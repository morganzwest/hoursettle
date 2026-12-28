package httpapi

import (
	"net/http"

	"github.com/morganzwest/hoursettle/internal/app"
	"github.com/morganzwest/hoursettle/internal/billing"
)

// Everyone's own weeks, timer and calendar.

// queryDate reads a date after the ? in the address. On failure it replies and
// returns false.
func queryDate(w http.ResponseWriter, r *http.Request, name string) (billing.Date, bool) {
	var d billing.Date
	if err := d.UnmarshalText([]byte(r.URL.Query().Get(name))); err != nil {
		writeError(w, http.StatusBadRequest, "Give "+name+" as a date like 2026-03-31.")
		return d, false
	}
	return d, true
}

func (s *server) week(w http.ResponseWriter, r *http.Request) {
	if day, ok := queryDate(w, r, "day"); ok {
		out, err := s.app.Week(r.Context(), currentUser(r), day)
		s.reply(w, r, out, err)
	}
}

func (s *server) submitWeek(w http.ResponseWriter, r *http.Request) {
	var in app.WeekInput
	if read(w, r, &in) {
		s.reply(w, r, nil, s.app.SubmitWeek(r.Context(), currentUser(r), in))
	}
}

func (s *server) todo(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.Todo(r.Context(), currentUser(r))
	s.reply(w, r, out, err)
}

func (s *server) timer(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.Timer(r.Context(), currentUser(r))
	s.reply(w, r, map[string]*app.Timer{"timer": out}, err)
}

func (s *server) startTimer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On billing.Date `json:"on"`
		app.TimerInput
	}
	if read(w, r, &in) {
		s.reply(w, r, nil, s.app.StartTimer(r.Context(), currentUser(r), in.On, in.TimerInput))
	}
}

func (s *server) changeTimer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID int64 `json:"id"`
		app.TimerInput
	}
	if read(w, r, &in) {
		s.reply(w, r, nil, s.app.ChangeTimer(r.Context(), currentUser(r), in.ID, in.TimerInput))
	}
}

func (s *server) stopTimer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID      int64            `json:"id"`
		Minutes *billing.Minutes `json:"minutes"`
		app.TimerInput
	}
	if read(w, r, &in) {
		id, err := s.app.StopTimer(r.Context(), currentUser(r), in.ID, in.TimerInput, in.Minutes)
		s.reply(w, r, created{id}, err)
	}
}

func (s *server) discardTimer(w http.ResponseWriter, r *http.Request) {
	if id, ok := queryNumber(w, r, "id"); !ok {
		return
	} else if id == nil {
		writeError(w, http.StatusBadRequest, "Say which timer.")
	} else {
		s.reply(w, r, nil, s.app.DiscardTimer(r.Context(), currentUser(r), *id))
	}
}

func (s *server) calendar(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.Calendar(r.Context(), currentUser(r))
	s.reply(w, r, out, err)
}

func (s *server) saveCalendar(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Address string `json:"address"`
		Zone    string `json:"zone"`
	}
	if read(w, r, &in) {
		s.reply(w, r, nil, s.app.SaveCalendar(r.Context(), currentUser(r), in.Address, in.Zone))
	}
}

func (s *server) removeCalendar(w http.ResponseWriter, r *http.Request) {
	s.reply(w, r, nil, s.app.RemoveCalendar(r.Context(), currentUser(r)))
}

func (s *server) meetings(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.Meetings(r.Context(), currentUser(r), r.URL.Query().Get("zone"))
	s.reply(w, r, out, err)
}

func (s *server) ignoreMeeting(w http.ResponseWriter, r *http.Request) {
	var in app.MeetingChoice
	if read(w, r, &in) {
		s.reply(w, r, nil, s.app.IgnoreMeeting(r.Context(), currentUser(r), in))
	}
}

func (s *server) restoreMeeting(w http.ResponseWriter, r *http.Request) {
	var in app.MeetingChoice
	if read(w, r, &in) {
		s.reply(w, r, nil, s.app.RestoreMeeting(r.Context(), currentUser(r), in))
	}
}

// For those who approve other people's weeks.

func (s *server) approvals(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.Approvals(r.Context(), currentUser(r))
	s.reply(w, r, out, err)
}

func (s *server) approvalDetail(w http.ResponseWriter, r *http.Request) {
	first, ok := queryDate(w, r, "first")
	if !ok {
		return
	}
	if user, ok := queryNumber(w, r, "user"); !ok {
		return
	} else if user == nil {
		writeError(w, http.StatusBadRequest, "Say whose week.")
	} else {
		out, err := s.app.ApprovalDetail(r.Context(), currentUser(r), *user, first)
		s.reply(w, r, out, err)
	}
}

func (s *server) approveWeek(w http.ResponseWriter, r *http.Request) {
	var in app.Decision
	if read(w, r, &in) {
		s.reply(w, r, nil, s.app.ApproveWeek(r.Context(), currentUser(r), in))
	}
}

func (s *server) returnWeek(w http.ResponseWriter, r *http.Request) {
	var in app.Decision
	if read(w, r, &in) {
		s.reply(w, r, nil, s.app.ReturnWeek(r.Context(), currentUser(r), in))
	}
}

// For admins.

func (s *server) timePanel(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.TimePanel(r.Context())
	s.reply(w, r, out, err)
}

func (s *server) updateTimeSettings(w http.ResponseWriter, r *http.Request) {
	var in app.TimeSettings
	if read(w, r, &in) {
		s.reply(w, r, nil, s.app.UpdateTimeSettings(r.Context(), in))
	}
}
