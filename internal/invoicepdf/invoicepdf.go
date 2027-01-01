// Package invoicepdf writes an invoice as a PDF, laid out like the one on
// screen.
package invoicepdf

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"strings"
	"time"
	"unicode"

	"codeberg.org/go-pdf/fpdf"
	"golang.org/x/image/draw"
	"golang.org/x/image/font/sfnt"
	_ "golang.org/x/image/webp"
	"golang.org/x/text/unicode/norm"
)

// Row is a line with an amount, already written out.
type Row struct {
	Label, Amount string
	Bold          bool // a heading, or a sum
	Indent        bool // under the heading before it
	Muted         bool // counted in the heading before it
}

// Stands for the number of pages until it is known. Nobody can type it, as
// "clean" takes out what is not text.
const pages = "{\x01}"

// Invoice is what to print. Every value is text, ready to show.
type Invoice struct {
	Title   string // such as "Invoice 0012"
	Status  string // such as "Paid", or empty
	Facts   []Row  // dates and references
	Logo    Picture
	Seller  string
	Details []string // the seller's address and numbers, one line each
	Buyer   string
	Address []string // the buyer's contact and address
	Lines   []Row
	Sums    []Row // what leads to the total
	Total   Row
	Note    string // for the client, below the total
	Hours   []Hours
	Payment string
	Made    time.Time // when the PDF was made
}

// Hours explains how the hours under an agreement were worked out.
type Hours struct {
	Heading string
	Columns [4]string
	Rows    [][4]string
	Total   [4]string
	Note    string
}

//go:embed fonts/Geist-Regular.ttf
var regular []byte

//go:embed fonts/Geist-SemiBold.ttf
var bold []byte

// Inter has the Greek letters that Geist lacks.
//
//go:embed fonts/Inter-Regular.ttf
var interRegular []byte

//go:embed fonts/Inter-SemiBold.ttf
var interBold []byte

// Both weights of a font have the same letters.
var (
	geist, _ = sfnt.Parse(regular)
	inter, _ = sfnt.Parse(interRegular)
)

// Sizes, in millimetres and points.
const (
	margin = 18.0
	width  = 210 - 2*margin
	bottom = 297 - 20.0
	line   = 4.7
	small  = 9.0
	normal = 9.5
)

type page struct{ *fpdf.Fpdf }

// Write returns the invoice as a PDF.
func Write(inv Invoice) ([]byte, error) {
	p := &page{fpdf.New("P", "mm", "A4", "")}
	p.SetMargins(margin, margin, margin)
	p.SetAutoPageBreak(true, 297-bottom)
	p.SetCatalogSort(true)
	p.SetCreationDate(inv.Made)
	p.SetModificationDate(inv.Made)
	p.AddUTF8FontFromBytes("Geist", "", regular)
	p.AddUTF8FontFromBytes("Geist", "B", bold)
	title, _, _ := fit(inv.Title + ", " + inv.Buyer)
	author, _, _ := fit(inv.Seller)
	p.SetTitle(title, true)
	p.SetAuthor(author, true)
	p.SetCellMargin(0)
	p.AliasNbPages(pages)
	p.SetFooterFunc(func() {
		p.SetY(-13)
		p.ink(true)
		p.SetFont("Geist", "", 8)
		p.CellFormat(width, 4, p.clean(inv.Title)+", page "+fmt.Sprint(p.PageNo())+" of "+pages, "", 0, "L", false, 0, "")
	})
	p.AddPage()
	p.header(inv)
	p.table(inv)
	if strings.TrimSpace(inv.Note) != "" {
		p.gap(5)
		p.text(normal, "", false)
		p.MultiCell(width, line, p.clean(inv.Note), "", "L", false)
	}
	for _, h := range inv.Hours {
		p.hours(h)
	}
	if strings.TrimSpace(inv.Payment) != "" {
		p.gap(7)
		p.text(normal, "", false)
		payment := p.clean(inv.Payment)
		p.keep(min(40, float64(len(p.SplitText(payment, width)))*line))
		p.MultiCell(width, line, payment, "", "L", false)
	}
	var out bytes.Buffer
	err := p.Output(&out)
	return out.Bytes(), err
}

func (p *page) header(inv Invoice) {
	const half = width/2 - 4
	top := p.GetY()

	// Who it is from, on the right.
	y := top
	if logo := inv.Logo; logo.png != nil {
		h := 13.0
		w := h * logo.ratio
		if w > 60 {
			w, h = 60, 60/logo.ratio
		}
		p.RegisterImageOptionsReader("logo", fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(logo.png))
		p.ImageOptions("logo", margin+width-w, y, w, h, false, fpdf.ImageOptions{ImageType: "PNG"}, 0, "")
		y += h + 4
	}
	right := margin + width/2 + 4
	p.SetXY(right, y)
	p.text(normal, "B", false)
	p.MultiCell(half, line, p.clean(inv.Seller), "", "R", false)
	p.text(small, "", true)
	for _, d := range inv.Details {
		p.SetX(right)
		p.MultiCell(half, line, p.clean(d), "", "R", false)
	}
	end := p.GetY()

	// What it is, on the left.
	p.SetXY(margin, top)
	p.text(16, "B", false)
	title := p.clean(inv.Title)
	p.CellFormat(p.GetStringWidth(title)+4, 8, title, "", 0, "L", false, 0, "")
	if inv.Status != "" {
		p.text(small, "", true)
		p.CellFormat(0, 8.6, p.clean(inv.Status), "", 0, "L", false, 0, "")
	}
	p.SetXY(margin, top+10)
	p.text(small, "", true)
	label := 0.0
	for _, f := range inv.Facts {
		label = max(label, p.GetStringWidth(p.clean(f.Label)))
	}
	for _, f := range inv.Facts {
		p.text(small, "", true)
		p.CellFormat(label+5, line, p.clean(f.Label), "", 0, "L", false, 0, "")
		p.ink(false)
		p.MultiCell(half-label-5, line, p.clean(f.Amount), "", "L", false)
	}
	p.SetXY(margin, max(p.GetY(), end)+7)

	p.text(8, "", true)
	p.CellFormat(half, line, "To", "", 1, "L", false, 0, "")
	p.text(normal, "B", false)
	p.MultiCell(half, line, p.clean(inv.Buyer), "", "L", false)
	p.text(normal, "", false)
	for _, l := range inv.Address {
		p.MultiCell(half, line, p.clean(l), "", "L", false)
	}
	p.gap(7)
}

func (p *page) table(inv Invoice) {
	const amount = 34.0
	row := func(r Row, style string, size float64, rule int) {
		if r.Bold {
			style = "B"
		}
		indent := 0.0
		if r.Indent {
			indent = 5
		}
		p.text(size, style, r.Muted)
		label := p.clean(r.Label)
		h := float64(max(1, len(p.SplitText(label, width-amount-indent))))*line + 3.4
		if r.Bold {
			p.keep(h + line + 3.4) // with the line after it
		} else {
			p.keep(h)
		}
		p.rule(rule)
		x, y := p.GetXY()
		p.SetXY(x+indent, y+1.7)
		p.MultiCell(width-amount-indent, line, label, "", "L", false)
		p.SetXY(x+width-amount, y+1.7)
		p.CellFormat(amount, line, p.clean(r.Amount), "", 0, "R", false, 0, "")
		p.SetXY(x, y+h)
	}
	for _, r := range inv.Lines {
		row(r, "", normal, 225)
	}
	for i, r := range inv.Sums {
		rule := 225
		if i == 0 {
			rule = 140
		}
		row(r, "", normal, rule)
	}
	row(inv.Total, "B", 11.5, 10)
	p.rule(225)
}

func (p *page) hours(h Hours) {
	columns := [4]float64{width - 3*28, 28, 28, 28}
	const row = line + 2.6
	p.gap(9)
	p.text(small, "", true)
	note := p.SplitText(p.clean(h.Note), width)
	// Together on one page, unless it could never fit.
	if whole := row*float64(len(h.Rows)+2) + 9 + float64(len(note))*line; whole < bottom-margin {
		p.keep(whole)
	}
	p.text(normal, "B", false)
	p.MultiCell(width, line+1.5, p.clean(h.Heading), "", "L", false)
	cells := func(c [4]string, style string, muted bool, rule int) {
		p.keep(row)
		p.rule(rule)
		p.text(small, style, muted)
		for i, text := range c {
			align := "R"
			if i == 0 {
				align = "L"
			}
			p.CellFormat(columns[i], row, p.clean(text), "", 0, align, false, 0, "")
		}
		p.Ln(row)
	}
	cells(h.Columns, "", true, 255)
	for _, r := range h.Rows {
		cells(r, "", false, 225)
	}
	cells(h.Total, "B", false, 10)
	if h.Note != "" {
		p.gap(1.5)
		p.text(small, "", true)
		p.MultiCell(width, line, p.clean(h.Note), "", "L", false)
	}
}

func (p *page) text(size float64, style string, muted bool) {
	p.SetFont("Geist", style, size)
	p.ink(muted)
}

func (p *page) ink(muted bool) {
	if muted {
		p.SetTextColor(110, 110, 110)
	} else {
		p.SetTextColor(10, 10, 10)
	}
}

// gap leaves room, except at the top of a page.
func (p *page) gap(h float64) {
	if p.GetY() > margin+1 {
		p.SetY(p.GetY() + h)
	}
}

// keep starts a new page if there is not this much room left.
func (p *page) keep(h float64) {
	if p.GetY()+h > bottom {
		p.AddPage()
	}
}

// rule draws a line across the page, in a shade of grey.
func (p *page) rule(grey int) {
	p.SetDrawColor(grey, grey, grey)
	p.SetLineWidth(0.2)
	p.Line(margin, p.GetY(), margin+width, p.GetY())
}

// clean returns what can be drawn of some text, and changes to the font that
// has it. So it comes after "text", and just before measuring or drawing.
func (p *page) clean(s string) string {
	s, family, _ := fit(s)
	if family == "Inter" {
		// Only here, as every font that was added makes the file bigger.
		p.AddUTF8FontFromBytes("Inter", "", interRegular)
		p.AddUTF8FontFromBytes("Inter", "B", interBold)
	}
	if !strings.EqualFold(family, p.GetFontFamily()) {
		p.SetFont(family, p.GetFontStyle(), 0) // the same size
	}
	return s
}

// Lost returns the words that are not printed properly, if text is printed as
// one piece.
func Lost(text string) []string {
	_, _, lost := fit(text)
	return lost
}

// fit finds the font for some text, and the words in it that do not come out
// properly. It puts a question mark for each letter that the font lacks, which
// would otherwise be an empty box or stop the PDF from being made.
//
// Each text has one font, so that no word is made of two. That is Geist, unless
// Inter can draw more of it.
func fit(s string) (text, family string, lost []string) {
	// Accents have to be part of their letter, as nothing here places them.
	s = norm.NFC.String(strings.TrimSpace(strings.ReplaceAll(s, "\r", "")))
	family, font := "Geist", geist
	if missing := lacks(geist, s); missing > 0 && lacks(inter, s) < missing {
		family, font = "Inter", inter
	}
	for _, word := range strings.Fields(s) {
		if lacks(font, word) > 0 {
			lost = append(lost, word)
		}
	}
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r < ' ':
			return ' '
		case !has(font, r):
			return '?'
		}
		return r
	}, s), family, lost
}

// lacks counts the letters that do not come out properly. An accent that is
// still on its own is drawn beside its letter, not on it.
func lacks(font *sfnt.Font, s string) int {
	n := 0
	for _, r := range s {
		if r >= ' ' && (!has(font, r) || unicode.Is(unicode.M, r)) {
			n++
		}
	}
	return n
}

// has reports whether a font can draw a letter. Both have symbols of their own
// under codes that mean something else, or nothing, everywhere else.
func has(font *sfnt.Font, r rune) bool {
	i, err := font.GlyphIndex(nil, r)
	return err == nil && i != 0 && r <= 0xffff && !unicode.Is(unicode.Co, r)
}

// Picture is a logo made ready to print.
type Picture struct {
	png   []byte
	ratio float64 // its width for every unit of height
}

const (
	mostPixels = 12_000_000 // more takes too much memory to read
	widest     = 720        // enough for the 60 mm it can fill
)

// ReadPicture makes a PNG, JPEG or WebP ready to print. The PDF library reads
// only some kinds of PNG and no WebP. One that cannot be read is left out.
func ReadPicture(data []byte) Picture {
	size, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || size.Width < 1 || size.Height < 1 || size.Width*size.Height > mostPixels {
		return Picture{}
	}
	picture, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Picture{}
	}
	w, h := size.Width, size.Height
	if most := max(w, h); most > widest {
		w, h = max(1, w*widest/most), max(1, h*widest/most)
	}
	flat := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(flat, flat.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(flat, flat.Bounds(), picture, picture.Bounds(), draw.Over, nil)
	var out bytes.Buffer
	if err := png.Encode(&out, flat); err != nil {
		return Picture{}
	}
	return Picture{out.Bytes(), float64(size.Width) / float64(size.Height)}
}
