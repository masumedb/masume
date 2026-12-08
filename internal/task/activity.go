package task

import (
	"context"
	"strconv"

	"github.com/masumedb/masume/internal/db"
)

// StoppedBackend returns an attempt at stopping the statement or the session of a backend.
type StoppedBackend struct {
	PID     int64
	Ended   bool
	Stopped bool
	Problem string
}

// StopBackend stops the statement of a backend, or ends its session.
func StopBackend(session db.ServerAdmin, pid int64, ends bool) StoppedBackend {
	ctx, stop := context.WithTimeout(context.Background(), ReadTimeout)
	defer stop()

	stopped, err := session.CancelBackend(ctx, pid, ends)
	return StoppedBackend{
		PID: pid, Ended: ends, Stopped: stopped,
		Problem: db.DescribeError(err),
	}
}

// Describe returns the report of the stop, and true where the stop failed.
func (stopped StoppedBackend) Describe() (string, bool) {
	named := strconv.FormatInt(stopped.PID, 10)
	done := "the statement in session " + named
	if stopped.Ended {
		done = "session " + named
	}
	switch {
	case stopped.Problem != "":
		return done + " was not stopped: " + stopped.Problem, true
	case stopped.Stopped:
		return done + " was stopped", false
	}
	return "session " + named + " is no longer on the server", false
}
