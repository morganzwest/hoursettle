// Package csvfile reads CSV files as spreadsheets save them, and the dates and
// lengths of time that people type into them.
package csvfile

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"

	"github.com/morganzwest/hoursettle/internal/billing"
)

// Row is one line of a file, by the number a spreadsheet would show beside it.
type Row struct {
	Line  int
	Cells []string
}

// Table is a file with its headings taken off.
type Table struct {
	Headings []string
	Rows     []Row
}

// Read takes in a CSV file. It works out how the text is stored and what
// separates the columns, because Excel does both differently from one
// computer to the next. Errors are sentences to show.
func Read(raw []byte, most int) (Table, error) {
	if bytes.HasPrefix(raw, []byte("PK\x03\x04")) || bytes.HasPrefix(raw, []byte("\xD0\xCF\x11\xE0")) {
		return Table{}, errors.New("That is an Excel workbook. In Excel, choose File, Save As, and then CSV UTF-8.")
	}
	text, err := decode(raw)
	if err != nil || strings.ContainsRune(text, 0) {
		return Table{}, errors.New("That is not a CSV file.")
	}
	if !strings.Contains(text, "\n") {
		text = strings.ReplaceAll(text, "\r", "\n") // from an old Mac
	}
	separator := rune(0)
	if first, rest, _ := strings.Cut(text, "\n"); strings.HasPrefix(strings.ToLower(first), "sep=") && len(strings.TrimRight(first, "\r")) == 5 {
		separator, text = rune(first[4]), rest // Excel's own note to itself, which it does not show
	}
	if separator == 0 {
		separator = separatorOf(text)
	}

	var out Table
	for r := (reader{text: text, separator: separator}); r.text != ""; {
		cells, err := r.next()
		if err != nil {
			return Table{}, err
		}
		empty := true
		for i := range cells {
			cells[i] = strings.TrimSpace(strings.ReplaceAll(cells[i], "\u00a0", " "))
			if len(cells[i]) > 1 && cells[i][0] == '\'' && strings.ContainsRune("=+-@", rune(cells[i][1])) {
				cells[i] = cells[i][1:] // put there so that a spreadsheet would not run it
			}
			empty = empty && cells[i] == ""
		}
		switch {
		case empty:
		case out.Headings == nil:
			out.Headings = cells
		default:
			if len(out.Rows) == most {
				return Table{}, fmt.Errorf("That file has more than %d lines. Split it into several.", most)
			}
			out.Rows = append(out.Rows, Row{r.line, cells})
		}
	}
	if len(out.Rows) == 0 {
		return Table{}, errors.New("There is nothing in that file. The first line should be headings, with a line for each thing below it.")
	}
	return out, nil
}

// mostColumns is more than any real file has.
const mostColumns = 200

// reader takes a file apart. Unlike encoding/csv, it allows quotation marks
// inside a cell that does not begin with one, as in 5" pipe, but nothing after
// the one that ends a cell. Otherwise a stray one would swallow the lines that
// follow without a word.
type reader struct {
	text      string
	separator rune
	line      int // the row it is on, from 1
}

// next reads one row, which may be several lines of the file.
func (r *reader) next() ([]string, error) {
	var cells []string
	for r.line++; ; {
		var cell string
		if quoted := strings.TrimLeft(r.text, " "); strings.HasPrefix(quoted, `"`) {
			var ok bool
			if cell, r.text, ok = unquote(quoted[1:]); !ok || r.text != "" && !strings.HasPrefix(r.text, string(r.separator)) && r.text[0] != '\n' && r.text[0] != '\r' {
				return nil, fmt.Errorf("The quotation marks on line %d do not match. Put two for each one inside a cell, or take them out.", r.line)
			}
		} else {
			end := strings.IndexFunc(r.text, func(c rune) bool { return c == r.separator || c == '\n' })
			if end < 0 {
				end = len(r.text)
			}
			cell, r.text = strings.TrimSuffix(r.text[:end], "\r"), r.text[end:]
		}
		if cells = append(cells, cell); len(cells) > mostColumns {
			return nil, fmt.Errorf("That file has more than %d columns. Is it the right one?", mostColumns)
		}
		if rest, ok := strings.CutPrefix(r.text, string(r.separator)); ok {
			r.text = rest
			continue
		}
		r.text = strings.TrimPrefix(strings.TrimPrefix(r.text, "\r"), "\n")
		return cells, nil
	}
}

// unquote reads up to the quotation mark that ends a cell.
func unquote(s string) (cell, rest string, ok bool) {
	var b strings.Builder
	for {
		before, after, found := strings.Cut(s, `"`)
		b.WriteString(before)
		if !found {
			return "", "", false
		}
		if !strings.HasPrefix(after, `"`) {
			return strings.ReplaceAll(b.String(), "\r\n", "\n"), strings.TrimLeft(after, " "), true
		}
		b.WriteByte('"')
		s = after[1:]
	}
}

func decode(raw []byte) (string, error) {
	switch {
	case bytes.HasPrefix(raw, []byte("\xEF\xBB\xBF")):
		raw = raw[3:]
	case bytes.HasPrefix(raw, []byte("\xFF\xFE")), bytes.HasPrefix(raw, []byte("\xFE\xFF")):
		out, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder().Bytes(raw)
		return string(out), err
	}
	if utf8.Valid(raw) {
		return string(raw), nil
	}
	out, err := charmap.Windows1252.NewDecoder().Bytes(raw)
	return string(out), err
}

// separatorOf picks whichever is most common in the headings, outside quotes.
func separatorOf(text string) rune {
	counts, quoted := map[rune]int{}, false
	for _, c := range strings.TrimLeft(text, "\r\n") {
		if c == '"' {
			quoted = !quoted
		} else if c == '\n' && !quoted {
			break
		} else if !quoted {
			counts[c]++
		}
	}
	best := ','
	for _, c := range []rune{';', '\t'} {
		if counts[c] > counts[best] {
			best = c
		}
	}
	return best
}

var (
	dayFirst  = regexp.MustCompile(`^(\d{1,2})[/.\- ](\d{1,2})[/.\- ](\d{4}|\d{2})$`)
	yearFirst = regexp.MustCompile(`^(\d{4})[/.\-](\d{1,2})[/.\-](\d{1,2})$`)
	dayInWord = regexp.MustCompile(`^(?:[A-Za-z]{3,9},? +)?(\d{1,2})(?:st|nd|rd|th)?[ \-/]+([A-Za-z]{3,9})[ \-/,]+(\d{4}|\d{2})$`)
	clockTime = regexp.MustCompile(`[ T]\d{1,2}:\d{2}(:\d{2}(\.\d+)?)?(Z| ?[AaPp][Mm])?$`)
)

// Day reads a date with the day first, as in Britain, or the year first.
func Day(s string) (billing.Date, bool) {
	s = clockTime.ReplaceAllString(strings.TrimSpace(s), "")
	var day, month, year string
	if m := dayFirst.FindStringSubmatch(s); m != nil {
		day, month, year = m[1], m[2], m[3]
	} else if m := yearFirst.FindStringSubmatch(s); m != nil {
		day, month, year = m[3], m[2], m[1]
	} else if m := dayInWord.FindStringSubmatch(s); m != nil {
		day, year = m[1], m[3]
		for i := time.January; i <= time.December; i++ {
			if name := strings.ToLower(i.String()); name == strings.ToLower(m[2]) || name[:3] == strings.ToLower(m[2]) || m[2] == "Sept" && i == time.September {
				month = strconv.Itoa(int(i))
			}
		}
	}
	d, _ := strconv.Atoi(day)
	m, _ := strconv.Atoi(month)
	y, _ := strconv.Atoi(year)
	if len(year) == 2 {
		y += 2000
	}
	out := billing.Date{Year: y, Month: time.Month(m), Day: d}
	return out, y >= 2000 && y < 2100 && billing.DateOf(out.Time()) == out
}

var (
	clock   = regexp.MustCompile(`^(\d{1,3}):([0-5]\d)(?::([0-5]\d))?$`)
	inWords = regexp.MustCompile(`^(?:(\d{1,3}) *h(?:rs?|ours?)?)? *(?:(\d{1,4}) *m(?:ins?|inutes?)?)?$`)
	decimal = regexp.MustCompile(`^(\d{0,5}[.,]?\d+|[1-9]\d{0,2}(?:,\d{3})+(?:\.\d+)?)( *h(?:rs?|ours?)?)?$`)
	unclear = regexp.MustCompile(`^([1-9]\d{0,2}),(\d{3})(?: *h(?:rs?|ours?)?)?$`)
)

// Unclear reports whether a length of time could mean two things, and which:
// 1,250 is 1250 to some people and 1.25 to others.
func Unclear(s string) (thousands, fraction string, ok bool) {
	m := unclear.FindStringSubmatch(strings.ToLower(strings.TrimSpace(s)))
	if m == nil {
		return "", "", false
	}
	return m[1] + m[2], strings.TrimRight(strings.TrimRight(m[1]+"."+m[2], "0"), "."), true
}

// Minutes reads a length of time: 1.5, 1,5, 1:30, 1:30:00, 1h 30m or 90m. A
// plain number is hours, unless the column is of minutes. It refuses what is
// Unclear. The web app reads commas the same way, in parseTime.
func Minutes(s string, ofMinutes bool) (billing.Minutes, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if _, _, ok := Unclear(s); ok {
		return 0, false
	}
	number := func(s string) float64 {
		// Beside a dot, or another comma, it can only separate thousands.
		if strings.Contains(s, ".") || strings.Count(s, ",") > 1 {
			s = strings.ReplaceAll(s, ",", "")
		}
		n, _ := strconv.ParseFloat("0"+strings.Replace(s, ",", ".", 1), 64)
		return n
	}
	var minutes float64
	if m := clock.FindStringSubmatch(s); m != nil {
		minutes = number(m[1])*60 + number(m[2]) + number(m[3])/60
	} else if m := decimal.FindStringSubmatch(s); m != nil {
		if minutes = number(m[1]); !ofMinutes || m[2] != "" {
			minutes *= 60
		}
	} else if m := inWords.FindStringSubmatch(s); m != nil && s != "" {
		minutes = number(m[1])*60 + number(m[2])
	} else {
		return 0, false
	}
	if minutes > 0 && minutes < 1 {
		return 1, true
	}
	return billing.Minutes(math.Round(minutes)), true
}

// YesNo reads yes or no. It reports false for anything else.
func YesNo(s string) (yes, ok bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "yes", "y", "true", "1", "billable", "x":
		return true, true
	case "no", "n", "false", "0", "non-billable", "not billable":
		return false, true
	}
	return false, false
}

// Lines writes line numbers in words: "Line 7", or "Lines 3, 5 and 9 to 12".
// They must be in order.
func Lines(lines []int) string {
	const most = 6
	var parts []string
	left := 0
	for i := 0; i < len(lines); {
		j := i
		for j+1 < len(lines) && lines[j+1] == lines[j]+1 {
			j++
		}
		switch {
		case len(parts) == most:
			left += j - i + 1
		case j-i < 2:
			parts = append(parts, strconv.Itoa(lines[i]))
			j = i
		default:
			parts = append(parts, fmt.Sprintf("%d to %d", lines[i], lines[j]))
		}
		i = j + 1
	}
	if left > 0 {
		parts = append(parts, fmt.Sprintf("%d more", left))
	}
	word := "Lines "
	if len(lines) == 1 {
		word = "Line "
	}
	if last := len(parts) - 1; last > 0 {
		return word + strings.Join(parts[:last], ", ") + " and " + parts[last]
	}
	return word + strings.Join(parts, "")
}
