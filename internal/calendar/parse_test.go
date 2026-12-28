package calendar

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// read parses events, and writes each meeting as a line in London's time.
func read(t *testing.T, events ...string) string {
	t.Helper()
	body := "BEGIN:VCALENDAR\nVERSION:2.0\n"
	for i, e := range events {
		if !strings.Contains(e, "UID:") {
			e = fmt.Sprintf("UID:%d\n%s", i, e)
		}
		body += "BEGIN:VEVENT\n" + strings.TrimSpace(e) + "\nEND:VEVENT\n"
	}
	w := march(t)
	got, err := parse(t.Context(), strings.NewReader(body+"END:VCALENDAR\n"), w)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, m := range got {
		if m.Start.Location() != w.Zone {
			t.Error("holds on to a zone of the calendar's")
		}
		s := m.Start.In(london(t)).Format("Jan 2 15:04") + m.End.In(london(t)).Format("-15:04") + " " + m.Title
		if m.Private {
			s += " (private)"
		}
		out = append(out, strings.TrimSpace(s))
	}
	return strings.Join(out, ", ")
}

const nine = "DTSTART;TZID=Europe/London:20260318T090000\nDTEND;TZID=Europe/London:20260318T093000\n"

func TestWhichMeetings(t *testing.T) {
	for name, c := range map[string]struct {
		events []string
		want   string
	}{
		"plain":             {[]string{nine + "SUMMARY:Stand-up"}, "Mar 18 09:00-09:30 Stand-up"},
		"no title":          {[]string{nine}, "Mar 18 09:00-09:30"},
		"escaped":           {[]string{nine + `SUMMARY:Plan\, then\n build\; ship`}, "Mar 18 09:00-09:30 Plan, then build; ship"},
		"folded":            {[]string{nine + "SUMMARY:Plan\n ning"}, "Mar 18 09:00-09:30 Planning"},
		"lower case":        {[]string{"dtstart:20260318T090000z\nduration:pt45m\nsummary:Call"}, "Mar 18 09:00-09:45 Call"},
		"private":           {[]string{nine + "CLASS:PRIVATE\nSUMMARY:Doctor"}, "Mar 18 09:00-09:30 Doctor (private)"},
		"confidential":      {[]string{nine + "CLASS:CONFIDENTIAL\nSUMMARY:Pay"}, "Mar 18 09:00-09:30 Pay (private)"},
		"some other class":  {[]string{nine + "CLASS:X-PERSONAL\nSUMMARY:Gym"}, "Mar 18 09:00-09:30 Gym (private)"},
		"public":            {[]string{nine + "CLASS:PUBLIC\nSUMMARY:Call"}, "Mar 18 09:00-09:30 Call"},
		"a lone BEGIN":      {[]string{nine + "BEGIN\nSUMMARY:Call"}, "Mar 18 09:00-09:30 Call"},
		"a quoted colon":    {[]string{nine + "SUMMARY;ALTREP=\"cid:1\":Call: Ana"}, "Mar 18 09:00-09:30 Call: Ana"},
		"all day":           {[]string{"DTSTART;VALUE=DATE:20260318\nDTEND;VALUE=DATE:20260319\nSUMMARY:Holiday"}, ""},
		"twelve hours":      {[]string{"DTSTART:20260318T080000Z\nDTEND:20260318T200000Z"}, ""},
		"no length":         {[]string{"DTSTART:20260318T080000Z"}, ""},
		"backwards":         {[]string{"DTSTART:20260318T080000Z\nDTEND:20260318T070000Z"}, ""},
		"cancelled":         {[]string{nine + "STATUS:CANCELLED"}, ""},
		"free":              {[]string{nine + "TRANSP:TRANSPARENT"}, ""},
		"free in Outlook":   {[]string{nine + "X-MICROSOFT-CDO-BUSYSTATUS:FREE"}, ""},
		"declined":          {[]string{nine + "ATTENDEE;CN=\"Sam; Lee\";PARTSTAT=DECLINED:mailto:SAM@example.com"}, ""},
		"declined by other": {[]string{nine + "ATTENDEE;PARTSTAT=DECLINED:mailto:tom@example.com\nATTENDEE;PARTSTAT=ACCEPTED:mailto:sam@example.com"}, "Mar 18 09:00-09:30"},
		"a big meeting":     {[]string{nine + strings.Repeat("ATTENDEE;PARTSTAT=ACCEPTED:mailto:somebody.with.a.long.name@example.com\n", 2000) + "SUMMARY:All hands"}, "Mar 18 09:00-09:30 All hands"},
		"an alarm's own":    {[]string{nine + "SUMMARY:Call\nBEGIN:VALARM\nSUMMARY:Ring\nDURATION:PT5M\nEND:VALARM"}, "Mar 18 09:00-09:30 Call"},
		"out of the window": {[]string{"DTSTART:20260301T090000Z\nDURATION:PT1H", "DTSTART:20260406T090000Z\nDURATION:PT1H"}, ""},
		"nonsense": {[]string{"DTSTART:tomorrow\nDTEND:later", "SUMMARY:When?", nine + ":\n;;;\nX\nSUMMARY:Still here", "DTSTART:99999999T999999\nDURATION:PT1H", nine + "DURATION:P1Y"},
			"Mar 18 09:00-09:30 Still here"},
		"across midnight": {[]string{"DTSTART:20260318T233000Z\nDTEND:20260319T003000Z\nSUMMARY:Deploy"}, "Mar 18 23:30-00:30 Deploy"},

		// Time zones.
		"another zone":    {[]string{"DTSTART;TZID=America/New_York:20260318T090000\nDURATION:PT1H"}, "Mar 18 13:00-14:00"}, // four hours, that week
		"by Windows":      {[]string{"DTSTART;TZID=W. Europe Standard Time:20260318T090000\nDURATION:PT1H"}, "Mar 18 08:00-09:00"},
		"in quotes":       {[]string{"DTSTART;TZID=\"W. Europe Standard Time\":20260318T090000\nDURATION:PT1H"}, "Mar 18 08:00-09:00"},
		"inside a path":   {[]string{"DTSTART;TZID=/example.org/20260101/Europe/Berlin:20260318T090000\nDURATION:PT1H"}, "Mar 18 08:00-09:00"},
		"one of its own":  {[]string{"DTSTART;TZID=Somewhere:20260318T090000\nDURATION:PT1H"}, "Mar 18 09:00-10:00"},
		"none":            {[]string{"DTSTART:20260318T090000\nDURATION:PT1H"}, "Mar 18 09:00-10:00"},
		"in summer":       {[]string{"DTSTART:20260401T080000Z\nDURATION:PT1H"}, "Apr 1 09:00-10:00"},
		"a zone and a Z":  {[]string{"DTSTART;TZID=America/New_York:20260318T090000Z\nDURATION:PT1H"}, "Mar 18 09:00-10:00"},
		"not a zone file": {[]string{"DTSTART;TZID=../../etc/passwd:20260318T090000\nDURATION:PT1H"}, "Mar 18 09:00-10:00"},

		// Repeats.
		"weekly from long ago": {[]string{"DTSTART;TZID=Europe/London:20190107T100000\nDURATION:PT30M\nRRULE:FREQ=WEEKLY;BYDAY=MO\nSUMMARY:Plan"},
			"Mar 2 10:00-10:30 Plan, Mar 9 10:00-10:30 Plan, Mar 16 10:00-10:30 Plan, Mar 23 10:00-10:30 Plan, Mar 30 10:00-10:30 Plan"}, // the clocks change on the 29th
		"every other week, until a day": {[]string{"DTSTART;TZID=Europe/London:20260304T100000\nDURATION:PT1H\nRRULE:FREQ=WEEKLY;INTERVAL=2;UNTIL=20260401"},
			"Mar 4 10:00-11:00, Mar 18 10:00-11:00, Apr 1 10:00-11:00"},
		"until a time": {[]string{"DTSTART;TZID=Europe/London:20260304T100000\nDURATION:PT1H\nRRULE:FREQ=WEEKLY;UNTIL=20260311T095959Z"}, "Mar 4 10:00-11:00"},
		"a few times":  {[]string{"DTSTART:20260330T080000Z\nDURATION:PT1H\nRRULE:FREQ=DAILY;COUNT=2"}, "Mar 30 09:00-10:00, Mar 31 09:00-10:00"},
		"last Friday":  {[]string{"DTSTART;TZID=Europe/London:20260130T150000\nDURATION:PT1H\nRRULE:FREQ=MONTHLY;BYDAY=-1FR"}, "Mar 27 15:00-16:00"},
		"left out": {[]string{"DTSTART;TZID=Europe/London:20260302T100000\nDURATION:PT1H\nRRULE:FREQ=WEEKLY\nEXDATE;TZID=Europe/London:20260309T100000,20260316T100000\nEXDATE:20260330T090000Z\nEXDATE;VALUE=DATE:20260323"},
			"Mar 2 10:00-11:00"},
		"extra dates": {[]string{"DTSTART:20260302T100000Z\nDURATION:PT1H\nRDATE:20260304T100000Z,20260305T100000Z/PT1H,20260302T100000Z"},
			"Mar 2 10:00-11:00, Mar 4 10:00-11:00, Mar 5 10:00-11:00"},
		"one moved, one cancelled, one declined": {[]string{
			"UID:x\nDTSTART;TZID=Europe/London:20260302T100000\nDURATION:PT1H\nRRULE:FREQ=WEEKLY\nSUMMARY:Plan",
			"UID:x\nRECURRENCE-ID;TZID=Europe/London:20260309T100000\nDTSTART;TZID=Europe/London:20260310T140000\nDURATION:PT2H\nSUMMARY:Long plan",
			"UID:x\nRECURRENCE-ID:20260316T100000Z\nDTSTART:20260316T100000Z\nDURATION:PT1H\nSTATUS:CANCELLED",
			"UID:x\nRECURRENCE-ID:20260323T100000Z\nDTSTART:20260323T100000Z\nDURATION:PT1H\nATTENDEE;PARTSTAT=DECLINED:mailto:sam@example.com",
		}, "Mar 2 10:00-11:00 Plan, Mar 10 14:00-16:00 Long plan, Mar 30 10:00-11:00 Plan"},
		"moved out of the window, and in": {[]string{
			"UID:x\nDTSTART:20260330T090000Z\nDURATION:PT1H\nRRULE:FREQ=WEEKLY;COUNT=2",
			"UID:x\nRECURRENCE-ID:20260330T090000Z\nDTSTART:20260701T090000Z\nDURATION:PT1H",
			"UID:x\nRECURRENCE-ID:20260406T090000Z\nDTSTART:20260403T090000Z\nDURATION:PT1H",
		}, "Apr 3 10:00-11:00"},
		"changed twice": {[]string{
			"UID:x\nSEQUENCE:1\n" + nine + "SUMMARY:Old", "UID:x\nSEQUENCE:3\n" + nine + "SUMMARY:New", "UID:x\nSEQUENCE:2\n" + nine + "SUMMARY:Older",
		}, "Mar 18 09:00-09:30 New"},
		"one of a private series changed": {[]string{
			"UID:x\nCLASS:PRIVATE\n" + nine + "RRULE:FREQ=WEEKLY;COUNT=1\nSUMMARY:Doctor",
			"UID:x\nRECURRENCE-ID;TZID=Europe/London:20260318T090000\nDTSTART:20260318T110000Z\nDURATION:PT1H\nSUMMARY:Doctor",
		}, "Mar 18 11:00-12:00 Doctor (private)"},
		"a change without its series": {[]string{"UID:x\nRECURRENCE-ID:20260318T090000Z\nDTSTART:20260318T110000Z\nDURATION:PT1H"}, "Mar 18 11:00-12:00"},
		"a series that is cancelled":  {[]string{nine + "RRULE:FREQ=DAILY\nSTATUS:CANCELLED"}, ""},

		// Rules that are unreasonable.
		"every second": {[]string{nine + "RRULE:FREQ=SECONDLY"}, ""},
		"every hour":   {[]string{nine + "RRULE:FREQ=DAILY;BYHOUR=0,1,2,3,4,5,6,7,8,9,10,11,12"}, ""},
		"never":        {[]string{nine + "RRULE:FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=30"}, ""},
		"no such rule": {[]string{nine + "RRULE:FREQ=SOMETIMES", nine + "RRULE:FREQ=DAILY;INTERVAL=0;BYDAY=9XX", nine + "RRULE:" + strings.Repeat("A", 600)}, ""},
	} {
		if got := read(t, c.events...); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c.want)
		}
	}
}

// What a meeting is known by has to stay the same when it is moved.
func TestKnownBy(t *testing.T) {
	first := func(events string) Meeting {
		got, err := parse(t.Context(), strings.NewReader("BEGIN:VCALENDAR\n"+events), march(t))
		if err != nil || len(got) == 0 {
			t.Fatal(got, err)
		}
		return got[0]
	}
	weekly := "BEGIN:VEVENT\nUID:x\nDTSTART:20260304T100000Z\nDURATION:PT1H\nRRULE:FREQ=WEEKLY;COUNT=1\nEND:VEVENT\n"
	moved := "BEGIN:VEVENT\nUID:x\nRECURRENCE-ID:20260304T100000Z\nDTSTART:20260305T120000Z\nDURATION:PT1H\nEND:VEVENT\n"
	later := strings.ReplaceAll(weekly, "T100000Z", "T113000Z") // the whole series
	for _, after := range []string{weekly + moved, later} {
		if a, b := first(weekly), first(after); a.Occurrence != b.Occurrence || a.UID != b.UID || a.Start.Equal(b.Start) {
			t.Errorf("%v became %v", a, b)
		}
	}
	// It is one day in Auckland and another in UTC, whichever the change is given in.
	auckland := "BEGIN:VEVENT\nUID:x\nDTSTART;TZID=Pacific/Auckland:20260304T090000\nDURATION:PT1H\nRRULE:FREQ=WEEKLY;COUNT=1\nEND:VEVENT\n"
	moved = "BEGIN:VEVENT\nUID:x\nRECURRENCE-ID:20260303T200000Z\nDTSTART:20260305T200000Z\nDURATION:PT1H\nEND:VEVENT\n"
	if a, b := first(auckland), first(auckland+moved); a.Occurrence != "2026-03-04" || b.Occurrence != a.Occurrence {
		t.Errorf("%v became %v", a, b)
	}
	// Two on one day are two meetings.
	got, err := parse(t.Context(), strings.NewReader("BEGIN:VCALENDAR\n"+strings.Replace(weekly, "RRULE", "RDATE:20260304T150000Z\nRRULE", 1)), march(t))
	if err != nil || len(got) != 2 || got[0].Occurrence == got[1].Occurrence {
		t.Errorf("%v, %v", got, err)
	}
}

// slower is how many times longer everything may take: more with the race detector.
var slower time.Duration = 1

// Each of these is small, and once took many seconds.
func TestSlowCalendars(t *testing.T) {
	var changes strings.Builder
	for i := range 20_000 {
		fmt.Fprintf(&changes, "BEGIN:VEVENT\nUID:x\nRECURRENCE-ID:%s\nDTSTART:20260318T090000Z\nDURATION:PT1H\nEND:VEVENT\n", time.Unix(int64(i)*86400, 0).UTC().Format("20060102T150405Z"))
	}
	for name, body := range map[string]string{
		"changes":    changes.String(),
		"zone":       "BEGIN:VEVENT\nDTSTART;TZID=" + strings.Repeat("a/", 31_000) + ":20260318T090000\nEND:VEVENT\n",
		"many lines": strings.Repeat("BEGIN:VEVENT\n"+nine+strings.Repeat("SUMMARY;"+strings.Repeat("A=b;", 200)+"A=b:x\n", 75)+"END:VEVENT\n", 40),
		"too many":   strings.Repeat("BEGIN:VEVENT\n"+nine+strings.Repeat("UID:\n", 9000)+"END:VEVENT\n", 40),
		"parameters": "BEGIN:VEVENT\nDTSTART;" + strings.Repeat("A=b;", 15_000) + "A=b:20260318T090000\nSUMMARY;A=\"x\"y\":\"" + strings.Repeat("A=b;", 200) + ":x\nEND:VEVENT\n",
	} {
		started := time.Now()
		if _, err := parse(t.Context(), strings.NewReader("BEGIN:VCALENDAR\n"+body), march(t)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if took := time.Since(started); took > slower*3*time.Second {
			t.Errorf("%s took %v", name, took)
		}
	}
	// Rules that match nothing until the year 9999 cannot be stopped, so they
	// have to be quick or refused.
	many := strings.TrimSuffix(strings.Repeat("2,", 100), ",")
	places := []string{}
	for i := range 100 {
		places = append(places, fmt.Sprint(i+100))
	}
	for _, rule := range []string{
		"FREQ=DAILY;BYSETPOS=" + many, "FREQ=DAILY;BYSETPOS=" + strings.Join(places, ","), "FREQ=WEEKLY;BYSETPOS=8",
		"FREQ=MONTHLY;BYDAY=MO;BYSETPOS=6,7,8,9,10,11,12", "FREQ=MONTHLY;BYDAY=MO;BYSETPOS=" + strings.Join(places, ","),
		"FREQ=YEARLY;BYSETPOS=360,361,362,363,364,365,366;BYDAY=MO", "FREQ=DAILY;BYMONTH=2;BYMONTHDAY=30", "FREQ=DAILY;BYYEARDAY=" + many + ";BYMONTH=2;BYMONTHDAY=30",
	} {
		started := time.Now()
		if _, err := parse(t.Context(), strings.NewReader("BEGIN:VCALENDAR\nBEGIN:VEVENT\nDTSTART:19010101T090000Z\nDURATION:PT1H\nRRULE:"+rule+"\nEND:VEVENT\n"), march(t)); err != nil {
			t.Errorf("%s: %v", rule, err)
		}
		took := time.Since(started)
		t.Logf("%v: %.60s", took, rule)
		if took > slower*5*time.Second {
			t.Errorf("%s took %v", rule, took)
		}
	}
	dates := "BEGIN:VEVENT\n" + nine + strings.Repeat("EXDATE:20260318T090000Z\n", 900) + "END:VEVENT\n"
	if _, err := parse(t.Context(), strings.NewReader("BEGIN:VCALENDAR\n"+strings.Repeat(dates, 60)), march(t)); err != tooBig {
		t.Errorf("too many dates: %v", err)
	}
}

func TestHostileCalendars(t *testing.T) {
	started := time.Now()
	event := func(uid int, rest string) string {
		return fmt.Sprintf("BEGIN:VEVENT\nUID:%d\nDTSTART:19700101T090000Z\nDURATION:PT1H\n%s\nEND:VEVENT\n", uid, rest)
	}
	var never, many strings.Builder
	never.WriteString("BEGIN:VCALENDAR\n")
	many.WriteString("BEGIN:VCALENDAR\n")
	for i := range 5000 {
		never.WriteString(event(i, "RRULE:FREQ=DAILY;BYMONTH=2;BYMONTHDAY=30"))
	}
	if _, err := parse(t.Context(), strings.NewReader(never.String()), march(t)); err != tooBig {
		t.Errorf("rules that never happen: %v", err)
	}
	for i := range 40 {
		many.WriteString(event(i, "RRULE:FREQ=DAILY;COUNT=100000"))
	}
	got, err := parse(t.Context(), strings.NewReader(many.String()), march(t))
	if err != nil || len(got) != mostMeetings {
		t.Errorf("too many meetings: %d, %v", len(got), err)
	}
	long := "BEGIN:VCALENDAR\n" + event(1, "SUMMARY:"+strings.Repeat("a", 5<<20)) + "BEGIN:VEVENT\nUID:2\n" + nine + "SUMMARY:After\nEND:VEVENT\nBEGIN:VEVENT\nUID:3\n" + nine
	if got, err := parse(t.Context(), strings.NewReader(long), march(t)); err != nil || len(got) != 1 || got[0].Title != "After" {
		t.Errorf("a line that never ends: %d, %v", len(got), err)
	}
	if took := time.Since(started); took > slower*10*time.Second {
		t.Errorf("took %v", took)
	}
}

func FuzzParse(f *testing.F) {
	f.Add(small)
	f.Add("BEGIN:VCALENDAR\nBEGIN:VEVENT\nDTSTART;TZID=\"x\":20260318T090000\nRRULE:FREQ=WEEKLY;BYDAY=MO,1TU;BYSETPOS=-1\nEXDATE:20260318\nEND:VEVENT")
	f.Add("BEGIN:VCALENDAR\nBEGIN:VEVENT\nBEGIN\nSUMMARY;A=\"b:c\";D:e\nCLASS:X\nRECURRENCE-ID:20260318T090000Z\nDTSTART:20260318T090000Z\nDURATION:PT1H\nEND:VEVENT")
	f.Fuzz(func(t *testing.T, body string) {
		got, _ := parse(t.Context(), strings.NewReader(body), march(t))
		for _, m := range got {
			if m.End.Sub(m.Start) < time.Minute || m.Start.Before(march(t).From) {
				t.Errorf("%+v", m)
			}
		}
	})
}
