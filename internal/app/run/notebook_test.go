package run_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/run"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/notebook"
)

// openNotebook opens a notebook of the markdown text in a new tab of the connection.
func openNotebook(connection *app.Connection, text string) *app.Tab {
	return connection.OpenNotebook(notebook.Parse(text), "", notebook.OriginPersonal)
}

// listCellResults returns the first result and the result count of every cell.
func listCellResults(tab *app.Tab) [][2]int {
	places := [][2]int{}
	for _, cell := range tab.Notebook.Cells {
		places = append(places, [2]int{cell.FirstResult, cell.ResultCount})
	}
	return places
}

// listNotices returns the texts of the notices among events.
func listNotices(events []app.Event) []string {
	texts := []string{}
	for _, event := range events {
		if notice, posted := event.(app.NoticePosted); posted {
			texts = append(texts, notice.Text)
		}
	}
	return texts
}

// transactionSession fails the begin of a transaction where beginError is set, and reports a
// failed transaction after a failed statement until a rollback.
type transactionSession struct {
	db.Session
	beginError error

	mu        sync.Mutex
	failed    bool
	rollbacks int
}

func (session *transactionSession) BeginTransaction(ctx context.Context) error {
	if session.beginError != nil {
		return session.beginError
	}
	return session.Session.BeginTransaction(ctx)
}

func (session *transactionSession) ReadPage(ctx context.Context, read db.ComposedRead, window db.ReadWindow) (db.QueryResult, error) {
	result, err := session.Session.ReadPage(ctx, read, window)
	if err != nil {
		session.mu.Lock()
		session.failed = true
		session.mu.Unlock()
	}
	return result, err
}

func (session *transactionSession) ReadTransactionState() db.TransactionState {
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.failed {
		return db.TransactionFailed
	}
	return session.Session.ReadTransactionState()
}

func (session *transactionSession) RollbackTransaction(ctx context.Context) error {
	session.mu.Lock()
	session.failed = false
	session.rollbacks++
	session.mu.Unlock()
	return session.Session.RollbackTransaction(ctx)
}

// wrapTransactions puts a transactionSession in place of the session of the connection.
func wrapTransactions(connection *app.Connection, beginError error) *transactionSession {
	connection.Lock()
	defer connection.Unlock()
	session := &transactionSession{Session: connection.Session, beginError: beginError}
	connection.Session, connection.OpenTabSession = session, nil
	return session
}

const singleTransaction = "+++\n[run]\ntransaction = \"single\"\n+++\n\n"

func TestRunNotebookAsksBeforeItDropsStagedChanges(t *testing.T) {
	workspace, id, connection, _ := openWorkspace(t, nil)
	tab := openNotebook(connection, "```sql\nselect 1\n```\n")
	tab.Pending.DeletedRows[0] = true

	asked := run.NewService(workspace).RunNotebook(id, tab.ID, string(app.RunEveryCell))
	if asked.Question == nil || asked.Question.Kind != app.ConfirmQuestion {
		t.Fatalf("the run returned %+v", asked)
	}
	ran := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})

	if !ran.Done || len(tab.Results.Results()) != 1 {
		t.Errorf("the answer returned %+v", ran)
	}
}

func TestRunNotebookAsksForTheValuesNoParameterCellHolds(t *testing.T) {
	for _, test := range []struct {
		name  string
		cells string
		asks  bool
	}{
		{"a parameter cell gives the value", "```param\nid = 3\n```\n\n", false},
		{"no parameter cell asks for it", "", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			workspace, id, connection, _ := openWorkspace(t, nil)
			tab := openNotebook(connection, test.cells+"```sql\nselect name from items where id = :id\n```\n")

			ran := run.NewService(workspace).RunNotebook(id, tab.ID, string(app.RunEveryCell))
			if test.asks {
				if ran.Question == nil || ran.Question.Topic != run.ParametersTopic {
					t.Fatalf("the run returned %+v", ran)
				}
				ran = answerValues(workspace, ran.Question, `{"id": 3}`)
			}

			if !ran.Done {
				t.Fatalf("the run returned %+v", ran)
			}
			if cells := readCells(t, tab); !slices.Equal(cells, []string{"c"}) {
				t.Errorf("the cell read %q", cells)
			}
		})
	}
}

func TestTheTransactionOfANotebookOpensAfterTheQuestions(t *testing.T) {
	workspace, id, connection, _ := openWorkspace(t, func(profile *cfg.Profile) {
		profile.WritePlan, profile.ConfirmWrites = cfg.PlanOff, cfg.ConfirmWrite
	})
	tab := openNotebook(connection, singleTransaction+"```sql\ndelete from items where id = 1\n```\n")
	events := recordEvents(t, workspace)

	asked := run.NewService(workspace).RunNotebook(id, tab.ID, string(app.RunEveryCell))
	if asked.Question == nil {
		t.Fatalf("the run returned %+v", asked)
	}
	if state := connection.ReadTabTransactionState(tab); state != db.TransactionNone || tab.Notebook.HoldsTransaction {
		t.Fatalf("the question waits inside the transaction state %q", state)
	}
	ran := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})

	if !ran.Done || connection.ReadTabTransactionState(tab) != db.TransactionNone {
		t.Fatalf("the answer returned %+v", ran)
	}
	if notices := listNotices(events("noticePosted")); !slices.Equal(notices, []string{format.TransactionCommit}) {
		t.Errorf("the run posted %q", notices)
	}
}

func TestAFailedBeginOfTheNotebookTransactionRunsNoCell(t *testing.T) {
	workspace, id, connection, _ := openWorkspace(t, nil)
	tab := openNotebook(connection, singleTransaction+"```sql\nselect 1\n```\n\n```sql\nselect 2\n```\n")
	wrapTransactions(connection, errors.New("no begin"))
	events := recordEvents(t, workspace)

	ran := run.NewService(workspace).RunNotebook(id, tab.ID, string(app.RunEveryCell))

	if !ran.Done {
		t.Fatalf("the run returned %+v", ran)
	}
	messages := []string{}
	for _, held := range tab.Results.Results() {
		messages = append(messages, held.State.Message)
	}
	if !slices.Equal(messages, []string{"no begin", format.SkippedStatement}) {
		t.Errorf("the results say %q", messages)
	}
	if notices := listNotices(events("noticePosted")); !slices.Equal(notices, []string{"no begin"}) {
		t.Errorf("the run posted %q", notices)
	}
}

func TestANotebookThatGoesOnAfterAFailureRollsBackFirst(t *testing.T) {
	workspace, id, connection, _ := openWorkspace(t, nil)
	tab := openNotebook(connection, "+++\n[run]\ntransaction = \"single\"\non_error = \"continue\"\n+++\n\n"+
		"```sql\nselect nope from nowhere\n```\n\n```sql\nselect 2\n```\n")
	session := wrapTransactions(connection, nil)
	events := recordEvents(t, workspace)

	ran := run.NewService(workspace).RunNotebook(id, tab.ID, string(app.RunEveryCell))

	if !ran.Done {
		t.Fatalf("the run returned %+v", ran)
	}
	kinds := []app.QueryStateKind{}
	for _, held := range tab.Results.Results() {
		kinds = append(kinds, held.State.Kind)
	}
	if !slices.Equal(kinds, []app.QueryStateKind{app.QueryFailed, app.QuerySucceeded}) {
		t.Errorf("the results are %q", kinds)
	}
	if session.rollbacks != 1 {
		t.Errorf("the run rolled back %d times", session.rollbacks)
	}
	held := events("statementAnswered")
	for deadline := time.Now().Add(time.Second); len(listNotices(held)) < 2 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
		held = events("statementAnswered")
	}
	want := []string{"cell 1 failed; the transaction is still open", app.RolledBackNotice}
	if notices := listNotices(held); len(notices) < 2 || !slices.Equal(notices[:2], want) {
		t.Errorf("the run posted %q, wanted %q", notices, want)
	}
}

func TestACancelledWriteQuestionKeepsTheCellsOfTheLastRun(t *testing.T) {
	workspace, id, connection, _ := openWorkspace(t, func(profile *cfg.Profile) {
		profile.WritePlan, profile.ConfirmWrites = cfg.PlanOff, cfg.ConfirmWrite
	})
	tab := openNotebook(connection, "```sql\nselect 1\n```\n\n```sql\ndelete from items where id = 1\n```\n")
	service := run.NewService(workspace)
	tab.Notebook.FocusCell(0)
	service.RunNotebook(id, tab.ID, string(app.RunCell))
	kept := listCellResults(tab)

	asked := service.RunNotebook(id, tab.ID, string(app.RunEveryCell))
	if asked.Question == nil {
		t.Fatalf("the run returned %+v", asked)
	}
	workspace.Answer(asked.Question.ID, app.Answer{})

	if places := listCellResults(tab); !slices.Equal(places, kept) {
		t.Errorf("the cells point at %v, wanted %v", places, kept)
	}
}

func TestAReadOfANotebookDuringItsRunChangesNothing(t *testing.T) {
	workspace, id, connection, _ := openWorkspace(t, nil)
	tab := openNotebook(connection, "```sql\nselect 1\n```\n\n```sql\nselect 2\n```\n")
	service := run.NewService(workspace)
	session := gateReads(connection)

	ran := make(chan app.Outcome, 1)
	go func() { ran <- service.RunNotebook(id, tab.ID, string(app.RunEveryCell)) }()
	<-session.entered
	connection.Lock()
	tab.Notebook.Stopped = true
	kept := listCellResults(tab)
	connection.Unlock()

	read := service.ReadTab(id, tab.ID)

	connection.Lock()
	stopped, places := tab.Notebook.Stopped, listCellResults(tab)
	connection.Unlock()
	close(session.gate)
	<-session.entered
	<-ran
	if read.Notice != format.RunningInTab || !stopped || !slices.Equal(places, kept) {
		t.Errorf("the read returned %+v, the stop is %t and the cells point at %v, wanted %v",
			read, stopped, places, kept)
	}
}
