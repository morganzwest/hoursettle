package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/invoicepdf"
)

func formatInvoice(number int32) string { return fmt.Sprintf("%04d", number) }

// title is what an invoice is called.
func (inv Invoice) title() string {
	if inv.Number == nil {
		return "Draft invoice"
	}
	return "Invoice " + formatInvoice(*inv.Number)
}

func (inv Invoice) fileName() string { return inv.title() + ".pdf" }

// PDF is a file to download.
type PDF struct {
	Name string
	Data []byte
}

// InvoicePDF returns an issued invoice as a PDF, to anyone who may see it.
func (a *App) InvoicePDF(ctx context.Context, u User, id int64) (PDF, error) {
	inv, err := a.Invoice(ctx, u, id)
	if err != nil {
		return PDF{}, err
	}
	return a.invoiceFile(ctx, inv)
}

// PortalInvoicePDF returns an invoice as a PDF for the client it was issued to.
func (a *App) PortalInvoicePDF(ctx context.Context, clientID, id int64) (PDF, error) {
	inv, err := a.PortalInvoice(ctx, clientID, id)
	if err != nil {
		return PDF{}, err
	}
	return a.invoiceFile(ctx, inv)
}

func (a *App) invoiceFile(ctx context.Context, inv Invoice) (PDF, error) {
	if inv.Status == Draft {
		return PDF{}, conflict("Issue the invoice first. A draft can still change.")
	}
	// Each takes a moment and some memory, so that a crowd of them at once
	// must not take it all. Emails are made one at a time, and never wait here.
	select {
	case a.drawing <- struct{}{}:
		defer func() { <-a.drawing }()
	case <-ctx.Done():
		return PDF{}, ctx.Err()
	}
	data, err := a.invoicePDF(ctx, inv)
	return PDF{inv.fileName(), data}, err
}

func (a *App) invoicePDF(ctx context.Context, inv Invoice) ([]byte, error) {
	out := invoicepdf.Invoice{
		Title: inv.title(), Seller: inv.SellerName, Buyer: inv.BuyerName, Payment: inv.PaymentDetails, Made: a.now(),
		Total: invoicepdf.Row{Label: "Total due", Amount: formatPence(inv.Total)},
	}
	if inv.Status == Paid || inv.Status == Void {
		out.Total.Label, out.Payment = "Total", "" // nothing is owed
	}
	var err error
	if out.Logo, err = a.printedLogo(ctx); err != nil {
		return nil, err
	}
	switch inv.Status {
	case Paid:
		out.Status = "Paid"
	case Void:
		out.Status = "Void"
	}
	for _, f := range []struct {
		label string
		date  *billing.Date
	}{{"Issued", inv.IssuedOn}, {"Due", inv.DueOn}, {"Paid", inv.PaidOn}} {
		if f.date != nil {
			out.Facts = append(out.Facts, invoicepdf.Row{Label: f.label, Amount: formatDate(*f.date)})
		}
	}
	if inv.Reference != "" {
		out.Facts = append(out.Facts, invoicepdf.Row{Label: "Your reference", Amount: inv.Reference})
	}
	out.Details = addressLines(inv.SellerAddress)
	if inv.TaxNumber != "" {
		out.Details = append(out.Details, inv.taxNumber())
	}
	if inv.CompanyNumber != "" {
		out.Details = append(out.Details, "Company number "+inv.CompanyNumber)
	}
	out.Address = append(addressLines(inv.BuyerContact), addressLines(inv.BuyerAddress)...)
	out.Lines, out.Note = inv.rows(), inv.Note
	if inv.TaxRate != 0 {
		out.Sums = []invoicepdf.Row{
			{Label: "Total before " + inv.TaxLabel, Amount: formatPence(inv.Subtotal)},
			{Label: inv.TaxLabel + " at " + formatPercent(inv.TaxRate), Amount: formatPence(inv.Tax)},
		}
	}
	for _, p := range inv.Parts {
		if p.Statement == nil {
			continue
		}
		hours := statementHours(p.Statement)
		if len(inv.Parts) > 1 {
			hours.Heading = p.label() + ": " + strings.ToLower(hours.Heading[:1]) + hours.Heading[1:]
		}
		out.Hours = append(out.Hours, hours)
	}
	return invoicepdf.Write(out)
}

// rows lays out the lines as on screen. If the invoice has several parts, each
// month's lines are under a heading with what they came to.
func (inv Invoice) rows() []invoicepdf.Row {
	var out []invoicepdf.Row
	var charges billing.Pence
	charged, headed, summed, discounts := 0, -1, false, false
	for i, l := range inv.Lines {
		row := invoicepdf.Row{Label: l.label(), Amount: formatPence(l.Amount)}
		switch l.Kind {
		case "":
			part := inv.Parts[l.Part]
			if row.Indent = len(inv.Parts) > 1 && part.Month != nil; row.Indent && headed != l.Part {
				heading := invoicepdf.Row{Label: part.label(), Bold: true}
				if i+1 < len(inv.Lines) && inv.Lines[i+1].Kind == "" && inv.Lines[i+1].Part == l.Part {
					heading.Amount = formatPence(part.Amount)
				}
				headed, summed, out = l.Part, heading.Amount != "", append(out, heading)
			}
			row.Muted = row.Indent && summed
		case LineDiscount:
			if !discounts && charged > 1 {
				out = append(out, invoicepdf.Row{Label: "Charges", Amount: formatPence(charges), Bold: true})
			}
			discounts = true
		}
		if l.Kind != LineDiscount {
			charges, charged = charges+l.Amount, charged+1
		}
		out = append(out, row)
	}
	return out
}

// Unprinted is text that the PDF does not show properly.
type Unprinted struct {
	Where string   `json:"where"`
	Words []string `json:"words"`
}

// unprinted finds what the PDF of an invoice does not show properly, such as a
// name in a script that it has no letters for. Each text is given here as it is
// printed, because that decides its font.
func (inv Invoice) unprinted() []Unprinted {
	var tax, lines, names, payment []string
	if inv.TaxRate != 0 {
		tax = append(tax, inv.TaxLabel)
	}
	if inv.TaxNumber != "" {
		tax = append(tax, inv.taxNumber())
	}
	if inv.Total != 0 {
		payment = append(payment, inv.PaymentDetails)
	}
	for _, l := range inv.Lines {
		lines = append(lines, l.label())
	}
	if len(inv.Parts) > 1 {
		for _, p := range inv.Parts {
			if p.Month != nil || p.Statement != nil { // above its lines or hours
				names = append(names, p.label())
			}
		}
	}
	var out []Unprinted
	for _, place := range []struct {
		where string
		texts []string
	}{
		{"your company's name", []string{inv.SellerName}},
		{"your address", addressLines(inv.SellerAddress)},
		{"your tax details", tax},
		{"your company number", []string{inv.CompanyNumber}},
		{"the client's name", []string{inv.BuyerName}},
		{"the contact's name", addressLines(inv.BuyerContact)},
		{"the client's address", addressLines(inv.BuyerAddress)},
		{"the client's reference", []string{inv.Reference}},
		{"the names of agreements", names},
		{"the lines", lines},
		{"the note", []string{inv.Note}},
		{"the payment details", payment},
	} {
		var words []string
		for _, text := range place.texts {
			for _, word := range invoicepdf.Lost(text) {
				if !slices.Contains(words, word) {
					words = append(words, word)
				}
			}
		}
		if words != nil {
			out = append(out, Unprinted{place.where, words})
		}
	}
	return out
}

func (inv Invoice) taxNumber() string { return inv.TaxLabel + " number " + inv.TaxNumber }

// formatPercent writes basis points as 20% or 12.5%.
func formatPercent(basisPoints int32) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", float64(basisPoints)/100), "0"), ".") + "%"
}

// cachedLogo is the logo made ready to print, which is slow for a large one.
type cachedLogo struct {
	sync.Mutex
	version string
	picture invoicepdf.Picture
}

func (a *App) printedLogo(ctx context.Context) (invoicepdf.Picture, error) {
	a.logo.Lock()
	defer a.logo.Unlock()
	row, err := a.q.GetLogo(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return invoicepdf.Picture{}, nil
	} else if err != nil {
		return invoicepdf.Picture{}, err
	}
	if a.logo.version != row.Version {
		a.logo.version, a.logo.picture = row.Version, invoicepdf.ReadPicture(row.Image)
	}
	return a.logo.picture, nil
}

func addressLines(text string) []string {
	out := []string{}
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// statementHours lays out how the hours were worked out, in the same words as
// the invoice on screen.
func statementHours(s *Statement) invoicepdf.Hours {
	out := invoicepdf.Hours{Heading: "Hours so far", Columns: [4]string{"Month", "Allowed", "Used", "Difference"}}
	if s.Settled {
		out.Heading = "How the hours were worked out"
	}
	if s.CarriedIn != 0 {
		out.Rows = append(out.Rows, [4]string{"Unused hours carried in", "", "", signedHours(-s.CarriedIn)})
	}
	var allowed, used billing.Minutes
	for _, m := range s.Months {
		allowed, used = allowed+m.Allowed, used+m.Used
		out.Rows = append(out.Rows, [4]string{formatMonth(m.Month), shortHours(m.Allowed), shortHours(m.Used), signedHours(m.Used - m.Allowed)})
	}
	out.Total = [4]string{"Balance", shortHours(allowed), shortHours(used), signedHours(s.Balance)}
	switch {
	case !s.Settled:
		out.Note = "Hours are averaged until the end of " + s.Last.First().Time().Format("January") + ". Any difference is settled then."
	case s.Waived != 0:
		out.Note = formatMinutes(s.Waived) + " waived, so " + formatMinutes(s.Billed) + " charged."
	case s.CarriedOut != 0:
		out.Note = formatMinutes(s.CarriedOut) + " carried forward."
	}
	return out
}

// shortHours writes a length of time as 10 or 1:30.
func shortHours(m billing.Minutes) string {
	sign := ""
	if m < 0 {
		sign, m = "−", -m
	}
	if m%60 == 0 {
		return fmt.Sprintf("%s%d", sign, m/60)
	}
	return fmt.Sprintf("%s%d:%02d", sign, m/60, m%60)
}

func signedHours(m billing.Minutes) string {
	if m > 0 {
		return "+" + shortHours(m)
	}
	return shortHours(m)
}
