// Package workbook writes Excel files. Lengths of time, money and dates go in
// as real numbers and dates, and totals as formulas, so people can carry on
// working in the file.
package workbook

import (
	"cmp"
	"fmt"
	"io"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"

	"github.com/morganzwest/hoursettle/internal/billing"
)

// Kind is what a column holds.
type Kind int

const (
	Text    Kind = iota // a string
	Long                // a string that can run over several lines
	Number              // an int
	Serial              // an invoice number, as an int32
	Date                // a billing.Date or *billing.Date
	Month               // a billing.Month or *billing.Month
	Hours               // billing.Minutes or *billing.Minutes
	Money               // billing.Pence or *billing.Pence
	PerHour             // an amount for each hour, worked out from two other columns
	Percent             // a share, worked out from two other columns
)

// right is whether it lines up on the right, as figures do.
func (k Kind) right() bool {
	switch k {
	case Number, Hours, Money, PerHour, Percent:
		return true
	}
	return false
}

// Column is one column of a table.
type Column struct {
	Title string
	Kind  Kind
	Width float64 // in characters; a sensible one for the kind if 0
	Total bool    // add it up at the bottom
	// For PerHour and Percent, the titles of the columns to divide.
	Of, By string
}

// Book is an Excel file being written. The first error stops everything after
// it, and comes back from Write.
type Book struct {
	file   *excelize.File
	clock  bool // hours as 7:30, not 7.50
	err    error
	styles map[style]int
	names  map[string]bool // sheets, in lower case
	tables int
}

type style struct {
	kind   Kind
	weight string // "", "total", "title", "note", "big" or "link"
	indent bool   // away from the figures before it
}

// New starts a file with one empty sheet. With clock, hours are shown as 7:30
// and otherwise as 7.50.
func New(first string, clock bool) *Book {
	b := &Book{file: excelize.NewFile(), clock: clock, styles: map[style]int{}, names: map[string]bool{strings.ToLower(first): true}}
	b.keep(b.file.SetSheetName("Sheet1", first))
	b.keep(b.file.SetDefaultFont("Calibri"))
	return b
}

func (b *Book) keep(err error) {
	if b.err == nil {
		b.err = err
	}
}

// Write sends the file.
func (b *Book) Write(w io.Writer) error {
	defer b.file.Close()
	if b.err != nil {
		return b.err
	}
	return b.file.Write(w)
}

const accent = "1F4E79"

func (b *Book) style(kind Kind, weight string) int {
	return b.styled(style{kind: kind, weight: weight})
}

func (b *Book) styled(key style) int {
	kind, weight := key.kind, key.weight
	if kind == Serial && weight == "" {
		key.weight = "serial"
	}
	if id, ok := b.styles[key]; ok {
		return id
	}
	s := &excelize.Style{Font: &excelize.Font{Family: "Calibri", Size: 11}, Alignment: &excelize.Alignment{Vertical: "top"}}
	format := func(f string) { s.CustomNumFmt = &f }
	switch kind {
	case Long:
		s.Alignment.WrapText = true
	case Number:
		format("#,##0")
	case Serial:
		format("0000")
		s.Alignment.Horizontal = "left"
	case Date:
		format("d mmm yyyy")
		s.Alignment.Horizontal = "left"
	case Month:
		format("mmm yyyy")
		s.Alignment.Horizontal = "left"
	case Hours:
		format("#,##0.00")
		if b.clock {
			format("[h]:mm")
		}
	case Money, PerHour:
		format("£#,##0.00;-£#,##0.00")
	case Percent:
		format("0%")
	}
	switch weight {
	case "total":
		s.Font.Bold = true
		s.Border = []excelize.Border{{Type: "top", Color: "000000", Style: 1}}
	case "title":
		s.Font.Bold, s.Font.Size, s.Alignment.Vertical = true, 18, "bottom"
	case "big":
		s.Font.Bold = true
		s.Alignment.Horizontal = "right"
	case "heading":
		s.Font.Bold, s.Font.Color = true, accent
	case "note":
		s.Font.Color = "595959"
	case "link":
		s.Font.Color, s.Font.Underline = "0563C1", "single"
	case "header", "header right":
		s.Font.Bold = true
		s.Alignment.WrapText = true // and stays at the top, clear of the filter's button
		if weight == "header right" {
			s.Alignment.Horizontal = "right"
		}
	}
	if key.indent {
		s.Alignment.Horizontal, s.Alignment.Indent = "left", 1
	}
	id, err := b.file.NewStyle(s)
	b.keep(err)
	b.styles[key] = id
	return id
}

// value turns what the app holds into what Excel holds.
func (b *Book) value(v any) any {
	switch v := v.(type) {
	case billing.Minutes:
		if b.clock {
			return float64(v) / (24 * 60)
		}
		return float64(v) / 60
	case *billing.Minutes:
		if v != nil {
			return b.value(*v)
		}
		return nil
	case billing.Pence:
		return float64(v) / 100
	case *billing.Pence:
		if v != nil {
			return b.value(*v)
		}
		return nil
	case billing.Date:
		return serial(v.Time())
	case *billing.Date:
		if v != nil {
			return b.value(*v)
		}
		return nil
	case billing.Month:
		return serial(v.First().Time())
	case *billing.Month:
		if v != nil {
			return b.value(*v)
		}
		return nil
	case *int32:
		if v != nil {
			return *v
		}
		return nil
	case string:
		if v == "" {
			return nil
		}
		return clip(v)
	}
	return v
}

// serial counts days the way Excel does.
func serial(t time.Time) float64 {
	return math.Round(t.Sub(time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)).Hours() / 24)
}

// clip keeps within what one cell can hold.
func clip(text string) string {
	if utf8.RuneCountInString(text) > excelize.TotalCellChars {
		return string([]rune(text)[:excelize.TotalCellChars])
	}
	return text
}

var widths = map[Kind]float64{Text: 24, Long: 60, Number: 10, Serial: 10, Date: 13, Month: 12, Hours: 13, Money: 14, PerHour: 14, Percent: 12}

// SheetName returns a name Excel will accept that is not already taken.
func (b *Book) SheetName(want string) string {
	clean := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`:\/?*[]`, r) || r < ' ' {
			return ' '
		}
		return r
	}, want)
	clean = strings.Trim(strings.TrimSpace(clean), "'")
	runes := []rune(cmp.Or(clean, "Sheet"))
	for n := 1; ; n++ {
		suffix := ""
		if n > 1 {
			suffix = fmt.Sprintf(" %d", n)
		}
		name := strings.TrimSpace(string(runes[:min(len(runes), excelize.MaxSheetNameLength-len(suffix))])) + suffix
		if key := strings.ToLower(name); !b.names[key] && key != "history" { // Excel keeps that one
			b.names[key] = true
			return name
		}
	}
}

func cell(column, row int) string {
	name, _ := excelize.CoordinatesToCellName(column, row)
	return name
}

func letter(column int) string {
	name, _ := excelize.ColumnNumberToName(column)
	return name
}

// Table adds a sheet holding one table, with filters and a row of totals that
// follow them. It returns the sheet's name.
func (b *Book) Table(sheet string, columns []Column, rows [][]any) string {
	if b.err != nil {
		return ""
	}
	sheet = b.SheetName(sheet)
	_, err := b.file.NewSheet(sheet)
	b.keep(err)
	landscape, a4, wide, tall, fit := "landscape", 9, 1, 0, true
	b.keep(b.file.SetSheetProps(sheet, &excelize.SheetPropsOptions{FitToPage: &fit}))
	b.keep(b.file.SetPageLayout(sheet, &excelize.PageLayoutOptions{Size: &a4, Orientation: &landscape, FitToWidth: &wide, FitToHeight: &tall}))
	b.keep(b.file.SetHeaderFooter(sheet, &excelize.HeaderFooterOptions{OddFooter: "&L&A&RPage &P of &N"}))
	w, err := b.file.NewStreamWriter(sheet)
	if b.keep(err); b.err != nil {
		return sheet
	}
	place := map[string]int{}
	header, styles := make([]any, len(columns)), make([]style, len(columns))
	for i, c := range columns {
		place[c.Title] = i
		// Headings line up with what is under them.
		styles[i] = style{kind: c.Kind, indent: !c.Kind.right() && i > 0 && columns[i-1].Kind.right()}
		head := style{kind: Text, weight: "header", indent: styles[i].indent}
		if c.Kind.right() {
			head.weight = "header right"
		}
		header[i] = excelize.Cell{StyleID: b.styled(head), Value: c.Title}
		b.keep(w.SetColWidth(i+1, i+1, cmp.Or(c.Width, widths[c.Kind])))
	}
	b.keep(w.SetPanes(&excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}))
	b.keep(w.SetRow("A1", header, excelize.RowOpts{Height: 48}))

	totals := make([]float64, len(columns))
	line := func(row int, values []any, weight string) {
		cells := make([]any, len(columns))
		number := func(i int) float64 {
			n, _ := values[i].(float64)
			return n
		}
		for i, c := range columns {
			look := styles[i]
			look.weight = weight
			out := excelize.Cell{StyleID: b.styled(look), Value: values[i]}
			if c.Kind == Percent || c.Kind == PerHour {
				of, by := place[c.Of], place[c.By]
				hours := ""
				share := 0.0
				if d := number(by); d != 0 {
					share = number(of) / d
				}
				if c.Kind == PerHour && b.clock {
					hours = "*24" // Excel counts a day as 1
					share /= 24
				}
				out.Formula = fmt.Sprintf(`IF(%[2]s=0,"",%[1]s/(%[2]s%[3]s))`, cell(of+1, row), cell(by+1, row), hours)
				if out.Value = share; number(by) == 0 {
					out.Value = ""
				}
			}
			if weight == "total" && c.Total {
				out.Formula = fmt.Sprintf("SUBTOTAL(109,%s2:%s%d)", letter(i+1), letter(i+1), row-1)
			}
			cells[i] = out
		}
		b.keep(w.SetRow(cell(1, row), cells))
	}
	last := 1
	for _, r := range rows {
		values := make([]any, len(columns))
		for i := range columns {
			if i < len(r) {
				values[i] = b.value(r[i])
			}
			if n, ok := values[i].(float64); ok && columns[i].Total {
				totals[i] += n
			} else if n, ok := values[i].(int); ok && columns[i].Total {
				totals[i] += float64(n)
			}
		}
		last++
		line(last, values, "")
	}
	if len(rows) > 0 {
		values, sums := make([]any, len(columns)), false
		for i, c := range columns {
			if c.Total {
				values[i], sums = totals[i], true
			}
		}
		if sums {
			if values[0] == nil {
				values[0] = "Total"
			}
			line(last+1, values, "total")
		}
		b.tables++
		stripes := true
		b.keep(w.AddTable(&excelize.Table{
			Range: fmt.Sprintf("A1:%s", cell(len(columns), last)), Name: fmt.Sprintf("Table%d", b.tables),
			StyleName: "TableStyleLight1", ShowRowStripes: &stripes,
		}))
	}
	b.keep(w.Flush())
	b.keep(b.file.SetDefinedName(&excelize.DefinedName{
		Name: "_xlnm.Print_Titles", RefersTo: "'" + strings.ReplaceAll(sheet, "'", "''") + "'!$1:$1", Scope: sheet,
	}))
	return sheet
}

// Figure is a headline number.
type Figure struct {
	Label string
	Kind  Kind
	Value any
	Note  string
}

// Series is a chart's data.
type Series struct {
	Title string
	Axis  string   // what the names are
	Names []string // along the bottom
	Kind  Kind
	Parts []Part // stacked on each other
}

// Part is one colour of a chart.
type Part struct {
	Name   string
	Values []any
}

// Link points to another sheet.
type Link struct{ Sheet, About string }

// Cover is what the first sheet says.
type Cover struct {
	Company string
	Logo    []byte // PNG or JPEG; anything else is left out
	Type    string
	Title   string
	Lines   []string
	Figures []Figure
	Charts  []Series
	Sheets  []Link
}

var partColours = []string{"2563C9", "B8C4D6"}

// Cover fills in the first sheet.
func (b *Book) Cover(sheet string, c Cover) {
	f := b.file
	set := func(column, row int, v any, s int) {
		b.keep(f.SetCellValue(sheet, cell(column, row), b.value(v)))
		b.keep(f.SetCellStyle(sheet, cell(column, row), cell(column, row), s))
	}
	off := false
	portrait, a4, wide, fit := "portrait", 9, 1, true
	b.keep(f.SetSheetView(sheet, 0, &excelize.ViewOptions{ShowGridLines: &off}))
	b.keep(f.SetSheetProps(sheet, &excelize.SheetPropsOptions{FitToPage: &fit}))
	b.keep(f.SetPageLayout(sheet, &excelize.PageLayoutOptions{Size: &a4, Orientation: &portrait, FitToWidth: &wide, FitToHeight: &wide}))
	b.keep(f.SetColWidth(sheet, "A", "A", 30))
	b.keep(f.SetColWidth(sheet, "B", "D", 16))
	b.keep(f.SetColWidth(sheet, "E", "H", 12))

	row := 1
	extension := map[string]string{"image/png": ".png", "image/jpeg": ".jpg"}[c.Type]
	if len(c.Logo) > 0 && extension != "" {
		b.keep(f.SetRowHeight(sheet, row, 52))
		b.keep(b.picture(sheet, c.Logo, extension, c.Company))
	} else {
		set(1, row, c.Company, b.style(Text, "note"))
	}
	row++
	set(1, row, c.Title, b.style(Text, "title"))
	b.keep(f.SetRowHeight(sheet, row, 36))
	for _, line := range c.Lines {
		row++
		set(1, row, line, b.style(Text, "note"))
	}
	row += 2
	for _, x := range c.Figures {
		set(1, row, x.Label, b.style(Text, ""))
		set(2, row, x.Value, b.style(x.Kind, "big"))
		if x.Note != "" {
			set(3, row, x.Note, b.styled(style{kind: Text, weight: "note", indent: true}))
		}
		row++
	}
	if len(c.Sheets) > 0 {
		row++
		set(1, row, "In this file", b.style(Text, "heading"))
		for _, s := range c.Sheets {
			row++
			set(1, row, s.Sheet, b.style(Text, "link"))
			b.keep(f.SetCellHyperLink(sheet, cell(1, row), "'"+strings.ReplaceAll(s.Sheet, "'", "''")+"'!A1", "Location"))
			set(2, row, s.About, b.style(Text, "note"))
		}
		row++
	}
	for _, s := range c.Charts {
		row = b.chart(sheet, s, row+1)
	}
	b.keep(f.SetDocProps(&excelize.DocProperties{Creator: c.Company, Title: c.Title}))
}

func (b *Book) picture(sheet string, image []byte, extension, name string) error {
	// Fit within the row, whatever size the picture is.
	return b.file.AddPictureFromBytes(sheet, "A1", &excelize.Picture{
		Extension: extension, File: image, Format: &excelize.GraphicOptions{
			AltText: name, AutoFit: true, LockAspectRatio: true, OffsetX: 2, OffsetY: 4,
		},
	})
}

// chart draws a chart over the figures it is made from, and returns the row
// after both.
func (b *Book) chart(sheet string, s Series, row int) int {
	if len(s.Names) < 2 {
		return row
	}
	f := b.file
	b.keep(f.SetCellStr(sheet, cell(1, row), s.Title))
	b.keep(f.SetCellStyle(sheet, cell(1, row), cell(1, row), b.style(Text, "heading")))
	top := row + 1
	const height = 17
	first := top + height + 1
	b.keep(f.SetCellStr(sheet, cell(1, first), s.Axis))
	b.keep(f.SetCellStyle(sheet, cell(1, first), cell(1, first), b.style(Text, "header")))
	b.keep(f.SetCellStyle(sheet, cell(2, first), cell(1+len(s.Parts), first), b.style(Text, "header right")))
	last := first + len(s.Names)
	// Programs disagree on how tall a row is unless told, and the chart lies on
	// top of the rows, so it would cover the figures under it.
	for r := row; r <= last; r++ {
		b.keep(f.SetRowHeight(sheet, r, 15))
	}
	quoted := "'" + strings.ReplaceAll(sheet, "'", "''") + "'!"
	span := func(column int) string {
		return fmt.Sprintf("%s$%s$%d:$%s$%d", quoted, letter(column), first+1, letter(column), last)
	}
	for i, name := range s.Names {
		b.keep(f.SetCellStr(sheet, cell(1, first+1+i), name))
	}
	series := []excelize.ChartSeries{}
	for p, part := range s.Parts {
		b.keep(f.SetCellStr(sheet, cell(2+p, first), part.Name))
		for i, v := range part.Values {
			b.keep(f.SetCellValue(sheet, cell(2+p, first+1+i), b.value(v)))
		}
		b.keep(f.SetCellStyle(sheet, cell(2+p, first+1), cell(2+p, last), b.style(s.Kind, "")))
		series = append(series, excelize.ChartSeries{
			Name: fmt.Sprintf("%s$%s$%d", quoted, letter(2+p), first), Categories: span(1), Values: span(2 + p),
			Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{partColours[p%len(partColours)]}},
		})
	}
	legend, gap := "top", uint(60)
	if len(s.Parts) == 1 {
		legend = "none"
	}
	format := map[Kind]string{Hours: "#,##0", Money: "£#,##0"}[s.Kind]
	if s.Kind == Hours && b.clock {
		format = "[h]"
	}
	ink := excelize.Font{Color: "595959", Size: 9}
	b.keep(f.AddChart(sheet, cell(1, top), &excelize.Chart{
		Type: excelize.ColStacked, Series: series, Legend: excelize.ChartLegend{Position: legend}, GapWidth: &gap,
		Dimension: excelize.ChartDimension{Width: 640, Height: height*20 - 30},
		XAxis:     excelize.ChartAxis{Font: ink},
		YAxis:     excelize.ChartAxis{Font: ink, MajorGridLines: true, NumFmt: excelize.ChartNumFmt{CustomNumFmt: format}},
	}))
	return last + 1
}
