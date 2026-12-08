package tui

import (
	"context"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/task"
)

// waitingWriteSession is a server whose writes and commits wait for a lock until their
// context ends.
type waitingWriteSession struct {
	offlineSession
	state    db.TransactionState
	deadline time.Time
}

func (session *waitingWriteSession) ReadTransactionState() db.TransactionState {
	return session.state
}

func (session *waitingWriteSession) ApplyChanges(ctx context.Context, _ []db.Change) error {
	<-ctx.Done()
	return ctx.Err()
}

func (session *waitingWriteSession) CommitTransaction(ctx context.Context) error {
	session.deadline, _ = ctx.Deadline()
	<-ctx.Done()
	return ctx.Err()
}

func buildWaitingWriteModel(t *testing.T) (*Model, *app.Connection, *waitingWriteSession) {
	t.Helper()
	model := buildOfflineModel(t, 100, 30)
	connection := model.Active()
	session := &waitingWriteSession{
		offlineSession: offlineSession{
			capabilities: core.Capabilities{HasTransactions: true, CancelsByContext: true},
		},
		state: db.TransactionNone,
	}
	connection.Session = session
	connection.Autocommit = true
	return model, connection, session
}

func TestGridSaveRunsUntilTheCancelKey(t *testing.T) {
	model, connection, _ := buildWaitingWriteModel(t)
	tab := connection.Active()
	tab.Results.Start([]string{"select * from orders"}, 200)
	tab.Results.Succeed(0, db.ComposedRead{Text: "select * from orders", Display: "select * from orders"},
		db.QueryResult{Columns: []db.ResultColumn{{Name: "id", DataType: "integer"}}, Rows: [][]any{{int64(1)}}})
	tab.Target = app.EditTarget{
		Table: db.TableRef{Schema: "public", Name: "orders"}, Editable: true, KeyColumns: []string{"id"},
	}
	tab.StageChange(func(pending *core.PendingChanges) { pending.DeletedRows[0] = true })

	_, command := model.applyStagedChanges(connection, tab)
	answers := make(chan tea.Msg, 1)
	go func() { answers <- command() }()
	for label := ""; label != "save"; {
		connection.Lock()
		label, _ = connection.FindWrite()
		connection.Unlock()
		time.Sleep(time.Millisecond)
	}
	if text, _ := model.describeStatus(connection, tab); text != "running save" {
		t.Errorf("the bar shows %q during the save", text)
	}

	model.finishStep(model.cancelQuery(connection))
	if connection.Notice == nil || connection.Notice.Text != "cancel signal sent" {
		t.Errorf("the cancel key reported %+v", connection.Notice)
	}
	var answered tea.Msg
	select {
	case answered = <-answers:
	case <-time.After(5 * time.Second):
		t.Fatal("the save still waits after the cancel key")
	}
	model.finishStep(model.Update(answered))
	if connection.Notice == nil || connection.Notice.Text != "statement cancelled" {
		t.Errorf("the save reported %+v", connection.Notice)
	}
	if label, writing := connection.FindWrite(); writing {
		t.Errorf("%q still runs after its answer", label)
	}
}

func TestTransactionStepRunsUntilItAnswers(t *testing.T) {
	model, connection, session := buildWaitingWriteModel(t)
	session.state = db.TransactionOpen

	_, command := model.runTransaction(connection, connection.Active(), keymap.ActionCommitTransaction)
	answers := make(chan tea.Msg, 1)
	go func() { answers <- command() }()
	for label := ""; label != "commit"; {
		connection.Lock()
		label, _ = connection.FindWrite()
		connection.Unlock()
		time.Sleep(time.Millisecond)
	}
	connection.Lock()
	connection.StopRuns()
	connection.Unlock()
	model.Update(<-answers)
	if connection.Notice == nil || connection.Notice.Text != "statement cancelled" {
		t.Errorf("the commit reported %+v", connection.Notice)
	}
	if label, writing := connection.FindWrite(); writing {
		t.Errorf("%q still runs after its answer", label)
	}
}

func TestCommitBeforeQuitHasATimeLimit(t *testing.T) {
	model, connection, session := buildWaitingWriteModel(t)
	session.state = db.TransactionOpen

	asked := model.connectionService.Quit()
	if asked.Question == nil {
		t.Fatal("the quit did not ask about the open transaction")
	}
	answers := make(chan app.Outcome, 1)
	go func() {
		answers <- model.workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerCommit})
	}()
	// The quit path stops every run before it closes the sessions.
	for {
		connection.Lock()
		_, writing := connection.FindWrite()
		connection.Unlock()
		if writing {
			break
		}
		time.Sleep(time.Millisecond)
	}
	connection.Lock()
	connection.StopRuns()
	connection.Unlock()
	var answered app.Outcome
	select {
	case answered = <-answers:
	case <-time.After(5 * time.Second):
		t.Fatal("the commit still waits after the runs were stopped")
	}
	if session.deadline.IsZero() || session.deadline.After(time.Now().Add(task.QuitCommitTimeout)) {
		t.Errorf("the commit ran with the deadline %v", session.deadline)
	}
	if answered.Problem == "" {
		t.Error("a commit that never ended was reported as done")
	}
	if label, writing := connection.FindWrite(); writing {
		t.Errorf("%q still runs after its answer", label)
	}
}
