package invoicepdf

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/image/font/sfnt"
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

// What is printed for some text, in which font, and what the draft warns about.
func TestFit(t *testing.T) {
	for _, test := range []struct{ text, want, family, lost string }{
		{"Harbour Hôtels, Łódź, Việt, Москва, −£50.00", "Harbour Hôtels, Łódź, Việt, Москва, −£50.00", "Geist", ""},
		{"Αθήνα Design", "Αθήνα Design", "Inter", ""},
		{"Ἀθῆναι, Москва, Łódź", "Ἀθῆναι, Москва, Łódź", "Inter", ""},
		{"שלום Design", "???? Design", "Geist", "שלום"},
		{"مرحبا", "?????", "Geist", "مرحبا"},
		{"東京 1-2-3", "?? 1-2-3", "Geist", "東京"},
		{"서울 and हिन्दी", "?? and ??????", "Geist", "서울 हिन्दी"},
		{"Αθήνα 東京", "Αθήνα ??", "Inter", "東京"},
		{"🎉", "?", "Geist", "🎉"},
		// Accents typed on their own join their letter, or are warned about.
		{"Cafe\u0301", "Café", "Geist", ""},
		{"Αθη\u0301να", "Αθήνα", "Inter", ""},
		{"o\u0323\u0301", "ọ\u0301", "Geist", "ọ\u0301"},
		// Reversed on screen, and private symbols that mean nothing elsewhere.
		{"a \u202eb", "a ?b", "Geist", "\u202eb"},
		{"\uf8ff \ue000", "? ?", "Geist", "\uf8ff \ue000"},
		{" two\r\nlines\t ", "two\nlines", "Geist", ""},
		{"", "", "Geist", ""},
	} {
		got, family, lost := fit(test.text)
		if got != test.want || family != test.family || strings.Join(lost, " ") != test.lost {
			t.Errorf("%q is %q in %s without %q, want %q in %s without %q", test.text, got, family, lost, test.want, test.family, test.lost)
		}
	}
}

// Letters must be in both weights, as only one is looked at.
func TestWeights(t *testing.T) {
	for name, fonts := range map[string][2][]byte{"Geist": {regular, bold}, "Inter": {interRegular, interBold}} {
		light, err := sfnt.Parse(fonts[0])
		if err != nil {
			t.Fatal(err)
		}
		heavy, err := sfnt.Parse(fonts[1])
		if err != nil {
			t.Fatal(err)
		}
		for r := rune(' '); r <= 0xffff; r++ {
			if has(light, r) != has(heavy, r) {
				t.Errorf("only one weight of %s has %U", name, r)
			}
		}
	}
}

func TestGreek(t *testing.T) {
	const second = "/BaseFont /utf8inter"
	if bytes.Contains(write(t, example()), []byte(second)) {
		t.Error("the second font is in an invoice that does not need it")
	}
	inv := example()
	inv.Buyer, inv.Address = "Αθήνα Design", []string{"Ελένη Παπαδοπούλου", "Leeds"}
	inv.Note = strings.Repeat("Ευχαριστούμε για τη συνεργασία. ", 200) // onto another page
	inv.Payment = "Πληρωμή"
	out := write(t, inv)
	for _, font := range []string{second + "\n", second + "B\n", "/BaseFont /utf8geist\n"} {
		if !bytes.Contains(out, []byte(font)) {
			t.Errorf("%q is missing", font)
		}
	}
	if !bytes.Equal(out, write(t, inv)) {
		t.Error("the same invoice came out differently")
	}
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
