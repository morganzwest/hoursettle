package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/calendar"
	"github.com/morganzwest/hoursettle/internal/store"
)

const (
	meetingWeeks  = 4                // before this one
	meetingsKept  = 10 * time.Minute // in memory
	problemsKept  = time.Minute
	readsAtOnce   = 4
	waitsForTurn  = 5 * time.Second
	mostIgnored   = 5000
	learnFromLast = 180 // days of descriptions, to guess a project from
)

// calendarReader reads calendars, a few at a time, and remembers what was in
// them for a few minutes. That is never written down.
type calendarReader struct {
	from  *calendar.Reader
	slots chan struct{}

	mu   sync.Mutex
	kept map[int64]*keptCalendar // by user
	busy map[int64]chan struct{} // closed when that user's has been read
}

type keptCalendar struct {
	id       int64 // of the calendars row, which is new for each address
	zone     string
	day      billing.Date
	at       time.Time
	meetings []calendar.Meeting
	err      error
	drop     *time.Timer // which forgets it
}

func newCalendarReader(transport http.RoundTripper) *calendarReader {
	return &calendarReader{
		from: calendar.NewReader(transport), slots: make(chan struct{}, readsAtOnce),
		kept: map[int64]*keptCalendar{}, busy: map[int64]chan struct{}{},
	}
}

func (r *calendarReader) forget(user int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.remove(user)
}

// remove forgets what is kept for a user. Its timer holds on to the meetings
// until it stops.
func (r *calendarReader) remove(user int64) {
	if k := r.kept[user]; k != nil {
		k.drop.Stop()
		delete(r.kept, user)
	}
}

func (r *calendarReader) forgetAll() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for user := range r.kept {
		r.remove(user)
	}
}

func (r *calendarReader) keep(user int64, k *keptCalendar) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.remove(user)
	r.kept[user] = k
	k.drop = time.AfterFunc(meetingsKept, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.kept[user] == k {
			delete(r.kept, user)
		}
	})
}

// recent returns what is remembered. If there is nothing, it is the caller's
// turn to read the calendar, and they must call done.
func (r *calendarReader) recent(ctx context.Context, user int64, fits func(*keptCalendar) bool) (k *keptCalendar, done func(), err error) {
	for {
		r.mu.Lock()
		if k := r.kept[user]; k != nil && fits(k) {
			r.mu.Unlock()
			return k, nil, nil
		}
		wait, busy := r.busy[user]
		if !busy {
			mine := make(chan struct{})
			r.busy[user] = mine
			r.mu.Unlock()
			return nil, func() {
				r.mu.Lock()
				defer r.mu.Unlock()
				delete(r.busy, user)
				close(mine)
			}, nil
		}
		r.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	}
}

func (r *calendarReader) read(ctx context.Context, address string, w calendar.Window) ([]calendar.Meeting, error) {
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	case <-time.After(waitsForTurn):
		return nil, calendar.Problem("Hoursettle is busy with other calendars. Try again in a minute.")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return r.from.Read(ctx, address, w)
}

// CalendarInfo is what the owner of a calendar is told about it.
type CalendarInfo struct {
	Connected bool       `json:"connected"`
	Site      string     `json:"site,omitempty"`
	ReadAt    *time.Time `json:"readAt,omitempty"` // when it last worked
}

// Calendar describes the user's calendar, without its address.
func (a *App) Calendar(ctx context.Context, u User) (CalendarInfo, error) {
	c, err := a.q.GetCalendar(ctx, u.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return CalendarInfo{}, nil
	}
	return CalendarInfo{err == nil, c.Site, c.ReadAt}, err
}

var errCalendarsOff = &Error{Conflict, "Calendars are turned off."}

func calendarPurpose(user int64) string { return "calendar address of user " + formatID(user) }

func timeZone(name string) (*time.Location, error) {
	if len(name) < 100 && name != "Local" {
		if z, err := time.LoadLocation(name); err == nil {
			return z, nil
		}
	}
	return nil, invalid("This device has a time zone that Hoursettle does not know.")
}

// window is this week and the four before, for a person in a time zone. All of
// this week, or a series would seem to be missing the days still to come.
func (a *App) window(u User, zone *time.Location) calendar.Window {
	monday := billing.Monday(billing.DateOf(a.now().In(zone)))
	at := func(d billing.Date) time.Time { return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, zone) }
	return calendar.Window{
		From: at(monday.AddDays(-7 * meetingWeeks)), To: at(monday.AddDays(7)), Zone: zone, Me: []string{u.Email},
	}
}

// SaveCalendar reads a calendar, to be sure that it works, and keeps its
// address.
func (a *App) SaveCalendar(ctx context.Context, u User, address, zone string) error {
	s, err := a.q.GetTimeSettings(ctx)
	if err != nil {
		return err
	}
	if !s.Calendars {
		return errCalendarsOff
	}
	if a.vault == nil {
		return errNoKey
	}
	where, err := timeZone(zone)
	if err != nil {
		return err
	}
	address, site, err := calendar.CheckAddress(address)
	if err == nil {
		// One at a time for each person, so that nobody can take every slot.
		_, done, wait := a.calendars.recent(ctx, u.ID, func(*keptCalendar) bool { return false })
		if wait != nil {
			return wait
		}
		defer done()
		_, err = a.calendars.read(ctx, address, a.window(u, where))
	}
	if p, ok := errors.AsType[calendar.Problem](err); ok {
		return invalid("%s", p)
	} else if err != nil {
		return err
	}
	return a.tx(ctx, func(q *store.Queries) error {
		person, err := q.LockPerson(ctx, u.ID)
		if err != nil {
			return err
		}
		if !person.Active {
			return errAccountOff // since they asked
		}
		if s, err := q.ShareTimeSettings(ctx); err != nil {
			return err
		} else if !s.Calendars {
			return errCalendarsOff // since they asked
		}
		if _, err := q.DeleteCalendar(ctx, u.ID); err != nil {
			return err
		}
		a.calendars.forget(u.ID)
		return q.AddCalendar(ctx, store.AddCalendarParams{
			UserID: u.ID, Address: a.vault.seal(address, calendarPurpose(u.ID)), Site: site, ReadAt: new(a.now()),
		})
	})
}

// RemoveCalendar deletes the user's calendar address.
func (a *App) RemoveCalendar(ctx context.Context, u User) error {
	return a.tx(ctx, func(q *store.Queries) error { return a.dropCalendar(ctx, q, u.ID) })
}

func (a *App) dropCalendar(ctx context.Context, q *store.Queries, user int64) error {
	if _, err := q.DeleteCalendar(ctx, user); err != nil {
		return err
	}
	a.calendars.forget(user)
	return q.ForgetIgnored(ctx, &user)
}

// MeetingKey is the fingerprint of a meeting, and of the series it is in. It
// is all that is kept of one.
type MeetingKey struct{ series, one [32]byte }

func meetingKey(user int64, m calendar.Meeting) MeetingKey {
	if m.Repeats {
		return keyOf(user, m.UID, m.Occurrence)
	}
	return keyOf(user, m.UID, once)
}

// once stands for the time of a meeting that does not repeat, so that moving
// it does not make it a new one.
const once = "once"

func keyOf(user int64, uid, when string) MeetingKey {
	owner := formatID(user) + "\x00" + uid
	return MeetingKey{sha256.Sum256([]byte("series\x00" + owner)), sha256.Sum256([]byte("one\x00" + when + "\x00" + owner))}
}

// MarshalText writes the key for a browser to send back.
func (k MeetingKey) MarshalText() ([]byte, error) {
	return base64.RawURLEncoding.AppendEncode(nil, append(k.series[:], k.one[:]...)), nil
}

// UnmarshalText reads a key.
func (k *MeetingKey) UnmarshalText(text []byte) error {
	raw, err := base64.RawURLEncoding.DecodeString(string(text))
	if err != nil || len(raw) != 64 {
		return errors.New("that is not a meeting")
	}
	copy(k.series[:], raw)
	copy(k.one[:], raw[32:])
	return nil
}

// Meetings is what the user's calendar suggests.
type Meetings struct {
	Connected bool      `json:"connected"`
	Meetings  []Meeting `json:"meetings"`
	Problem   string    `json:"problem,omitempty"` // it could not be read
}

// Meeting is one that is not in the user's time yet.
type Meeting struct {
	Key     MeetingKey      `json:"key"`
	Day     billing.Date    `json:"day"`
	Start   string          `json:"start"` // 09:30, where the user is
	End     string          `json:"end"`
	Minutes billing.Minutes `json:"minutes"`
	Title   string          `json:"title"`
	Private bool            `json:"private"`
	Repeats bool            `json:"repeats"`
	Ignored string          `json:"ignored,omitempty"` // "one" or "series"
	// was is the key that it has if its series was a single meeting once, and
	// first is whether it would be that one.
	was   MeetingKey
	first bool
	// words is its title in lower case, even if it is private.
	words string

	// What it would be logged as. The description is empty for a private one.
	ProjectID   *int64 `json:"projectId"`
	Description string `json:"description"`
	Billable    bool   `json:"billable"`
}

// Meetings lists meetings from this week and the four before that are over or
// have begun, and are not in the user's time. Weeks already approved are left
// out.
func (a *App) Meetings(ctx context.Context, u User, zoneName string) (Meetings, error) {
	out := Meetings{Meetings: []Meeting{}}
	zone, err := timeZone(zoneName)
	if err != nil {
		return out, err
	}
	s, err := a.q.GetTimeSettings(ctx)
	if err != nil || !s.Calendars {
		return out, err
	}
	row, err := a.q.GetCalendar(ctx, u.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	} else if err != nil {
		return out, err
	}
	out.Connected = true
	w := a.window(u, zone)
	all, err := a.readCalendar(ctx, u, row, w)
	if p, ok := errors.AsType[calendar.Problem](err); ok {
		out.Problem = string(p)
		return out, nil
	} else if err != nil {
		return out, err
	}

	approved := map[billing.Date]bool{}
	if s.Approval != approvalOff {
		since := billing.StretchOf(billing.DateOf(w.From)).First
		sheets, err := a.q.ListTimesheets(ctx, store.ListTimesheetsParams{FirstDay: since.Time(), UserID: &u.ID})
		if err != nil {
			return out, err
		}
		for _, t := range sheets {
			approved[billing.DateOf(t.FirstDay)] = t.Status == weekApproved
		}
	}
	series, titles := [][]byte{}, []string{}
	now := inCalendar{map[MeetingKey]bool{}, map[MeetingKey]bool{}, map[seriesDay]bool{}, map[seriesWeek]int{}}
	for _, m := range all {
		key, was := meetingKey(u.ID, m), MeetingKey{}
		now.keys[key] = true
		start, end := m.Start.In(zone), m.End.In(zone)
		day := billing.DateOf(start)
		if m.Repeats {
			was = keyOf(u.ID, m.UID, once)
			now.firsts[was] = now.firsts[was] || m.First
		}
		now.days[seriesDay{key.series, day}] = true
		now.weeks[seriesWeek{key.series, billing.Monday(day)}]++
		if start.After(a.now()) || approved[billing.StretchOf(day).First] {
			continue
		}
		v := Meeting{
			Key: key, was: was, first: m.First, Day: day, Start: start.Format("15:04"), End: end.Format("15:04"),
			Minutes: billing.Minutes(m.End.Sub(m.Start) / time.Minute), Title: m.Title, Private: m.Private, Repeats: m.Repeats,
			words: strings.ToLower(m.Title),
		}
		if !m.Private {
			v.Description = m.Title
		}
		titles = append(titles, v.words)
		out.Meetings = append(out.Meetings, v)
		series = append(series, v.Key.series[:])
	}
	return out, a.recogniseMeetings(ctx, u, &out, billing.DateOf(w.From), now, series, titles)
}

type seriesDay struct {
	series [32]byte
	day    billing.Date
}

// seriesWeek is one week of a series.
type seriesWeek struct {
	series [32]byte
	monday billing.Date
}

// inCalendar is everything in a calendar, whether or not it is suggested.
type inCalendar struct {
	keys map[MeetingKey]bool
	// firsts has the key that each series had if it did not always repeat, and
	// whether its first meeting is here.
	firsts map[MeetingKey]bool
	days   map[seriesDay]bool
	weeks  map[seriesWeek]int // how many
}

// recogniseMeetings leaves out the meetings already logged, marks those
// ignored, and fills in the project that the others were logged on before.
func (a *App) recogniseMeetings(ctx context.Context, u User, out *Meetings, since billing.Date, now inCalendar, series [][]byte, titles []string) error {
	known, err := a.q.ListMeetings(ctx, store.ListMeetingsParams{UserID: u.ID, Series: series})
	if err != nil {
		return err
	}
	logged, ignored := map[MeetingKey]bool{}, map[MeetingKey]bool{}
	before := map[MeetingKey]billing.Date{} // logged before it began to repeat
	gone := map[seriesWeek]int{}            // logged, and no longer in the calendar
	for _, k := range known {
		key := MeetingKey{[32]byte(k.Series), [32]byte(k.Meeting)}
		logged[key], ignored[key] = k.EntryID != nil, k.EntryID == nil
		if k.EntryID == nil || now.keys[key] {
			continue
		}
		day := billing.DateOf(k.WorkedOn)
		if first, ok := now.firsts[key]; ok && (first || now.days[seriesDay{key.series, day}]) {
			before[key] = day
		} else {
			gone[seriesWeek{key.series, billing.Monday(day)}]++
		}
	}
	// The one on the day that it was logged for, or else the first.
	isLogged := func(m Meeting) bool {
		day, was := before[m.was]
		return logged[m.Key] || was && (day == m.Day || m.first && !now.days[seriesDay{m.Key.series, day}])
	}
	// Time that they logged themselves, in the same words.
	type worded struct {
		day   billing.Date
		words string
	}
	byHand := map[worded]int{}
	hand, err := a.q.ListLoggedByHand(ctx, store.ListLoggedByHandParams{UserID: u.ID, Since: since.Time(), Descriptions: titles})
	if err != nil {
		return err
	}
	for _, t := range hand {
		byHand[worded{billing.DateOf(t.WorkedOn), t.Description}]++
	}
	any := u.Can(ScopeBilling)
	past, err := a.q.LastOfSeries(ctx, store.LastOfSeriesParams{UserID: u.ID, Series: series, AnyProject: any})
	if err != nil {
		return err
	}
	bySeries := map[[32]byte]store.LastOfSeriesRow{}
	for _, p := range past {
		bySeries[[32]byte(p.Series)] = p
	}
	same, err := a.q.LastOfDescriptions(ctx, store.LastOfDescriptionsParams{
		UserID: u.ID, Since: a.today().AddDays(-learnFromLast).Time(), Descriptions: titles, AnyProject: any,
	})
	if err != nil {
		return err
	}
	byTitle := map[string]store.LastOfDescriptionsRow{}
	for _, p := range same {
		byTitle[p.Description] = p
	}
	keep := out.Meetings[:0]
	for _, m := range out.Meetings {
		if isLogged(m) {
			continue
		}
		// A weekly series that moved to another day has what was logged of it on
		// the old one. If it happens more often, nobody can tell which is which.
		if w := (seriesWeek{m.Key.series, billing.Monday(m.Day)}); gone[w] == 1 && now.weeks[w] == 1 {
			continue
		}
		if w := (worded{m.Day, m.words}); m.words != "" && byHand[w] > 0 {
			byHand[w]--
			continue
		}
		if ignored[MeetingKey{series: m.Key.series}] {
			m.Ignored = "series"
		} else if ignored[m.Key] {
			m.Ignored = "one"
		} else if m.first && ignored[m.was] {
			m.Ignored, m.Key = "one", m.was // which is what to restore
		}
		if p, ok := bySeries[m.Key.series]; ok {
			m.ProjectID, m.Billable = &p.ProjectID, p.Billable
		} else if p, ok := byTitle[m.words]; ok && m.Description != "" {
			m.ProjectID, m.Billable = &p.ProjectID, p.Billable
		}
		keep = append(keep, m)
	}
	out.Meetings = keep
	return nil
}

func (a *App) readCalendar(ctx context.Context, u User, row store.Calendar, w calendar.Window) ([]calendar.Meeting, error) {
	day := billing.DateOf(w.From)
	same := func(k *keptCalendar) bool { return k.zone == w.Zone.String() && k.day == day }
	k, done, err := a.calendars.recent(ctx, u.ID, func(k *keptCalendar) bool {
		age := meetingsKept
		if k.err != nil || !same(k) {
			age = problemsKept
		}
		return k.id == row.ID && a.now().Sub(k.at) < age
	})
	if err != nil {
		return nil, err
	}
	if k != nil && !same(k) {
		return nil, calendar.Problem("Your calendar was read a moment ago, for another time zone or week. Try again in a minute.")
	} else if k != nil {
		return k.meetings, k.err
	}
	defer done()
	address, err := a.vault.open(row.Address, calendarPurpose(u.ID))
	if errors.Is(err, errNoKey) {
		return nil, calendar.Problem(errNoKey.Message)
	} else if err != nil {
		return nil, calendar.Problem("The saved address cannot be read, because HOURSETTLE_SECRET_KEY has changed. Paste it again on your account page.")
	}
	k = &keptCalendar{id: row.ID, zone: w.Zone.String(), day: day, at: a.now()}
	k.meetings, k.err = a.calendars.read(ctx, address, w)
	k.at = a.now() // it can take a while
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	a.calendars.keep(u.ID, k)
	if k.err != nil {
		a.log.Warn("calendar not read", "user", u.ID, "site", row.Site, "problem", k.err)
		return nil, k.err
	}
	n, err := a.q.CalendarRead(ctx, store.CalendarReadParams{ID: row.ID, ReadAt: new(a.now())})
	if err != nil || n == 0 {
		a.calendars.forget(u.ID) // it was removed meanwhile
		return nil, err
	}
	return k.meetings, nil
}

// MeetingChoice is a meeting, or every one of its series.
type MeetingChoice struct {
	Key    MeetingKey `json:"key"`
	Series bool       `json:"series"`
}

func (c MeetingChoice) one() []byte {
	if c.Series {
		return make([]byte, 32)
	}
	return c.Key.one[:]
}

// IgnoreMeeting stops suggesting a meeting.
func (a *App) IgnoreMeeting(ctx context.Context, u User, c MeetingChoice) error {
	if i, err := a.Calendar(ctx, u); err != nil {
		return err
	} else if !i.Connected {
		return conflict("You have no calendar connected.")
	}
	if n, err := a.q.CountIgnored(ctx, u.ID); err != nil {
		return err
	} else if n >= mostIgnored {
		return conflict("You have ignored too many meetings. Remove your calendar and connect it again to start afresh.")
	}
	n, err := a.q.PutMeeting(ctx, store.PutMeetingParams{UserID: u.ID, Meeting: c.one(), Series: c.Key.series[:]})
	if err == nil && n == 0 {
		err = conflict("That meeting is in your week already.")
	}
	return err
}

// RestoreMeeting suggests one again.
func (a *App) RestoreMeeting(ctx context.Context, u User, c MeetingChoice) error {
	return a.q.RestoreMeeting(ctx, store.RestoreMeetingParams{UserID: u.ID, Series: c.Key.series[:], Meeting: c.one()})
}
