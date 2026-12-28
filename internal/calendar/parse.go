package calendar

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the server may have no time zones of its own
	"unicode"

	ics "github.com/arran4/golang-ical"
	"github.com/teambition/rrule-go"
)

const (
	longest      = 12 * time.Hour // more is a trip or a holiday, not a meeting
	mostTitle    = 200
	mostUID      = 200
	mostHead     = 1 << 10  // of a line, before its value
	mostParts    = 20       // of that
	mostLines    = 1_000    // of an event
	mostExcept   = 50_000   // dates left out, in all of a calendar
	mostEvent    = 64 << 10 // of what is read of an event
	mostEvents   = 20_000   // that could matter
	mostMeetings = 1_000
	mostRule     = 500
	mostInterval = 1_000
	mostOfOne    = 60     // values for one part of a rule
	mostPlaces   = 7      // for BYSETPOS, which is slow
	mostTimes    = 50_000 // found, before the oldest are left out
)

// thinking is how long may go on making sense of events, and again on working
// out repeats. Only tests change it.
var thinking = 3 * time.Second

// Meeting is one meeting, or one time that it happens.
type Meeting struct {
	UID     string
	Repeats bool
	// Occurrence is the day this was first due, for one that repeats. It stays
	// the same if the meeting is moved, or if the whole series is, to another
	// time of day. A second one on the same day has its time too.
	Occurrence string
	First      bool // of its series
	Start, End time.Time
	Title      string
	Private    bool
}

// event is one VEVENT.
type event struct {
	uid, title  string
	sequence    int
	start       time.Time
	length      time.Duration
	allDay      bool
	private     bool
	ignored     bool // cancelled, declined, or not busy
	rule        string
	also        []time.Time // RDATE
	except      map[int64]bool
	exceptDays  map[string]bool
	replaces    time.Time // the time of a repeating event that this one changes
	replacesDay bool      // which was given as a date
}

// The properties that matter. Descriptions, attachments and the rest are never
// kept.
var wanted = map[string]bool{
	"UID": true, "SUMMARY": true, "SEQUENCE": true, "DTSTART": true, "DTEND": true, "DURATION": true, "RRULE": true, "RDATE": true, "EXDATE": true,
	"RECURRENCE-ID": true, "STATUS": true, "TRANSP": true, "CLASS": true, "ATTENDEE": true, "X-MICROSOFT-CDO-BUSYSTATUS": true,
}

// parse reads a calendar one event at a time, so that it never holds all of a
// large one and an event that makes no sense costs only itself.
func parse(ctx context.Context, r io.Reader, w Window) ([]Meeting, error) {
	lines := bufio.NewReaderSize(r, 32<<10)
	p := &parser{w: w, zones: map[string]*time.Location{}}
	var block []string // the event being read
	size, inEvent, inside := 0, false, ""
	first := true
	for {
		line, err := readLine(lines)
		if err != nil && err != io.EOF {
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if first && (len(line) > 0 || err == io.EOF) {
			if first = false; !strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(line, "\ufeff")), "BEGIN:VCALENDAR") {
				return nil, notOne
			}
		}
		name := line
		if i := strings.IndexAny(line, ":;"); i >= 0 {
			name = line[:i]
		}
		switch name = strings.ToUpper(name); {
		case strings.EqualFold(line, "BEGIN:VEVENT"):
			block, size, inEvent, inside = block[:0], 0, true, ""
		case !inEvent:
		case inside != "": // an alarm, whose properties are not the event's
			if strings.EqualFold(line, "END:"+inside) {
				inside = ""
			}
		case name == "BEGIN":
			_, inside, _ = strings.Cut(line, ":")
		case strings.EqualFold(line, "END:VEVENT"):
			inEvent = false
			if size <= mostEvent && len(block) <= mostLines {
				if err := p.add(block); err != nil {
					return nil, err
				}
			}
		case name == "ATTENDEE" && !strings.Contains(strings.ToUpper(line), "DECLINED"):
			// A big meeting has hundreds, and only a refusal matters.
		case wanted[name]:
			if size += len(line); size <= mostEvent && len(block) <= mostLines {
				block = append(block, line)
			}
		}
		if err == io.EOF {
			return p.meetings(ctx)
		}
	}
}

// readLine returns a whole line, joining what was folded to fit. One that is
// far too long is cut short.
func readLine(r *bufio.Reader) (string, error) {
	var out []byte
	for {
		part, err := r.ReadSlice('\n')
		if len(out) <= mostEvent {
			out = append(out, part...)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		out = bytes.TrimRight(out, "\r\n")
		if err != nil {
			return string(out), err
		}
		next, err := r.Peek(1)
		if err != nil || next[0] != ' ' && next[0] != '\t' {
			return string(out), nil // any error comes again on the next read
		}
		_, _ = r.Discard(1)
	}
}

type parser struct {
	w       Window
	zones   map[string]*time.Location
	events  []event
	excepts int
	spent   time.Duration // on events
}

var startsOn = regexp.MustCompile(`^DTSTART[^:]*:(\d{8})`)

// add keeps an event if it could matter.
func (p *parser) add(lines []string) error {
	started := time.Now()
	defer func() { p.spent += time.Since(started) }()
	if p.spent > thinking {
		return tooBig
	}
	once, day := true, ""
	for _, l := range lines {
		if m := startsOn.FindStringSubmatch(strings.ToUpper(l)); m != nil {
			day = m[1]
		}
		switch name, _, _ := strings.Cut(strings.ToUpper(l[:min(len(l), 20)]), ":"); {
		case strings.HasPrefix(name, "RRULE"), strings.HasPrefix(name, "RDATE"), strings.HasPrefix(name, "RECURRENCE-ID"):
			once = false
		}
	}
	const stamp = "20060102"
	if once && day != "" && (day < p.w.From.AddDate(0, 0, -2).Format(stamp) || day > p.w.To.AddDate(0, 0, 2).Format(stamp)) {
		return nil // most of a long calendar goes here
	}
	e, ok := p.event(lines)
	if !ok {
		return nil
	}
	if len(p.events) >= mostEvents {
		return tooBig
	}
	p.events = append(p.events, e)
	return nil
}

// event makes sense of the lines of an event, if there is any.
func (p *parser) event(lines []string) (e event, ok bool) {
	e.except, e.exceptDays = map[int64]bool{}, map[string]bool{}
	var end time.Time
	for _, line := range lines {
		head := valueAt(line)
		// The library takes very long over a line with a lot before its value.
		if head < 0 || head > mostHead || strings.Count(line[:head], ";")+strings.Count(line[:head], ",") > mostParts {
			continue
		}
		prop := &ics.BaseProperty{IANAToken: line[:head-1]}
		if strings.Contains(prop.IANAToken, ";") {
			var err error
			if prop, err = ics.ParseProperty(ics.ContentLine(line[:head] + "-")); err != nil || prop == nil {
				continue
			}
		}
		prop.Value = line[head:]
		value := strings.TrimSpace(prop.Value)
		upper := strings.ToUpper(value)
		switch strings.ToUpper(prop.IANAToken) {
		case "UID":
			e.uid = strings.Clone(value) // and not the line that it is in
		case "SUMMARY":
			e.title = title(prop.Value)
		case "SEQUENCE":
			e.sequence, _ = strconv.Atoi(value)
		case "DTSTART":
			if e.start, e.allDay, ok = p.time(value, prop); !ok {
				return e, false
			}
		case "DTEND":
			if end, _, ok = p.time(value, prop); !ok {
				return e, false
			}
		case "DURATION":
			if e.length, ok = duration(upper); !ok {
				return e, false
			}
		case "RRULE":
			if e.rule == "" {
				e.rule = upper
			}
		case "RDATE":
			for v := range strings.SplitSeq(value, ",") {
				if p.excepts++; p.excepts > mostExcept {
					break
				}
				v, _, _ = strings.Cut(v, "/") // a period, by its start
				if t, day, ok := p.time(v, prop); ok && !day {
					e.also = append(e.also, t)
				}
			}
		case "EXDATE":
			for v := range strings.SplitSeq(value, ",") {
				if p.excepts++; p.excepts > mostExcept {
					break
				}
				if t, day, ok := p.time(v, prop); ok && day {
					e.exceptDays[t.Format(time.DateOnly)] = true
				} else if ok {
					e.except[t.Unix()] = true
				}
			}
		case "RECURRENCE-ID":
			if e.replaces, e.replacesDay, ok = p.time(value, prop); !ok {
				return e, false
			}
		case "STATUS":
			e.ignored = e.ignored || upper == "CANCELLED"
		case "TRANSP":
			e.ignored = e.ignored || upper == "TRANSPARENT"
		case "X-MICROSOFT-CDO-BUSYSTATUS":
			e.ignored = e.ignored || upper == "FREE" || upper == "OOF"
		case "CLASS":
			e.private = upper != "" && upper != "PUBLIC" // one that is not known counts as private
		case "ATTENDEE":
			e.ignored = e.ignored || p.declined(prop)
		}
	}
	if e.start.IsZero() {
		return e, false
	}
	if !end.IsZero() {
		e.length = end.Sub(e.start)
	}
	switch {
	case e.uid == "":
		e.uid = hash(e.start.UTC().String() + e.title)
	case len(e.uid) > mostUID:
		e.uid = hash(e.uid)
	}
	return e, true
}

func hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// valueAt finds where the value of a line starts, after the first colon that
// is not in quotes, or returns -1.
func valueAt(line string) int {
	quoted := false
	for i := range len(line) {
		switch line[i] {
		case '"':
			quoted = !quoted
		case ':':
			if !quoted {
				return i + 1
			}
		}
	}
	return -1
}

func (p *parser) declined(prop *ics.BaseProperty) bool {
	if !slices.ContainsFunc(prop.ICalParameters["PARTSTAT"], func(s string) bool { return strings.EqualFold(s, "DECLINED") }) {
		return false
	}
	who := prop.Value
	if i := strings.Index(who, ":"); i >= 0 {
		who = who[i+1:] // mailto:
	}
	return slices.ContainsFunc(p.w.Me, func(me string) bool { return strings.EqualFold(me, strings.TrimSpace(who)) })
}

// time reads a date, or a date and time. One with neither a time zone nor a Z
// is wherever the person is.
func (p *parser) time(value string, prop *ics.BaseProperty) (t time.Time, day, ok bool) {
	value = strings.ToUpper(strings.TrimSpace(value))
	zone := p.w.Zone
	if id := prop.ICalParameters["TZID"]; len(id) > 0 {
		zone = p.zone(id[0])
	}
	layout := "20060102T150405"
	if len(value) == len("20060102") {
		layout, day = "20060102", true
	} else if strings.HasSuffix(value, "Z") {
		value, zone = strings.TrimSuffix(value, "Z"), time.UTC
	}
	t, err := time.ParseInLocation(layout, value, zone)
	return t, day, err == nil && t.Year() > 1900 && t.Year() < 2200
}

// zone finds a time zone by its usual name, by the one Windows has for it, or
// inside a longer one such as /example.org/Europe/London. Calendars can also
// define their own, but the ones people use have one of these names.
func (p *parser) zone(id string) *time.Location {
	if z, ok := p.zones[id]; ok {
		return z
	}
	z := p.w.Zone
	if len(p.zones) >= 1000 {
		return z // nobody has that many
	}
	name := strings.Trim(id, `"/ `)
	if len(name) > 100 {
		return z
	}
	if found := ics.WindowsTimezoneToIANA(name); found != nil {
		z = found
	} else {
		parts := strings.Split(name, "/")
		for parts = parts[max(0, len(parts)-3):]; len(parts) > 0; parts = parts[1:] { // America/Argentina/Salta has three
			if tail := strings.Join(parts, "/"); tail != "" && tail != "Local" {
				if found, err := time.LoadLocation(tail); err == nil {
					z = found
					break
				}
			}
		}
	}
	p.zones[strings.Clone(id)] = z
	return z
}

var durations = regexp.MustCompile(`^\+?P(?:(\d{1,4})W)?(?:(\d{1,4})D)?(?:T(?:(\d{1,5})H)?(?:(\d{1,6})M)?(?:(\d{1,7})S)?)?$`)

func duration(s string) (time.Duration, bool) {
	m := durations.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	var out time.Duration
	for i, unit := range []time.Duration{7 * 24 * time.Hour, 24 * time.Hour, time.Hour, time.Minute, time.Second} {
		n, _ := strconv.Atoi(cmp.Or(m[i+1], "0"))
		out += time.Duration(n) * unit
	}
	return out, true
}

func title(s string) string {
	s = strings.ToValidUTF8(ics.FromText(s), "")
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if r := []rune(s); len(r) > mostTitle {
		s = strings.TrimSpace(string(r[:mostTitle-1])) + "…"
	}
	return strings.Clone(s)
}

// meetings works out every time that something happens in the window.
func (p *parser) meetings(ctx context.Context) ([]Meeting, error) {
	if p.excepts > mostExcept {
		return nil, tooBig
	}
	started := time.Now()
	var whole []event
	latest := map[string]int{} // where each UID is in whole
	// Changes to one time of a repeating event, by its UID and that time. If
	// there are several, the newest counts.
	changes := map[string]map[int64]event{}
	for _, e := range p.events {
		if !e.replaces.IsZero() {
			of := changes[e.uid]
			if of == nil {
				of = map[int64]event{}
				changes[e.uid] = of
			}
			if old, ok := of[e.replaces.Unix()]; !ok || e.sequence >= old.sequence {
				of[e.replaces.Unix()] = e
			}
			continue
		}
		if i, ok := latest[e.uid]; !ok {
			latest[e.uid] = len(whole)
			whole = append(whole, e)
		} else if e.sequence >= whole[i].sequence {
			whole[i] = e
		}
	}
	out := []Meeting{}
	add := func(e event, start time.Time, occurrence string) {
		if e.ignored || e.allDay || e.length < time.Minute || e.length >= longest || start.Before(p.w.From) || !start.Before(p.w.To) {
			return
		}
		start = start.In(p.w.Zone) // and let go of the calendar's own zones
		out = append(out, Meeting{
			UID: e.uid, Repeats: occurrence != "", Occurrence: occurrence,
			First: occurrence != "" && start.Equal(e.start) && e.replaces.IsZero(), Start: start, End: start.Add(e.length), Title: e.title, Private: e.private,
		})
	}
	for _, e := range whole {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if time.Since(started) > thinking || len(out) > mostTimes {
			return nil, tooBig
		}
		repeats := e.rule != "" || len(e.also) > 0
		if !repeats && !e.ignored && !e.allDay {
			add(e, e.start, "")
		}
		var times []time.Time
		if repeats && !e.ignored && !e.allDay {
			times = e.times(p.w.From, p.w.To, started.Add(thinking))
		}
		// A rule and a date can give the same time.
		slices.SortFunc(times, time.Time.Compare)
		times = slices.CompactFunc(times, time.Time.Equal)
		names, days := map[int64]string{}, map[string]bool{}
		for _, t := range times {
			day := t.In(e.start.Location()).Format(time.DateOnly)
			names[t.Unix()] = day
			if days[day] {
				names[t.Unix()] = t.In(e.start.Location()).Format("2006-01-02 15:04")
			}
			days[day] = true
		}
		for at, c := range changes[e.uid] {
			if c.replacesDay {
				e.exceptDays[c.replaces.Format(time.DateOnly)] = true
			} else {
				e.except[at] = true
				c.replaces = c.replaces.In(e.start.Location())
			}
			c.private = c.private || e.private
			add(c, c.start, cmp.Or(names[at], c.replaces.Format(time.DateOnly)))
		}
		delete(changes, e.uid)
		for _, t := range times {
			if !e.except[t.Unix()] && !e.exceptDays[t.Format(time.DateOnly)] {
				add(e, t, names[t.Unix()])
			}
		}
	}
	for _, of := range changes { // to something that the calendar leaves out
		for _, c := range of {
			add(c, c.start, c.replaces.Format(time.DateOnly))
		}
	}
	slices.SortFunc(out, func(a, b Meeting) int {
		return cmp.Or(a.Start.Compare(b.Start), a.End.Compare(b.End), cmp.Compare(a.UID, b.UID), cmp.Compare(a.Occurrence, b.Occurrence))
	})
	return slices.Clone(out[max(0, len(out)-mostMeetings):]), nil // so that the rest can go
}

var untilDay = regexp.MustCompile(`UNTIL=(\d{8})(;|$)`)

// times returns when a repeating event starts within the window, leaving out
// rules that are unreasonable. An impossible one, such as 30 February, ends by
// itself, since the library stops at the year 9999. That has to be quick, as
// nothing can stop it sooner.
func (e event) times(from, to, deadline time.Time) (out []time.Time) {
	defer func() {
		if recover() != nil {
			out = nil // a rule that the library cannot take
		}
	}()
	for _, t := range e.also {
		if !t.Before(from) && t.Before(to) {
			out = append(out, t)
		}
	}
	if e.rule == "" {
		return append(out, e.start)
	}
	if len(e.rule) > mostRule {
		return out
	}
	// The whole of the last day counts, if only the day is given.
	o, err := rrule.StrToROptionInLocation(untilDay.ReplaceAllString(e.rule, "UNTIL=${1}T235959$2"), e.start.Location())
	if err != nil || o.Freq > rrule.DAILY || o.Interval > mostInterval || len(o.Byhour)+len(o.Byminute)+len(o.Bysecond)+len(o.Byeaster) > 0 {
		return out
	}
	for _, of := range []*[]int{&o.Bymonth, &o.Bymonthday, &o.Byyearday, &o.Byweekno, &o.Bysetpos} {
		slices.Sort(*of)
		if *of = slices.Compact(*of); len(*of) > mostOfOne {
			return out
		}
	}
	if len(o.Byweekday) > mostOfOne || len(o.Bysetpos) > mostPlaces || len(o.Bysetpos) > 0 && o.Freq > rrule.MONTHLY {
		return out
	}
	o.Dtstart = e.start
	r, err := rrule.NewRRule(*o)
	if err != nil {
		return out
	}
	for next := r.Iterator(); ; {
		t, ok := next()
		if !ok || !t.Before(to) || time.Now().After(deadline) {
			return out
		}
		if !t.Before(from) {
			out = append(out, t)
		}
	}
}
