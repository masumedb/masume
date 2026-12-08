package run_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/run"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/db/engines"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/notebook"
)

// openWorkspace returns a workspace with one SQLite connection of one query tab, on a
// session of its own, and a table items of five rows.
func openWorkspace(t *testing.T, change func(*cfg.Profile)) (*app.Workspace, int, *app.Connection, *app.Tab) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "runs.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	profile := cfg.Profile{
		Name: "runs", Engine: core.EngineSqlite, Database: path,
		AccessMode: cfg.AccessWrite, PageSize: 2, Autocommit: true,
	}
	adapters := engines.CreateAdapters()
	ctx := context.Background()
	setup, err := adapters.Open(ctx, profile, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, written := range []string{
		"create table items (id integer primary key, name text)",
		"insert into items values (1, 'a'), (2, 'b'), (3, 'c'), (4, 'd'), (5, 'e')",
	} {
		if _, err := setup.RunQuery(ctx, written, 0, nil); err != nil {
			t.Fatal(err)
		}
	}
	_ = setup.Close()
	if change != nil {
		change(&profile)
	}
	session, err := adapters.Open(ctx, profile, "")
	if err != nil {
		t.Fatal(err)
	}
	tables, err := session.ListTables(ctx)
	if err != nil {
		t.Fatal(err)
	}
	connection := app.NewConnection(session, nil, false)
	connection.Catalog.Tables = tables
	connection.OpenTabSession = func(ctx context.Context) (db.Session, error) {
		return adapters.Open(ctx, profile, "")
	}
	t.Cleanup(func() {
		for _, held := range connection.TakeTabSessions() {
			_ = held.Close()
		}
		_ = session.Close()
	})
	workspace := app.NewWorkspace()
	return workspace, workspace.AddConnection(connection), connection, connection.Tabs[0]
}

func writeEditor(tab *app.Tab, text string) {
	tab.Editor.SetTextWithCaret(text, len(text))
}

// readCells returns the rows of the result on show, as text.
func readCells(t *testing.T, tab *app.Tab) []string {
	t.Helper()
	active := tab.Results.Active()
	if active == nil || active.State.Kind != app.QuerySucceeded {
		t.Fatalf("the tab has no result: %+v", active)
	}
	cells := []string{}
	for _, row := range active.State.Result.Rows {
		for _, value := range row {
			cells = append(cells, core.FormatCell(value, ""))
		}
	}
	return cells
}

// recordEvents records the events the workspace publishes from now on. The returned
// function waits until an event of the topic arrived, and returns every event so far.
func recordEvents(t *testing.T, workspace *app.Workspace) func(until string) []app.Event {
	t.Helper()
	var mu sync.Mutex
	events := []app.Event{}
	stop := workspace.Subscribe(func(event app.Event) {
		mu.Lock()
		events = append(events, event)
		mu.Unlock()
	})
	t.Cleanup(stop)
	return func(until string) []app.Event {
		deadline := time.Now().Add(time.Second)
		for {
			mu.Lock()
			held := slices.Clone(events)
			mu.Unlock()
			if time.Now().After(deadline) || slices.ContainsFunc(held, func(event app.Event) bool {
				return event.ReadTopic() == until
			}) {
				return held
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
}

// listTopics returns the topics of events.
func listTopics(events []app.Event) []string {
	topics := []string{}
	for _, event := range events {
		topics = append(topics, event.ReadTopic())
	}
	return topics
}

func TestRunRunsTheStatementAtTheCaret(t *testing.T) {
	workspace, id, _, tab := openWorkspace(t, nil)
	events := recordEvents(t, workspace)
	text := "select 1 as one;\nselect name from items where id = 3"
	tab.Editor.SetTextWithCaret(text, len(text))

	ran := run.NewService(workspace).Run(id, tab.ID)

	if !ran.Done || ran.Question != nil || ran.Problem != "" {
		t.Fatalf("the run returned %+v", ran)
	}
	if cells := readCells(t, tab); !slices.Equal(cells, []string{"c"}) {
		t.Errorf("the run read %q", cells)
	}
	if topics := listTopics(events("statementAnswered")); !slices.Equal(topics, []string{"runStarted", "statementAnswered"}) {
		t.Errorf("the run published %q", topics)
	}
}

func TestRunAllRunsEveryStatementAndStopsAtAFailure(t *testing.T) {
	workspace, id, _, tab := openWorkspace(t, nil)
	writeEditor(tab, "select 1; select nope from nowhere; select 3")

	ran := run.NewService(workspace).RunAll(id, tab.ID)

	if !ran.Done {
		t.Fatalf("the run returned %+v", ran)
	}
	kinds := []app.QueryStateKind{}
	for _, held := range tab.Results.Results() {
		kinds = append(kinds, held.State.Kind)
	}
	if !slices.Equal(kinds, []app.QueryStateKind{app.QuerySucceeded, app.QueryFailed, app.QueryFailed}) {
		t.Fatalf("the results are %q", kinds)
	}
	if message := tab.Results.ResultAt(2).State.Message; message != format.SkippedStatement {
		t.Errorf("the third statement says %q", message)
	}
}

func TestRunRefusesASecondRunOfTheTab(t *testing.T) {
	workspace, id, _, tab := openWorkspace(t, nil)
	writeEditor(tab, "select 1")
	tab.Results.Start([]string{"select 2"}, 2)

	ran := run.NewService(workspace).Run(id, tab.ID)

	if ran.Notice != format.RunningInTab || ran.Done {
		t.Errorf("the run returned %+v", ran)
	}
}

func TestRunAsksBeforeItDropsStagedChanges(t *testing.T) {
	for _, test := range []struct {
		name   string
		choice string
		runs   bool
	}{
		{"a yes runs", app.AnswerYes, true},
		{"a no keeps the changes", app.AnswerNo, false},
		{"a cancel keeps the changes", "", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			workspace, id, _, tab := openWorkspace(t, nil)
			writeEditor(tab, "select 1")
			tab.Pending.DeletedRows[0] = true

			asked := run.NewService(workspace).Run(id, tab.ID)
			if asked.Question == nil || asked.Question.Kind != app.ConfirmQuestion {
				t.Fatalf("the run returned %+v", asked)
			}
			answered := workspace.Answer(asked.Question.ID, app.Answer{Choice: test.choice})

			if answered.Done != test.runs || (core.CountChanges(tab.Pending) == 0) != test.runs {
				t.Errorf("the answer returned %+v with %d staged", answered, core.CountChanges(tab.Pending))
			}
		})
	}
}

func TestRunAsksForTheValuesOfTheMarks(t *testing.T) {
	workspace, id, _, tab := openWorkspace(t, nil)
	writeEditor(tab, "select name from items where id = :id")
	service := run.NewService(workspace)

	asked := service.Run(id, tab.ID)
	question := asked.Question
	if question == nil || question.Topic != run.ParametersTopic || question.Kind != app.FormQuestion {
		t.Fatalf("the run returned %+v", asked)
	}
	if field, found := question.FindField(run.ValuesField); !found || !strings.Contains(field.Value, `"id"`) {
		t.Fatalf("the question has the fields %+v", question.Fields)
	}
	answered := workspace.Answer(question.ID, app.Answer{
		Choice: app.AnswerYes, Values: map[string]string{run.ValuesField: `{"id": 4}`},
	})

	if !answered.Done {
		t.Fatalf("the answer returned %+v", answered)
	}
	if cells := readCells(t, tab); !slices.Equal(cells, []string{"d"}) {
		t.Errorf("the run read %q", cells)
	}
}

func TestRunRefusesAWriteOnAReadOnlyConnection(t *testing.T) {
	workspace, id, _, tab := openWorkspace(t, func(profile *cfg.Profile) {
		profile.AccessMode = cfg.AccessReadOnly
	})
	writeEditor(tab, "delete from items")

	ran := run.NewService(workspace).Run(id, tab.ID)

	if ran.Problem != format.ReadOnlyRefusal || len(tab.Results.Results()) != 0 {
		t.Errorf("the run returned %+v", ran)
	}
}

func TestRunConfirmsAWrite(t *testing.T) {
	for _, test := range []struct {
		name   string
		choice string
		rows   string
	}{
		{"a yes writes", app.AnswerYes, "4"},
		{"a no writes nothing", app.AnswerNo, "5"},
	} {
		t.Run(test.name, func(t *testing.T) {
			workspace, id, _, tab := openWorkspace(t, func(profile *cfg.Profile) {
				profile.ConfirmWrites, profile.WritePlan = cfg.ConfirmWrite, cfg.PlanOff
			})
			writeEditor(tab, "delete from items where id = 1")
			service := run.NewService(workspace)

			asked := service.Run(id, tab.ID)
			if asked.Question == nil || asked.Question.Kind != app.ConfirmQuestion || !asked.Question.Destructive {
				t.Fatalf("the run returned %+v", asked)
			}
			workspace.Answer(asked.Question.ID, app.Answer{Choice: test.choice})

			writeEditor(tab, "select count(*) from items")
			service.Run(id, tab.ID)
			if cells := readCells(t, tab); !slices.Equal(cells, []string{test.rows}) {
				t.Errorf("the table holds %q rows", cells)
			}
		})
	}
}

func TestRunAsksWithTheWritePlanAndKeepsTheUndo(t *testing.T) {
	workspace, id, connection, tab := openWorkspace(t, func(profile *cfg.Profile) {
		profile.WritePlan, profile.UndoRows = cfg.PlanUndo, cfg.DefaultUndoRows
	})
	writeEditor(tab, "delete from items where id = 2")

	asked := run.NewService(workspace).Run(id, tab.ID)
	question := asked.Question
	if question == nil || question.Kind != app.WritePlanQuestion || question.WritePlan == nil {
		t.Fatalf("the run returned %+v", asked)
	}
	if question.WritePlan.RunLabel != "delete 1 row" || len(question.Plan) == 0 {
		t.Errorf("the plan is %+v with the rows %+v", question.WritePlan, question.Plan)
	}
	answered := workspace.Answer(question.ID, app.Answer{Choice: app.AnswerYes})

	if !answered.Done {
		t.Fatalf("the answer returned %+v", answered)
	}
	if connection.Undo == nil || !connection.Undo.Undo.IsHeld() || connection.Undo.TabID != tab.ID {
		t.Errorf("the connection keeps the undo %+v", connection.Undo)
	}
	if active := tab.Results.Active(); active == nil || !active.Undo.IsHeld() {
		t.Errorf("the result keeps no undo")
	}
}

func TestFetchPageAddsThePageAfterTheLoadedRows(t *testing.T) {
	workspace, id, _, tab := openWorkspace(t, nil)
	writeEditor(tab, "select name from items order by id")
	service := run.NewService(workspace)
	service.Run(id, tab.ID)

	fetched := service.FetchPage(id, tab.ID)

	if !fetched.Done {
		t.Fatalf("the page read returned %+v", fetched)
	}
	if cells := readCells(t, tab); !slices.Equal(cells, []string{"a", "b", "c", "d"}) {
		t.Errorf("the result holds %q", cells)
	}
	every := service.FetchAllRows(id, tab.ID)
	if !every.Done || len(readCells(t, tab)) != 5 {
		t.Fatalf("the read of every row returned %+v with %q", every, readCells(t, tab))
	}
	if last := service.FetchPage(id, tab.ID); last.Notice != format.EveryRowLoaded {
		t.Errorf("a read past the end returned %+v", last)
	}
}

func TestCountRowsCountsTheWholeResult(t *testing.T) {
	workspace, id, _, tab := openWorkspace(t, nil)
	writeEditor(tab, "select name from items")
	service := run.NewService(workspace)
	service.Run(id, tab.ID)

	counted := service.CountRows(id, tab.ID)

	active := tab.Results.Active()
	if !counted.Done || !active.HasTotalRows || active.TotalRows != 5 {
		t.Errorf("the count returned %+v with %d rows", counted, active.TotalRows)
	}
}

func TestSelectResultPutsAnotherStatementOnShow(t *testing.T) {
	workspace, id, _, tab := openWorkspace(t, nil)
	writeEditor(tab, "select 1; select 2")
	service := run.NewService(workspace)
	service.RunAll(id, tab.ID)

	service.SelectResult(id, tab.ID, 1)
	selected := tab.Results.ActiveIndex()
	service.StepResult(id, tab.ID, 1)

	if selected != 1 || tab.Results.ActiveIndex() != 0 {
		t.Errorf("the results on show were %d and %d", selected, tab.Results.ActiveIndex())
	}
}

func TestExplainReadsThePlanOfTheStatement(t *testing.T) {
	workspace, id, _, tab := openWorkspace(t, nil)
	writeEditor(tab, "select name from items where id = 1")

	explained := run.NewService(workspace).Explain(id, tab.ID, false)

	if !explained.Done || tab.View != app.ViewPlan || tab.ViewData.Kind != app.DataPlan {
		t.Errorf("the plan returned %+v with the pane %+v", explained, tab.ViewData.Kind)
	}
}

func TestRunTransactionOpensAndRollsBack(t *testing.T) {
	workspace, id, connection, tab := openWorkspace(t, nil)
	service := run.NewService(workspace)

	opened := service.RunTransaction(id, tab.ID, "begin")
	state := connection.ReadTabTransactionState(tab)
	rolled := service.RunTransaction(id, tab.ID, "rollback")

	if opened.Notice != format.TransactionOpened || state != db.TransactionOpen {
		t.Errorf("the begin returned %+v with the state %q", opened, state)
	}
	if rolled.Notice != format.TransactionRollback || connection.ReadTabTransactionState(tab) != db.TransactionNone {
		t.Errorf("the rollback returned %+v", rolled)
	}
}

func TestSetAutocommitSwitchesAutocommit(t *testing.T) {
	workspace, id, connection, _ := openWorkspace(t, nil)

	switched := run.NewService(workspace).SetAutocommit(id, false)

	if connection.Autocommit || switched.Notice != format.AutocommitOff {
		t.Errorf("the switch returned %+v", switched)
	}
}

func TestCancelWithNothingRunning(t *testing.T) {
	workspace, id, _, tab := openWorkspace(t, nil)

	cancelled := run.NewService(workspace).Cancel(id, tab.ID)

	if cancelled.Notice != format.NothingToCancel {
		t.Errorf("the cancel returned %+v", cancelled)
	}
}

func TestReadTabReadsTheRelationOfATableTab(t *testing.T) {
	workspace, id, connection, _ := openWorkspace(t, nil)
	table := connection.Catalog.Tables[0]
	tab := connection.OpenTable(table, "")
	tab.Sort = []core.SortState{{Column: "id", Direction: core.SortDescending}}

	read := run.NewService(workspace).ReadTab(id, tab.ID)

	if !read.Done {
		t.Fatalf("the read returned %+v", read)
	}
	if cells := readCells(t, tab); !slices.Equal(cells, []string{"5", "e", "4", "d"}) {
		t.Errorf("the read returned %q", cells)
	}
}

func TestRunNotebookRunsEveryCellWithItsLabel(t *testing.T) {
	workspace, id, connection, _ := openWorkspace(t, nil)
	tab := connection.OpenNotebook(notebook.Parse(
		"```sql\n-- first\nselect 1\n```\n\n```sql\n-- second\nselect name from items where id = 2\n```\n"),
		"", notebook.OriginPersonal)

	ran := run.NewService(workspace).RunNotebook(id, tab.ID, string(app.RunEveryCell))

	if !ran.Done || len(tab.Results.Results()) != 2 {
		t.Fatalf("the run returned %+v with %d results", ran, len(tab.Results.Results()))
	}
	labels := []string{}
	for _, held := range tab.Results.Results() {
		labels = append(labels, held.Label)
	}
	if !slices.Equal(labels, []string{"first", "second"}) {
		t.Errorf("the results are labelled %q", labels)
	}
}

// gatedSession holds a read at the gate until the test lets it go.
type gatedSession struct {
	db.Session
	entered chan struct{}
	gate    chan struct{}
}

func (session *gatedSession) ReadPage(ctx context.Context, read db.ComposedRead, window db.ReadWindow) (db.QueryResult, error) {
	if session.gate != nil {
		session.entered <- struct{}{}
		<-session.gate
	}
	return session.Session.ReadPage(ctx, read, window)
}

// gateReads makes every read of the connection wait at a gate, and returns the session.
func gateReads(connection *app.Connection) *gatedSession {
	connection.Lock()
	defer connection.Unlock()
	session := &gatedSession{
		Session: connection.Session, entered: make(chan struct{}), gate: make(chan struct{}),
	}
	connection.Session, connection.OpenTabSession = session, nil
	return session
}

func TestFetchPageDropsThePageOfAReplacedResult(t *testing.T) {
	workspace, id, connection, tab := openWorkspace(t, nil)
	writeEditor(tab, "select name from items order by id")
	service := run.NewService(workspace)
	service.Run(id, tab.ID)
	session := gateReads(connection)

	fetched := make(chan app.Outcome, 1)
	go func() { fetched <- service.FetchPage(id, tab.ID) }()
	<-session.entered
	connection.Lock()
	tab.Results.Start([]string{"select 2"}, 2)
	connection.Unlock()
	close(session.gate)

	if outcome := <-fetched; outcome.Done || outcome.Notice != "" || outcome.Problem != "" {
		t.Errorf("the page of the replaced result returned %+v", outcome)
	}
	if active := tab.Results.Active(); active.State.Kind != app.QueryRunning || len(active.State.Result.Rows) != 0 {
		t.Errorf("the page went into the result that replaced its own: %+v", active.State)
	}
}

func TestANewerReadOfATableTabReplacesTheOneThatRuns(t *testing.T) {
	workspace, id, connection, _ := openWorkspace(t, nil)
	tab := connection.OpenTable(connection.Catalog.Tables[0], "")
	service := run.NewService(workspace)
	session := gateReads(connection)

	first := make(chan app.Outcome, 1)
	go func() { first <- service.ReadTab(id, tab.ID) }()
	<-session.entered
	second := make(chan app.Outcome, 1)
	go func() { second <- service.ReadTab(id, tab.ID) }()
	<-session.entered
	close(session.gate)

	replaced, newer := <-first, <-second
	if replaced.Done || !newer.Done {
		t.Errorf("the reads returned %+v and %+v", replaced, newer)
	}
	if cells := readCells(t, tab); len(cells) != 4 {
		t.Errorf("the tab holds %q", cells)
	}
}

func TestReadTabReadsTheStatementOnShowOfAQueryTab(t *testing.T) {
	workspace, id, _, tab := openWorkspace(t, nil)
	writeEditor(tab, "select name from items where id < :below")
	service := run.NewService(workspace)
	asked := service.Run(id, tab.ID)
	workspace.Answer(asked.Question.ID, app.Answer{
		Choice: app.AnswerYes, Values: map[string]string{run.ValuesField: `{"below": 3}`},
	})
	writeEditor(tab, "select name from items where id < :below; delete from items")
	tab.Sort = []core.SortState{{Column: "name", Direction: core.SortDescending}}

	read := service.ReadTab(id, tab.ID)

	if !read.Done || read.Question != nil || len(tab.Results.Results()) != 1 {
		t.Fatalf("the read returned %+v with %d results", read, len(tab.Results.Results()))
	}
	if cells := readCells(t, tab); !slices.Equal(cells, []string{"b", "a"}) {
		t.Errorf("the read returned %q", cells)
	}
}

func TestSelectResultRefusesWhileAPageIsRead(t *testing.T) {
	workspace, id, _, tab := openWorkspace(t, nil)
	writeEditor(tab, "select 1; select 2")
	service := run.NewService(workspace)
	service.RunAll(id, tab.ID)
	tab.Results.Active().FetchingMore = true

	selected := service.SelectResult(id, tab.ID, 1)
	stepped := service.StepResult(id, tab.ID, 1)

	if selected.Notice != format.RunningInTab || stepped.Notice != format.RunningInTab || tab.Results.ActiveIndex() != 0 {
		t.Errorf("the moves returned %+v and %+v on result %d", selected, stepped, tab.Results.ActiveIndex())
	}
}

func TestRunOfATableTabWithTheEditorShownReadsTheTable(t *testing.T) {
	workspace, id, connection, _ := openWorkspace(t, nil)
	tab := connection.OpenRelationWithEditor(connection.Catalog.Tables[0])
	writeEditor(tab, "select 1 as one")

	ran := run.NewService(workspace).Run(id, tab.ID)

	if !ran.Done || ran.Problem != "" {
		t.Fatalf("the run returned %+v", ran)
	}
	if cells := readCells(t, tab); !slices.Equal(cells, []string{"1", "a", "2", "b"}) {
		t.Errorf("the run read %q", cells)
	}
}

func TestRunOfAQueryTabWithTheEditorHiddenRunsTheStatementAtTheCaret(t *testing.T) {
	workspace, id, _, tab := openWorkspace(t, nil)
	writeEditor(tab, "select 1 as one;\nselect name from items where id = 3")
	tab.ToggleEditor()

	ran := run.NewService(workspace).Run(id, tab.ID)

	if !ran.Done || ran.Problem != "" {
		t.Fatalf("the run returned %+v", ran)
	}
	if cells := readCells(t, tab); !slices.Equal(cells, []string{"c"}) {
		t.Errorf("the run read %q", cells)
	}
}
