package tui

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/db"
)

// closingSession records that the connection was closed.
type closingSession struct {
	*offlineSession
	closed atomic.Bool
}

func (session *closingSession) Close() error {
	session.closed.Store(true)
	return nil
}

// waitForClose reports whether the session closes within two seconds.
func waitForClose(session *closingSession) bool {
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		if session.closed.Load() {
			return true
		}
		time.Sleep(time.Millisecond)
	}
	return false
}

// closingTransactionSession is a closing session with a transaction open.
type closingTransactionSession struct {
	*closingSession
}

func (session *closingTransactionSession) ReadTransactionState() db.TransactionState {
	return db.TransactionOpen
}

// A connection the user was asked about must be closed the same way as one that needed no
// question: the session ends and the command that opened the port is stopped. Only taking
// the connection off the screen would leave both behind.
func TestRequestCloseConnectionClosesTheSessionItWasAskedAbout(t *testing.T) {
	model := buildOfflineModel(t, 160, 48)
	connection := model.Active()
	session := &closingSession{offlineSession: connection.Session.(*offlineSession)}
	connection.Session = session
	connection.Tabs = append(connection.Tabs, app.NewQueryTab(connection.Tabs[0].ID+1, ""))

	model.finishStep(model.requestCloseConnection(connection))
	if connection.Overlay.Kind != app.OverlayConfirm {
		t.Fatalf("the question was not asked; the card is %q", connection.Overlay.Kind)
	}
	if connection.Overlay.Answers.Answer == nil {
		t.Fatal("the question holds no answer")
	}

	finishAnswer(model, connection.Overlay.Answers.Answer(true))
	if model.workspace.CountConnections() != 0 {
		t.Fatalf("the client holds %d connections, wanted none", model.workspace.CountConnections())
	}
	if !waitForClose(session) {
		t.Error("the session was left open")
	}
}

// A question the user said no to leaves the connection open.
func TestRequestCloseConnectionKeepsTheConnectionOnANo(t *testing.T) {
	model := buildOfflineModel(t, 160, 48)
	connection := model.Active()
	session := &closingSession{offlineSession: connection.Session.(*offlineSession)}
	connection.Session = session
	connection.Tabs = append(connection.Tabs, app.NewQueryTab(connection.Tabs[0].ID+1, ""))

	model.finishStep(model.requestCloseConnection(connection))
	finishAnswer(model, connection.Overlay.Answers.Answer(false))

	if model.workspace.CountConnections() != 1 {
		t.Error("the connection was closed although the answer was no")
	}
	if session.closed.Load() {
		t.Error("the session was closed although the answer was no")
	}
}

// A read-only connection refuses a staged write in the client. MongoDB and a key store hold
// no read-only session, so a check only in the server would let the write through.
func TestApplyStagedChangesRefusesAReadOnlyConnection(t *testing.T) {
	model := buildOfflineModel(t, 160, 48)
	connection := model.Active()
	tab := connection.Active()
	profile := connection.Session.Describe().Profile
	profile.AccessMode = cfg.AccessReadOnly
	connection.Session.(*offlineSession).profile = profile

	model.finishStep(model.applyStagedChanges(connection, tab))

	if connection.Notice == nil || connection.Notice.Tone != app.NoticeError {
		t.Fatalf("the refusal was not reported; the report is %v", connection.Notice)
	}
	if !strings.Contains(connection.Notice.Text, "read-only") {
		t.Errorf("the report reads %q, wanted it to say the connection is read-only",
			connection.Notice.Text)
	}
}

// A press on the close mark of a connection with one tab and a transaction open asks first,
// and a yes closes the session.
func TestClosingByMouseAsksWhileATransactionIsOpen(t *testing.T) {
	model := buildOfflineModel(t, 160, 48)
	connection := model.Active()
	closing := &closingSession{offlineSession: connection.Session.(*offlineSession)}
	connection.Session = &closingTransactionSession{closingSession: closing}
	model.View()

	model.finishStep(model.readMouse(tea.MouseClickMsg{
		X: model.layout.closeConnectionTo, Y: model.layout.connections.top,
		Button: tea.MouseLeft,
	}))
	if connection.Overlay.Kind != app.OverlayConfirm {
		t.Fatalf("the press asked nothing; the card is %q", connection.Overlay.Kind)
	}
	if !strings.Contains(connection.Overlay.Body, "1 open transaction") {
		t.Errorf("the question reads %q, wanted it to count the open transaction",
			connection.Overlay.Body)
	}
	if model.workspace.CountConnections() != 1 || closing.closed.Load() {
		t.Fatal("the connection was closed before the answer")
	}

	finishAnswer(model, connection.Overlay.Answers.Answer(true))
	if !waitForClose(closing) {
		t.Error("the session was left open")
	}
}

// The close mark of a connection row is drawn only under the pointer.
func TestTheCloseMarkOfAConnectionShowsOnlyOnHover(t *testing.T) {
	model := buildOfflineModel(t, 160, 48)
	model.View()
	row := model.layout.connections.top
	glyph := model.icons.Icon(cfg.IconClose)

	before := stripStyles(strings.Split(model.frame.shown, "\n")[row])
	if strings.Contains(before, glyph) {
		t.Errorf("the row draws the close mark with no pointer on it: %q", before)
	}
	model = movePointer(model, model.layout.closeConnectionFrom-4, row)
	after := stripStyles(strings.Split(model.frame.shown, "\n")[row])
	if !strings.Contains(after, glyph) {
		t.Errorf("the row under the pointer draws no close mark: %q", after)
	}
}
