package csvfile

import (
	"slices"
	"strings"
	"testing"

	"golang.org/x/text/encoding/unicode"

	"github.com/morganzwest/hoursettle/internal/billing"
)

func TestRead(t *testing.T) {
	want := "Name|Notes\n2:Café|one, two\n3:Bar|a\nb\n4:Baz|"
	utf16, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewEncoder().String("Name\tNotes\r\nCafé\tone, two\r\nBar\t\"a\nb\"\r\nBaz\t\r\n")
	if err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string]string{
		"plain":            "Name,Notes\nCafé,\"one, two\"\nBar,\"a\nb\"\nBaz,\n",
		"Excel's UTF-8":    "\ufeffName,Notes\r\nCafé,\"one, two\"\r\nBar,\"a\r\nb\"\r\nBaz,\r\n,,\r\n",
		"semicolons":       "Name;Notes\nCafé;one, two\nBar;\"a\nb\"\nBaz\n",
		"a note to itself": "sep=;\r\nName;Notes\r\n", // checked below
		"loose quotes":     "Name,Notes\nCafé, \"one, two\" \nBar,\"a\nb\"\nBaz,",
		"Windows":          "Name,Notes\nCaf\xe9,\"one, two\"\nBar,\"a\nb\"\nBaz,\n",
		"UTF-16":           utf16,
	} {
		if name == "a note to itself" {
			got, err := Read([]byte(raw+"x;y\r\n"), 10)
			if err != nil || got.Rows[0].Line != 2 || got.Rows[0].Cells[1] != "y" {
				t.Errorf("%s: %v %v", name, got, err)
			}
			continue
		}
		got, err := Read([]byte(raw), 10)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var b strings.Builder
		b.WriteString(strings.Join(got.Headings, "|"))
		for _, r := range got.Rows {
			b.WriteString("\n" + string(rune('0'+r.Line)) + ":" + strings.Join(append(r.Cells, "")[:2], "|"))
		}
		if b.String() != want {
			t.Errorf("%s: got %q, want %q", name, b.String(), want)
		}
	}
	for raw, reason := range map[string]string{
		"A\n\"x\" y\n2\n": "marks on line 2", "A,B\n1,\"never closed\n2,3\n": "marks on line 2", strings.Repeat(",", 200) + "\n1\n": "more than 200 columns",
		"PK\x03\x04rest": "Excel workbook", "a\x00b\nc": "not a CSV", "": "nothing in that file", "Name\n": "nothing in that file", "A\n1\n2\n3\n": "more than 2",
	} {
		if _, err := Read([]byte(raw), 2); err == nil || !strings.Contains(err.Error(), reason) {
			t.Errorf("%q: got %v, want %q", raw, err, reason)
		}
	}
	if got, err := Read([]byte("Name,Notes\n5\" pipe,\"say \"\"hello\"\"\"\n"), 5); err != nil || got.Rows[0].Cells[0] != `5" pipe` || got.Rows[0].Cells[1] != `say "hello"` {
		t.Errorf("quotes inside cells: %v %v", got.Rows, err)
	}
	// The numbers are those that a spreadsheet shows, with its empty lines.
	if got, err := Read([]byte("sep=\t\r\nName\tNotes\r\n\r\nCaf\u00e9\tx\r\n"), 5); err != nil || got.Rows[0].Line != 3 || got.Rows[0].Cells[1] != "x" {
		t.Errorf("tabs, and an empty line: %v %v", got, err)
	}
	got, _ := Read([]byte("Name\n'=1+1\n'tis\n"), 5)
	if got.Rows[0].Cells[0] != "=1+1" || got.Rows[1].Cells[0] != "'tis" {
		t.Errorf("quoted formulas: %v", got.Rows)
	}
}

func TestDay(t *testing.T) {
	want := billing.Date{Year: 2026, Month: 3, Day: 31}
	for _, s := range []string{"31/03/2026", "31/3/26", "31-03-2026", "31.03.2026", "2026-03-31", "2026/3/31", "31-Mar-26", "31 March 2026",
		"31st March 2026", "Tue 31 Mar 2026", "Tuesday, 31 March 2026", "31/03/2026 09:30", "2026-03-31T09:30:00Z", " 31/03/2026 "} {
		if got, ok := Day(s); !ok || got != want {
			t.Errorf("%q: got %v %v", s, got, ok)
		}
	}
	for _, s := range []string{"", "03/31/2026", "31/02/2026", "31 Foo 2026", "46112", "2026", "1/1/1999", "31/03/20266"} {
		if got, ok := Day(s); ok {
			t.Errorf("%q was read as %v", s, got)
		}
	}
	if got, _ := Day("03/04/2026"); got.Month != 4 {
		t.Errorf("3 April was read as %v", got)
	}
}

func TestMinutes(t *testing.T) {
	for s, want := range map[string]billing.Minutes{
		"1.5": 90, "1,5": 90, "1:30": 90, "01:30:00": 90, "1h 30m": 90, "1h30": -1, "90m": 90, "90 mins": 90, "1.5h": 90, "1.5 hours": 90, "2 hrs": 120,
		".25": 15, "0.33": 20, "0:00:20": 1, "0.001": 1, "0": 0, "8": 480, "": -1, "-1": -1, "x": -1, "1:75": -1, "0.0083": 1,
		"12,50": 750, "1,2345": 74, "0,250": 15, ",5": 30, "1.250": 75, "1.000": 60, "1000": 60000, "1,234.5": 74070, "1,234.56 hours": 74074, "1,234,567": 74074020,
		"1,000": -1, "1,250": -1, "12,500 hours": -1, "1 000": -1, "1.234,56": -1, "1.234.567": -1, "1,23,456": -1, "12,34.5": -1, "1,000:30": -1, "1,000m": -1,
	} {
		got, ok := Minutes(s, false)
		if want == -1 && ok || want != -1 && (!ok || got != want) {
			t.Errorf("%q: got %d %v, want %d", s, got, ok, want)
		}
	}
	if got, _ := Minutes("45", true); got != 45 {
		t.Errorf("a column of minutes: got %d", got)
	}
	if got, _ := Minutes("1:30", true); got != 90 {
		t.Errorf("a clock in a column of minutes: got %d", got)
	}
	if got, ok := Minutes("1,000", true); ok {
		t.Errorf("1,000 in a column of minutes was read as %d", got)
	}
}

func TestUnclear(t *testing.T) {
	for s, want := range map[string][2]string{
		"1,000": {"1000", "1"}, "1,250": {"1250", "1.25"}, " 12,500 Hours ": {"12500", "12.5"}, "100,000h": {"100000", "100"},
	} {
		if thousands, fraction, ok := Unclear(s); !ok || thousands != want[0] || fraction != want[1] {
			t.Errorf("%q: got %s, %s, %v", s, thousands, fraction, ok)
		}
	}
	for _, s := range []string{"", "1,5", "12,50", "0,250", "1.250", "1,2345", "1234,567", "1,234.5", "1,234,567", "1:30"} {
		if _, _, ok := Unclear(s); ok {
			t.Errorf("%q has one meaning", s)
		}
	}
}

func TestLines(t *testing.T) {
	for want, lines := range map[string][]int{
		"Line 7": {7}, "Lines 3 and 4": {3, 4}, "Lines 3, 5 and 9 to 12": {3, 5, 9, 10, 11, 12},
		"Lines 1, 3, 5, 7, 9, 11 and 3 more": {1, 3, 5, 7, 9, 11, 13, 15, 17},
	} {
		if got := Lines(slices.Clone(lines)); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
