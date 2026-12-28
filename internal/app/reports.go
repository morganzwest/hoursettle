package app

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/morganzwest/hoursettle/internal/billing"
)

// TimeReport adds up the time that matches a filter.
type TimeReport struct {
	Count    int             `json:"count"`
	Total    billing.Minutes `json:"totalMinutes"`
	Billable billing.Minutes `json:"billableMinutes"`

	Clients  []ReportRow `json:"clients"`
	Projects []ReportRow `json:"projects"`
	People   []ReportRow `json:"people"`

	// Entries are the latest ones. The CSV has them all.
	Entries []TimeEntry `json:"entries"`
}

// ReportRow is the time for one client, project or person.
type ReportRow struct {
	Name     string          `json:"name"`
	Detail   string          `json:"detail"` // a project's client
	Total    billing.Minutes `json:"totalMinutes"`
	Billable billing.Minutes `json:"billableMinutes"`
}

const reportEntries = 200

// ReportTime works out a time report.
func (a *App) ReportTime(ctx context.Context, u User, f TimeFilter) (TimeReport, error) {
	entries, err := a.Time(ctx, u, f)
	if err != nil {
		return TimeReport{}, err
	}
	out := TimeReport{Count: len(entries), Entries: entries[:min(len(entries), reportEntries)]}
	clients, projects, people := tally[string]{}, tally[int64]{}, tally[int64]{}
	for _, e := range entries {
		out.Total += e.Minutes
		if e.Billable {
			out.Billable += e.Minutes
		}
		clients.add(e.ClientName, e.ClientName, "", e)
		projects.add(e.ProjectID, e.ProjectName, e.ClientName, e)
		people.add(e.UserID, e.UserName, "", e)
	}
	out.Clients, out.Projects, out.People = clients.rows(), projects.rows(), people.rows()
	return out, nil
}

type tally[K comparable] map[K]*ReportRow

func (t tally[K]) add(key K, name, detail string, e TimeEntry) {
	row := t[key]
	if row == nil {
		row = &ReportRow{Name: name, Detail: detail}
		t[key] = row
	}
	row.Total += e.Minutes
	if e.Billable {
		row.Billable += e.Minutes
	}
}

// rows returns the most time first.
func (t tally[K]) rows() []ReportRow {
	out := []ReportRow{}
	for _, r := range t {
		out = append(out, *r)
	}
	slices.SortFunc(out, func(a, b ReportRow) int {
		return cmp.Or(cmp.Compare(b.Total, a.Total), strings.Compare(a.Name, b.Name), strings.Compare(a.Detail, b.Detail))
	})
	return out
}

// InvoicesBetween lists the invoices issued between two dates, oldest first.
func (a *App) InvoicesBetween(ctx context.Context, from, to billing.Date) ([]InvoiceSummary, error) {
	all, err := a.Invoices(ctx)
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(i InvoiceSummary) bool {
		return i.IssuedOn == nil || i.IssuedOn.Before(from) || i.IssuedOn.After(to)
	})
	slices.Reverse(all)
	return all, nil
}
