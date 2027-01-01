package app

import (
	"fmt"
	"testing"

	"github.com/morganzwest/hoursettle/internal/billing"
)

// Every place on an invoice where somebody can type is looked at, and only if
// it is printed.
func TestUnprinted(t *testing.T) {
	const x = "東京"
	month := billing.Month{Year: 2026, Month: 1}
	full := Invoice{
		SellerName: x, SellerAddress: "Leeds\n" + x, CompanyNumber: x, TaxNumber: x, TaxLabel: "VAT", PaymentDetails: x, Total: 1,
		BuyerName: x, BuyerContact: x, BuyerAddress: x, Reference: x, Note: x, Lines: []InvoiceLine{{Description: "Fee"}, {Description: x}},
		Parts: []InvoicePart{{Name: x, Month: &month}, {Name: "Advice", Month: &month}},
	}
	places := func(inv Invoice) string {
		out := []string{}
		for _, u := range inv.unprinted() {
			if len(u.Words) != 1 {
				t.Errorf("%s: %q", u.Where, u.Words)
			}
			out = append(out, u.Where)
		}
		return fmt.Sprintf("%q", out)
	}
	all := []string{
		"your company's name", "your address", "your tax details", "your company number", "the client's name", "the contact's name",
		"the client's address", "the client's reference", "the names of agreements", "the lines", "the note", "the payment details",
	}
	if got, want := places(full), fmt.Sprintf("%q", all); got != want {
		t.Errorf("got %s, want %s", got, want)
	}

	// With nothing to pay there are no payment details, and the name of the
	// only agreement is not a heading. The tax is named if it is charged.
	bare := Invoice{PaymentDetails: x, TaxLabel: x, Parts: full.Parts[:1]}
	if got := places(bare); got != "[]" {
		t.Errorf("got %s for what is not printed", got)
	}
	bare.TaxRate = 2000
	if got := places(bare); got != `["your tax details"]` {
		t.Errorf("got %s for the tax", got)
	}
	if got := places(Invoice{BuyerName: "Αθήνα", SellerName: "Łódź", Note: "Москва"}); got != "[]" {
		t.Errorf("got %s for letters that are there", got)
	}
}
