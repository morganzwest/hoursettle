package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// calendarSite answers for every calendar's site, without a network.
type calendarSite struct{ w *world }

func (s calendarSite) RoundTrip(r *http.Request) (*http.Response, error) {
	out := httptest.NewRecorder()
	if s.w.site == nil {
		out.WriteHeader(http.StatusInternalServerError)
	} else {
		s.w.site(out, r)
	}
	return out.Result(), nil
}

func timeSettings(changes obj) obj {
	in := obj{
		"approval": "off", "approvalFrom": "2026-03-02", "weekMinutes": nil, "nudges": true, "skip": nil, "timers": false, "calendars": false, "people": []obj{},
	}
	for k, v := range changes {
		in[k] = v
	}
	return in
}

func (p *person) setTime(changes obj) {
	p.w.t.Helper()
	p.call("PUT", "/api/time-settings", timeSettings(changes), 204)
}

func (p *person) submit(want int, weeks ...string) {
	p.w.t.Helper()
	p.call("POST", "/api/week/submit", obj{"weeks": weeks, "note": ""}, want)
}

// statuses is how the parts of a person's own week stand.
func (p *person) statuses(day string) string {
	p.w.t.Helper()
	out := []string{}
	for _, part := range at(p.get("/api/week?day="+day), "parts").([]any) {
		s := at(part, "status").(string)
		if at(part, "changed") == true {
			s += " changed"
		}
		if at(part, "asked") == true {
			s += " asked"
		}
		out = append(out, s)
	}
	return strings.Join(out, ", ")
}

// approve approves a week as it is now.
func (p *person) approve(whose *person, first string, want int) {
	p.w.t.Helper()
	path, status := "/api/approvals/week?user="+str(whose.id)+"&first="+first, 200
	if want == 404 {
		status = 404 // they cannot look at it either
	}
	week := p.call("GET", path, nil, status)
	p.call("POST", "/api/approvals/approve", obj{"userId": whose.id, "first": first, "version": at(week, "version")}, want)
}

func (p *person) sendBack(whose *person, first, reason string, want int) {
	p.w.t.Helper()
	status := 200
	if want == 404 {
		status = 404
	}
	week := p.call("GET", "/api/approvals/week?user="+str(whose.id)+"&first="+first, nil, status)
	p.call("POST", "/api/approvals/return", obj{"userId": whose.id, "first": first, "version": at(week, "version"), "reason": reason}, want)
}

// listed names the weeks in a list of approvals.
func listed(v any) []string {
	out := []string{}
	for _, w := range v.([]any) {
		out = append(out, str(at(w, "userId"))+" "+at(w, "first").(string))
	}
	return out
}

func (p *person) is(first string) string { return str(p.id) + " " + first }

func TestSubmittingAndApproving(t *testing.T) {
	w := newWorld(t, "2026-03-18")
	priya := w.admin()
	grace, sam := w.join(priya, "grace@example.com", "manager"), w.join(priya, "sam@example.com", "member")
	_, project := harbour(priya, nil, sam)
	id := sam.add("/api/time", entry(project, "2026-03-09", 300))

	// Off, nothing is asked.
	w.expect("off", sam.statuses("2026-03-11"), "open")
	w.expect("todo", sam.get("/api/week/todo"), obj{"mine": 0, "approvals": 0})
	grace.call("POST", "/api/approvals/approve", obj{"userId": sam.id, "first": "2026-03-09", "version": ""}, 409)
	w.expect("nobody approves", at(grace.get("/api/session"), "time", "approver"), false)

	detail := "/api/approvals/week?user=" + str(sam.id) + "&first="
	grace.call("GET", detail+"2026-03-09", nil, 404)

	priya.setTime(obj{"approval": "warn", "approvalFrom": "2026-03-09"})
	grace.call("GET", detail+"2026-03-09", nil, 200)
	grace.call("GET", detail+"2026-03-02", nil, 404) // before it began
	grace.call("GET", "/api/approvals/week?user=999&first=2026-03-09", nil, 404)
	grace.call("POST", "/api/approvals/approve", obj{"userId": 999, "first": "2026-03-09", "version": ""}, 404)
	w.expect("on", at(grace.get("/api/session"), "time", "approver"), true)
	w.expect("asked", sam.statuses("2026-03-11"), "open asked")
	w.expect("before it began", sam.statuses("2026-03-04"), "open")
	w.expect("todo", sam.get("/api/week/todo"), obj{"mine": 1, "approvals": 0})
	w.expect("overdue", at(sam.get("/api/week?day=2026-03-18"), "overdue", 0, "first"), "2026-03-09")
	w.expect("missing", listed(at(grace.get("/api/approvals"), "missing")), []string{sam.is("2026-03-09")})
	w.expect("approvers", at(sam.get("/api/week?day=2026-03-18"), "parts", 0, "approvers"), []string{"Sam", "Priya"}) // everyone who joins is called Sam

	for _, weeks := range [][]string{{}, {"2026-03-10"}, {"2020-03-09"}, {"2030-03-11"}, {"2026-03-09", "2026-03-16", "2026-03-23"}} {
		sam.submit(422, weeks...)
	}
	sam.submit(204, "2026-03-09")
	w.expect("submitted", sam.statuses("2026-03-09"), "submitted")
	w.expect("todo", grace.get("/api/week/todo"), obj{"mine": 0, "approvals": 1})
	noMoney(t, "/api/week", sam.get("/api/week?day=2026-03-09"))

	// Nobody approves their own, and members nobody's.
	sam.call("POST", "/api/approvals/approve", obj{"userId": sam.id, "first": "2026-03-09", "version": ""}, 403)
	sam.call("GET", "/api/approvals", nil, 403)

	// It has to be what they looked at.
	stale := at(grace.get("/api/approvals"), "submitted", 0, "version")
	sam.call("PUT", "/api/time/"+id, entry(project, "2026-03-09", 330), 204)
	w.expect("still submitted", sam.statuses("2026-03-09"), "submitted")
	grace.call("POST", "/api/approvals/approve", obj{"userId": sam.id, "first": "2026-03-09", "version": stale}, 409)

	seen := at(grace.get("/api/approvals"), "submitted", 0, "version")
	grace.sendBack(sam, "2026-03-09", " ", 422)
	grace.sendBack(sam, "2026-03-09", "Which project was this?", 204)
	grace.sendBack(sam, "2026-03-09", "Again", 409)

	// Nor can one approver undo what another has just decided.
	submitted := at(sam.get("/api/week?day=2026-03-09"), "parts", 0, "status")
	w.expect("sent back", submitted, "returned")
	grace.call("POST", "/api/approvals/approve", obj{"userId": sam.id, "first": "2026-03-09", "version": seen}, 409)
	week := at(sam.get("/api/week?day=2026-03-09"), "parts", 0)
	w.expect("reason", at(week, "reason"), "Which project was this?")
	w.expect("by", at(week, "by"), "Sam")
	w.expect("asked again", sam.statuses("2026-03-09"), "returned asked")
	w.expect("todo", sam.get("/api/week/todo"), obj{"mine": 1, "approvals": 0})
	sam.submit(204, "2026-03-09")
	w.expect("no reason now", at(sam.get("/api/week?day=2026-03-09"), "parts", 0, "reason"), "")
	grace.approve(sam, "2026-03-09", 204)
	grace.approve(sam, "2026-03-09", 409)
	w.expect("approved", sam.statuses("2026-03-09"), "approved")
	grace.sendBack(sam, "2026-03-09", "Approved by mistake", 204)
	w.expect("taken back", sam.statuses("2026-03-09"), "returned asked")
	sam.submit(204, "2026-03-09")
	grace.approve(sam, "2026-03-09", 204)
	sam.submit(204, "2026-03-09")
	w.expect("still approved", sam.statuses("2026-03-09"), "approved")

	// Whoever could approve it can change it. Anybody else sends it back.
	grace.call("PUT", "/api/time/"+id, entry(project, "2026-03-09", 340), 204)
	w.expect("changed by a manager", sam.statuses("2026-03-09"), "approved")
	sam.call("PUT", "/api/time/"+id, entry(project, "2026-03-09", 350), 204)
	w.expect("changed by them", sam.statuses("2026-03-09"), "submitted changed")
	grace.approve(sam, "2026-03-09", 204)
	other := sam.add("/api/time", entry(project, "2026-03-10", 10))
	w.expect("added to", sam.statuses("2026-03-09"), "submitted changed")
	grace.approve(sam, "2026-03-09", 204)
	sam.call("DELETE", "/api/time/"+other, nil, 204)
	w.expect("taken from", sam.statuses("2026-03-09"), "submitted changed")
	grace.approve(sam, "2026-03-09", 204)

	// Moving time changes both weeks, whether or not approval is on.
	sam.submit(204, "2026-03-16")
	grace.approve(sam, "2026-03-16", 204)
	priya.setTime(nil)
	sam.call("PUT", "/api/time/"+id, entry(project, "2026-03-17", 350), 204)
	priya.setTime(obj{"approval": "warn", "approvalFrom": "2026-03-09"})
	w.expect("moved from", sam.statuses("2026-03-09"), "submitted changed")
	w.expect("moved to", sam.statuses("2026-03-16"), "submitted changed")

	// Once it is over, a week can be approved for somebody who is not there.
	w.travel("2026-03-25")
	grace.approve(sam, "2026-03-23", 409) // not over
	sam.add("/api/time", entry(project, "2026-03-23", 60))
	w.travel("2026-03-30")
	grace.approve(sam, "2026-03-23", 204)
	w.expect("log", strings.HasPrefix(at(priya.get("/api/activity?area=time"), "events", 0, "summary").(string), "Approved the week of 23 March 2026 for Sam"), true)
}

// Correcting time on a project they have left sends its week back as well.
func TestApprovalOfTimeCorrectedAfterLeaving(t *testing.T) {
	w := newWorld(t, "2026-03-18")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	agreement, project := harbour(priya, nil, sam)
	priya.setTime(obj{"approval": "warn", "approvalFrom": "2026-03-09"})
	free := func(minutes int) obj {
		e := entry(project, "2026-03-10", minutes)
		e["billable"] = false
		return e
	}
	billed := sam.add("/api/time", entry(project, "2026-03-09", 60))
	other := sam.add("/api/time", free(30))
	sam.submit(204, "2026-03-09")
	priya.approve(sam, "2026-03-09", 204)
	priya.call("PUT", "/api/projects/"+project, obj{"name": "Website", "agreementId": json.RawMessage(agreement), "active": true, "memberIds": []int64{}}, 204)
	w.expect("approved", sam.statuses("2026-03-09"), "approved")

	sam.call("PUT", "/api/time/"+billed, entry(project, "2026-03-09", 90), 204)
	w.expect("billable time changed", sam.statuses("2026-03-09"), "submitted changed")
	priya.approve(sam, "2026-03-09", 204)
	sam.call("PUT", "/api/time/"+other, free(45), 204)
	w.expect("other time changed", sam.statuses("2026-03-09"), "submitted changed")
}

func TestTheOnlyApprover(t *testing.T) {
	w := newWorld(t, "2026-03-18")
	priya := w.admin()
	_, project := harbour(priya, nil, priya)
	priya.setTime(obj{"approval": "block", "approvalFrom": "2026-03-09"})
	id := priya.add("/api/time", entry(project, "2026-03-16", 60))
	priya.submit(204, "2026-03-16")
	w.expect("approved at once", priya.statuses("2026-03-16"), "approved")
	priya.call("PUT", "/api/time/"+id, entry(project, "2026-03-16", 90), 204)
	w.expect("still approved", priya.statuses("2026-03-16"), "approved")

	// With somebody else to ask, it needs them.
	grace := w.join(priya, "grace@example.com", "manager")
	priya.call("PUT", "/api/time/"+id, entry(project, "2026-03-16", 95), 204)
	w.expect("needs Grace", priya.statuses("2026-03-16"), "submitted changed")
	priya.approve(priya, "2026-03-16", 404)
	w.expect("not in her list", listed(at(priya.get("/api/approvals"), "submitted")), []string{})
	w.expect("in Grace's", listed(at(grace.get("/api/approvals"), "submitted")), []string{priya.is("2026-03-16")})

	// Unless they leave before doing it.
	priya.call("PUT", "/api/people/"+str(grace.id), obj{"role": "manager", "active": false}, 204)
	w.expect("back to her", listed(at(priya.get("/api/approvals"), "submitted")), []string{priya.is("2026-03-16")})
	priya.approve(priya, "2026-03-16", 204)
}

func TestLeadsApproveTheirTeam(t *testing.T) {
	w := newWorld(t, "2026-03-18")
	priya := w.admin()
	maya, sam, tom := w.join(priya, "maya@example.com", "member"), w.join(priya, "sam@example.com", "member"), w.join(priya, "tom@example.com", "member")
	success := priya.team("Success", false, maya, sam)
	priya.team("Sales", true, tom)
	_, project := harbour(priya, nil, sam, tom)
	client := str(at(priya.get("/api/projects"), 0, "clientId"))
	internal := priya.add("/api/projects", obj{"name": "Research", "memberIds": []int64{sam.id}})
	priya.setTime(obj{"approval": "warn", "approvalFrom": "2026-03-09"})

	office := entry(internal, "2026-03-09", 60)
	office["billable"] = false
	sam.add("/api/time", office)
	tom.add("/api/time", entry(project, "2026-03-09", 60))
	sam.submit(204, "2026-03-09")
	tom.submit(204, "2026-03-09")
	w.expect("internal work on her team", listed(at(maya.get("/api/approvals"), "submitted")), []string{sam.is("2026-03-09")})
	w.expect("not another team's", listed(at(maya.get("/api/approvals"), "missing")), []string{})
	maya.call("GET", "/api/approvals/week?user="+str(tom.id)+"&first=2026-03-09", nil, 404)
	maya.sendBack(tom, "2026-03-09", "No", 404)
	w.expect("a team that is not a lead's", listed(at(sam.get("/api/approvals"), "submitted")), []string{})
	noMoney(t, "/api/approvals", maya.get("/api/approvals"))
	noMoney(t, "/api/approvals/week", maya.get("/api/approvals/week?user="+str(sam.id)+"&first=2026-03-09"))

	// Not once there is time for a client that is not her team's.
	sam.add("/api/time", entry(project, "2026-03-10", 60))
	list := maya.get("/api/approvals")
	w.expect("beyond her", at(list, "beyond"), 1)
	w.expect("beyond her", listed(at(list, "submitted")), []string{})
	maya.call("GET", "/api/approvals/week?user="+str(sam.id)+"&first=2026-03-09", nil, 404)
	w.expect("who can", at(sam.get("/api/week?day=2026-03-09"), "parts", 0, "approvers"), []string{"Priya"})
	sam.add("/api/time", entry(project, "2026-03-30", 60))
	parts := at(sam.get("/api/week?day=2026-03-30"), "parts")
	w.expect("each part has its own", []any{at(parts, 0, "approvers"), len(at(parts, 1, "approvers").([]any))}, []any{[]string{"Priya"}, 2})

	priya.call("PUT", "/api/clients/"+client+"/teams/"+success, obj{"ownerId": nil}, 204)
	w.expect("who can now", len(at(sam.get("/api/week?day=2026-03-09"), "parts", 0, "approvers").([]any)), 2)
	maya.approve(sam, "2026-03-09", 204)

	// Her own goes to a manager.
	maya.submit(204, "2026-03-09")
	maya.approve(maya, "2026-03-09", 404)
	w.expect("a manager's list", listed(at(priya.get("/api/approvals"), "submitted")), []string{maya.is("2026-03-09"), tom.is("2026-03-09")})

	// What was approved is easy to find for a while. A lead sees only theirs.
	priya.approve(tom, "2026-03-09", 204)
	priya.approve(maya, "2026-03-09", 204)
	w.expect("a manager sees all", len(at(priya.get("/api/approvals"), "approved").([]any)), 3)
	w.expect("a lead sees theirs", listed(at(maya.get("/api/approvals"), "approved")), []string{sam.is("2026-03-09")})
	w.expect("a member sees none", listed(at(sam.get("/api/approvals"), "approved")), []string{})
	noMoney(t, "/api/approvals", maya.get("/api/approvals"))
	maya.sendBack(sam, "2026-03-09", "A mistake", 204)
	w.expect("sent back", listed(at(maya.get("/api/approvals"), "approved")), []string{})
	w.travel("2026-04-10")
	priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	w.expect("not for ever", listed(at(priya.get("/api/approvals"), "approved")), []string{})
}

func TestApprovalAtMonthEnd(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	sam, tom := w.join(priya, "sam@example.com", "member"), w.join(priya, "tom@example.com", "member")
	agreement, project := harbour(priya, obj{"start": "2026-02-01", "kind": "monthly"}, sam, tom)
	sam.add("/api/time", entry(project, "2026-02-04", 60))
	priya.setTime(obj{"approval": "block", "approvalFrom": "2026-02-09"})
	sam.add("/api/time", entry(project, "2026-02-10", 60))
	sam.add("/api/time", entry(project, "2026-03-01", 60))
	sam.add("/api/time", entry(project, "2026-02-27", 60))
	w.travel("2026-03-04")
	item := func() any { return at(priya.get("/api/month-end"), "items", 0) }
	unapproved := func() []string {
		out := []string{}
		for _, u := range at(item(), "unapproved").([]any) {
			out = append(out, at(u, "first").(string))
		}
		return out
	}
	closeEnd := "/api/agreements/" + agreement + "/close"

	// Only weeks with time in the month, from the first week on.
	w.expect("unapproved", unapproved(), []string{"2026-02-09", "2026-02-23"})
	w.expect("blocked", at(item(), "blocked"), true)
	w.expect("may be missing", listed(at(item(), "unsubmitted")), []string{ // Sam's others are listed already
		sam.is("2026-02-16"), tom.is("2026-02-09"), tom.is("2026-02-16"), tom.is("2026-02-23"),
	})
	priya.call("POST", closeEnd, closing("2026-02", 180, -420), 409)
	priya.approve(sam, "2026-02-09", 204)

	// Time put in an earlier week needs approving too, unless a manager did it.
	early := sam.add("/api/time", entry(project, "2026-02-05", 30))
	w.expect("a late change", unapproved(), []string{"2026-02-02", "2026-02-23"})
	w.expect("asks for it", sam.statuses("2026-02-02"), "open asked")
	priya.approve(sam, "2026-02-02", 204)
	priya.call("PUT", "/api/time/"+early, entry(project, "2026-02-05", 40), 204)
	w.expect("a manager's change", sam.statuses("2026-02-02"), "approved")
	priya.approve(sam, "2026-02-23", 204)
	w.expect("ready", unapproved(), []string{})
	late := func() []string { return listed(at(priya.get("/api/approvals"), "approved")) }
	w.expect("can still go back", len(late()), 3)
	priya.call("POST", closeEnd, closing("2026-02", 220, -380), 200)
	w.expect("not once it is closed", late(), []string{})

	// Late time counts in March, and its week goes back for approval.
	sam.add("/api/time", entry(project, "2026-02-11", 15))
	w.expect("back again", sam.statuses("2026-02-11"), "submitted changed")
	w.travel("2026-04-02")
	w.expect("March waits for it", unapproved(), []string{"2026-02-09", "2026-03-01"})

	// With a warning, it can be closed, and the log says so.
	priya.setTime(obj{"approval": "warn", "approvalFrom": "2026-02-09"})
	w.expect("not blocked", at(item(), "blocked"), false)
	priya.call("POST", closeEnd, closing("2026-03", 75, -525), 200)
	w.expect("log", strings.HasSuffix(at(priya.get("/api/activity?area=billing"), "events", 0, "summary").(string), "while 2 weeks are not approved"), true)

	// A week whose time is all locked has nothing left to approve.
	w.expect("dropped", listed(at(priya.get("/api/approvals"), "submitted")), []string{})
	sam.submit(409, "2026-03-01")
	priya.approve(sam, "2026-02-09", 409)
	w.expect("closed months say nothing", at(priya.get("/api/month-end"), "items", 0, "unapproved"), []obj{})
}

// The first days of a week can be approved while the rest is still going on.
func TestAWeekInTwoMonths(t *testing.T) {
	w := newWorld(t, "2026-04-01")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	_, project := harbour(priya, nil, sam)
	priya.setTime(obj{"approval": "block", "approvalFrom": "2026-03-30", "weekMinutes": 2400})
	sam.add("/api/time", entry(project, "2026-03-30", 60))
	sam.add("/api/time", entry(project, "2026-04-01", 90))
	week := sam.get("/api/week?day=2026-04-05")
	w.expect("parts", sam.statuses("2026-04-01"), "open asked, open asked")
	w.expect("first", at(week, "parts", 0, "last"), "2026-03-31")
	w.expect("the whole week's time", at(week, "minutes"), 150)
	w.expect("against the whole week's hours", at(week, "expectedMinutes"), 2400)
	w.expect("nothing overdue yet", sam.get("/api/week/todo"), obj{"mine": 0, "approvals": 0})
	sam.submit(204, "2026-03-30")
	priya.approve(sam, "2026-03-30", 204)
	sam.add("/api/time", entry(project, "2026-04-02", 90))
	w.expect("parts", sam.statuses("2026-04-01"), "approved, open asked")

	// A weekend at the start of a month is only asked for if somebody worked.
	w.travel("2026-08-05")
	w.expect("weekend", sam.statuses("2026-08-01"), "open asked, open")
	w.expect("missing", strings.Contains(str(listed(at(priya.get("/api/approvals"), "missing"))), "2026-08-01"), false)
	sam.add("/api/time", entry(project, "2026-08-01", 90))
	w.expect("weekend", sam.statuses("2026-08-01"), "open asked, open asked")
}

// Only people who should have time in a week are asked for an empty one.
func TestWhoIsAskedForAWeek(t *testing.T) {
	w := newWorld(t, "2026-03-04")
	priya := w.admin()
	sam, tom := w.join(priya, "sam@example.com", "member"), w.join(priya, "tom@example.com", "member")
	project := priya.add("/api/projects", obj{"name": "Research", "memberIds": []int64{sam.id}})
	priya.setTime(obj{"approval": "warn", "approvalFrom": "2026-02-23", "timers": true})
	w.travel("2026-03-18")
	w.expect("on a project", sam.statuses("2026-03-09"), "open asked")
	w.expect("the week they joined", sam.statuses("2026-03-02"), "open asked")
	w.expect("before that", sam.statuses("2026-02-23"), "open, open")
	w.expect("on none", tom.statuses("2026-03-09"), "open")
	w.expect("needed all the same", at(tom.get("/api/week?day=2026-03-09"), "parts", 0, "needed"), true)
	w.expect("a timer", at(sam.get("/api/session"), "time", "timer"), true)
	w.expect("nothing to time", at(tom.get("/api/session"), "time", "timer"), false)

	// Nor from before they were on a project.
	priya.call("PUT", "/api/projects/"+project, obj{"name": "Research", "memberIds": []int64{sam.id, tom.id}, "active": true}, 204)
	w.expect("put on one today", tom.statuses("2026-03-09"), "open")
	w.expect("and asked from now on", tom.statuses("2026-03-18"), "open asked")
	w.expect("still on it", sam.statuses("2026-03-09"), "open asked")

	// An old week that is emptied again needs nothing.
	slip := entry(project, "2026-01-12", 60)
	slip["billable"] = false
	id := sam.add("/api/time", slip)
	w.expect("a slip", sam.statuses("2026-01-12"), "open asked")
	sam.call("DELETE", "/api/time/"+id, nil, 204)
	w.expect("undone", sam.statuses("2026-01-12"), "open")
	w.expect("not overdue", strings.Contains(str(at(sam.get("/api/week?day=2026-03-18"), "overdue")), "2026-01-12"), false)

	// Before the first week, time is logged as ever.
	priya.setTime(obj{"approval": "warn", "approvalFrom": "2026-03-23"})
	today := entry(project, "2026-03-18", 60)
	today["billable"] = false
	sam.add("/api/time", today)
	w.expect("not begun", sam.statuses("2026-03-18"), "open")
	priya.setTime(obj{"approval": "warn", "approvalFrom": "2026-02-23"})

	// Time added long after the week has to be submitted, however old it is.
	old := entry(project, "2025-02-03", 60)
	old["billable"] = false
	sam.submit(422, "2025-02-03")
	sam.add("/api/time", old)
	w.expect("an old week", sam.statuses("2025-02-03"), "open asked")
	sam.submit(204, "2025-02-03")
	priya.approve(sam, "2025-02-03", 204)
}

func TestTimeSettings(t *testing.T) {
	w := newWorld(t, "2026-03-18")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	panel := priya.get("/api/time-settings")
	w.expect("off at first", at(panel, "approval"), "off")
	w.expect("this week", at(panel, "approvalFrom"), "2026-03-16")
	w.expect("next email", at(panel, "nextNudge"), "2026-03-20")
	w.expect("which is off", at(panel, "nudges"), false)
	w.expect("nothing shown", at(sam.get("/api/session"), "time"), obj{"approval": false, "expected": false, "timer": false, "calendar": false, "approver": false})
	for name, changes := range map[string]obj{
		"some other approval": {"approval": "maybe"},
		"a Tuesday":           {"approval": "warn", "approvalFrom": "2026-03-17"},
		"no hours":            {"weekMinutes": 0},
		"too many hours":      {"weekMinutes": 10081},
		"less than none":      {"people": []obj{{"userId": sam.id, "weekMinutes": -1}}},
		"the same person":     {"people": []obj{{"userId": sam.id, "weekMinutes": 1}, {"userId": sam.id, "weekMinutes": 2}}},
	} {
		if at(priya.call("PUT", "/api/time-settings", timeSettings(changes), 422), "error") == nil {
			t.Errorf("%s: no reason given", name)
		}
	}
	priya.call("PUT", "/api/time-settings", timeSettings(obj{"people": []obj{{"userId": 999, "weekMinutes": 1}}}), 404)
	priya.setTime(obj{"weekMinutes": 2250, "timers": true, "people": []obj{{"userId": sam.id, "weekMinutes": 1200}}})
	w.expect("their own", at(sam.get("/api/week?day=2026-03-18"), "expectedMinutes"), 1200)
	w.expect("not on a project", at(priya.get("/api/week?day=2026-03-18"), "expectedMinutes"), nil)
	harbour(priya, nil, priya)
	w.expect("on a project", at(priya.get("/api/week?day=2026-03-18"), "expectedMinutes"), 2250)
	priya.setTime(obj{"weekMinutes": 2250, "people": []obj{{"userId": sam.id, "weekMinutes": 0}}})
	w.expect("none", at(sam.get("/api/week?day=2026-03-18"), "expectedMinutes"), nil)
	priya.setTime(obj{"skip": "2026-03-20"})
	w.expect("skipped", at(priya.get("/api/time-settings"), "skip"), "2026-03-20")
	w.travel("2026-03-21")
	w.expect("not the one after", at(priya.get("/api/time-settings"), "skip"), nil)
	priya.setTime(obj{"skip": "2026-03-20"}) // from a page that was open since before then
	w.expect("still not", at(priya.get("/api/time-settings"), "skip"), nil)
}

func TestMissingTimeEmails(t *testing.T) {
	w := newWorld(t, "2026-03-04")
	priya := w.admin()
	people := map[string]*person{}
	for _, name := range []string{"sam", "tom", "maya", "owen", "leo", "nadia"} {
		people[name] = w.join(priya, name+"@example.com", "member")
	}
	sam, tom, maya, owen, leo := people["sam"], people["tom"], people["maya"], people["owen"], people["leo"]
	_, project := harbour(priya, nil, sam, tom, maya, owen, leo)
	smtp := priya.mail(nil)
	priya.setTime(obj{"weekMinutes": 1200, "people": []obj{{"userId": owen.id, "weekMinutes": 0}}})
	friday := func(day string, hour int) {
		w.travel(day)
		w.now = w.now.Add(time.Duration(hour-9) * time.Hour)
	}

	nudged := func(p *person, day string) any { return at(p.get("/api/week?day="+day), "nudged") }
	w.expect("told on the week they joined", nudged(sam, "2026-03-04"), false)
	friday("2026-03-20", 15)
	w.expect("told", nudged(sam, "2026-03-20"), true)
	w.expect("not of another week", nudged(sam, "2026-03-13"), false)
	w.expect("nor without hours", nudged(owen, "2026-03-20"), false)
	priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	joined := w.join(priya, "rhea@example.com", "member") // this week, so not them
	priya.add("/api/projects", obj{"name": "Research", "memberIds": []int64{joined.id}})
	sam.add("/api/time", entry(project, "2026-03-16", 600))
	sam.add("/api/time", entry(project, "2026-03-18", 150))
	// Time from a file counts too.
	priya.saveFile("time", "Date,Person,Client,Project,Hours,Description\n17/03/2026,tom@example.com,Harbour,Website,20,Old\n", "")
	maya.submit(204, "2026-03-16")
	w.expect("not before four", recipients(w.deliver(smtp)), []string{})
	friday("2026-03-20", 16)
	w.expect("too late to say so", nudged(sam, "2026-03-20"), false)
	got := w.deliver(smtp)
	w.expect("who", recipients(got), []string{"sam@example.com", "leo@example.com"})
	if len(got) == 2 {
		m := got[0]
		w.expect("subject", m.Subject, "Your week is 7 hours 30 minutes short")
		for _, want := range []string{"Tuesday, Thursday and Friday", "12 hours 30 minutes", "20 hours", address + "/week?week=2026-03-16"} {
			if !strings.Contains(m.Text, want) {
				t.Errorf("no %q in %s", want, m.Text)
			}
		}
		noMoney(t, "the email", m.Text)
	}
	w.expect("once", recipients(w.deliver(smtp)), []string{})
	friday("2026-03-21", 17)
	w.expect("not on a Saturday", recipients(w.deliver(smtp)), []string{})

	// Skipped, off, and just turned on.
	priya.setTime(obj{"weekMinutes": 1200, "skip": "2026-03-27"})
	friday("2026-03-27", 17)
	w.expect("skipped", recipients(w.deliver(smtp)), []string{})
	priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	priya.setTime(obj{"weekMinutes": 1200, "skip": "2026-04-03"}) // the next one, by now
	w.expect("still skipped", recipients(w.deliver(smtp)), []string{})
	priya.setTime(obj{"weekMinutes": 1200, "nudges": false})
	friday("2026-04-03", 17)
	w.expect("off", recipients(w.deliver(smtp)), []string{})
	priya.setTime(obj{"weekMinutes": 1200})
	w.expect("not on the day it is turned on", recipients(w.deliver(smtp)), []string{})
	priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	priya.call("PUT", "/api/email", emailSettings(smtp, obj{"enabled": false}), 204)
	friday("2026-04-10", 17)
	priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	priya.call("PUT", "/api/email", emailSettings(smtp, nil), 204)
	w.expect("nor when email is", recipients(w.deliver(smtp)), []string{})

	// It is written when it goes, or not at all.
	friday("2026-04-17", 17)
	smtp.Answer("RCPT", "451 Later")
	w.expect("held up", recipients(w.deliver(smtp)), []string{})
	smtp.Answer("RCPT", "")
	for _, p := range []*person{tom, maya, owen, leo, joined} {
		p.submit(204, "2026-04-13")
	}
	sam.add("/api/time", entry(project, "2026-04-15", 300))
	w.now = w.now.Add(2 * time.Hour)
	got = w.deliver(smtp)
	w.expect("only who is still short", recipients(got), []string{"sam@example.com"})
	if len(got) == 1 {
		w.expect("as it is now", got[0].Subject, "Your week is 15 hours short")
	}

	// Going back to everybody's hours on a Friday does not send one at once.
	friday("2026-04-24", 17)
	for _, p := range []*person{sam, tom, maya, leo, joined} {
		p.submit(204, "2026-04-20")
	}
	priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	priya.setTime(obj{"weekMinutes": 1200, "people": []obj{{"userId": owen.id, "weekMinutes": 0}}})
	priya.setTime(obj{"weekMinutes": 1200})
	w.expect("not on the day it changes", recipients(w.deliver(smtp)), []string{})
}

// The last days of a month can be closed before the Friday of their week.
func TestMissingTimeAfterClosing(t *testing.T) {
	w := newWorld(t, "2026-02-20")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	agreement, project := harbour(priya, obj{"start": "2026-03-01", "kind": "monthly"}, sam)
	smtp := priya.mail(nil)
	priya.setTime(obj{"weekMinutes": 1200, "approval": "warn", "approvalFrom": "2026-03-02"})
	sam.add("/api/time", entry(project, "2026-03-30", 60))
	w.travel("2026-04-01")
	priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	sam.call("POST", "/api/login", obj{"email": "sam@example.com", "password": password}, 200)
	priya.call("POST", "/api/agreements/"+agreement+"/close", closing("2026-03", 60, -540), 200)
	sam.submit(409, "2026-03-30")
	sam.submit(204, "2026-04-01")
	w.travel("2026-04-03")
	w.now = w.now.Add(8 * time.Hour)
	w.expect("they have said all they can", recipients(w.deliver(smtp)), []string{})
}

// A change to a very old week does not bring back all of the time since.
func TestOneOldChange(t *testing.T) {
	w := newWorld(t, "2026-03-18")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	project := priya.add("/api/projects", obj{"name": "Research", "memberIds": []int64{sam.id}})
	work := func(day string) obj {
		e := entry(project, day, 60)
		e["billable"] = false
		return e
	}
	sam.add("/api/time", work("2025-06-04"))
	priya.setTime(obj{"approval": "warn", "approvalFrom": "2026-03-09"})
	old := sam.add("/api/time", work("2024-01-03"))
	sam.add("/api/time", work("2026-03-10"))
	missing := func() []string { return listed(at(priya.get("/api/approvals"), "missing")) }
	w.expect("only what changed", missing(), []string{sam.is("2024-01-01"), sam.is("2026-03-09")})
	sam.call("DELETE", "/api/time/"+old, nil, 204)
	w.expect("nor that, once it is undone", missing(), []string{sam.is("2026-03-09")})
}

func TestSentBackEmail(t *testing.T) {
	w := newWorld(t, "2026-03-18")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	_, project := harbour(priya, nil, sam)
	priya.setTime(obj{"approval": "warn", "approvalFrom": "2026-03-09"})
	sam.add("/api/time", entry(project, "2026-03-09", 60))
	sam.submit(204, "2026-03-09")
	priya.sendBack(sam, "2026-03-09", "Email is off", 204) // which is no problem
	smtp := priya.mail(nil)
	w.expect("nothing from before", recipients(w.deliver(smtp)), []string{})
	sam.submit(204, "2026-03-09")
	priya.sendBack(sam, "2026-03-09", "Split Monday by project.\n\nThanks", 204)
	got := w.deliver(smtp)
	w.expect("who", recipients(got), []string{"sam@example.com"})
	if len(got) == 1 && (!strings.Contains(got[0].Text, "Priya sent back your week of 9 March 2026") || !strings.Contains(got[0].Text, "Split Monday by project.")) {
		t.Error(got[0].Text)
	}
	sam.submit(204, "2026-03-09")
	priya.sendBack(sam, "2026-03-09", "Tuesday too", 204)
	sam.submit(204, "2026-03-09")
	priya.sendBack(sam, "2026-03-09", "And Friday", 204)
	got = w.deliver(smtp)
	w.expect("only the last", recipients(got), []string{"sam@example.com"})
	if len(got) == 1 && !strings.Contains(got[0].Text, "And Friday") {
		t.Error(got[0].Text)
	}
	sam.submit(204, "2026-03-09")
	priya.sendBack(sam, "2026-03-09", "Once more", 204)
	sam.submit(204, "2026-03-09")
	w.expect("not once it is fixed", recipients(w.deliver(smtp)), []string{})

	// Nobody can fill their inbox.
	for _, want := range [][]string{{"sam@example.com"}, {}, {}} {
		priya.sendBack(sam, "2026-03-09", "Again", 204)
		w.expect("three a day", recipients(w.deliver(smtp)), want)
		sam.submit(204, "2026-03-09")
	}
}

func TestTimer(t *testing.T) {
	w := newWorld(t, "2026-03-18")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	agreement, project := harbour(priya, obj{"kind": "monthly"}, sam)
	hidden := priya.add("/api/projects", obj{"name": "Hidden"})
	start := func(on string) obj { return obj{"on": on, "projectId": nil, "description": "", "billable": true} }
	sam.call("POST", "/api/timer", start("2026-03-18"), 409)
	priya.setTime(obj{"timers": true})
	w.expect("none", at(sam.get("/api/timer"), "timer"), nil)
	sam.call("POST", "/api/timer", start("2026-03-20"), 422)
	sam.call("POST", "/api/timer", start("2026-03-18"), 204)
	sam.call("POST", "/api/timer", start("2026-03-18"), 409)
	running := func() json.RawMessage { return json.RawMessage(str(at(sam.get("/api/timer"), "timer", "id"))) }
	id := running()
	w.expect("somebody else's", at(priya.get("/api/timer"), "timer"), nil)
	priya.call("DELETE", "/api/timer?id="+string(id), nil, 409)

	fill := func(changes obj) obj {
		in := obj{"id": id, "projectId": json.RawMessage(project), "description": "Login page", "billable": true}
		for k, v := range changes {
			in[k] = v
		}
		return in
	}
	sam.call("PUT", "/api/timer", fill(obj{"projectId": json.RawMessage(hidden)}), 404)
	sam.call("PUT", "/api/timer", fill(nil), 204)
	w.now = w.now.Add(42*time.Minute + 40*time.Second)
	timer := at(sam.get("/api/timer"), "timer")
	w.expect("description", at(timer, "description"), "Login page")
	w.expect("so far", at(timer, "seconds"), 42*60+40)
	noMoney(t, "/api/timer", timer)

	// It keeps running until it can be saved.
	for name, changes := range map[string]obj{"no project": {"projectId": nil}, "no description": {"description": " "}, "a day and more": {"minutes": 1441}, "nothing": {"minutes": 0}} {
		if at(sam.call("POST", "/api/timer/stop", fill(changes), 422), "error") == nil {
			t.Errorf("%s: no reason given", name)
		}
	}
	w.expect("still running", running(), id)
	sam.call("POST", "/api/timer/stop", fill(nil), 200)
	sam.call("POST", "/api/timer/stop", fill(nil), 409)
	list := sam.get("/api/time?from=2026-03-01&to=2026-03-31")
	w.expect("one entry", len(list.([]any)), 1)
	w.expect("minutes", at(list, 0, "minutes"), 43)
	w.expect("billable", at(list, 0, "billable"), true)

	// Past midnight, it is still the day it started.
	w.now = w.now.Add(14 * time.Hour) // 23:42
	sam.call("POST", "/api/timer", start("2026-03-18"), 204)
	id = running()
	w.now = w.now.Add(2 * time.Hour)
	sam.call("POST", "/api/timer/stop", fill(nil), 200)
	w.expect("the day it started", at(sam.get("/api/time?from=2026-03-18&to=2026-03-19"), 0, "workedOn"), "2026-03-18")

	// Left running overnight, it does not guess.
	sam.call("POST", "/api/timer", start("2026-03-19"), 204)
	id = running()
	w.now = w.now.Add(10 * time.Hour)
	w.expect("long", at(sam.get("/api/timer"), "timer", "long"), true)
	sam.call("POST", "/api/timer/stop", fill(nil), 422)
	sam.call("POST", "/api/timer/stop", fill(obj{"minutes": 45}), 200)

	// The month closed meanwhile, so it counts in the next.
	w.travel("2026-03-31")
	sam.call("POST", "/api/timer", start("2026-03-31"), 204)
	id = running()
	w.travel("2026-04-01")
	priya.call("POST", "/api/agreements/"+agreement+"/close", closing("2026-01", 0, -600), 200)
	priya.call("POST", "/api/agreements/"+agreement+"/close", closing("2026-02", 0, -600), 200)
	priya.call("POST", "/api/agreements/"+agreement+"/close", closing("2026-03", 208, -392), 200)
	sam.call("POST", "/api/timer/stop", fill(obj{"minutes": 30}), 200)
	w.expect("next month", at(sam.get("/api/time?from=2026-03-31&to=2026-03-31"), 0, "countsIn"), "2026-04")

	// Turned off, one that is running can still be stopped.
	sam.call("POST", "/api/timer", start("2026-04-01"), 204)
	id = running()
	priya.setTime(nil)
	w.expect("still shown", at(sam.get("/api/session"), "time", "timer"), true)
	sam.call("DELETE", "/api/timer?id="+string(id), nil, 204)
	w.expect("not now", at(sam.get("/api/session"), "time", "timer"), false)
}

func TestStoppingATimerTwiceAtOnce(t *testing.T) {
	w := newWorld(t, "2026-03-18")
	priya := w.admin()
	_, project := harbour(priya, nil, priya)
	priya.setTime(obj{"timers": true})
	priya.call("POST", "/api/timer", obj{"on": "2026-03-18", "projectId": nil, "description": "", "billable": true}, 204)
	id := json.RawMessage(str(at(priya.get("/api/timer"), "timer", "id")))
	body := str(obj{"id": id, "projectId": json.RawMessage(project), "description": "Work", "billable": true, "minutes": 5})
	var all sync.WaitGroup
	for range 8 {
		all.Go(func() {
			res, err := priya.http.Post(address+"/api/timer/stop", "application/json", strings.NewReader(body))
			if err == nil {
				res.Body.Close()
			}
		})
	}
	all.Wait()
	w.expect("entries", len(priya.get("/api/time?from=2026-03-18&to=2026-03-18").([]any)), 1)
}

// Every way of changing time locks its owner first and the agreement next, so
// that none of them can wait for each other.
func TestChangingTimeAtOnce(t *testing.T) {
	w := newWorld(t, "2026-04-03")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	agreement, project := harbour(priya, obj{"kind": "monthly", "start": "2026-03-01"}, sam)
	priya.setTime(obj{"approval": "warn", "approvalFrom": "2026-03-02"})
	ids := []string{}
	for i := range 4 {
		ids = append(ids, sam.add("/api/time", entry(project, fmt.Sprintf("2026-03-%02d", 10+i), 60)))
	}
	sam.submit(204, "2026-03-09")
	var all sync.WaitGroup
	send := func(p *person, method, path string, body any) {
		all.Go(func() {
			req, _ := http.NewRequest(method, address+path, strings.NewReader(str(body)))
			res, err := p.http.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			defer res.Body.Close()
			if text, _ := io.ReadAll(res.Body); res.StatusCode >= 500 {
				t.Errorf("%s %s: %d %s", method, path, res.StatusCode, text)
			}
		})
	}
	for i := range 20 {
		send(sam, "PUT", "/api/time/"+ids[i%4], entry(project, fmt.Sprintf("2026-03-%02d", 10+i%7), 60+i))
		send(priya, "PUT", "/api/time/"+ids[(i+1)%4], entry(project, fmt.Sprintf("2026-03-%02d", 16-i%7), 60+i))
		send(sam, "POST", "/api/week/submit", obj{"weeks": []string{"2026-03-09"}, "note": ""})
		send(priya, "POST", "/api/approvals/return", obj{"userId": sam.id, "first": "2026-03-09", "reason": "Look again"})
		send(priya, "POST", "/api/agreements/"+agreement+"/close", closing("2026-03", 240+i, 0))
	}
	all.Wait()
}

func ical(events ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "BEGIN:VCALENDAR\nBEGIN:VEVENT\n"+strings.Join(events, "\nEND:VEVENT\nBEGIN:VEVENT\n")+"\nEND:VEVENT\nEND:VCALENDAR\n")
	}
}

func TestCalendar(t *testing.T) {
	w := newWorld(t, "2026-03-18")
	w.now = w.now.Add(3 * time.Hour) // noon
	priya := w.admin()
	sam, tom := w.join(priya, "sam@example.com", "member"), w.join(priya, "tom@example.com", "member")
	_, project := harbour(priya, nil, sam)
	const secret = "webcal://calendar.example/private-s3cret/basic.ics"
	save := obj{"address": secret, "zone": "Europe/London"}
	list := "/api/calendar/meetings?zone=Europe/London"
	fetched := 0
	serve := func(h http.HandlerFunc) {
		w.site = func(out http.ResponseWriter, r *http.Request) { fetched++; h(out, r) }
	}
	serve(ical(
		"UID:standup\nDTSTART:20260302T090000Z\nDURATION:PT15M\nRRULE:FREQ=WEEKLY\nSUMMARY:Stand-up",
		"UID:call\nDTSTART:20260318T100000Z\nDURATION:PT1H\nSUMMARY:Harbour call",
		"UID:later\nDTSTART:20260318T140000Z\nDURATION:PT1H\nSUMMARY:Not yet",
		"UID:doctor\nDTSTART:20260317T100000Z\nDURATION:PT1H\nCLASS:PRIVATE\nSUMMARY:Doctor",
		"UID:no\nDTSTART:20260317T100000Z\nDURATION:PT1H\nSUMMARY:Declined\nATTENDEE;PARTSTAT=DECLINED:mailto:sam@example.com",
	))
	sam.call("PUT", "/api/calendar", save, 409)
	priya.setTime(obj{"calendars": true})
	w.expect("not yet", sam.get("/api/calendar"), obj{"connected": false})
	sam.call("PUT", "/api/calendar", obj{"address": "http://calendar.example/x.ics", "zone": "Europe/London"}, 422)
	sam.call("PUT", "/api/calendar", obj{"address": secret, "zone": "Local"}, 422)
	sam.call("PUT", "/api/calendar", save, 204)

	// The address is encrypted, and never comes back.
	info := sam.get("/api/calendar")
	w.expect("site", at(info, "site"), "calendar.example")
	var stored []byte
	if err := w.pool.QueryRow(t.Context(), "SELECT address FROM calendars").Scan(&stored); err != nil || strings.Contains(string(stored), "s3cret") {
		t.Errorf("stored as %q, %v", stored, err)
	}

	titles := func() []string {
		out := []string{}
		for _, m := range at(sam.get(list), "meetings").([]any) {
			s := at(m, "day").(string)[5:] + " " + at(m, "start").(string) + " " + at(m, "title").(string)
			if v := at(m, "ignored"); v != nil {
				s += " ignored " + v.(string)
			}
			if at(m, "projectId") != nil {
				s += " known"
			}
			out = append(out, s)
		}
		return out
	}
	all := sam.get(list)
	if s := str(all) + str(info); strings.Contains(s, "s3cret") || strings.Contains(s, "UID") {
		t.Errorf("gave away %s", s)
	}
	noMoney(t, list, all)
	w.expect("meetings", titles(), []string{"03-02 09:00 Stand-up", "03-09 09:00 Stand-up", "03-16 09:00 Stand-up", "03-17 10:00 Doctor", "03-18 10:00 Harbour call"})
	w.expect("a private one says nothing", at(all, "meetings", 3, "description"), "")
	w.expect("nobody else's", at(priya.get(list), "meetings"), []obj{})

	// One read serves ten minutes.
	before := fetched
	titles()
	w.expect("not read again", fetched, before)
	w.now = w.now.Add(11 * time.Minute)
	titles()
	w.expect("read again", fetched, before+1)

	// Adding one leaves it out, and teaches the project of the others.
	key := func(i int) any { return at(sam.get(list), "meetings", i, "key") }
	log := entry(project, "2026-03-02", 15)
	log["description"], log["meeting"] = "Stand-up with Harbour", key(0)
	id := sam.add("/api/time", log)
	sam.call("POST", "/api/time", log, 409)
	w.expect("known", titles(), []string{"03-09 09:00 Stand-up known", "03-16 09:00 Stand-up known", "03-17 10:00 Doctor", "03-18 10:00 Harbour call"})
	w.expect("in its own words", at(sam.get(list), "meetings", 0, "description"), "Stand-up")
	call := entry(project, "2026-02-03", 15)
	call["description"] = "harbour CALL"
	sam.add("/api/time", call)
	w.expect("by its words", titles()[3], "03-18 10:00 Harbour call known")
	log["meeting"] = "nonsense"
	sam.call("POST", "/api/time", log, 400)

	// Ignored, one at a time or all of them, and back.
	monday, doctor := key(0), key(2)
	sam.call("POST", "/api/calendar/ignore", obj{"key": doctor, "series": false}, 204)
	sam.call("POST", "/api/calendar/ignore", obj{"key": monday, "series": true}, 204)
	w.expect("ignored", titles()[:3], []string{"03-09 09:00 Stand-up ignored series known", "03-16 09:00 Stand-up ignored series known", "03-17 10:00 Doctor ignored one"})
	sam.call("POST", "/api/calendar/restore", obj{"key": monday, "series": true}, 204)
	sam.call("POST", "/api/calendar/restore", obj{"key": doctor, "series": false}, 204)
	sam.call("DELETE", "/api/time/"+id, nil, 204)
	w.expect("offered again", titles()[0], "03-02 09:00 Stand-up")

	// One that was added stays added when its series moves to another time.
	log["meeting"] = key(0)
	id = sam.add("/api/time", log)
	w.expect("added", titles()[0], "03-09 09:00 Stand-up known")
	serve(ical(
		"UID:standup\nDTSTART:20260302T103000Z\nDURATION:PT15M\nRRULE:FREQ=WEEKLY\nSUMMARY:Stand-up",
		"UID:call\nDTSTART:20260318T100000Z\nDURATION:PT1H\nSUMMARY:Harbour call",
	))
	w.now = w.now.Add(11 * time.Minute)
	w.expect("moved", titles(), []string{"03-09 10:30 Stand-up known", "03-16 10:30 Stand-up known", "03-18 10:00 Harbour call known"})

	// Or to another day of the week. A meeting that starts to repeat is the
	// same one, and so is time that they logged themselves in the same words.
	once := entry(project, "2026-03-18", 60)
	once["meeting"], once["description"] = key(2), "Harbour call"
	logged := sam.add("/api/time", once)
	hand := entry(project, "2026-03-17", 45)
	hand["description"] = "budget REVIEW"
	byHand := sam.add("/api/time", hand)
	serve(ical(
		"UID:standup\nDTSTART:20260303T103000Z\nDURATION:PT15M\nRRULE:FREQ=WEEKLY\nSUMMARY:Stand-up",
		"UID:call\nDTSTART:20260318T100000Z\nDURATION:PT1H\nRRULE:FREQ=WEEKLY\nSUMMARY:Harbour call",
		"UID:budget\nDTSTART:20260317T100000Z\nDURATION:PT1H\nSUMMARY:Budget review",
	))
	w.now = w.now.Add(11 * time.Minute)
	w.expect("nothing twice", titles(), []string{"03-10 10:30 Stand-up known", "03-17 10:30 Stand-up known"})

	// If the series starts before the one that was logged, that one is the same.
	serve(ical("UID:audit\nDTSTART:20260317T160000Z\nDURATION:PT1H\nSUMMARY:Audit"))
	w.now = w.now.Add(11 * time.Minute)
	audit := entry(project, "2026-03-17", 60)
	audit["meeting"], audit["description"] = key(0), "Audit"
	audited := sam.add("/api/time", audit)
	serve(ical("UID:audit\nDTSTART:20260310T160000Z\nDURATION:PT1H\nRRULE:FREQ=WEEKLY\nSUMMARY:Audit"))
	w.now = w.now.Add(11 * time.Minute)
	w.expect("not twice", titles(), []string{"03-10 16:00 Audit known"})
	sam.call("DELETE", "/api/time/"+audited, nil, 204)

	// One that was ignored before it repeated can be suggested again.
	serve(ical("UID:lunch\nDTSTART:20260316T120000Z\nDURATION:PT1H\nSUMMARY:Lunch"))
	w.now = w.now.Add(11 * time.Minute)
	sam.call("POST", "/api/calendar/ignore", obj{"key": key(0), "series": false}, 204)
	serve(ical("UID:lunch\nDTSTART:20260316T120000Z\nDURATION:PT1H\nRRULE:FREQ=WEEKLY\nSUMMARY:Lunch"))
	w.now = w.now.Add(11 * time.Minute)
	w.expect("ignored", titles(), []string{"03-16 12:00 Lunch ignored one"})
	sam.call("POST", "/api/calendar/restore", obj{"key": key(0), "series": false}, 204)
	w.expect("restored", titles(), []string{"03-16 12:00 Lunch"})

	// In a series that is there every day, one that went says nothing about the
	// others. A private one that they logged in the same words is not offered.
	serve(ical("UID:daily\nDTSTART:20260316T083000Z\nDURATION:PT15M\nRRULE:FREQ=DAILY\nSUMMARY:Daily", "UID:gp\nDTSTART:20260317T140000Z\nDURATION:PT1H\nCLASS:PRIVATE\nSUMMARY:Budget Review"))
	w.now = w.now.Add(11 * time.Minute)
	w.expect("a private one logged by hand", titles(), []string{"03-16 08:30 Daily", "03-17 08:30 Daily", "03-18 08:30 Daily"})
	daily := entry(project, "2026-03-16", 15)
	daily["meeting"], daily["description"] = key(0), "Daily"
	gone := sam.add("/api/time", daily)
	serve(ical("UID:daily\nDTSTART:20260316T083000Z\nDURATION:PT15M\nRRULE:FREQ=DAILY\nEXDATE:20260316T083000Z,20260318T083000Z\nSUMMARY:Daily"))
	w.now = w.now.Add(11 * time.Minute)
	w.expect("the others stay", titles(), []string{"03-17 08:30 Daily known"})
	sam.call("DELETE", "/api/time/"+gone, nil, 204)
	for _, id := range []string{id, logged, byHand} {
		sam.call("DELETE", "/api/time/"+id, nil, 204)
	}
	serve(ical("UID:standup\nDTSTART:20260302T103000Z\nDURATION:PT15M\nRRULE:FREQ=WEEKLY\nSUMMARY:Stand-up"))
	w.now = w.now.Add(11 * time.Minute)

	// None in a week that is approved.
	priya.setTime(obj{"calendars": true, "approval": "warn", "approvalFrom": "2026-03-02"})
	priya.approve(sam, "2026-03-02", 204)
	w.expect("approved", titles()[0], "03-09 10:30 Stand-up")

	// A site with a problem says so, and is not asked again at once.
	serve(func(out http.ResponseWriter, _ *http.Request) { out.WriteHeader(404) })
	w.now = w.now.Add(11 * time.Minute)
	before = fetched
	sam.get(list)
	if problem, _ := at(sam.get(list), "problem").(string); !strings.Contains(problem, "no calendar") || fetched != before+1 {
		t.Errorf("%q after %d reads", problem, fetched-before)
	}
	sam.call("PUT", "/api/calendar", save, 422)
	w.expect("the old one stays", at(sam.get("/api/calendar"), "connected"), true)

	// Removed with the account, and by hand.
	serve(ical("UID:x\nDTSTART:20260318T100000Z\nDURATION:PT1H\nSUMMARY:Call"))
	tom.call("PUT", "/api/calendar", save, 204)
	tom.call("DELETE", "/api/calendar", nil, 204)
	w.expect("removed", at(tom.get(list), "meetings"), []obj{})
	priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	left := func(name string) {
		t.Helper()
		var n int
		if err := w.pool.QueryRow(t.Context(), "SELECT count(*) FROM calendars").Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: %d calendars left, %v", name, n, err)
		}
	}
	priya.call("PUT", "/api/people/"+str(sam.id), obj{"role": "member", "active": false}, 204)
	left("the account")

	// And when nobody can use them any more.
	w.now = w.now.Add(time.Hour)
	tom.call("PUT", "/api/calendar", save, 204)
	priya.setTime(nil)
	left("turned off")
}

// Time from a file or a program follows the rule for time typed in: an
// approved week goes back, unless whoever did it could have approved it.
func TestApprovalOfTimeFromElsewhere(t *testing.T) {
	w := newWorld(t, "2026-03-18")
	priya := w.admin()
	grace, sam := w.join(priya, "grace@example.com", "manager"), w.join(priya, "sam@example.com", "member")
	_, project := harbour(priya, nil, sam)
	priya.setTime(obj{"approval": "block", "approvalFrom": "2026-03-02"})
	week := "2026-03-09"
	sam.add("/api/time", entry(project, week, 300))
	grace.add("/api/time", entry(project, week, 300))
	again := func(who, by *person) {
		t.Helper()
		who.submit(204, week)
		by.approve(who, week, 204)
		w.expect("approved", who.statuses(week), "approved")
	}
	again(sam, grace)
	again(grace, priya)

	// A manager brings in time for both. It could be Sam's approver, but not
	// Grace's own.
	file := "Date,Person,Client,Project,Hours,Description\n" +
		"10/03/2026,sam@example.com,Harbour,Website,2,Old\n10/03/2026,grace@example.com,Harbour,Website,2,Old\n18/02/2026,sam@example.com,Harbour,Website,1,Older\n"
	w.expect("told", at(grace.upload("time", file, "", 200), "toApprove"), 1)
	w.expect("not of Sam's", at(priya.upload("time", file, "", 200), "toApprove"), 0)
	w.expect("a preview changes nothing", grace.statuses(week), "approved")
	w.expect("saved", counts(grace.saveFile("time", file, "")), "3 0 0")
	w.expect("Sam's, by a manager", sam.statuses(week), "approved")
	w.expect("Sam's from before approval", sam.statuses("2026-02-18"), "open")
	w.expect("Grace's own", grace.statuses(week), "submitted changed")

	again(grace, priya)
	grace.call("DELETE", "/api/imports/"+str(at(grace.get("/api/imports"), 0, "id")), nil, 204)
	w.expect("Sam's, undone by a manager", sam.statuses(week), "approved")
	w.expect("Grace's own, undone", grace.statuses(week), "submitted changed")

	// A key acts as the person whose time it is, whoever made the key.
	p := priya.key("Tracker", "time:change")
	id := str(at(p.call("POST", "/v1/time", obj{"personId": sam.id, "projectId": json.RawMessage(project), "date": week, "minutes": 30, "description": "Work"}, 200), "id"))
	w.expect("logged", sam.statuses(week), "submitted changed")
	again2 := func() {
		t.Helper()
		grace.approve(sam, week, 204)
		w.expect("approved", sam.statuses(week), "approved")
	}
	again2()
	p.call("PATCH", "/v1/time/"+id, obj{"minutes": 60}, 204)
	w.expect("changed", sam.statuses(week), "submitted changed")
	again2()
	p.call("DELETE", "/v1/time/"+id, nil, 204)
	w.expect("deleted", sam.statuses(week), "submitted changed")
}

// Prepaid hours have no month to close, so approval never holds them up, but
// weeks that hold them are approved like any other.
func TestApprovalOfPrepaidTime(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	monthly, website := harbour(priya, obj{"start": "2026-02-01", "kind": "monthly"}, sam)
	client := at(priya.get("/api/agreements/"+monthly), "clientId")
	hours := priya.add("/api/agreements", obj{
		"clientId": client, "name": "Hours", "kind": "prepaid", "start": "2026-02-01", "block": obj{"minutes": 600, "pricePence": 0},
	})
	advice := priya.add("/api/projects", obj{"name": "Advice", "clientId": client, "agreementId": json.RawMessage(hours), "memberIds": []int64{sam.id}})
	left := func() any { return at(priya.get("/api/agreements/"+hours), "prepaid", "blocks", 0, "leftMinutes") }
	unapproved := func() []string {
		out := []string{}
		for _, u := range at(priya.get("/api/month-end"), "items", 0, "unapproved").([]any) {
			out = append(out, at(u, "first").(string))
		}
		return out
	}
	priya.setTime(obj{"approval": "block", "approvalFrom": "2026-02-02"})
	p := priya.key("Tracker", "time:change")

	// It counts as soon as it is logged, whatever its week says.
	logged := sam.add("/api/time", entry(advice, "2026-02-10", 60))
	w.expect("counts at once", left(), 540)
	sam.add("/api/time", entry(website, "2026-02-17", 60))
	sam.add("/api/time", entry(advice, "2026-02-17", 30))
	w.travel("2026-03-04")
	w.expect("only the monthly one closes", []any{len(at(priya.get("/api/month-end"), "items").([]any)), str(at(priya.get("/api/month-end"), "items", 0, "agreement", "id"))}, []any{1, monthly})
	w.expect("only its weeks hold it up", unapproved(), []string{"2026-02-16"})
	priya.call("POST", "/api/agreements/"+monthly+"/close", closing("2026-02", 60, -540), 409)
	priya.approve(sam, "2026-02-16", 204)
	priya.call("POST", "/api/agreements/"+monthly+"/close", closing("2026-02", 60, -540), 200)

	// A closed month does not finish a week that holds prepaid time too.
	priya.approve(sam, "2026-02-09", 204)
	w.expect("approved", sam.statuses("2026-02-10"), "approved")
	sam.call("PUT", "/api/time/"+logged, entry(advice, "2026-02-10", 90), 204)
	w.expect("a change goes back", sam.statuses("2026-02-10"), "submitted changed")
	w.expect("and counts", left(), 480)
	priya.approve(sam, "2026-02-09", 204)
	sam.call("DELETE", "/api/time/"+logged, nil, 204)
	w.expect("so does deleting it", sam.statuses("2026-02-10"), "submitted changed")
	sam.add("/api/time", entry(advice, "2026-02-18", 30))
	w.expect("and adding to the other", sam.statuses("2026-02-17"), "submitted changed")

	// From a file or a key, it is the same.
	p.call("POST", "/v1/time", obj{"personId": sam.id, "projectId": json.RawMessage(advice), "date": "2026-02-23", "minutes": 60, "description": "Work"}, 200)
	w.expect("a key's counts", left(), 480)
	priya.saveFile("time", "Date,Person,Client,Project,Hours,Description\n24/02/2026,sam@example.com,Harbour,Advice,1,Old\n", "")
	w.expect("a file's counts", left(), 420)
	w.expect("their week still needs approving", sam.statuses("2026-02-24") != "approved", true)
}

// An agreement's projects move to the one that takes over, but weeks that may
// be missing from its last month are still named.
func TestUnsubmittedBeforeAReplacement(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	agreement, _ := harbour(priya, obj{"start": "2026-02-01", "kind": "monthly"}, sam)
	priya.setTime(obj{"approval": "warn", "approvalFrom": "2026-02-09"})
	w.travel("2026-03-04")
	missing := func() []string { return listed(at(priya.get("/api/month-end"), "items", 0, "unsubmitted")) }
	before := missing()
	w.expect("some are missing", len(before) > 0, true)
	priya.add("/api/agreements", obj{
		"clientId": at(priya.get("/api/agreements/"+agreement), "clientId"), "name": "Support 2", "kind": "monthly", "start": "2026-03-01", "billOverage": true,
		"terms": obj{"monthlyFeePence": 1000_00, "allowanceMinutes": 600, "overageRatePence": 100_00}, "replaces": json.RawMessage(agreement),
	})
	w.expect("the old one's month", str(at(priya.get("/api/month-end"), "items", 0, "agreement", "id")), agreement)
	w.expect("still missing", missing(), before)
	second := at(priya.get("/api/agreements/"+agreement), "replacedBy", "id")
	priya.add("/api/agreements", obj{
		"clientId": at(priya.get("/api/agreements/"+agreement), "clientId"), "name": "Support 3", "kind": "monthly", "start": "2026-04-01", "billOverage": true,
		"terms": obj{"monthlyFeePence": 1000_00, "allowanceMinutes": 600, "overageRatePence": 100_00}, "replaces": second,
	})
	w.expect("after another too", missing(), before)
}
