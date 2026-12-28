package app

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

// A flood of sign-ins must not keep everyone else out after it stops.
func TestWaitingToCheckAPassword(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		turns := newTurns(1, 2, 5*time.Second)
		done, err := turns.start(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		gone, leave := context.WithCancel(t.Context())
		left, late := make(chan error, 1), make(chan error, 1)
		go func() { _, err := turns.start(gone); left <- err }()
		go func() { _, err := turns.start(t.Context()); late <- err }()
		synctest.Wait()

		if _, err := turns.start(t.Context()); !errors.Is(err, errBusy) {
			t.Errorf("one too many waiting: got %v, want errBusy", err)
		}
		leave()
		if err := <-left; !errors.Is(err, context.Canceled) {
			t.Errorf("someone who left: got %v, want context.Canceled", err)
		}
		started := time.Now()
		if err := <-late; !errors.Is(err, errBusy) || time.Since(started) != 5*time.Second {
			t.Errorf("waiting too long: got %v after %v, want errBusy after 5s", err, time.Since(started))
		}

		done()
		done, err = turns.start(t.Context())
		if err != nil {
			t.Fatalf("once it is quiet: %v", err)
		}
		done()
	})
}
