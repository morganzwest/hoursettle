package httpapi

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"strings"

	"github.com/morganzwest/hoursettle/internal/app"
	"github.com/morganzwest/hoursettle/internal/billing"
)

// dates reads the from and to dates in the address. On failure it replies and
// returns false.
func dates(w http.ResponseWriter, r *http.Request) (from, to billing.Date, ok bool) {
	query := r.URL.Query()
	if from.UnmarshalText([]byte(query.Get("from"))) != nil || to.UnmarshalText([]byte(query.Get("to"))) != nil {
		writeError(w, http.StatusBadRequest, "Give from and to as dates like 2026-03-31.")
		return from, to, false
	}
	return from, to, true
}

// timeFilter reads which time to list. On failure it replies and returns false.
func timeFilter(w http.ResponseWriter, r *http.Request) (app.TimeFilter, bool) {
	var f app.TimeFilter
	var ok bool
	if f.From, f.To, ok = dates(w, r); !ok {
		return f, false
	}
	for name, to := range map[string]**int64{"user": &f.UserID, "project": &f.ProjectID, "client": &f.ClientID} {
		if *to, ok = queryNumber(w, r, name); !ok {
			return f, false
		}
	}
	switch text := r.URL.Query().Get("billable"); text {
	case "":
	case "true", "false":
		billable := text == "true"
		f.Billable = &billable
	default:
		writeError(w, http.StatusBadRequest, "Give billable as true or false.")
		return f, false
	}
	return f, true
}

func (s *server) timeReport(w http.ResponseWriter, r *http.Request) {
	if f, ok := timeFilter(w, r); ok {
		out, err := s.app.ReportTime(r.Context(), currentUser(r), f)
		s.reply(w, r, out, err)
	}
}

func (s *server) timeCSV(w http.ResponseWriter, r *http.Request) {
	f, ok := timeFilter(w, r)
	if !ok {
		return
	}
	entries, err := s.app.Time(r.Context(), currentUser(r), f)
	if err != nil {
		s.reply(w, r, nil, err)
		return
	}
	rows := [][]string{{"Date", "Person", "Client", "Project", "Description", "Hours", "Billable", "Counts in", "Locked"}}
	for _, e := range entries {
		rows = append(rows, []string{
			e.WorkedOn.String(), plain(e.UserName), plain(e.ClientName), plain(e.ProjectName), plain(e.Description),
			fmt.Sprintf("%.2f", float64(e.Minutes)/60), yesNo(e.Billable), e.CountsIn.String(), yesNo(e.Locked),
		})
	}
	writeCSV(w, fmt.Sprintf("time-%s-to-%s.csv", f.From, f.To), rows)
}

func (s *server) invoicesCSV(w http.ResponseWriter, r *http.Request) {
	from, to, ok := dates(w, r)
	if !ok {
		return
	}
	list, err := s.app.InvoicesBetween(r.Context(), from, to)
	if err != nil {
		s.reply(w, r, nil, err)
		return
	}
	date := func(d *billing.Date) string {
		if d == nil {
			return ""
		}
		return d.String()
	}
	rows := [][]string{{"Number", "Status", "Client", "Reference", "Agreement", "Month", "Issued", "Due", "Paid", "Before tax", "Tax rate %", "Tax", "Total"}}
	for _, i := range list {
		month := ""
		if i.Month != nil {
			month = i.Month.String()
		}
		rows = append(rows, []string{
			fmt.Sprintf("%04d", *i.Number), i.Status, plain(i.ClientName), plain(i.Reference), plain(i.AgreementName), month,
			date(i.IssuedOn), date(i.DueOn), date(i.PaidOn),
			pounds(i.Subtotal), fmt.Sprintf("%.2f", float64(i.TaxRate)/100), pounds(i.Tax), pounds(i.Total),
		})
	}
	writeCSV(w, fmt.Sprintf("invoices-%s-to-%s.csv", from, to), rows)
}

func pounds(p billing.Pence) string { return fmt.Sprintf("%d.%02d", p/100, p%100) }

func yesNo(b bool) string {
	if b {
		return "Yes"
	}
	return "No"
}

// plain stops a spreadsheet from running text that someone typed as if it were
// a formula.
func plain(text string) string {
	if strings.IndexAny(text, "=+-@\t\r") == 0 {
		return "'" + text
	}
	return text
}

func writeCSV(w http.ResponseWriter, name string, rows [][]string) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	// Excel only reads accents correctly if the file starts with this mark.
	_, _ = w.Write([]byte("\ufeff"))
	// The status is already sent, so a failed write cannot be reported.
	_ = csv.NewWriter(w).WriteAll(rows)
}
