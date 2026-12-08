package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/activity"
	"github.com/masumedb/masume/internal/db"
)

// tickMsg wakes the app so a report can be taken off the bar.
type tickMsg time.Time

// How often the app wakes itself. While something is waited for, the wheel of the wait turns
// on every frame of it; with nothing to wait for, the wake only has to take a report off the
// bar, so it is rare and the client draws nothing between one and the next.
const (
	spinnerFrameWait = 100 * time.Millisecond
	restingWait      = time.Second
)

// tick asks to be woken again, so a report leaves the bar without a key and the wheel of a
// wait keeps turning.
func tick(wait time.Duration) tea.Cmd {
	return tea.Tick(wait, func(at time.Time) tea.Msg { return tickMsg(at) })
}

// wakeMsg wakes the app so a mark that has run out is taken off the frame. It carries no work
// of its own and starts no wheel of its own, so a wake never leaves a second clock running.
type wakeMsg struct{}

// wake asks for one frame after this long, and nothing else.
func wake(after time.Duration) tea.Cmd {
	return tea.Tick(after, func(time.Time) tea.Msg { return wakeMsg{} })
}

// firstAnswerWait is how long the first frame waits for the terminal to report its colours. A
// terminal returns in about a third of a second. Without the wait a theme that follows the
// terminal is drawn first in the standard palette and then in the colours of the terminal.
const firstAnswerWait = 500 * time.Millisecond

// How long the client waits before it asks the terminal for its colours again, at first and
// at most. The wait doubles between the two.
const (
	firstAskAgainSeconds   = 1
	longestAskAgainSeconds = 64
)

// watchTerminalWait is how often the colours are read again once every one of them has
// arrived, so a palette the user edits is followed. A terminal reports a switch of its own
// theme, and reports nothing when a slot of its palette is changed.
const watchTerminalWait = 2 * time.Second

// terminalColorsWaitedMsg says the wait for the colours of the terminal has run out.
type terminalColorsWaitedMsg struct{}

// waitForTerminalColors holds the first frame back until the terminal has answered.
func waitForTerminalColors() tea.Cmd {
	return tea.Tick(firstAnswerWait, func(time.Time) tea.Msg {
		return terminalColorsWaitedMsg{}
	})
}

// The two ways the dashboard is read.
const (
	readAsked   = false
	readRefresh = true
)

// readActivity reads the server of a connection with the activity service.
func (model *Model) readActivity(connection *app.Connection, refresh bool) tea.Cmd {
	id, service := model.workspace.FindConnectionID(connection), model.activityService
	return runService(func() activity.Reading {
		return service.ReadActivity(id)
	}, func(reading activity.Reading) tea.Cmd {
		return model.readActivityAnswer(id, refresh, reading)
	})
}

// openTabSessionAhead connects the session of a tab in the background. A failed open shows
// nothing: the next statement of the tab connects again and reports the failure.
func openTabSessionAhead(session *db.TabSession) tea.Cmd {
	return func() tea.Msg {
		_ = session.OpenAhead(context.Background())
		return nil
	}
}

// The delay before the server is asked what it thinks of the buffer: long enough that no
// request follows a key press, short enough to feel live. Each statement over the count
// costs one request per pause, for faults nobody reads.
const checkDelay = 400 * time.Millisecond

// checkDueMsg says the typing stopped, so the buffer may be sent to the server.
type checkDueMsg struct {
	ConnectionID int
	TabID        int
	SQL          string
}

// scheduleStatementCheck waits for the typing to stop before the buffer is sent.
func scheduleStatementCheck(connectionID, tabID int, sql string) tea.Cmd {
	return tea.Tick(checkDelay, func(time.Time) tea.Msg {
		return checkDueMsg{ConnectionID: connectionID, TabID: tabID, SQL: sql}
	})
}

// healthDueMsg says the wait passed, so the server can be asked whether it responds.
type healthDueMsg struct{ ConnectionID int }

// scheduleHealthCheck waits before the server is asked again. A profile with no interval
// is never checked.
func scheduleHealthCheck(connectionID int, delay time.Duration) tea.Cmd {
	if delay <= 0 {
		return nil
	}
	return tea.Tick(delay, func(time.Time) tea.Msg {
		return healthDueMsg{ConnectionID: connectionID}
	})
}
