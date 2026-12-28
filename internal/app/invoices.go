package app

import (
	"context"
	"encoding/json"
	"errors"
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

// InvoiceLine is one charge, before tax.
type InvoiceLine struct {
	Description string        `json:"description"`
	Amount      billing.Pence `json:"amountPence"`
}

// InvoiceSummary is an invoice as shown in a list.
type InvoiceSummary struct {
	InvoiceRef
	ClientID      int64          `json:"clientId"`
	ClientName    string         `json:"clientName"`
	AgreementName string         `json:"agreementName"`
	Month         *billing.Month `json:"month"`
	IssuedOn      *billing.Date  `json:"issuedOn"`
	DueOn         *billing.Date  `json:"dueOn"`
	PaidOn        *billing.Date  `json:"paidOn"`
	Overdue       bool           `json:"overdue"`
	Reference     string         `json:"reference"`
	Subtotal      billing.Pence  `json:"subtotalPence"`
	TaxRate       int32          `json:"taxRateBasisPoints"`
	Tax           billing.Pence  `json:"taxPence"`
	Total         billing.Pence  `json:"totalPence"`
}

// Invoice is an invoice in full.
type Invoice struct {
	InvoiceRef
	AgreementID    int64          `json:"agreementId"`
	Month          *billing.Month `json:"month"`
	IssuedOn       *billing.Date  `json:"issuedOn"`
	DueOn          *billing.Date  `json:"dueOn"`
	PaidOn         *billing.Date  `json:"paidOn"`
	Overdue        bool           `json:"overdue"`
	SellerName     string         `json:"sellerName"`
	SellerAddress  string         `json:"sellerAddress"`
	CompanyNumber  string         `json:"companyNumber"`
	TaxNumber      string         `json:"taxNumber"`
	PaymentDetails string         `json:"paymentDetails"`
	BuyerName      string         `json:"buyerName"`
	BuyerContact   string         `json:"buyerContact"`
	BuyerAddress   string         `json:"buyerAddress"`
	Reference      string         `json:"reference"`
	Lines          []InvoiceLine  `json:"lines"`
	Subtotal       billing.Pence  `json:"subtotalPence"`
	TaxLabel       string         `json:"taxLabel"`
	TaxRate        int32          `json:"taxRateBasisPoints"`
	Tax            billing.Pence  `json:"taxPence"`
	Total          billing.Pence  `json:"totalPence"`
	Statement      *Statement     `json:"statement"`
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

func (a *App) draftInvoice(ctx context.Context, q *store.Queries, l *ledger, m *billing.Month, lines []InvoiceLine, s *Statement) (*InvoiceRef, error) {
	h, err := loadLetterhead(ctx, q, l.row.ClientID)
	if err != nil {
		return nil, err
	}
	statement, err := s.encode()
	if err != nil {
		return nil, err
	}
	p := store.CreateInvoiceParams{
		ClientID: l.row.ClientID, AgreementID: l.row.ID,
		SellerName: h.settings.CompanyName, SellerAddress: h.settings.Address, PaymentDetails: h.settings.PaymentDetails,
		BuyerName: h.client.Name, BuyerContact: h.client.ContactName, BuyerAddress: h.client.Address,
		TaxLabel: h.settings.TaxLabel, TaxRateBp: h.settings.TaxRateBp, Statement: statement,
		SellerCompanyNumber: h.settings.CompanyNumber, SellerTaxNumber: h.settings.TaxNumber, BuyerReference: h.client.Reference,
	}
	if m != nil {
		month := m.First().Time()
		p.Month = &month
	}
	id, err := q.CreateInvoice(ctx, p)
	if err != nil {
		return nil, err
	}
	for i, line := range lines {
		err := q.CreateInvoiceLine(ctx, store.CreateInvoiceLineParams{
			InvoiceID: id, Position: int32(i), Description: line.Description, AmountPence: int64(line.Amount),
		})
		if err != nil {
			return nil, err
		}
	}
	return &InvoiceRef{ID: id, Status: Draft}, nil
}

// InvoiceFixedFee drafts the invoice for a fixed-price project.
func (a *App) InvoiceFixedFee(ctx context.Context, agreementID int64) (*InvoiceRef, error) {
	var ref *InvoiceRef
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
		lines := []InvoiceLine{{l.row.Name + ", fixed price", billing.Pence(*l.row.FixedFeePence)}}
		if ref, err = a.draftInvoice(ctx, q, l, nil, lines, nil); err != nil {
			return err
		}
		return a.record(ctx, q, AreaBilling, "Drafted the invoice for %s", l)
	})
	return ref, err
}

// liveInvoice finds the invoice for an agreement's month that has not been
// voided, or nil. A nil month means a fixed-price project.
func (a *App) liveInvoice(ctx context.Context, q *store.Queries, agreementID int64, m *billing.Month) (*InvoiceRef, error) {
	p := store.GetLiveInvoiceParams{AgreementID: agreementID}
	if m != nil {
		month := m.First().Time()
		p.Month = &month
	}
	row, err := q.GetLiveInvoice(ctx, p)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return &InvoiceRef{row.ID, row.Status, row.Number}, nil
}

func (a *App) overdue(status string, due *billing.Date) bool {
	return status == Issued && due != nil && due.Before(a.today())
}

// Invoices lists every invoice, drafts first and then newest first.
func (a *App) Invoices(ctx context.Context) ([]InvoiceSummary, error) {
	rows, err := a.q.ListInvoices(ctx)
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
	out := []InvoiceSummary{}
	for _, r := range rows {
		rate := r.TaxRateBp
		if r.Status == Draft {
			rate = settings.TaxRateBp
		}
		subtotal, due := billing.Pence(r.SubtotalPence), datePtr(r.DueOn)
		tax := billing.Tax(subtotal, int64(rate))
		s := InvoiceSummary{
			InvoiceRef: InvoiceRef{r.ID, r.Status, r.Number}, ClientID: r.ClientID, ClientName: r.BuyerName, AgreementName: r.AgreementName,
			IssuedOn: datePtr(r.IssuedOn), DueOn: due, PaidOn: datePtr(r.PaidOn), Overdue: a.overdue(r.Status, due),
			Reference: r.BuyerReference, Subtotal: subtotal, TaxRate: rate, Tax: tax, Total: subtotal + tax,
		}
		if r.Month != nil {
			m := monthOf(*r.Month)
			s.Month = &m
		}
		out = append(out, s)
	}
	return out, nil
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
	return a.invoice(ctx, r)
}

var errNoInvoice = &Error{NotFound, "That invoice does not exist."}

func (a *App) invoice(ctx context.Context, r store.Invoice) (Invoice, error) {
	due := datePtr(r.DueOn)
	inv := Invoice{
		InvoiceRef: InvoiceRef{r.ID, r.Status, r.Number}, AgreementID: r.AgreementID,
		IssuedOn: datePtr(r.IssuedOn), DueOn: due, PaidOn: datePtr(r.PaidOn), Overdue: a.overdue(r.Status, due),
		CompanyNumber: r.SellerCompanyNumber, TaxNumber: r.SellerTaxNumber, Reference: r.BuyerReference,
		SellerName: r.SellerName, SellerAddress: r.SellerAddress, PaymentDetails: r.PaymentDetails,
		BuyerName: r.BuyerName, BuyerContact: r.BuyerContact, BuyerAddress: r.BuyerAddress,
		TaxLabel: r.TaxLabel, TaxRate: r.TaxRateBp, Lines: []InvoiceLine{},
	}
	if r.Month != nil {
		m := monthOf(*r.Month)
		inv.Month = &m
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
	if r.Statement != nil {
		if err := json.Unmarshal(r.Statement, &inv.Statement); err != nil {
			return inv, err
		}
	}
	lines, err := a.q.ListInvoiceLines(ctx, r.ID)
	for _, l := range lines {
		inv.Lines = append(inv.Lines, InvoiceLine{l.Description, billing.Pence(l.AmountPence)})
		inv.Subtotal += billing.Pence(l.AmountPence)
	}
	inv.Tax = billing.Tax(inv.Subtotal, int64(inv.TaxRate))
	inv.Total = inv.Subtotal + inv.Tax
	return inv, err
}

// IssueInvoice gives a draft its number and dates, and fixes its details. It
// emails the invoice too, unless mail is nil.
func (a *App) IssueInvoice(ctx context.Context, id int64, mail *InvoiceMail) error {
	if mail != nil {
		if err := mail.check(); err != nil {
			return err
		}
		defer a.wake()
	}
	defer a.connecting.wake()
	return a.tx(ctx, func(q *store.Queries) error {
		inv, err := q.LockInvoice(ctx, id)
		if err != nil {
			return missing(err, "invoice")
		}
		if inv.Status != Draft {
			return conflict("This invoice has already been issued.")
		}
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
		if err := a.queueBook(ctx, q, id); err != nil {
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
	if status == Void {
		// Voiding it in the accounts may take a moment, and must not be left
		// half done if whoever asked has gone.
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 3*time.Minute)
		defer cancel()
	}
	return a.tx(ctx, func(q *store.Queries) error {
		inv, err := q.LockInvoice(ctx, id)
		if err != nil {
			return missing(err, "invoice")
		}
		switch [2]string{inv.Status, status} {
		case [2]string{Issued, Paid}, [2]string{Issued, Void}, [2]string{Paid, Issued}:
		default:
			return conflict("A %s invoice cannot be marked %s.", inv.Status, status)
		}
		if status == Void {
			if err := a.voidInBooks(ctx, q, inv); err != nil {
				return err
			}
		}
		return a.markInvoice(ctx, q, inv, status, new(a.today()))
	})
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
		summary, event = "Voided invoice %04d to %s", InvoiceVoided
	}
	if err := q.SetInvoiceStatus(ctx, p); err != nil {
		return err
	}
	if status == Issued {
		// Give them a day to see that it is owed after all.
		if err := q.SetInvoiceReminders(ctx, store.SetInvoiceRemindersParams{
			ID: id, RemindersStopped: inv.RemindersStopped, RemindersFrom: a.tomorrow(),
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
		if err := q.CancelEmails(ctx, cancel); err != nil {
			return err
		}
	}
	if err := a.announce(ctx, q, event, about{Invoice: &id}); err != nil {
		return err
	}
	return a.record(ctx, q, AreaBilling, summary, *inv.Number, inv.BuyerName)
}
