package app

import (
	"errors"
	"testing"
	"time"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/testdb"
)

// Time cannot be moved to an archived project, but what is there already can
// be corrected.
func TestChangingTimeOnAnArchivedProject(t *testing.T) {
	now := time.Date(2026, 1, 20, 9, 0, 0, 0, time.UTC)
	a, err := New(testdb.New(t), Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	u, err := a.Setup(t.Context(), SetupInput{Company: "Marlow", Name: "Priya", Email: "priya@example.com", Password: "a long password"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := As(t.Context(), u)
	log := func(project string) (int64, TimeInput) {
		t.Helper()
		id, err := a.SaveProject(ctx, 0, ProjectInput{Name: project, Active: true})
		if err != nil {
			t.Fatal(err)
		}
		in := TimeInput{ProjectID: id, WorkedOn: billing.DateOf(now), Minutes: 60, Description: "Work"}
		entry, err := a.LogTime(ctx, u, in)
		if err != nil {
			t.Fatal(err)
		}
		return entry, in
	}
	there, old := log("Website")
	other, moved := log("Research")
	if _, err := a.SaveProject(ctx, old.ProjectID, ProjectInput{Name: "Website"}); err != nil {
		t.Fatal(err)
	}

	moved.ProjectID = old.ProjectID
	var refused *Error
	if err := a.ChangeTime(ctx, u, other, moved); !errors.As(err, &refused) || refused.Reason != Conflict || refused.Message != "Website is archived." {
		t.Errorf("moving time to it: got %v, want a conflict", err)
	}
	old.WorkedOn, old.Minutes, old.Description = old.WorkedOn.AddDays(-1), 90, "Design"
	if err := a.ChangeTime(ctx, u, there, old); err != nil {
		t.Errorf("correcting time on it: %v", err)
	}
}
