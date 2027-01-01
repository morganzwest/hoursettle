package app

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"maps"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/csvfile"
	"github.com/morganzwest/hoursettle/internal/store"
)

// Kinds of file.
const (
	ImportClients  = "clients"
	ImportProjects = "projects"
	ImportTime     = "time"
)

// MostImported is the largest file, in bytes.
const MostImported = 5 << 20

const (
	mostTimeLines  = 20_000
	mostOtherLines = 2_000
	mostShown      = 200 // lines of each sort in a preview
	mostProblems   = 100
	mostUnused     = 20
)

// ImportOptions say what to do with a file.
type ImportOptions struct {
	Kind string
	File string // its name
	// Save is the Check of a preview. Empty saves nothing.
	Save string
	// NotBillable saves time that can no longer be billed as not billable.
	// Without it, such time is a problem.
	NotBillable bool
	// BilledTo is the last day that has already been billed. Time up to then
	// is saved as not billable.
	BilledTo *billing.Date
	// AddPeople adds anyone missing, as someone who has left. Admins only.
	AddPeople bool
}

// ImportPreview is what saving a file would do.
type ImportPreview struct {
	Kind     string          `json:"kind"`
	File     string          `json:"file"`
	New      int             `json:"new"`
	Existing int             `json:"existing"`
	Wrong    int             `json:"wrong"`
	Unused   []string        `json:"unused"` // headings
	Problems []ImportProblem `json:"problems"`
	Columns  []string        `json:"columns"`
	Rows     []ImportRow     `json:"rows"` // the first of them
	// Check stands for exactly this outcome. Saving needs it.
	Check string `json:"check"`
	Saved bool   `json:"saved"`

	// For time only.
	Minutes    billing.Minutes `json:"minutes"`
	From       *billing.Date   `json:"from"`
	To         *billing.Date   `json:"to"`
	Unbillable int             `json:"unbillable"` // lines that can no longer be billed
	WillBill   []ImportBill    `json:"willBill"`
	// WillAsk is time that is marked as already billed, under agreements that
	// would still invoice those months.
	WillAsk []ImportBill `json:"willAsk"`
	// TooLate is time from months that were invoiced elsewhere, which would count
	// if they had not been closed.
	TooLate []ImportBill `json:"tooLate"`
	// Without is time that is marked as already billed, by project, where the
	// project has no agreement that it could count towards yet.
	Without     []ImportBill `json:"without"`
	NewPeople   []string     `json:"newPeople"`
	CanAdd      int          `json:"canAdd"`    // people missing who could be added
	ToApprove   int          `json:"toApprove"` // the importer's own weeks that need approving after this
	NewClients  []string     `json:"newClients"`
	NewProjects [][2]string  `json:"newProjects"` // client and name
}

// ImportProblem is something wrong with some lines.
type ImportProblem struct {
	Where   string `json:"where"`
	Message string `json:"message"`
	lines   []int
}

// ImportRow is one line, as it would be saved.
type ImportRow struct {
	Line     int      `json:"line"`
	Existing bool     `json:"existing"`
	Cells    []string `json:"cells"`
	Note     string   `json:"note,omitempty"`
}

// ImportBill warns that old time would still be billed.
type ImportBill struct {
	ID        int64           `json:"id"` // of the agreement, as two can have one name
	Agreement string          `json:"agreement"`
	Minutes   billing.Minutes `json:"minutes"`
	From      billing.Month   `json:"from"`
	To        billing.Month   `json:"to"`
	Prepaid   bool            `json:"prepaid"` // it is taken from hours they have bought
}

// ImportRecord is a file that was imported.
type ImportRecord struct {
	ID       int64      `json:"id"`
	Kind     string     `json:"kind"`
	File     string     `json:"file"`
	Added    int32      `json:"added"`
	By       string     `json:"by"`
	At       time.Time  `json:"at"`
	UndoneAt *time.Time `json:"undoneAt"`
	// Undo is how much time would be taken away, or 0 if it cannot be.
	Undo   int64 `json:"undo"`
	Locked bool  `json:"locked"` // some of it is in a closed month
}

// The columns of each kind of file, and the other names they go by. The first
// is used in the example, and in messages.
var importColumns = map[string][]struct {
	key      string
	names    []string
	required bool
}{
	ImportClients: {
		{"name", []string{"Name", "Client", "Client name", "Company", "Company name", "Customer", "Contact organisation"}, true},
		{"contact", []string{"Contact", "Contact name", "Contact person"}, false},
		{"email", []string{"Email", "Contact email", "Email address", "E-mail"}, false},
		{"address", []string{"Address", "Billing address", "Postal address"}, false},
		{"reference", []string{"Reference", "Purchase order", "PO", "PO number", "Account number"}, false},
		{"days", []string{"Days to pay", "Payment days", "Payment terms", "Terms"}, false},
		{"invoices", []string{"Email for invoices", "Invoice email", "Invoices to", "Accounts email", "Billing email"}, false},
	},
	ImportProjects: {
		{"client", []string{"Client", "Client name", "Customer", "Company"}, false},
		{"name", []string{"Project", "Project name", "Name"}, true},
		{"agreement", []string{"Agreement", "Billed under", "Retainer"}, false},
		{"people", []string{"People", "Members", "Team", "Assigned to"}, false},
	},
	ImportTime: {
		{"date", []string{"Date", "Day", "Start date", "Worked on", "Spent date"}, true},
		{"person", []string{"Person", "User", "Name", "Who", "Staff", "Team member", "Employee", "Consultant"}, false},
		{"first", []string{"First name"}, false},
		{"last", []string{"Last name", "Surname"}, false},
		{"email", []string{"Email", "Email address", "User email"}, false},
		{"client", []string{"Client", "Client name", "Customer", "Company"}, false},
		{"project", []string{"Project", "Project name"}, true},
		{"hours", []string{"Hours", "Hours worked", "Duration (decimal)", "Duration (h)", "Duration", "Time (decimal)", "Time (h)", "Time"}, false},
		{"minutes", []string{"Minutes", "Mins"}, false},
		{"description", []string{"Description", "Notes", "Note", "Details", "What", "Work done"}, false},
		{"task", []string{"Task", "Task name", "Activity"}, false}, // for lines without a description
		{"billable", []string{"Billable", "Billable?", "Chargeable"}, false},
	},
}

// ImportExample is a file to start from.
func ImportExample(kind string) ([][]string, error) {
	switch kind {
	case ImportClients:
		return [][]string{
			{"Name", "Contact", "Email", "Address", "Reference", "Days to pay", "Email for invoices"},
			{"Harbour Hotels", "Ruth Adeyemi", "ruth@harbour.example", "4 Quay Street, Bristol BS1 4DB", "PO-1182", "30", "accounts@harbour.example"},
			{"Northfold", "", "", "", "", "", ""},
		}, nil
	case ImportProjects:
		return [][]string{
			{"Client", "Project", "Agreement", "People"},
			{"Harbour Hotels", "Website", "Support", "sam@example.com; tom@example.com"},
			{"", "Training", "", ""},
		}, nil
	case ImportTime:
		return [][]string{
			{"Date", "Person", "Client", "Project", "Hours", "Description", "Billable"},
			{"02/03/2026", "sam@example.com", "Harbour Hotels", "Website", "1.5", "Fixed the booking form", "Yes"},
			{"03/03/2026", "Sam Okoro", "", "Training", "0:45", "Read about accessibility", "No"},
		}, nil
	}
	return nil, errNoImport
}

var errNoImport = &Error{NotFound, "Choose clients, projects or time."}

// reading is a file being made sense of.
type reading struct {
	out      *ImportPreview
	column   map[string]int
	exported bool           // from Hoursettle, going by its headings
	problems map[string]int // where each message is in out.Problems
	hidden   int
	shown    map[bool]int
	check    hash.Hash
}

func read(kind, file string, raw []byte) (*reading, []csvfile.Row, error) {
	columns, ok := importColumns[kind]
	if !ok {
		return nil, nil, errNoImport
	}
	if len(raw) > MostImported {
		return nil, nil, invalid("That file is larger than 5 MB. Split it into several.")
	}
	most := mostOtherLines
	if kind == ImportTime {
		most = mostTimeLines
	}
	table, err := csvfile.Read(raw, most)
	if err != nil {
		return nil, nil, &Error{Invalid, err.Error()}
	}
	r := &reading{column: map[string]int{}, problems: map[string]int{}, shown: map[bool]int{}, check: sha256.New()}
	r.out = &ImportPreview{
		Kind: kind, File: file, Unused: []string{}, Problems: []ImportProblem{}, Columns: []string{}, Rows: []ImportRow{},
		WillBill: []ImportBill{}, WillAsk: []ImportBill{}, TooLate: []ImportBill{}, NewPeople: []string{}, NewClients: []string{}, NewProjects: [][2]string{},
	}
	at := map[string]int{}
	for i, h := range table.Headings {
		if _, twice := at[plainly(h)]; !twice {
			at[plainly(h)] = i
		}
	}
	has := func(names ...string) bool {
		return slices.ContainsFunc(names, func(name string) bool { _, ok := at[name]; return ok })
	}
	r.exported = has("counts in") // which no other program has
	if kind != ImportTime && has("date") && has("hours", "minutes", "time", "duration") {
		return nil, nil, invalid("This looks like a file of time, as it has dates and hours. Choose Time first.")
	} else if kind == ImportClients && has("project", "project name") {
		return nil, nil, invalid("This looks like a file of projects. Choose Projects first.")
	}
	clients := has("client", "client name", "customer", "company", "company name")
	if kind == ImportClients && clients && has("name") {
		return nil, nil, invalid("This file has two names on each line. If Name is a person, call that column Contact. If it is a project, choose Projects first.")
	} else if kind == ImportProjects && !clients && !has("project", "project name") && has("contact", "contact name", "email", "contact email", "address") {
		return nil, nil, invalid("This looks like a file of clients. Choose Clients first.")
	}
	used := map[int]bool{}
	for _, c := range columns {
		// The best name first, so that "Name" is only used if nothing fits better.
		for _, name := range c.names {
			if i, ok := at[plainly(name)]; ok && !used[i] {
				r.column[c.key], used[i] = i, true
				break
			}
		}
		if _, found := r.column[c.key]; !found && c.required {
			return nil, nil, invalid("There is no column called %s. The first line of the file should be headings.", c.names[0])
		}
	}
	for i, h := range table.Headings {
		if used[i] || h == "" {
			continue
		}
		if len(r.out.Unused) == mostUnused {
			r.out.Unused = append(r.out.Unused, "and more")
			break
		}
		r.out.Unused = append(r.out.Unused, shorten(h, 60))
	}
	rows := table.Rows[:0]
	for _, row := range table.Rows {
		// If something has been cut in two, none of the line can be relied on.
		stray := false
		for i, cell := range row.Cells {
			stray = stray || cell != "" && (i >= len(table.Headings) || table.Headings[i] == "")
		}
		if stray {
			r.wrong(row.Line, invalid("There is something in a column without a heading. Put quotation marks around text with commas in it, or give the column a heading."))
			continue
		}
		rows = append(rows, row)
	}
	return r, rows, nil
}

func (r *reading) has(key string) bool { _, ok := r.column[key]; return ok }

func (r *reading) cell(row csvfile.Row, key string) string {
	if i, ok := r.column[key]; ok && i < len(row.Cells) {
		return row.Cells[i]
	}
	return ""
}

// wrong notes a problem with a line, beside others with the same one.
func (r *reading) wrong(line int, err error) {
	message := err.Error()
	r.out.Wrong++
	r.decide(line, "wrong", message)
	if i, ok := r.problems[message]; ok {
		r.out.Problems[i].lines = append(r.out.Problems[i].lines, line)
		return
	}
	if len(r.out.Problems) == mostProblems {
		r.hidden++
		return
	}
	r.problems[message] = len(r.out.Problems)
	r.out.Problems = append(r.out.Problems, ImportProblem{Message: message, lines: []int{line}})
}

func (r *reading) show(line int, existing bool, note string, cells ...string) {
	if r.out.New++; existing {
		r.out.New--
		r.out.Existing++
	}
	if r.shown[existing]++; r.shown[existing] <= mostShown {
		r.out.Rows = append(r.out.Rows, ImportRow{line, existing, cells, note})
	}
}

// decide adds to what the preview's check stands for.
func (r *reading) decide(parts ...any) { fmt.Fprintf(r.check, "%q\n", parts) }

func (r *reading) finish() {
	slices.SortStableFunc(r.out.Problems, func(a, b ImportProblem) int { return a.lines[0] - b.lines[0] })
	for i := range r.out.Problems {
		r.out.Problems[i].Where = csvfile.Lines(r.out.Problems[i].lines)
	}
	if r.hidden > 0 {
		r.out.Problems = append(r.out.Problems, ImportProblem{Where: "Others", Message: fmt.Sprintf("%d more lines have problems of their own.", r.hidden)})
	}
	r.out.Check = hex.EncodeToString(r.check.Sum(nil))
}

// same compares names as a person would.
func same(a, b string) bool { return plainly(a) == plainly(b) }

func plainly(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// Import shows what a file would add, and adds it if o.Save is set. Then
// everything new in it is saved, or nothing is.
func (a *App) Import(ctx context.Context, u User, raw []byte, o ImportOptions) (ImportPreview, error) {
	o.File = shorten(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return -1
		}
		return c
	}, path.Base(strings.ReplaceAll(o.File, `\`, "/"))), 100)
	if o.AddPeople && !u.Can(ScopeAdmin) {
		return ImportPreview{}, &Error{Forbidden, "Only an admin can add people."}
	}
	// A large file takes a lot of memory, so there are only so many at once.
	select {
	case a.importing <- struct{}{}:
		defer func() { <-a.importing }()
	case <-ctx.Done():
		return ImportPreview{}, ctx.Err()
	}
	r, rows, err := read(o.Kind, o.File, raw)
	if err != nil {
		return ImportPreview{}, err
	}
	err = a.tx(ctx, func(q *store.Queries) error {
		if o.Save != "" {
			if err := q.LockImports(ctx); err != nil {
				return err
			}
		}
		var save func(int64) error
		var err error
		switch o.Kind {
		case ImportClients:
			save, err = a.planClients(ctx, q, r, rows)
		case ImportProjects:
			save, err = a.planProjects(ctx, q, r, rows)
		default:
			save, err = a.planTime(ctx, q, r, rows, u, o)
		}
		if r.finish(); err != nil || o.Save == "" {
			return err
		}
		switch {
		case r.out.Check != o.Save:
			return conflict("Something has changed since you looked at this file. Look again, then save it.")
		case r.out.Wrong > 0:
			return conflict("Nothing can be saved while there are problems in the file.")
		case r.out.New == 0:
			return conflict("There is nothing new in this file.")
		}
		id, err := q.AddImport(ctx, store.AddImportParams{Kind: o.Kind, File: o.File, Added: int32(r.out.New), ByName: u.Name, CreatedAt: a.now()})
		if err != nil {
			return err
		}
		if err := save(id); err != nil {
			return err
		}
		r.out.Saved = true
		area, what := AreaClients, plural(r.out.New, strings.TrimSuffix(o.Kind, "s"))
		if o.Kind == ImportTime {
			area, what = AreaTime, plural(r.out.New, "line")+" of time"
		}
		return a.record(ctx, q, area, "Imported %s from %s", what, o.File)
	})
	return *r.out, err
}

// busy turns two transactions that waited for each other into something to try
// again.
func busy(err error) error {
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "40P01" {
		return conflict("Somebody was changing the same things. Try again.")
	}
	return err
}

func (a *App) planClients(ctx context.Context, q *store.Queries, r *reading, rows []csvfile.Row) (func(int64) error, error) {
	have, err := q.ListClients(ctx, nil)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, c := range have {
		names[plainly(c.Name)] = true
	}
	r.out.Columns = []string{"Name", "Contact", "Email", "Address", "Reference", "Days to pay", "Email for invoices"}
	seen := map[string]Client{}
	line := map[string]int{}
	var list []Client
	for _, row := range rows {
		c := Client{
			Name: strings.Join(strings.Fields(r.cell(row, "name")), " "), ContactName: r.cell(row, "contact"), ContactEmail: r.cell(row, "email"),
			Address: r.cell(row, "address"), Reference: r.cell(row, "reference"), InvoiceEmail: r.cell(row, "invoices"),
		}
		days := strings.TrimSuffix(strings.ToLower(r.cell(row, "days")), " days")
		if days != "" {
			var n int32
			if _, err := fmt.Sscanf(days, "%d", &n); err != nil || fmt.Sprint(n) != days {
				r.wrong(row.Line, invalid("%s is not a number of days to pay.", shorten(r.cell(row, "days"), 40)))
				continue
			}
			c.PaymentDays = &n
		}
		if err := c.check(); err != nil {
			for _, email := range []string{c.ContactEmail, c.InvoiceEmail} {
				if _, bad := checkEmail(email); bad != nil && email != "" && bad.Error() == err.Error() {
					err = invalid("%s is not an email address.", shorten(email, 60))
					break
				}
			}
			r.wrong(row.Line, err)
			continue
		}
		key := plainly(c.Name)
		first, twice := seen[key]
		note := ""
		switch {
		case names[key]:
		case twice && !sameClient(first, c):
			r.wrong(row.Line, invalid("%s is on line %d too, with different details.", c.Name, line[key]))
			continue
		case twice:
			note = fmt.Sprintf("The same as line %d", line[key])
		default:
			seen[key], line[key] = c, row.Line
			list = append(list, c)
		}
		existing := names[key] || twice
		r.decide(row.Line, existing, c.Name, c.ContactName, c.ContactEmail, c.Address, c.Reference, days, c.InvoiceEmail)
		r.show(row.Line, existing, note, c.Name, c.ContactName, c.ContactEmail, c.Address, c.Reference, days, c.InvoiceEmail)
	}
	return func(int64) error {
		for _, c := range list {
			id, err := q.CreateClient(ctx, store.CreateClientParams{
				Name: c.Name, ContactName: c.ContactName, ContactEmail: c.ContactEmail, Address: c.Address,
				Reference: c.Reference, PaymentDays: c.PaymentDays, InvoiceEmail: c.InvoiceEmail,
			})
			if err != nil {
				return taken(err, clientTaken)
			}
			if err := a.announce(ctx, q, ClientAdded, about{Client: &id}); err != nil {
				return err
			}
		}
		return nil
	}, nil
}

func sameClient(a, b Client) bool {
	days := equalPtr(a.PaymentDays, b.PaymentDays)
	a.PaymentDays, b.PaymentDays, a.Name = nil, nil, b.Name
	return days && a == b
}

// directory finds clients, projects and people by what a file calls them.
type directory struct {
	clients  map[string][]store.Client
	projects map[string][]store.ListProjectsRow // by client and name
	emails   map[string]store.User
	names    map[string][]store.User
}

func loadDirectory(ctx context.Context, q *store.Queries) (*directory, error) {
	d := &directory{map[string][]store.Client{}, map[string][]store.ListProjectsRow{}, map[string]store.User{}, map[string][]store.User{}}
	clients, err := q.ListClients(ctx, nil)
	if err != nil {
		return nil, err
	}
	for _, c := range clients {
		d.clients[plainly(c.Name)] = append(d.clients[plainly(c.Name)], c)
	}
	projects, err := q.ListProjects(ctx, store.ListProjectsParams{})
	if err != nil {
		return nil, err
	}
	for _, p := range projects {
		key := projectKey(p.ClientID, p.Name)
		d.projects[key] = append(d.projects[key], p)
	}
	users, err := q.ListUsers(ctx)
	for _, u := range users {
		d.emails[strings.ToLower(u.Email)] = u
		d.names[plainly(u.Name)] = append(d.names[plainly(u.Name)], u)
	}
	return d, err
}

func projectKey(client *int64, name string) string {
	id := int64(0)
	if client != nil {
		id = *client
	}
	return fmt.Sprintf("%d %s", id, plainly(name))
}

// client returns nil for internal work.
func (d *directory) client(name string) (*store.Client, error) {
	found := d.clients[plainly(name)]
	switch {
	case name == "" || len(found) == 0 && same(name, "internal"):
		return nil, nil
	case len(found) == 0:
		return nil, invalid("There is no client called %s. Import or add them first.", shorten(name, 100))
	case len(found) > 1:
		return nil, invalid("There are %d clients called %s.", len(found), found[0].Name)
	}
	return &found[0], nil
}

func (d *directory) person(who string) (store.User, error) {
	if u, ok := d.emails[strings.ToLower(who)]; ok {
		return u, nil
	}
	found := d.names[plainly(who)]
	switch {
	case len(found) == 1:
		return found[0], nil
	case len(found) > 1:
		return store.User{}, invalid("There are %d people called %s. Use their email address.", len(found), found[0].Name)
	case strings.Contains(who, "@"):
		return store.User{}, invalid("Nobody here has the email address %s.", shorten(who, 100))
	}
	return store.User{}, invalid("Nobody here is called %s. Use their email address.", shorten(who, 100))
}

func (a *App) planProjects(ctx context.Context, q *store.Queries, r *reading, rows []csvfile.Row) (func(int64) error, error) {
	d, err := loadDirectory(ctx, q)
	if err != nil {
		return nil, err
	}
	agreements, err := q.ListAgreements(ctx, store.ListAgreementsParams{})
	if err != nil {
		return nil, err
	}
	// New work is for the agreement that took over, which often has the same name.
	after := map[int64]store.Agreement{}
	for _, g := range agreements {
		if g.Agreement.ReplacesID != nil {
			after[*g.Agreement.ReplacesID] = g.Agreement
		}
	}
	r.out.Columns = []string{"Client", "Project", "Agreement", "People"}
	type project struct {
		name              string
		client, agreement *int64
		people            []int64
	}
	var list []project
	line, said := map[string]int{}, map[string]string{}
rows:
	for _, row := range rows {
		p := project{name: strings.Join(strings.Fields(r.cell(row, "name")), " "), people: []int64{}}
		if err := text(&p.name, "a name for the project", 100); err != nil {
			r.wrong(row.Line, err)
			continue
		}
		client, err := d.client(r.cell(row, "client"))
		if err != nil {
			r.wrong(row.Line, err)
			continue
		}
		clientName := "Internal"
		if client != nil {
			p.client, clientName = &client.ID, client.Name
		}
		agreement := "None, so time cannot be billed"
		if name := r.cell(row, "agreement"); name != "" {
			var found []store.Agreement
			for _, g := range agreements {
				if client != nil && g.Agreement.ClientID == client.ID && same(g.Agreement.Name, name) {
					now := g.Agreement
					for next, ok := after[now.ID]; ok; next, ok = after[now.ID] {
						now = next
					}
					if !slices.ContainsFunc(found, func(f store.Agreement) bool { return f.ID == now.ID }) {
						found = append(found, now)
					}
				}
			}
			if len(found) != 1 {
				if len(found) == 0 {
					err = invalid("%s has no agreement called %s. Add it first, or leave this empty.", clientName, shorten(name, 100))
				} else {
					err = invalid("%s has %d agreements called %s. Leave this empty, and choose one afterwards.", clientName, len(found), found[0].Name)
				}
				r.wrong(row.Line, err)
				continue
			}
			p.agreement, agreement = &found[0].ID, found[0].Name
		}
		var names []string
		for _, who := range strings.FieldsFunc(r.cell(row, "people"), func(c rune) bool { return c == ',' || c == ';' || c == '\n' }) {
			if who = strings.TrimSpace(who); who == "" {
				continue
			}
			u, err := d.person(who)
			if err != nil {
				if strings.Contains(who, "@") {
					err = invalid("%s Leave them out, or an admin can invite them first.", err)
				}
				r.wrong(row.Line, err)
				continue rows
			}
			if !slices.Contains(p.people, u.ID) {
				p.people, names = append(p.people, u.ID), append(names, u.Name)
			}
		}
		key := projectKey(p.client, p.name)
		there := len(d.projects[key]) > 0
		first, twice := line[key]
		note, all := "", agreement+strings.Join(names, ",")
		switch {
		case there:
		case twice && said[key] != all:
			r.wrong(row.Line, invalid("%s, %s is on line %d too, with different details.", clientName, p.name, first))
			continue
		case twice:
			note = fmt.Sprintf("The same as line %d", first)
		default:
			line[key], said[key] = row.Line, all
			list = append(list, p)
		}
		r.decide(row.Line, there || twice, key, p.name, agreement, p.people)
		r.show(row.Line, there || twice, note, clientName, p.name, agreement, strings.Join(names, ", "))
	}
	return func(int64) error {
		// Again, in order and locked: one may have been replaced since.
		now := map[int64]*int64{}
		for _, p := range list {
			if p.agreement != nil {
				now[*p.agreement] = nil
			}
		}
		for _, id := range slices.Sorted(maps.Keys(now)) {
			if now[id], err = successor(ctx, q, &id); err != nil {
				return err
			}
		}
		for _, p := range list {
			if p.agreement != nil {
				p.agreement = now[*p.agreement]
			}
			id, err := q.CreateProject(ctx, store.CreateProjectParams{Name: p.name, ClientID: p.client, AgreementID: p.agreement})
			if err != nil {
				return err
			}
			if err := q.AddProjectMembers(ctx, store.AddProjectMembersParams{ProjectID: id, UserIds: p.people, AddedOn: a.today().Time()}); err != nil {
				return err
			}
			if err := a.announce(ctx, q, ProjectAdded, about{Project: &id}); err != nil {
				return err
			}
		}
		return nil
	}, nil
}

// lineOfTime is one entry from a file.
type lineOfTime struct {
	line        int
	user        int64 // below zero for somebody who is to be added
	person      string
	project     store.ListProjectsRow
	agreement   int64 // what it is billed under, if it is billable
	before      bool  // it was billed already, before it came here
	day         billing.Date
	minutes     billing.Minutes
	description string
	said        string // in the file, which may be nothing
	billable    bool
	nth         int // among lines that say the same
	note        string
}

// key stands for what the line says. It must never change, or files that were
// imported before would be imported again.
func (l *lineOfTime) key() []byte {
	h := sha256.New()
	for _, part := range []string{
		"time", formatID(l.user), formatID(l.project.ID), l.day.String(), formatID(int64(l.minutes)), l.said, formatID(int64(l.nth)),
	} {
		_ = binary.Write(h, binary.BigEndian, uint32(len(part)))
		h.Write([]byte(part))
	}
	return h.Sum(nil)
}

type contentOfTime struct {
	user, project int64
	day           billing.Date
	minutes       billing.Minutes
	description   string
}

func (l *lineOfTime) content() contentOfTime {
	return contentOfTime{l.user, l.project.ID, l.day, l.minutes, l.said}
}

type newPerson struct{ email, name string }

// planTime reads every line first, then locks the agreements they touch, so
// that no month can be closed before the time is in.
func (a *App) planTime(ctx context.Context, q *store.Queries, r *reading, rows []csvfile.Row, u User, o ImportOptions) (func(int64) error, error) {
	if !r.has("hours") && !r.has("minutes") {
		return nil, invalid("There is no column called Hours.")
	}
	if !r.has("person") && !r.has("email") && !r.has("first") {
		return nil, invalid("There is no column called Person.")
	}
	if !r.has("description") && !r.has("task") {
		return nil, invalid("There is no column called Description.")
	}
	if o.Save != "" {
		// A project cannot move to another agreement meanwhile.
		if _, err := q.ShareProjects(ctx); err != nil {
			return nil, err
		}
	}
	d, err := loadDirectory(ctx, q)
	if err != nil {
		return nil, err
	}
	invites, err := q.ListInvites(ctx, a.now())
	if err != nil {
		return nil, err
	}
	invited := map[string]bool{}
	for _, i := range invites {
		invited[strings.ToLower(i.Email)] = true
	}
	r.out.Columns = []string{"Day", "Person", "Client", "Project", "Time", "Description", "Billable"}

	var lines []*lineOfTime
	var joining []newPerson
	joins := map[string]int{} // where each is in joining
	missingClients, missingProjects, missingPeople := map[string]string{}, map[string][2]string{}, map[string]bool{}
	for _, row := range rows {
		l, err := a.readTime(r, d, row)
		if who, ok := errors.AsType[*stranger](err); ok && invited[strings.ToLower(who.email)] {
			// An account would break their invitation.
			err = invalid("%s has been invited, but has not joined yet. Import their time once they have, or cancel the invitation.", who.email)
		} else if ok {
			if who.email != "" {
				missingPeople[strings.ToLower(who.email)] = true
			}
			if err = who.error; who.email != "" {
				help := "An admin can add them while importing."
				if u.Can(ScopeAdmin) {
					help = "You can add them below."
				}
				err = invalid("%s %s", err, help)
			}
			if o.AddPeople && who.email != "" {
				i, ok := joins[strings.ToLower(who.email)]
				if !ok {
					i = len(joining)
					joins[strings.ToLower(who.email)] = i
					joining = append(joining, newPerson{who.email, who.name})
				}
				l.user, l.person, err = -int64(i)-1, joining[i].name, nil
			}
		}
		// Even if the line is wrong already, so that all that is missing is listed
		// at once.
		if other := a.findProject(r, d, row, l, o, missingClients, missingProjects); err == nil {
			err = other
		}
		if err != nil {
			r.wrong(row.Line, err)
			continue
		}
		lines = append(lines, l)
	}

	ids := map[int64]bool{}
	for _, l := range lines {
		if l.project.AgreementID != nil {
			ids[*l.project.AgreementID] = true
		}
	}
	list, err := withReplaced(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	if o.Save != "" {
		if len(joining) > 0 {
			// As when an account is changed, which has this before any person.
			if err := q.LockUsers(ctx); err != nil {
				return nil, err
			}
		}
		// Before their agreements, as when time is typed in.
		people := []int64{}
		for _, l := range lines {
			people = append(people, l.user)
		}
		if _, err := q.LockPeople(ctx, people); err != nil {
			return nil, err
		}
		if _, err := q.LockAgreements(ctx, list); err != nil {
			return nil, err
		}
	}
	found, err := q.ListAgreements(ctx, store.ListAgreementsParams{Ids: list})
	if err != nil {
		return nil, err
	}
	loaded, err := loadLedgers(ctx, q, found)
	if err != nil {
		return nil, err
	}
	ledgers := map[int64]*ledger{}
	for _, l := range loaded {
		ledgers[l.row.ID] = l
	}
	add, keep, err := a.matchTime(ctx, q, r, lines, ledgers, o)
	if err != nil {
		return nil, err
	}

	s, err := q.GetTimeSettings(ctx)
	if err != nil {
		return nil, err
	}
	if s.Approval != approvalOff {
		mine := []billing.Date{}
		for _, l := range add {
			if l.user == u.ID {
				mine = append(mine, l.day)
			}
		}
		weeks, err := a.weeksToAsk(ctx, q, u, u.ID, mine)
		if err != nil {
			return nil, err
		}
		r.out.ToApprove = len(weeks)
	}
	r.out.CanAdd = len(missingPeople)
	if o.AddPeople {
		r.out.CanAdd = 0
	}
	if !u.Can(ScopeAdmin) {
		r.out.CanAdd = 0
	}
	for _, p := range joining {
		r.out.NewPeople = append(r.out.NewPeople, p.email)
		r.decide("joining", p.email, p.name)
	}
	r.out.NewClients = slices.Sorted(maps.Values(missingClients))
	for _, k := range slices.Sorted(maps.Keys(missingProjects)) {
		r.out.NewProjects = append(r.out.NewProjects, missingProjects[k])
	}
	if r.out.NewClients == nil {
		r.out.NewClients = []string{}
	}
	return func(id int64) error { return a.saveTime(ctx, q, u, id, joining, add, keep) }, nil
}

// withReplaced adds the agreements that others took over from, as old time may
// be for those. Nobody can replace one while the projects are locked.
func withReplaced(ctx context.Context, q *store.Queries, ids map[int64]bool) ([]int64, error) {
	for look := slices.Collect(maps.Keys(ids)); len(look) > 0; {
		found, err := q.ListAgreements(ctx, store.ListAgreementsParams{Ids: look})
		if err != nil {
			return nil, err
		}
		look = nil
		for _, g := range found {
			if before := g.Agreement.ReplacesID; before != nil && !ids[*before] {
				ids[*before] = true
				look = append(look, *before)
			}
		}
	}
	return slices.Sorted(maps.Keys(ids)), nil
}

// stranger is a line for a person who is not here. Email is empty if the file
// does not give one that could be used to add them.
type stranger struct {
	error
	email, name string
}

func (a *App) readTime(r *reading, d *directory, row csvfile.Row) (*lineOfTime, error) {
	l := &lineOfTime{line: row.Line, said: r.cell(row, "description")}
	if l.said == "" {
		l.said = r.cell(row, "task")
	}
	var ok bool
	if l.day, ok = csvfile.Day(r.cell(row, "date")); !ok {
		return l, invalid("%s is not a date. Dates are read day first, such as 25/03/2026.", orNothing(r.cell(row, "date")))
	}
	if l.day.After(a.today()) {
		return l, invalid("%s is in the future.", formatDate(l.day))
	}
	var err error
	if l.minutes, l.note, err = r.length(row); err != nil {
		return l, err
	}
	in := TimeInput{WorkedOn: l.day, Minutes: l.minutes, Description: cmp.Or(l.said, "-")}
	if err := in.check(); err != nil {
		return l, err
	}
	if l.said != "" {
		l.said, l.description = in.Description, in.Description
	}

	name, email := r.cell(row, "person"), r.cell(row, "email")
	if name == "" {
		name = strings.TrimSpace(r.cell(row, "first") + " " + r.cell(row, "last"))
	}
	who := email
	if who == "" {
		who = name
	}
	if who == "" {
		return l, invalid("There is no person on this line.")
	}
	person, err := d.person(who)
	if err != nil {
		none := &stranger{error: err}
		if address, bad := checkEmail(who); bad == nil && isProblem(err) {
			if none.email, none.name = address, shorten(name, 100); name == "" || strings.Contains(name, "@") {
				none.name, _, _ = strings.Cut(address, "@")
			}
		}
		return l, none
	}
	l.user, l.person = person.ID, person.Name
	return l, nil
}

// length reads how long a line was. Some programs put the hours in one column
// and the minutes left over in another, and some put the same in both, as
// Hoursettle does. In its own files, the two are never added together: if they
// differ, somebody has changed one of them.
// The note says so if they were added together.
func (r *reading) length(row csvfile.Row) (m billing.Minutes, note string, err error) {
	hours, minutes := r.cell(row, "hours"), r.cell(row, "minutes")
	bad := func(typed string) error {
		if thousands, fraction, ok := csvfile.Unclear(typed); ok {
			return invalid("%s could mean %s or %s. Write the one you mean, without a comma.", typed, thousands, fraction)
		}
		return invalid("%s is not a length of time. Use 1.5 or 1:30.", orNothing(typed))
	}
	of, ok := csvfile.Minutes(hours, false)
	if minutes == "" || hours != "" && !ok {
		if !ok {
			return 0, "", bad(hours)
		}
		return of, "", nil
	}
	more, ok := csvfile.Minutes(minutes, true)
	switch {
	case !ok:
		return 0, "", bad(minutes)
	case more == of, hours == "":
		return more, "", nil
	case r.exported:
	case more == 0, of == 0:
		return max(of, more), "", nil
	case of%60 == 0 && more < 60:
		return of + more, "Hours and Minutes added together", nil
	}
	return 0, "", invalid("Hours says %s and Minutes says %s, which do not agree. Leave one of them empty.", shorten(hours, 20), shorten(minutes, 20))
}

func orNothing(s string) string {
	if s == "" {
		return "An empty cell"
	}
	return shorten(s, 40)
}

func (a *App) findProject(r *reading, d *directory, row csvfile.Row, l *lineOfTime, o ImportOptions, clients map[string]string, projects map[string][2]string) error {
	name := r.cell(row, "project")
	client, err := d.client(r.cell(row, "client"))
	if err != nil {
		if typed := r.cell(row, "client"); len(d.clients[plainly(typed)]) == 0 {
			clients[plainly(typed)] = typed
			if name != "" {
				projects[plainly(typed)+"\n"+plainly(name)] = [2]string{typed, name}
			}
		}
		return err
	}
	var id *int64
	of, clientName := "internal work", ""
	if client != nil {
		id, of, clientName = &client.ID, client.Name, client.Name
	}
	if name == "" {
		return invalid("There is no project on this line.")
	}
	switch found := d.projects[projectKey(id, name)]; {
	case len(found) == 0:
		projects[plainly(clientName)+"\n"+plainly(name)] = [2]string{clientName, name}
		return invalid("There is no project called %s for %s. Import or add it first.", shorten(name, 100), of)
	case len(found) > 1:
		return invalid("There are %d projects called %s for %s. Rename one of them.", len(found), found[0].Name, of)
	default:
		l.project = found[0]
	}
	if l.said == "" {
		l.description, l.note = l.project.Name, joinNotes(l.note, "No description, so it is the project's name")
	}
	switch yes, ok := csvfile.YesNo(r.cell(row, "billable")); {
	case r.cell(row, "billable") == "":
		// It is for a client, so it may have been billed.
		old := o.BilledTo != nil && !l.day.After(*o.BilledTo)
		l.billable = l.project.AgreementID != nil || old && l.project.ClientID != nil
	case !ok:
		return invalid("%s is not yes or no, for whether time is billable.", shorten(r.cell(row, "billable"), 40))
	default:
		l.billable = yes
	}
	return nil
}

// covers reports whether an agreement runs on a day.
func (l *ledger) covers(d billing.Date) bool {
	return !d.Before(billing.DateOf(l.row.StartDate)) && (l.row.EndDate == nil || !d.After(billing.DateOf(*l.row.EndDate)))
}

// stillBills says why time cannot be billed any more, if it cannot.
func (l *ledger) stillBills(d billing.Date) error {
	start, end := billing.DateOf(l.row.StartDate), datePtr(l.row.EndDate)
	switch {
	case d.Before(start):
		return invalid("%s started on %s, so earlier time cannot be billed.", l, formatDate(start))
	case end != nil && d.After(*end):
		return invalid("%s ended on %s, so later time cannot be billed.", l, formatDate(*end))
	case l.closed(d.In()):
		return invalid("%s is closed for %s, so its time cannot be billed.", formatMonth(d.In()), l)
	}
	return nil
}

// matchTime decides what is new. It returns the lines to add, and the entries
// that are there already but do not have a key yet.
func (a *App) matchTime(ctx context.Context, q *store.Queries, r *reading, lines []*lineOfTime, ledgers map[int64]*ledger, o ImportOptions) ([]*lineOfTime, map[int64][]byte, error) {
	// Which of several lines that say the same each one is.
	nth, first := map[contentOfTime]int{}, map[contentOfTime]int{}
	projects := map[int64]bool{}
	keys := [][]byte{}
	var from, to billing.Date
	for i, l := range lines {
		c := l.content()
		if l.nth = nth[c]; l.nth > 0 {
			l.note = joinNotes(l.note, fmt.Sprintf("The same as line %d", first[c]))
		} else {
			first[c] = l.line
		}
		nth[c]++
		projects[l.project.ID] = true
		keys = append(keys, l.key())
		if i == 0 || l.day.Before(from) {
			from = l.day
		}
		if i == 0 || l.day.After(to) {
			to = l.day
		}
	}
	imported := map[string]bool{}
	if len(lines) > 0 {
		list, err := q.ListImportKeys(ctx, keys)
		if err != nil {
			return nil, nil, err
		}
		for _, k := range list {
			imported[string(k)] = true
		}
	}
	typed := map[contentOfTime][]int64{}
	if len(lines) > 0 {
		list, err := q.ListUnkeyedTime(ctx, store.ListUnkeyedTimeParams{Projects: slices.Sorted(maps.Keys(projects)), FromDate: from.Time(), ToDate: to.Time()})
		if err != nil {
			return nil, nil, err
		}
		for _, t := range list {
			c := contentOfTime{t.UserID, t.ProjectID, billing.DateOf(t.WorkedOn), billing.Minutes(t.Minutes), strings.TrimSpace(t.Description)}
			typed[c] = append(typed[c], t.ID)
		}
	}

	var add []*lineOfTime
	keep, bills, asks, late, without := map[int64][]byte{}, map[int64]*ImportBill{}, map[int64]*ImportBill{}, map[int64]*ImportBill{}, map[int64]*ImportBill{}
	for i, l := range lines {
		c, existing := l.content(), imported[string(keys[i])]
		if !existing && len(typed[c]) > 0 {
			keep[typed[c][0]] = keys[i]
			typed[c], existing = typed[c][1:], true
			l.note = joinNotes(l.note, "Typed in by hand")
		}
		if !existing && l.billable {
			var err error
			ledger, note := (*ledger)(nil), "It can no longer be billed"
			if l.project.AgreementID != nil {
				ledger = ledgers[*l.project.AgreementID]
				for ledger.row.ReplacesID != nil && l.day.Before(billing.DateOf(ledger.row.StartDate)) {
					ledger = ledgers[*ledger.row.ReplacesID] // as inForceOn has it
				}
				l.agreement = ledger.row.ID
				err = ledger.stillBills(l.day)
			} else {
				err = invalid("%s is not billed under an agreement. Choose one for it in Projects first, if this time is to be billed.", l.project.Name)
				note = "The project has no agreement"
			}
			if l.before = o.BilledTo != nil && !l.day.After(*o.BilledTo); l.before {
				switch {
				case ledger == nil:
					if l.project.ClientID != nil {
						within(without, l.project.ID, ImportBill{Agreement: l.project.ClientName + ", " + l.project.Name}, l.day.In()).Minutes += l.minutes
					}
				case err != nil && hasMonths(ledger.row.Kind) && ledger.covers(l.day) && ledger.agreement().Elsewhere(l.day.In()):
					among(late, ledger, l.day.In()).Minutes += l.minutes
				}
			}
			switch {
			// Hours that were bought are used up by it all the same, and those of
			// months that were invoiced elsewhere count towards their period.
			case l.before && (err != nil || ledger.row.Kind != Prepaid && !ledger.agreement().Elsewhere(l.day.In())):
				if err == nil && hasMonths(ledger.row.Kind) && ledger.row.Kind != PayAsYouGo { // which has no fee
					b := among(asks, ledger, l.day.In())
					b.Minutes += l.minutes
				}
				l.billable, l.note = false, joinNotes(l.note, "Already billed")
			case err != nil:
				r.out.Unbillable++
				if !o.NotBillable {
					r.wrong(l.line, err)
					continue
				}
				l.billable, l.note = false, joinNotes(l.note, note)
			case ledger.row.Kind != Fixed && l.day.In().Before(a.today().In()) && !ledger.agreement().Elsewhere(l.day.In()):
				b := among(bills, ledger, l.day.In())
				b.Minutes += l.minutes
			}
		}
		client, billable := "Internal", "No"
		if l.project.ClientID != nil {
			client = l.project.ClientName
		}
		switch {
		case existing:
			billable = "" // what is there stays, whatever the file says
		case l.billable:
			billable = "Yes"
		}
		if !existing {
			add = append(add, l)
			r.out.Minutes += l.minutes
			if r.out.From == nil || l.day.Before(*r.out.From) {
				r.out.From = new(l.day)
			}
			if r.out.To == nil || l.day.After(*r.out.To) {
				r.out.To = new(l.day)
			}
		}
		agreement := int64(0)
		if l.billable {
			agreement = l.agreement
		}
		r.decide(l.line, existing, l.person, l.user, l.project.ID, agreement, l.before, l.day, l.minutes, l.description, l.nth)
		r.show(l.line, existing, l.note, formatDate(l.day), l.person, client, l.project.Name, shortTime(l.minutes), l.description, billable)
	}
	r.out.WillBill, r.out.WillAsk, r.out.TooLate = sortedBills(bills), sortedBills(asks), sortedBills(late)
	r.out.Without = sortedBills(without)
	return add, keep, nil
}

// among finds an agreement's own line, or adds it, and stretches it to a month.
func among(bills map[int64]*ImportBill, l *ledger, m billing.Month) *ImportBill {
	return within(bills, l.row.ID, ImportBill{Agreement: l.String(), Prepaid: l.row.Kind == Prepaid}, m)
}

func within(bills map[int64]*ImportBill, id int64, from ImportBill, m billing.Month) *ImportBill {
	b := bills[id]
	if b == nil {
		b = &from
		b.ID, b.From, b.To = id, m, m
		bills[id] = b
	}
	if m.Before(b.From) {
		b.From = m
	}
	if m.After(b.To) {
		b.To = m
	}
	return b
}

func sortedBills(bills map[int64]*ImportBill) []ImportBill {
	out := []ImportBill{}
	for _, b := range bills {
		out = append(out, *b)
	}
	slices.SortFunc(out, func(a, b ImportBill) int {
		return cmp.Or(strings.Compare(a.Agreement, b.Agreement), cmp.Compare(a.ID, b.ID))
	})
	return out
}

func joinNotes(a, b string) string {
	if a == "" {
		return b
	}
	return a + ". " + b
}

func shortTime(m billing.Minutes) string { return fmt.Sprintf("%d:%02d", m/60, m%60) }

func (a *App) saveTime(ctx context.Context, q *store.Queries, u User, id int64, joining []newPerson, add []*lineOfTime, keep map[int64][]byte) error {
	ids := []int64{}
	for _, p := range joining {
		row, err := q.CreateUser(ctx, store.CreateUserParams{Email: p.email, Name: p.name, Role: Member, CreatedAt: a.now()})
		if err != nil {
			return taken(err, "Somebody with the address "+p.email+" has just been added. Look again.")
		}
		if err := q.UpdateUserAccess(ctx, store.UpdateUserAccessParams{ID: row.ID, Role: Member, Active: false}); err != nil {
			return err
		}
		if err := a.record(ctx, q, AreaPeople, "Added %s as somebody who has left, while importing time", p.email); err != nil {
			return err
		}
		ids = append(ids, row.ID)
	}
	p, moved := store.ImportTimeParams{ImportID: id}, map[int64]bool{}
	days := map[int64][]billing.Date{}
	for _, l := range add {
		if l.user < 0 {
			l.user = ids[-l.user-1]
		}
		days[l.user] = append(days[l.user], l.day)
		agreement := int64(0)
		if l.billable {
			agreement = l.agreement
			moved[agreement] = true
		}
		p.Users, p.Projects, p.Agreements = append(p.Users, l.user), append(p.Projects, l.project.ID), append(p.Agreements, agreement)
		p.Days, p.Minutes = append(p.Days, l.day.Time()), append(p.Minutes, int64(l.minutes))
		p.Descriptions, p.Keys = append(p.Descriptions, l.description), append(p.Keys, l.key())
		p.BilledBefore = append(p.BilledBefore, l.before)
	}
	if err := a.inBulk(ctx, q, slices.Sorted(maps.Keys(moved)), func() error { return q.ImportTime(ctx, p) }); err != nil {
		return err
	}
	for person, days := range days {
		if err := a.weekChanged(ctx, q, u, person, days...); err != nil {
			return err
		}
	}
	if len(keep) == 0 {
		return nil
	}
	k := store.SetImportKeysParams{}
	for _, entry := range slices.Sorted(maps.Keys(keep)) {
		k.Ids, k.Keys = append(k.Ids, entry), append(k.Keys, keep[entry])
	}
	return q.SetImportKeys(ctx, k)
}

// Imports lists the latest files.
func (a *App) Imports(ctx context.Context) ([]ImportRecord, error) {
	rows, err := a.q.ListImports(ctx, a.now().AddDate(0, -3, 0))
	out := []ImportRecord{}
	for _, r := range rows {
		i := ImportRecord{ID: r.ID, Kind: r.Kind, File: r.File, Added: r.Added, By: r.ByName, At: r.CreatedAt, UndoneAt: r.UndoneAt, Locked: r.Locked}
		if r.Kind == ImportTime && r.UndoneAt == nil && !r.Locked {
			i.Undo = r.Remaining
		}
		out = append(out, i)
	}
	return out, err
}

// UndoImport takes away the time from one file, unless some of it is in a
// closed month.
func (a *App) UndoImport(ctx context.Context, u User, id int64) error {
	return busy(a.tx(ctx, func(q *store.Queries) error {
		// Nothing is imported meanwhile that would count on this being there.
		if err := q.LockImports(ctx); err != nil {
			return err
		}
		i, err := q.LockImport(ctx, id)
		if err != nil {
			return missing(err, "import")
		}
		if i.Kind != ImportTime {
			return invalid("Only time can be undone.")
		}
		if i.UndoneAt != nil {
			return conflict("This has already been undone.")
		}
		rows, err := q.ListImportedDays(ctx, &id)
		if err != nil {
			return err
		}
		people := []int64{}
		for _, r := range rows {
			people = append(people, r.UserID)
		}
		if _, err := q.LockPeople(ctx, people); err != nil {
			return err
		}
		// Time does not change hands, but until now it could change its day.
		if rows, err = q.ListImportedDays(ctx, &id); err != nil {
			return err
		}
		days := map[int64][]billing.Date{}
		for _, r := range rows {
			days[r.UserID] = append(days[r.UserID], billing.DateOf(r.WorkedOn))
		}
		agreements, err := q.ListImportedAgreements(ctx, &id)
		if err != nil {
			return err
		}
		if _, err := q.LockAgreements(ctx, agreements); err != nil {
			return err
		}
		if locked, err := q.ImportIsLocked(ctx, &id); err != nil {
			return err
		} else if locked {
			return conflict("Some of this time is in a month that has been closed, so it cannot be undone.")
		}
		n, err := q.DeleteImportedTime(ctx, &id)
		if err != nil {
			return err
		}
		for person, days := range days {
			if err := a.weekChanged(ctx, q, u, person, days...); err != nil {
				return err
			}
		}
		if err := q.SetImportUndone(ctx, store.SetImportUndoneParams{ID: id, UndoneAt: new(a.now())}); err != nil {
			return err
		}
		return a.record(ctx, q, AreaTime, "Undid the import of %s, and deleted %s of time", i.File, plural(int(n), "line"))
	}))
}
