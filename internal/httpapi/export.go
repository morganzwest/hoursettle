package httpapi

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/morganzwest/hoursettle/internal/app"
	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/workbook"
)

// What an export can hold, in the order it appears. The web app offers the
// same names.
var exportSheets = []string{
	"report", "clients", "projects", "people", "months", "agreements", "agreement-months", "fixed", "prepaid", "invoices", "unpaid", "entries", "each-client",
}

// What the sheets of time entries can show.
var entryColumns = []string{"date", "person", "client", "project", "agreement", "description", "hours", "billable", "counts-in", "locked"}

const mostClientSheets = 100

// choices reads a list like a,b from the address. Nothing means all of them.
func choices(w http.ResponseWriter, r *http.Request, name string, known []string) ([]string, bool) {
	text := r.URL.Query().Get(name)
	if text == "" {
		return known, true
	}
	list := strings.Split(text, ",")
	for _, c := range list {
		if !slices.Contains(known, c) {
			writeError(w, http.StatusBadRequest, "Choose "+name+" from "+strings.Join(known, ", ")+".")
			return nil, false
		}
	}
	return list, true
}

// export writes a report as an Excel file.
func (s *server) export(w http.ResponseWriter, r *http.Request) {
	f, ok := timeFilter(w, r)
	if !ok {
		return
	}
	sheets, ok := choices(w, r, "sheets", exportSheets)
	if !ok {
		return
	}
	columns, ok := choices(w, r, "columns", entryColumns)
	if !ok {
		return
	}
	e := exporter{s: s, ctx: r.Context(), user: currentUser(r), filter: f, layout: layout(r), columns: columns}
	e.book = workbook.New("Summary", r.URL.Query().Get("hours") == "clock")
	err := e.write(sheets)
	s.sendBook(w, r, e.book, fmt.Sprintf("report-%s-to-%s.xlsx", f.From, f.To), err)
}

// sendBook builds the whole file before sending any of it, so that a fault is
// an error and not half a file.
func (s *server) sendBook(w http.ResponseWriter, r *http.Request, b *workbook.Book, name string, err error) {
	var file bytes.Buffer
	if failed := b.Write(&file); err == nil {
		err = failed
	}
	if err != nil {
		s.reply(w, r, nil, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	_, _ = w.Write(file.Bytes())
}

type exporter struct {
	s       *server
	ctx     context.Context
	user    app.User
	filter  app.TimeFilter
	layout  app.Layout
	columns []string
	book    *workbook.Book
	links   []workbook.Link
}

func (e *exporter) add(name, about string, columns []workbook.Column, rows [][]any) {
	e.links = append(e.links, workbook.Link{Sheet: e.book.Table(name, columns, rows), About: about})
}

func longDate(d billing.Date) string { return d.Time().Format("2 January 2006") }

func (e *exporter) write(sheets []string) error {
	a := e.s.app
	report, err := a.ReportTime(e.ctx, e.user, e.filter, e.layout)
	if err != nil {
		return err
	}
	entries, err := a.Time(e.ctx, e.user, e.filter)
	if err != nil {
		return err
	}
	slices.Reverse(entries) // oldest first, as in a ledger
	agreements, err := a.ReportAgreements(e.ctx, e.filter)
	if err != nil {
		return err
	}
	invoices, err := a.ReportInvoices(e.ctx, e.filter)
	if err != nil {
		return err
	}
	want := func(name string) bool { return slices.Contains(sheets, name) }

	if want("report") {
		title := "By " + e.layout.Group
		if e.layout.Then != "" {
			title += " and " + e.layout.Then
		}
		columns, rows := pivotSheet(report.Columns, report.Rows, e.layout)
		e.add(title, "Hours grouped as they were on screen", columns, rows)
	}
	for _, by := range []struct{ sheet, title, group, about string }{
		{"clients", "Clients", app.ByClient, "Hours for each client"},
		{"projects", "Projects", app.ByProject, "Hours for each project"},
		{"people", "People", app.ByPerson, "Hours for each person"},
	} {
		if !want(by.sheet) {
			continue
		}
		l := app.Layout{Group: by.group}
		_, rows, err := app.Pivot(entries, l)
		if err != nil {
			return err
		}
		columns, values := pivotSheet(nil, rows, l)
		e.add(by.title, by.about, columns, values)
	}
	if want("months") {
		l := app.Layout{Group: app.ByClient, Across: app.ByMonth}
		months, rows, err := app.Pivot(entries, l)
		if err != nil {
			return err
		}
		columns, values := pivotSheet(months, rows, l)
		e.add("Clients by month", "A column of hours for each month", columns, values)
	}
	if want("agreements") {
		e.agreements(agreements)
	}
	if want("agreement-months") {
		e.agreementMonths(agreements)
	}
	if want("fixed") && len(agreements.Fixed) > 0 {
		e.fixed(agreements)
	}
	if want("prepaid") && len(agreements.Prepaid) > 0 {
		e.prepaid(agreements)
	}
	if want("invoices") {
		e.invoices(invoices)
	}
	if want("unpaid") {
		e.unpaid(invoices)
	}
	if want("entries") {
		columns, rows := e.entries(entries, e.columns)
		e.add("Time entries", "Every entry behind the figures", columns, rows)
	}
	if want("each-client") {
		if err := e.eachClient(entries); err != nil {
			return err
		}
	}
	return e.cover(report, agreements, invoices)
}

func (e *exporter) cover(report app.TimeReport, agreements app.AgreementReport, invoices app.InvoiceReport) error {
	a := e.s.app
	settings, err := a.Settings(e.ctx)
	if err != nil {
		return err
	}
	filter, err := a.DescribeFilter(e.ctx, e.filter)
	if err != nil {
		return err
	}
	c := workbook.Cover{
		Company: settings.CompanyName, Title: "Time and billing report", Sheets: e.links,
		Lines: append([]string{longDate(e.filter.From) + " to " + longDate(e.filter.To)}, filter...),
		Figures: []workbook.Figure{
			{Label: "Hours", Kind: workbook.Hours, Value: report.Total, Note: fmt.Sprintf("%d entries", report.Count)},
			{Label: "Billable hours", Kind: workbook.Hours, Value: report.Billable},
		},
	}
	c.Lines = append(c.Lines, "Made on "+a.Now().Format("2 January 2006")+" by "+e.user.Name)
	if logo, version := a.Logo(e.ctx); version == nil {
		c.Logo, c.Type = logo.Image, logo.Type
	}
	// These cover whole clients, so they would mislead beside one person's or
	// one project's hours.
	if e.filter.UserID == nil && e.filter.ProjectID == nil && e.filter.Billable == nil {
		c.Figures = append(c.Figures,
			workbook.Figure{Label: "Agreed fees", Kind: workbook.Money, Value: agreements.Fees, Note: "For the months in this period, before tax and any discounts"},
			workbook.Figure{Label: "Charges for hours over", Kind: workbook.Money, Value: agreements.Extra, Note: "Before tax and any discounts"},
		)
		if e.filter.AgreementID == nil {
			c.Figures = append(c.Figures,
				workbook.Figure{Label: "Invoiced", Kind: workbook.Money, Value: invoices.Subtotal, Note: fmt.Sprintf("%d issued in this period, before tax", invoices.Count)},
				workbook.Figure{Label: "Unpaid today", Kind: workbook.Money, Value: invoices.OwedAll.Total, Note: "From any period, with tax"},
			)
		}
	}
	hours := workbook.Series{Title: "Hours each " + report.Trend.Unit, Axis: map[string]string{
		app.ByDay: "Day", app.ByWeek: "Week from", app.ByMonth: "Month",
	}[report.Trend.Unit], Kind: workbook.Hours, Parts: []workbook.Part{{Name: "Billable"}, {Name: "Not billable"}}}
	for _, p := range report.Trend.Points {
		hours.Names = append(hours.Names, keyName(report.Trend.Unit, p.Key))
		hours.Parts[0].Values = append(hours.Parts[0].Values, p.Billable)
		hours.Parts[1].Values = append(hours.Parts[1].Values, p.Total-p.Billable)
	}
	c.Charts = append(c.Charts, hours)
	if e.filter.UserID == nil && e.filter.ProjectID == nil && e.filter.AgreementID == nil {
		billed := workbook.Series{Title: "Invoiced each month, before tax", Axis: "Month", Kind: workbook.Money, Parts: []workbook.Part{{Name: "Invoiced"}}}
		for _, m := range invoices.Months {
			billed.Names = append(billed.Names, keyName(app.ByMonth, m.Month.String()))
			billed.Parts[0].Values = append(billed.Parts[0].Values, m.Subtotal)
		}
		c.Charts = append(c.Charts, billed)
	}
	e.book.Cover("Summary", c)
	return nil
}

// keyName writes the key of a day, week or month for people.
func keyName(unit, key string) string {
	if unit == app.ByMonth {
		t, _ := time.Parse("2006-01", key)
		return t.Format("Jan 2006")
	}
	t, _ := time.Parse(time.DateOnly, key)
	return t.Format("2 Jan 2006")
}

var groupTitles = map[string]string{
	app.ByClient: "Client", app.ByProject: "Project", app.ByPerson: "Person", app.ByAgreement: "Agreement",
	app.ByMonth: "Month", app.ByWeek: "Week from", app.ByDay: "Day",
}

// groupColumns are the columns that name a row.
func groupColumns(group string) []workbook.Column {
	c := workbook.Column{Title: groupTitles[group], Width: 32}
	switch group {
	case app.ByMonth:
		c.Kind, c.Width = workbook.Month, 0
	case app.ByWeek, app.ByDay:
		c.Kind, c.Width = workbook.Date, 0
	}
	return []workbook.Column{c}
}

func groupValue(group string, r app.ReportRow) any {
	switch group {
	case app.ByMonth:
		var m billing.Month
		_ = m.UnmarshalText([]byte(r.Key))
		return m
	case app.ByWeek, app.ByDay:
		var d billing.Date
		_ = d.UnmarshalText([]byte(r.Key))
		return d
	case app.ByAgreement:
		return cmp.Or(r.Name, "Not billable")
	default:
		return cmp.Or(r.Name, "Internal")
	}
}

// detailed reports whether a group needs its client beside it. Only the first
// that could have it does.
func detailed(l app.Layout, group string) bool {
	hasClient := func(g string) bool { return g == app.ByProject || g == app.ByAgreement }
	return hasClient(group) && l.Group != app.ByClient && l.Then != app.ByClient && (group == l.Group || !hasClient(l.Group))
}

// names are the cells that say what a row is, from the outermost group in.
func names(l app.Layout, rows ...app.ReportRow) []any {
	out := []any{}
	for i, r := range rows {
		group := []string{l.Group, l.Then}[i]
		if detailed(l, group) {
			out = append(out, r.Detail)
		}
		out = append(out, groupValue(group, r))
	}
	return out
}

// pivotSheet lays a pivot out with a full set of names on every row, so that
// it can be sorted, filtered and pivoted again.
func pivotSheet(across []string, rows []app.ReportRow, l app.Layout) ([]workbook.Column, [][]any) {
	groups := []string{l.Group}
	if l.Then != "" {
		groups = append(groups, l.Then)
	}
	columns := []workbook.Column{}
	for _, g := range groups {
		if detailed(l, g) {
			columns = append(columns, workbook.Column{Title: "Client", Width: 28})
		}
		columns = append(columns, groupColumns(g)...)
	}
	for _, c := range across {
		title := keyName(l.Across, c)
		columns = append(columns, workbook.Column{Title: title, Kind: workbook.Hours, Total: true})
	}
	columns = append(columns,
		workbook.Column{Title: "Hours", Kind: workbook.Hours, Total: true},
		workbook.Column{Title: "Billable hours", Kind: workbook.Hours, Total: true},
		workbook.Column{Title: "Billable share", Kind: workbook.Percent, Of: "Billable hours", By: "Hours"},
		workbook.Column{Title: "Entries", Kind: workbook.Number, Total: true},
	)
	out := [][]any{}
	line := func(names []any, r app.ReportRow) {
		row := names
		for _, c := range r.Cells {
			row = append(row, c)
		}
		out = append(out, append(row, r.Total, r.Billable, nil, r.Count))
	}
	for _, r := range rows {
		if l.Then == "" {
			line(names(l, r), r)
			continue
		}
		for _, inner := range r.Rows {
			line(names(l, r, inner), inner)
		}
	}
	return columns, out
}

var kindNames = map[string]string{
	app.PayAsYouGo: "Pay as you go", app.Retainer: "Fixed retainer", app.Monthly: "Monthly hours", app.Rollover: "Monthly hours with rollover",
	app.Averaged: "Averaged hours",
}

// allowed leaves out the hours of an agreement that has none to run out of.
func allowed(unlimited bool, m billing.Minutes) any {
	if unlimited {
		return nil
	}
	return m
}

func (e *exporter) agreements(r app.AgreementReport) {
	columns := []workbook.Column{
		{Title: "Client", Width: 28}, {Title: "Agreement", Width: 24}, {Title: "Type", Width: 26},
		{Title: "Hours allowed", Kind: workbook.Hours, Total: true}, {Title: "Hours used", Kind: workbook.Hours, Total: true},
		{Title: "Hours charged as over", Kind: workbook.Hours, Total: true}, {Title: "Hours waived", Kind: workbook.Hours, Total: true},
		{Title: "Fees", Kind: workbook.Money, Total: true}, {Title: "Charges for hours over", Kind: workbook.Money, Total: true},
		{Title: "Total before tax", Kind: workbook.Money, Total: true},
		{Title: "Earned per hour", Kind: workbook.PerHour, Of: "Total before tax", By: "Hours used"},
		{Title: "Months still open", Kind: workbook.Number},
	}
	about := "Hours and fees for each agreement"
	if r.Elsewhere {
		about += ". Months invoiced elsewhere, before Hoursettle, are left out"
		columns = append(columns, workbook.Column{Title: "Months left out, invoiced elsewhere", Kind: workbook.Number, Width: 20})
	}
	rows := [][]any{}
	for _, a := range r.Rows {
		row := []any{
			a.ClientName, a.Name, kindNames[a.Kind], allowed(a.Unlimited, a.Allowed), a.Used, a.Billed, a.Waived,
			a.Fees, a.Extra, a.Fees + a.Extra, nil, a.Open,
		}
		if r.Elsewhere {
			row = append(row, a.Elsewhere)
		}
		rows = append(rows, row)
	}
	e.add("Agreements", about, columns, rows)
}

func (e *exporter) agreementMonths(r app.AgreementReport) {
	columns := []workbook.Column{
		{Title: "Client", Width: 28}, {Title: "Agreement", Width: 24}, {Title: "Month", Kind: workbook.Month},
		{Title: "Hours allowed", Kind: workbook.Hours, Total: true}, {Title: "Hours used", Kind: workbook.Hours, Total: true},
		{Title: "Over or under so far", Kind: workbook.Hours}, {Title: "Settled", Width: 10},
		{Title: "Hours charged as over", Kind: workbook.Hours, Total: true}, {Title: "Hours waived", Kind: workbook.Hours, Total: true},
		{Title: "Hours carried on", Kind: workbook.Hours, Total: true},
		{Title: "Fee", Kind: workbook.Money, Total: true}, {Title: "Charges for hours over", Kind: workbook.Money, Total: true},
		{Title: "Closed", Width: 10},
	}
	rows := [][]any{}
	for _, a := range r.Rows {
		for _, m := range a.Months {
			rows = append(rows, []any{
				a.ClientName, a.Name, m.Month, allowed(a.Unlimited, m.Allowed), m.Used, allowed(a.Unlimited, m.Balance), yesNo(m.Settles),
				m.Billed, m.Waived, m.CarriedOut, m.Fee, m.Extra, yesNo(m.Closed),
			})
		}
	}
	e.add("Agreements by month", "The working behind each agreement", columns, rows)
}

func (e *exporter) fixed(r app.AgreementReport) {
	columns := []workbook.Column{
		{Title: "Client", Width: 28}, {Title: "Project", Width: 28}, {Title: "Price", Kind: workbook.Money, Total: true},
		{Title: "Hours estimated", Kind: workbook.Hours, Total: true}, {Title: "Hours used", Kind: workbook.Hours, Total: true},
		{Title: "Earned per hour", Kind: workbook.PerHour, Of: "Price", By: "Hours used"},
	}
	rows := [][]any{}
	for _, x := range r.Fixed {
		rows = append(rows, []any{x.ClientName, x.Name, x.Fee, x.Estimate, x.Used})
	}
	e.add("Fixed prices", "Projects worked on in this period, over their whole life", columns, rows)
}

func (e *exporter) prepaid(r app.AgreementReport) {
	columns := []workbook.Column{
		{Title: "Client", Width: 28}, {Title: "Agreement", Width: 24}, {Title: "Hours added", Kind: workbook.Hours, Total: true},
		{Title: "Hours used", Kind: workbook.Hours, Total: true}, {Title: "Hours expired", Kind: workbook.Hours, Total: true},
		{Title: "Hours left", Kind: workbook.Hours, Total: true}, {Title: "Price of hours added", Kind: workbook.Money, Total: true},
	}
	rows := [][]any{}
	for _, x := range r.Prepaid {
		rows = append(rows, []any{x.ClientName, x.Name, x.Added, x.Used, x.Expired, x.Left, x.Price})
	}
	e.add("Prepaid hours", "Hours bought up front, and what is left of them", columns, rows)
}

func (e *exporter) invoices(r app.InvoiceReport) {
	columns := []workbook.Column{
		{Title: "Number", Kind: workbook.Serial}, {Title: "Client", Width: 28}, {Title: "Reference", Width: 16}, {Title: "Agreement", Width: 24},
		{Title: "Month", Kind: workbook.Month}, {Title: "Issued", Kind: workbook.Date}, {Title: "Due", Kind: workbook.Date}, {Title: "Paid", Kind: workbook.Date},
		{Title: "Status", Width: 11}, {Title: "Before tax", Kind: workbook.Money, Total: true}, {Title: "Tax", Kind: workbook.Money, Total: true},
		{Title: "Total", Kind: workbook.Money, Total: true}, {Title: "Still to pay", Kind: workbook.Money, Total: true},
	}
	rows := [][]any{}
	for _, i := range r.Invoices {
		status, owed := "Paid", billing.Pence(0)
		if i.Status == app.Issued {
			if status, owed = "Issued", i.Total; i.Overdue {
				status = "Overdue"
			}
		}
		rows = append(rows, []any{
			i.Number, i.ClientName, i.Reference, i.AgreementName, i.Month, i.IssuedOn, i.DueOn, i.PaidOn, status, i.Subtotal, i.Tax, i.Total, owed,
		})
	}
	e.add("Invoices", "Issued in this period", columns, rows)
}

func (e *exporter) unpaid(r app.InvoiceReport) {
	columns := []workbook.Column{{Title: "Client", Width: 32}, {Title: "Total to pay", Kind: workbook.Money, Total: true}}
	for i, name := range app.LateBy {
		if i > 0 {
			name += " late"
		}
		columns = append(columns, workbook.Column{Title: name, Kind: workbook.Money, Total: true})
	}
	rows := [][]any{}
	for _, o := range r.Owed {
		row := []any{o.Name, o.Total}
		for _, p := range o.Late {
			row = append(row, p)
		}
		rows = append(rows, row)
	}
	e.add("Unpaid", "Everything owed today, by how late it is", columns, rows)
}

// entries lays out time with the chosen columns.
func (e *exporter) entries(list []app.TimeEntry, chosen []string) ([]workbook.Column, [][]any) {
	all := map[string]struct {
		column workbook.Column
		value  func(app.TimeEntry) any
	}{
		"date":        {workbook.Column{Title: "Date", Kind: workbook.Date}, func(e app.TimeEntry) any { return e.WorkedOn }},
		"person":      {workbook.Column{Title: "Person", Width: 20}, func(e app.TimeEntry) any { return e.UserName }},
		"client":      {workbook.Column{Title: "Client", Width: 26}, func(e app.TimeEntry) any { return cmp.Or(e.ClientName, "Internal") }},
		"project":     {workbook.Column{Title: "Project", Width: 26}, func(e app.TimeEntry) any { return e.ProjectName }},
		"agreement":   {workbook.Column{Title: "Agreement", Width: 20}, func(e app.TimeEntry) any { return e.Agreement }},
		"description": {workbook.Column{Title: "Description", Kind: workbook.Long}, func(e app.TimeEntry) any { return e.Description }},
		"hours":       {workbook.Column{Title: "Hours", Kind: workbook.Hours, Total: true}, func(e app.TimeEntry) any { return e.Minutes }},
		"billable":    {workbook.Column{Title: "Billable", Width: 11}, func(e app.TimeEntry) any { return yesNo(e.Billable) }},
		"counts-in":   {workbook.Column{Title: "Counts in", Kind: workbook.Month}, func(e app.TimeEntry) any { return e.CountsIn }},
		"locked":      {workbook.Column{Title: "Month closed", Width: 11}, func(e app.TimeEntry) any { return yesNo(e.Locked) }},
	}
	columns, rows := []workbook.Column{}, make([][]any, 0, len(list))
	picked := []func(app.TimeEntry) any{}
	for _, name := range entryColumns { // always in the same order
		if slices.Contains(chosen, name) {
			columns, picked = append(columns, all[name].column), append(picked, all[name].value)
		}
	}
	for _, x := range list {
		row := make([]any, len(picked))
		for i, value := range picked {
			row[i] = value(x)
		}
		rows = append(rows, row)
	}
	return columns, rows
}

// eachClient adds a sheet of time for every client, ready to send to them.
func (e *exporter) eachClient(entries []app.TimeEntry) error {
	names, byClient := map[int64]string{}, map[int64][]app.TimeEntry{}
	for _, x := range entries {
		if x.ClientID != nil {
			names[*x.ClientID] = x.ClientName
			byClient[*x.ClientID] = append(byClient[*x.ClientID], x)
		}
	}
	if len(names) > mostClientSheets {
		return &app.Error{Reason: app.Invalid, Message: fmt.Sprintf(
			"That is %d clients, and a file can have a sheet each for up to %d. Choose a client or a team, or leave those sheets out.", len(names), mostClientSheets)}
	}
	ids := []int64{}
	for id := range names {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b int64) int { return strings.Compare(strings.ToLower(names[a]), strings.ToLower(names[b])) })
	chosen := slices.DeleteFunc(slices.Clone(e.columns), func(c string) bool { return c == "client" })
	if len(chosen) == 0 {
		chosen = []string{"hours"}
	}
	for _, id := range ids {
		columns, rows := e.entries(byClient[id], chosen)
		e.add(names[id], "Time for this client", columns, rows)
	}
	return nil
}

// portalExport writes a client's month as an Excel file, holding just what
// they can see on the page.
func (s *server) portalExport(w http.ResponseWriter, r *http.Request, clientID int64, m billing.Month) {
	time, err := s.app.PortalTime(r.Context(), clientID, m)
	if err == nil && !time.View.Downloads {
		err = &app.Error{Reason: app.NotFound, Message: "There is nothing at this address."}
	}
	if err != nil {
		s.reply(w, r, nil, err)
		return
	}
	settings, err := s.app.Settings(r.Context())
	if err != nil {
		s.reply(w, r, nil, err)
		return
	}
	b := workbook.New("Summary", false)
	month := m.First().Time().Format("January 2006")
	cover := workbook.Cover{
		Company: settings.CompanyName, Title: time.ClientName + ", " + month, Lines: []string{"Time for the month"},
		Figures: []workbook.Figure{{Label: "Hours", Kind: workbook.Hours, Value: time.Total}},
	}
	if logo, err := s.app.Logo(r.Context()); err == nil {
		cover.Logo, cover.Type = logo.Image, logo.Type
	}
	totals := func(sheet, name string, list []app.PortalTotal) {
		if len(list) == 0 {
			return
		}
		rows := [][]any{}
		for _, t := range list {
			rows = append(rows, []any{t.Name, t.Minutes})
		}
		cover.Sheets = append(cover.Sheets, workbook.Link{Sheet: b.Table(sheet, []workbook.Column{
			{Title: name, Width: 36}, {Title: "Hours", Kind: workbook.Hours, Total: true},
		}, rows), About: "Hours for each " + strings.ToLower(name)})
	}
	totals("Projects", "Project", time.Projects)
	totals("People", "Person", time.People)
	if time.Entries != nil {
		columns := []workbook.Column{{Title: "Date", Kind: workbook.Date}, {Title: "Project", Width: 28}}
		if time.View.People {
			columns = append(columns, workbook.Column{Title: "Person", Width: 22})
		}
		if time.View.Descriptions {
			columns = append(columns, workbook.Column{Title: "Work", Kind: workbook.Long})
		}
		columns = append(columns, workbook.Column{Title: "Hours", Kind: workbook.Hours, Total: true})
		if time.View.Unbilled {
			columns = append(columns, workbook.Column{Title: "Charged", Width: 11})
		}
		rows := [][]any{}
		for _, x := range time.Entries {
			row := []any{x.WorkedOn, x.Project}
			if time.View.People {
				row = append(row, x.Person)
			}
			if time.View.Descriptions {
				row = append(row, x.Description)
			}
			if row = append(row, x.Minutes); time.View.Unbilled {
				row = append(row, yesNo(x.Billable))
			}
			rows = append(rows, row)
		}
		cover.Sheets = append(cover.Sheets, workbook.Link{Sheet: b.Table("Time", columns, rows), About: "Each piece of work"})
	}
	b.Cover("Summary", cover)
	s.sendBook(w, r, b, "time-"+m.String()+".xlsx", nil)
}
