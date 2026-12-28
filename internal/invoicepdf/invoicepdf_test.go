package invoicepdf

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"
)

func example() Invoice {
	return Invoice{
		Title: "Invoice 0012", Status: "Paid",
		Facts:  []Row{{Label: "Issued", Amount: "1 March 2026"}, {Label: "Due", Amount: "31 March 2026"}, {Label: "Your reference", Amount: "PO 5512"}},
		Seller: "Ridgeline Consulting", Details: []string{"4 Mill Lane", "Leeds", "VAT number GB 123 4567 89"},
		Buyer: "Harbour Hôtels", Address: []string{"Ruth Ellis", "1 Quay Street", "Falmouth"},
		Lines: []Row{{Label: "Support, February 2026", Amount: "£1,200.00"}, {Label: "5 hours over, at £120.00 an hour", Amount: "£600.00"}, {Label: "Discount", Amount: "−£50.00"}},
		Sums:  []Row{{Label: "Total before VAT", Amount: "£1,750.00"}, {Label: "VAT at 20%", Amount: "£350.00"}}, Total: Row{Label: "Total due", Amount: "£2,100.00"},
		Hours: []Hours{{
			Heading: "How the hours were worked out", Columns: [4]string{"Month", "Allowed", "Used", "Difference"},
			Rows:  [][4]string{{"January 2026", "10", "9", "−1"}, {"February 2026", "10", "16", "+6"}},
			Total: [4]string{"Balance", "20", "25", "+5"}, Note: "2 hours waived.",
		}},
		Payment: "Pay to 12-34-56 12345678", Made: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC),
	}
}

func write(t *testing.T, inv Invoice) []byte {
	t.Helper()
	out, err := Write(inv)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(out, []byte("%PDF-")) {
		t.Fatal("not a PDF")
	}
	// Set this to look at them.
	if dir := os.Getenv("HOURSETTLE_TEST_PDF_DIR"); dir != "" {
		if err := os.WriteFile(dir+"/"+strings.ReplaceAll(t.Name(), "/", "-")+".pdf", out, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func TestWrite(t *testing.T) {
	first, second := write(t, example()), write(t, example())
	if !bytes.Equal(first, second) {
		t.Error("the same invoice came out differently")
	}
	if len(first) > 200_000 {
		t.Errorf("%d bytes is a lot to send", len(first))
	}
}

func TestAwkwardText(t *testing.T) {
	inv := example()
	inv.Buyer = "日本 🎉 \u0000\u202e " + strings.Repeat("Long", 60)
	inv.Lines = append(inv.Lines, Row{Label: strings.Repeat("unbroken", 80), Amount: "£1.00"}, Row{})
	inv.Lines = append(inv.Lines, Row{Label: strings.Repeat("Heading ", 40), Bold: true}, Row{Label: strings.Repeat("unbroken", 80), Indent: true})
	inv.Note = "{nb} " + strings.Repeat("Note\r\n", 90)
	inv.Payment = strings.Repeat("Line\r\n", 90)
	inv.Logo = ReadPicture([]byte("not a picture"))
	write(t, inv)
}

func TestManyLines(t *testing.T) {
	inv := example()
	for range 90 {
		inv.Lines = append(inv.Lines, inv.Lines[0])
	}
	for range 70 {
		inv.Hours[0].Rows = append(inv.Hours[0].Rows, inv.Hours[0].Rows[0])
	}
	if got := bytes.Count(write(t, inv), []byte("/Type /Page\n")); got < 4 {
		t.Errorf("%d pages", got)
	}
}

func TestLogo(t *testing.T) {
	picture := image.NewNRGBA64(image.Rect(0, 0, 1500, 300))
	for i := range picture.Pix {
		picture.Pix[i] = 0x80
	}
	var file bytes.Buffer
	if err := png.Encode(&file, picture); err != nil {
		t.Fatal(err)
	}
	inv := example()
	inv.Logo = ReadPicture(file.Bytes())
	if small, err := png.DecodeConfig(bytes.NewReader(inv.Logo.png)); err != nil || small.Width != widest || small.Height != 144 {
		t.Errorf("made %d by %d, %v", small.Width, small.Height, err)
	}
	if without := write(t, example()); len(write(t, inv)) <= len(without) {
		t.Error("the logo is missing")
	}
	// A small file can still claim to be enormous.
	huge := bytes.Clone(file.Bytes())
	copy(huge[16:], []byte{0, 0, 0xff, 0xff, 0, 0, 0xff, 0xff})
	if ReadPicture(huge).png != nil {
		t.Error("an enormous picture was accepted")
	}
}
