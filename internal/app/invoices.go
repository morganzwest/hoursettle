package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

// Invoice statuses. A draft has no number, and nothing on an issued invoice
// changes afterwards except its status.
const (
	Draft  = "draft"
	Issued = "issued"
	Paid   = "paid"
	Void   = "void"
)

// InvoiceRef points to an invoice.
type InvoiceRef struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
	Number *int32 `json:"number"`
}

// Kinds of line that a manager adds. One worked out from an agreement has none.
const (
	LineAdded    = "added"
	LineDiscount = "discount"

	lineCharge = "charge" // in the database
)

// InvoiceLine is one charge or discount, before tax.
type InvoiceLine struct {
	Description string        `json:"description"`
	Amount      billing.Pence `json:"amountPence"` // below zero for a discount
	Kind        string        `json:"kind,omitempty"`
	// Part is which of the invoice's parts it came from, counted from 0.
	Part int `json:"part,omitempty"`
	// Percent is set for a discount that is a percentage.
	Percent int32 `json:"percentBasisPoints,omitempty"`
	// Wanted is what a discount is meant to be, if there is not enough to take
	// it all from.
	Wanted billing.Pence `json:"wantedPence,omitempty"`
}

// label is the line's description, with its percentage.
func (l InvoiceLine) label() string {
	if l.Percent == 0 {
		return l.Description
	}
	return l.Description + ", " + formatPercent(l.Percent)
}

// InvoicePart is what an invoice is for: a month of an agreement, or its fixed
// price.
type InvoicePart struct {
	ID          int64          `json:"id,omitempty"`
	AgreementID int64          `json:"agreementId,omitempty"`
	Name        string         `json:"name"`
	Month       *billing.Month `json:"month"`             // nil for a fixed price
	Waiting     bool           `json:"waiting,omitempty"` // for its month to be closed again
	Amount      billing.Pence  `json:"amountPence"`
	Statement   *Statement     `json:"statement"`
}

func (p InvoicePart) label() string { return partLabel(p.Name, p.Month) }

func partLabel(name string, m *billing.Month) string {
	if m == nil {
		return name
	}
	return name + ", " + formatMonth(*m)
}

// InvoiceSummary is an invoice as shown in a list.
type InvoiceSummary struct {
	InvoiceRef
	ClientID   int64  `json:"clientId"`
	ClientName string `json:"clientName"`
	// AgreementName names every agreement on it. Month is the one they are all
	// for. If they differ it is nil, and each name has its month.
	AgreementName string         `json:"agreementName"`
	Month         *billing.Month `json:"month"`
	Hidden        bool           `json:"hidden,omitempty"` // from the portal
	IssuedOn      *billing.Date  `json:"issuedOn"`
	DueOn         *billing.Date  `json:"dueOn"`
	PaidOn        *billing.Date  `json:"paidOn"`
	Overdue       bool           `json:"overdue"`
	Arriving      bool           `json:"arriving,omitempty"`      // an online payment is on its way
	Failed        bool           `json:"paymentFailed,omitempty"` // the last one did not go through
	Reference     string         `json:"reference"`
	Subtotal      billing.Pence  `json:"subtotalPence"`
	TaxRate       int32          `json:"taxRateBasisPoints"`
	Tax           billing.Pence  `json:"taxPence"`
	Total         billing.Pence  `json:"totalPence"`
}

// Invoice is an invoice in full.
type Invoice struct {
	InvoiceRef
	Parts          []InvoicePart `json:"parts"`
	IssuedOn       *billing.Date `json:"issuedOn"`
	DueOn          *billing.Date `json:"dueOn"`
	PaidOn         *billing.Date `json:"paidOn"`
	Overdue        bool          `json:"overdue"`
	Arriving       bool          `json:"arriving,omitempty"` // an online payment is on its way
	SellerName     string        `json:"sellerName"`
	SellerAddress  string        `json:"sellerAddress"`
	CompanyNumber  string        `json:"companyNumber"`
	TaxNumber      string        `json:"taxNumber"`
	PaymentDetails string        `json:"paymentDetails"`
	BuyerName      string        `json:"buyerName"`
	BuyerContact   string        `json:"buyerContact"`
	BuyerAddress   string        `json:"buyerAddress"`
	Reference      string        `json:"reference"`
	Lines          []InvoiceLine `json:"lines"`
	Subtotal       billing.Pence `json:"subtotalPence"`
	TaxLabel       string        `json:"taxLabel"`
	TaxRate        int32         `json:"taxRateBasisPoints"`
	Tax            billing.Pence `json:"taxPence"`
	Total          billing.Pence `json:"totalPence"`
	Note           string        `json:"note"`
	// For staff only.
	*InvoiceDesk
}

// letterhead is the part of an invoice copied from settings and the client.
type letterhead struct {
	settings store.Setting
	client   store.Client
}

func loadLetterhead(ctx context.Context, q *store.Queries, clientID int64) (letterhead, error) {
	s, err := q.GetSettings(ctx)
	if err != nil {
		return letterhead{}, err
	}
	c, err := q.GetClient(ctx, clientID)
	return letterhead{s, c}, err
}

// newInvoice starts an empty draft.
func newInvoice(ctx context.Context, q *store.Queries, clientID int64, note string, inPortal, joins bool) (int64, error) {
	h, err := loadLetterhead(ctx, q, clientID)
	if err != nil {
		return 0, err
	}
	return q.CreateInvoice(ctx, store.CreateInvoiceParams{
		ClientID: clientID, Note: note, InPortal: inPortal, Joins: joins,
		SellerName: h.settings.CompanyName, SellerAddress: h.settings.Address, PaymentDetails: h.settings.PaymentDetails,
		BuyerName: h.client.Name, BuyerContact: h.client.ContactName, BuyerAddress: h.client.Address,
		TaxLabel: h.settings.TaxLabel, TaxRateBp: h.settings.TaxRateBp,
		SellerCompanyNumber: h.settings.CompanyNumber, SellerTaxNumber: h.settings.TaxNumber, BuyerReference: h.client.Reference,
	})
}

// InvoiceFixedFee drafts the invoice for a fixed-price project.
func (a *App) InvoiceFixedFee(ctx context.Context, agreementID int64) (*Drafted, error) {
	var ref *Drafted
	err := a.changeAgreement(ctx, agreementID, func(q *store.Queries, l *ledger) error {
		if l.row.Kind != Fixed {
			return invalid("Only a fixed-price project is invoiced this way.")
		}
		if existing, err := a.liveInvoice(ctx, q, agreementID, nil); err != nil {
			return err
		} else if existing != nil {
			return conflict("This project already has an invoice.")
		}
		var err error
		lines := []InvoiceLine{{Description: l.row.Name + ", fixed price", Amount: billing.Pence(*l.row.FixedFeePence)}}
		if ref, err = a.draftCharges(ctx, q, l, nil, lines, nil); err != nil {
			return err
		}
		return a.record(ctx, q, AreaBilling, "Drafted the invoice for %s", l)
	})
	return ref, err
}

// liveInvoice finds the invoice for an agreement's month that has not been
// voided, or nil. A nil month means a fixed-price project.
func (a *App) liveInvoice(ctx context.Context, q *store.Queries, agreementID int64, m *billing.Month) (*InvoiceRef, error) {
	row, err := q.GetLivePart(ctx, livePart(agreementID, m))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return &InvoiceRef{row.ID, row.Status, row.Number}, nil
}

func livePart(agreementID int64, m *billing.Month) store.GetLivePartParams {
	p := store.GetLivePartParams{AgreementID: agreementID}
	if m != nil {
		month := m.First().Time()
		p.Month = &month
	}
	return p
}

func (a *App) overdue(status string, due *billing.Date) bool {
	return status == Issued && due != nil && due.Before(a.today())
}

// Invoices lists every invoice, drafts first and then newest first.
func (a *App) Invoices(ctx context.Context) ([]InvoiceSummary, error) {
	rows, err := a.q.ListInvoices(ctx, nil)
	if err != nil {
		return nil, err
	}
	return a.invoiceSummaries(ctx, rows)
}

func (a *App) invoiceSummaries(ctx context.Context, rows []store.ListInvoicesRow) ([]InvoiceSummary, error) {
	settings, err := a.q.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	attempts, err := a.attempts(ctx, a.q, ids...)
	if err != nil {
		return nil, err
	}
	out := []InvoiceSummary{}
	for _, r := range rows {
		rate := r.TaxRateBp
		if r.Status == Draft {
			rate = settings.TaxRateBp
		}
		subtotal, due := billing.Pence(r.SubtotalPence), datePtr(r.DueOn)
		tax := billing.Tax(subtotal, int64(rate))
		name, month := describeParts(r.Names, r.Months)
		out = append(out, InvoiceSummary{
			InvoiceRef: InvoiceRef{r.ID, r.Status, r.Number}, ClientID: r.ClientID, ClientName: r.BuyerName,
			AgreementName: name, Month: month, Hidden: !r.InPortal && r.Status != Void,
			IssuedOn: datePtr(r.IssuedOn), DueOn: due, PaidOn: datePtr(r.PaidOn), Overdue: a.overdue(r.Status, due),
			Reference: r.BuyerReference, Subtotal: subtotal, TaxRate: rate, Tax: tax, Total: subtotal + tax,
		})
		if s := &out[len(out)-1]; r.Status == Issued {
			s.Failed = attempts[r.ID] == payFailed
			if s.Arriving = attempts[r.ID] == payProcessing; s.Arriving {
				s.Overdue = false
			}
		}
	}
	return out, nil
}

// describeParts names what an invoice is for, with the month if that is the
// same for all of it. A fixed price has none, given as the year 1.
func describeParts(names []string, months []time.Time) (string, *billing.Month) {
	var month *billing.Month
	same := true
	for _, t := range months {
		if t.Year() == 1 {
			continue
		}
		m := monthOf(t)
		same = same && (month == nil || *month == m)
		month = &m
	}
	list := []string{}
	for i, name := range names {
		if !same && months[i].Year() != 1 {
			name += " " + formatMonth(monthOf(months[i]))
		}
		if !slices.Contains(list, name) {
			list = append(list, name)
		}
	}
	if !same {
		month = nil
	}
	return joinWords(list), month
}

// Invoice returns one invoice, to anyone who may see its client's money. A
// draft shows the current company and client details, which are fixed when it
// is issued.
func (a *App) Invoice(ctx context.Context, u User, id int64) (Invoice, error) {
	r, err := a.q.GetInvoice(ctx, id)
	if err != nil {
		return Invoice{}, missing(err, "invoice")
	}
	if reach, err := a.reach(ctx, u); err != nil {
		return Invoice{}, err
	} else if !reach.seesMoney(r.ClientID) {
		return Invoice{}, errNoInvoice
	}
	inv, err := a.invoice(ctx, r)
	if err != nil {
		return inv, err
	}
	if inv.InvoiceDesk, err = a.desk(ctx, r); err == nil && inv.Status == Draft {
		inv.Unprinted = inv.unprinted()
	}
	return inv, err
}

var errNoInvoice = &Error{NotFound, "That invoice does not exist."}

func (a *App) invoice(ctx context.Context, r store.Invoice) (Invoice, error) {
	due := datePtr(r.DueOn)
	inv := Invoice{
		InvoiceRef: InvoiceRef{r.ID, r.Status, r.Number}, Parts: []InvoicePart{}, Note: r.Note,
		IssuedOn: datePtr(r.IssuedOn), DueOn: due, PaidOn: datePtr(r.PaidOn), Overdue: a.overdue(r.Status, due),
		CompanyNumber: r.SellerCompanyNumber, TaxNumber: r.SellerTaxNumber, Reference: r.BuyerReference,
		SellerName: r.SellerName, SellerAddress: r.SellerAddress, PaymentDetails: r.PaymentDetails,
		BuyerName: r.BuyerName, BuyerContact: r.BuyerContact, BuyerAddress: r.BuyerAddress,
		TaxLabel: r.TaxLabel, TaxRate: r.TaxRateBp, Lines: []InvoiceLine{},
	}
	if attempts, err := a.attempts(ctx, a.q, r.ID); err != nil {
		return inv, err
	} else if attempts[r.ID] == payProcessing && r.Status == Issued {
		inv.Arriving, inv.Overdue = true, false
	}
	if r.Status == Draft {
		h, err := loadLetterhead(ctx, a.q, r.ClientID)
		if err != nil {
			return inv, err
		}
		inv.SellerName, inv.SellerAddress, inv.PaymentDetails = h.settings.CompanyName, h.settings.Address, h.settings.PaymentDetails
		inv.BuyerName, inv.BuyerContact, inv.BuyerAddress = h.client.Name, h.client.ContactName, h.client.Address
		inv.TaxLabel, inv.TaxRate = h.settings.TaxLabel, h.settings.TaxRateBp
		inv.CompanyNumber, inv.TaxNumber, inv.Reference = h.settings.CompanyNumber, h.settings.TaxNumber, h.client.Reference
	}
	sheet, err := loadSheet(ctx, a.q, r)
	if err != nil {
		return inv, err
	}
	places := map[int64]int{}
	for i, p := range sheet.parts {
		part := InvoicePart{ID: p.ID, AgreementID: p.AgreementID, Name: p.Name, Month: monthPtr(p.Month), Waiting: p.DraftedAt == nil}
		if p.Statement != nil {
			if err := json.Unmarshal(p.Statement, &part.Statement); err != nil {
				return inv, err
			}
		}
		places[p.ID] = i
		inv.Parts = append(inv.Parts, part)
	}
	for _, l := range sheet.lines {
		line := InvoiceLine{Description: l.Description, Amount: billing.Pence(l.AmountPence)}
		if l.PartID != nil {
			line.Part = places[*l.PartID]
			inv.Parts[line.Part].Amount += line.Amount
		} else {
			line.Kind = l.Kind
		}
		if l.PercentBp != nil {
			line.Percent = *l.PercentBp
		}
		if l.DiscountPence != nil && *l.DiscountPence > -l.AmountPence {
			line.Wanted = billing.Pence(*l.DiscountPence)
		}
		inv.Lines = append(inv.Lines, line)
		inv.Subtotal += line.Amount
	}
	inv.Tax = billing.Tax(inv.Subtotal, int64(inv.TaxRate))
	inv.Total = inv.Subtotal + inv.Tax
	return inv, nil
}

// IssueInvoice gives a draft its number and dates, and fixes its details. It
// emails the invoice too, unless mail is nil. The revision is the one that
// whoever issues it has seen.
func (a *App) IssueInvoice(ctx context.Context, id int64, revision *int32, mail *InvoiceMail) error {
	if mail != nil {
		if err := mail.check(); err != nil {
			return err
		}
		defer a.wake()
	}
	defer a.connecting.wake()
	return a.tx(ctx, func(q *store.Queries) error {
		sheet, err := lockDraft(ctx, q, id, revision)
		if err != nil {
			return err
		}
		if problem := sheet.problem(); problem != "" {
			return conflict("%s", problem)
		}
		inv := sheet.row
		h, err := loadLetterhead(ctx, q, inv.ClientID)
		if err != nil {
			return err
		}
		// Taking the number in this transaction means none is ever skipped.
		number, err := q.TakeInvoiceNumber(ctx)
		if err != nil {
			return err
		}
		issued := a.today()
		due := issued.AddDays(int(h.settings.PaymentDays))
		if h.client.PaymentDays != nil {
			due = issued.AddDays(int(*h.client.PaymentDays))
		}
		err = q.IssueInvoice(ctx, store.IssueInvoiceParams{
			ID: id, Number: &number, IssuedOn: timePtr(&issued), DueOn: timePtr(&due),
			SellerName: h.settings.CompanyName, SellerAddress: h.settings.Address, PaymentDetails: h.settings.PaymentDetails,
			BuyerName: h.client.Name, BuyerContact: h.client.ContactName, BuyerAddress: h.client.Address,
			TaxLabel: h.settings.TaxLabel, TaxRateBp: h.settings.TaxRateBp,
			SellerCompanyNumber: h.settings.CompanyNumber, SellerTaxNumber: h.settings.TaxNumber, BuyerReference: h.client.Reference,
		})
		if err != nil {
			return err
		}
		if err := a.announce(ctx, q, InvoiceIssued, about{Invoice: &id}); err != nil {
			return err
		}
		if sheet.subtotal() == 0 {
			// There is nothing to wait for.
			if err := q.SetInvoiceStatus(ctx, store.SetInvoiceStatusParams{ID: id, Status: Paid, PaidOn: timePtr(&issued)}); err != nil {
				return err
			}
			if err := a.announce(ctx, q, InvoicePaid, about{Invoice: &id}); err != nil {
				return err
			}
		} else if err := a.queueBook(ctx, q, id); err != nil {
			return err
		}
		if err := a.record(ctx, q, AreaBilling, "Issued invoice %04d to %s", number, h.client.Name); err != nil || mail == nil {
			return err
		}
		inv.Number, inv.BuyerName = &number, h.client.Name
		return a.emailInvoice(ctx, q, inv, *mail)
	})
}

// MarkInvoice moves an issued invoice to paid or void, or a paid one back.
func (a *App) MarkInvoice(ctx context.Context, id int64, status string) error {
	defer wake(a.paying) // to close its payment page
	voided := ""
	if status == Void {
		// Voiding it in the accounts may take a moment, and must not be left
		// half done if whoever asked has gone.
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 3*time.Minute)
		defer cancel()
		var err error
		if voided, err = a.voidInBooks(ctx, id); err != nil {
			return err
		}
	}
	mark := func(q *store.Queries) error {
		inv, err := q.LockInvoice(ctx, id)
		if err != nil {
			return missing(err, "invoice")
		}
		// Once it is void there, it has to be void here, even if somebody has just
		// marked it as paid.
		if err := mayMark(ctx, q, inv, status); err != nil && (voided == "" || inv.Status != Paid) {
			return err
		}
		if status == Void {
			if err := a.noteVoided(ctx, q, inv, voided); err != nil {
				return err
			}
		}
		if status == Issued {
			// Somebody knows better, such as after a refund.
			if err := q.UndoPayments(ctx, &id); err != nil {
				return err
			}
		}
		return a.markInvoice(ctx, q, inv, status, new(a.today()))
	}
	if status == Void {
		parts, err := a.q.ListParts(ctx, id)
		if err != nil {
			return err
		}
		if len(parts) > 0 && parts[0].TopUp {
			// This takes hours away from the agreement.
			return a.changeHours(ctx, parts[0].AgreementID, func(q *store.Queries, _ *ledger) error { return mark(q) })
		}
	}
	return a.tx(ctx, mark)
}

// mayMark says why an invoice cannot be given a status, if it cannot.
func mayMark(ctx context.Context, q *store.Queries, inv store.Invoice, status string) error {
	if status != Issued && status != Paid && status != Void {
		return invalid("An invoice can be marked as issued, paid or void.")
	}
	sheet, err := loadSheet(ctx, q, inv)
	if err != nil {
		return err
	}
	free := sheet.subtotal() == 0 // so it was paid from the start
	switch [2]string{inv.Status, status} {
	case [2]string{Issued, Paid}, [2]string{Issued, Void}:
		return nil
	case [2]string{Paid, Issued}:
		if free {
			return conflict("There is nothing to pay on this invoice.")
		}
		return nil
	case [2]string{Paid, Void}:
		if free {
			return nil
		}
	}
	return conflict("%s invoice cannot be marked %s.", map[string]string{Draft: "A draft", Issued: "An issued", Paid: "A paid", Void: "A void"}[inv.Status], status)
}

// markInvoice changes the status of a locked invoice, and whatever follows
// from that. PaidOn is only for one that is paid.
func (a *App) markInvoice(ctx context.Context, q *store.Queries, inv store.Invoice, status string, paidOn *billing.Date) error {
	id, event := inv.ID, InvoiceUnpaid
	p, summary := store.SetInvoiceStatusParams{ID: id, Status: status}, "Marked invoice %04d to %s as not paid"
	switch status {
	case Paid:
		p.PaidOn, summary, event = timePtr(paidOn), "Marked invoice %04d to %s as paid", InvoicePaid
	case Void:
		p.VoidedOn, summary, event = new(a.today().Time()), "Voided invoice %04d to %s", InvoiceVoided
	}
	if err := q.SetInvoiceStatus(ctx, p); err != nil {
		return err
	}
	if err := q.ForgetPaymentsLeft(ctx, &id); err != nil {
		return err
	}
	if status == Void {
		if err := q.ReleaseParts(ctx, id); err != nil {
			return err
		}
	}
	if status == Issued {
		// They would ask for all of it, so not if some is paid in the accounts.
		part, err := q.MuchPaidInBooks(ctx, id)
		if err != nil {
			return err
		}
		// Give them a day to see that it is owed after all.
		if err := q.SetInvoiceReminders(ctx, store.SetInvoiceRemindersParams{
			ID: id, RemindersStopped: inv.RemindersStopped || part, RemindersFrom: a.tomorrow(),
		}); err != nil {
			return err
		}
	}
	// Nothing about it should arrive after this.
	cancel := store.CancelEmailsParams{Invoice: &id}
	if status == Paid {
		cancel.Kind = new(mailReminder)
	}
	if status == Paid || status == Void {
		// Nobody should pay it now. Whoever locks a payment has the invoice first.
		if _, err := q.CheckPaymentsNow(ctx, store.CheckPaymentsNowParams{Now: a.now(), Invoice: &id}); err != nil {
			return err
		}
		if status == Void && inv.Status == Paid {
			// It was paid online while it was being voided in the accounts.
			if err := q.FlagPaymentsOfVoid(ctx, &id); err != nil {
				return err
			}
		}
		if err := q.CancelEmails(ctx, cancel); err != nil {
			return err
		}
	}
	if err := a.announce(ctx, q, event, about{Invoice: &id}); err != nil {
		return err
	}
	return a.record(ctx, q, AreaBilling, summary, *inv.Number, inv.BuyerName)
}
