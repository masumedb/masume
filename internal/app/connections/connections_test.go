package connections_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/connections"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
)

// fakeSession is a session on one database of a server that lists its databases.
type fakeSession struct {
	db.Session
	profile     cfg.Profile
	transaction db.TransactionState
	commitErr   error
	committed   atomic.Bool
	closed      atomic.Bool
}

func (session *fakeSession) Describe() db.SessionDescriptor {
	return db.SessionDescriptor{Profile: session.profile}
}

func (session *fakeSession) Capabilities() core.Capabilities {
	return core.Capabilities{ListsDatabases: true}
}

func (session *fakeSession) ReadTransactionState() db.TransactionState {
	return session.transaction
}

func (session *fakeSession) ListDatabases(context.Context) ([]string, error) {
	return []string{"sales", "shop"}, nil
}

func (session *fakeSession) CommitTransaction(context.Context) error {
	if session.commitErr != nil {
		return session.commitErr
	}
	session.committed.Store(true)
	session.transaction = db.TransactionNone
	return nil
}

func (session *fakeSession) Close() error {
	session.closed.Store(true)
	return nil
}

func buildSession(database string) *fakeSession {
	return &fakeSession{profile: cfg.Profile{
		Name: "shop", Engine: core.EnginePostgres, Database: database,
	}, transaction: db.TransactionNone}
}

// openWorkspace returns a workspace with one connection on the database shop, which can
// switch to another database.
func openWorkspace(t *testing.T) (*app.Workspace, int, *app.Connection, *fakeSession) {
	t.Helper()
	session := buildSession("shop")
	connection := app.NewConnection(session, nil, false)
	var openDatabase func(database string) (db.SessionSet, error)
	openDatabase = func(database string) (db.SessionSet, error) {
		return db.SessionSet{Session: buildSession(database), OpenDatabase: openDatabase}, nil
	}
	connection.OpenDatabase = openDatabase
	workspace := app.NewWorkspace()
	return workspace, workspace.AddConnection(connection), connection, session
}

func waitForClose(session *fakeSession) bool {
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		if session.closed.Load() {
			return true
		}
		time.Sleep(time.Millisecond)
	}
	return false
}

func stageChange(tab *app.Tab) {
	tab.Pending = core.NewPendingChanges()
	tab.Pending.DeletedRows[0] = true
}

func TestCloseConnectionClosesAConnectionWithOneTab(t *testing.T) {
	workspace, id, _, session := openWorkspace(t)

	closed := connections.NewService(workspace).CloseConnection(id)

	if !closed.Done || workspace.CountConnections() != 0 {
		t.Fatalf("the close returned %+v with %d connections", closed, workspace.CountConnections())
	}
	if !waitForClose(session) {
		t.Error("the session was left open")
	}
}

func TestCloseConnectionAsksWithSeveralTabsAndCloses(t *testing.T) {
	workspace, id, connection, session := openWorkspace(t)
	connection.Tabs = append(connection.Tabs, app.NewQueryTab(100, "select 1"))

	asked := connections.NewService(workspace).CloseConnection(id)
	if asked.Question == nil || asked.Question.Kind != app.ConfirmQuestion || asked.Question.Destructive {
		t.Fatalf("the close returned %+v, wanted a confirm question", asked)
	}
	if !strings.Contains(asked.Question.Body, "2 tabs") {
		t.Errorf("the question reads %q", asked.Question.Body)
	}
	closed := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})

	if !closed.Done || workspace.CountConnections() != 0 || !waitForClose(session) {
		t.Errorf("the answer returned %+v", closed)
	}
}

func TestCloseConnectionKeepsTheConnectionOnNo(t *testing.T) {
	workspace, id, connection, session := openWorkspace(t)
	stageChange(connection.Active())

	asked := connections.NewService(workspace).CloseConnection(id)
	if asked.Question == nil || !asked.Question.Destructive {
		t.Fatalf("the close returned %+v, wanted a destructive question", asked)
	}
	kept := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerNo})

	if kept.Done || workspace.CountConnections() != 1 || session.closed.Load() {
		t.Errorf("the answer returned %+v", kept)
	}
}

func TestCloseConnectionShowsTheNeighbour(t *testing.T) {
	workspace, first, _, _ := openWorkspace(t)
	second := workspace.AddConnection(app.NewConnection(buildSession("sales"), nil, false))
	third := workspace.AddConnection(app.NewConnection(buildSession("ledger"), nil, false))
	workspace.ShowConnection(second)

	connections.NewService(workspace).CloseConnection(second)

	if shown := workspace.FindShownConnectionID(); shown != third {
		t.Errorf("connection %d is on show, wanted %d", shown, third)
	}
	connections.NewService(workspace).CloseConnection(third)
	if shown := workspace.FindShownConnectionID(); shown != first {
		t.Errorf("connection %d is on show, wanted %d", shown, first)
	}
}

func TestListDatabasesMarksTheCurrentDatabase(t *testing.T) {
	workspace, id, _, _ := openWorkspace(t)

	listed := connections.NewService(workspace).ListDatabases(id)

	if listed.Problem != "" || len(listed.Rows) != 2 {
		t.Fatalf("the list is %+v", listed)
	}
	for _, row := range listed.Rows {
		if (row.Detail == "current") != (row.Label == "shop") {
			t.Errorf("the row %+v is marked wrong", row)
		}
	}
}

func TestListDatabasesIsRefusedWithStagedChanges(t *testing.T) {
	workspace, id, connection, _ := openWorkspace(t)
	stageChange(connection.Active())

	listed := connections.NewService(workspace).ListDatabases(id)

	if !strings.HasPrefix(listed.Problem, "cannot switch database with 1 staged change") || len(listed.Rows) != 0 {
		t.Errorf("the list is %+v", listed)
	}
}

func TestSwitchDatabasePutsTheNewSessionInPlace(t *testing.T) {
	workspace, id, connection, old := openWorkspace(t)

	switched := connections.NewService(workspace).SwitchDatabase(id, app.DatabasePrefix+"sales")

	if !switched.Done || switched.Notice != "switched to sales" {
		t.Fatalf("the switch returned %+v", switched)
	}
	if connection.Profile().Database != "sales" || !waitForClose(old) {
		t.Error("the old session is still in place")
	}
}

func TestSwitchDatabaseToTheCurrentDatabaseOpensNothing(t *testing.T) {
	workspace, id, connection, old := openWorkspace(t)

	switched := connections.NewService(workspace).SwitchDatabase(id, app.DatabasePrefix+"shop")

	if switched.Done || switched.Notice != "already on shop" || connection.Session != old {
		t.Errorf("the switch returned %+v", switched)
	}
}

func TestSwitchDatabaseIsRefusedWithStagedChanges(t *testing.T) {
	workspace, id, connection, old := openWorkspace(t)
	stageChange(connection.Active())

	switched := connections.NewService(workspace).SwitchDatabase(id, app.DatabasePrefix+"sales")

	if switched.Done || switched.Problem == "" || connection.Session != old {
		t.Errorf("the switch returned %+v", switched)
	}
}

func TestSwitchDatabaseIsRefusedWhileATransferRuns(t *testing.T) {
	workspace, id, connection, old := openWorkspace(t)
	connection.Transfer = &app.TransferForm{Kind: app.TransferDump, Dump: app.DumpRequest{Running: true}}
	service := connections.NewService(workspace)

	listed := service.ListDatabases(id)
	switched := service.SwitchDatabase(id, app.DatabasePrefix+"sales")

	if listed.Problem != "cannot switch database while a statement runs" || len(listed.Rows) != 0 {
		t.Errorf("the list is %+v", listed)
	}
	if switched.Done || switched.Problem != listed.Problem || connection.Session != old {
		t.Errorf("the switch returned %+v", switched)
	}
}

func TestSwitchDatabaseReportsAFailedConnect(t *testing.T) {
	workspace, id, connection, old := openWorkspace(t)
	connection.OpenDatabase = func(string) (db.SessionSet, error) {
		return db.SessionSet{}, errors.New("refused")
	}

	switched := connections.NewService(workspace).SwitchDatabase(id, app.DatabasePrefix+"sales")

	if switched.Problem != "cannot switch to sales: refused" || connection.Session != old {
		t.Errorf("the switch returned %+v", switched)
	}
}

func TestASwitchThatLandsAfterAStagedChangeIsDropped(t *testing.T) {
	workspace, id, connection, old := openWorkspace(t)
	opened := buildSession("sales")
	connection.OpenDatabase = func(string) (db.SessionSet, error) {
		stageChange(connection.Active())
		return db.SessionSet{Session: opened}, nil
	}

	switched := connections.NewService(workspace).SwitchDatabase(id, app.DatabasePrefix+"sales")

	if switched.Done || switched.Problem == "" || connection.Session != old {
		t.Errorf("the switch returned %+v", switched)
	}
	if !waitForClose(opened) {
		t.Error("the session of the dropped switch was left open")
	}
}

func TestASwitchThatLandsAfterTheCloseIsDropped(t *testing.T) {
	workspace, id, connection, _ := openWorkspace(t)
	service := connections.NewService(workspace)
	opened := buildSession("sales")
	connection.OpenDatabase = func(string) (db.SessionSet, error) {
		service.CloseConnection(id)
		return db.SessionSet{Session: opened}, nil
	}

	switched := service.SwitchDatabase(id, app.DatabasePrefix+"sales")

	if switched.Problem != "the connection closed" || !waitForClose(opened) {
		t.Errorf("the switch returned %+v", switched)
	}
}

func TestASwitchThatLandsWhileTheConnectionClosesIsDropped(t *testing.T) {
	workspace, id, connection, _ := openWorkspace(t)
	opened := buildSession("sales")
	locked := make(chan struct{})
	connection.OpenDatabase = func(string) (db.SessionSet, error) {
		go func() {
			connection.Lock()
			close(locked)
		}()
		<-locked
		return db.SessionSet{Session: opened}, nil
	}
	answers := make(chan app.Outcome, 1)
	go func() {
		answers <- connections.NewService(workspace).SwitchDatabase(id, app.DatabasePrefix+"sales")
	}()

	<-locked
	workspace.RemoveConnection(id)
	connection.Unlock()

	if switched := <-answers; switched.Problem != "the connection closed" || switched.Done {
		t.Errorf("the switch returned %+v", switched)
	}
	if connection.Session == opened || !waitForClose(opened) {
		t.Error("the session of the dropped switch was put in place or left open")
	}
}

func TestQuitWithNothingToAskIsDone(t *testing.T) {
	workspace, _, _, _ := openWorkspace(t)
	service := connections.NewService(workspace)

	if service.HasQuitQuestion() {
		t.Error("the quit has a question with nothing to ask")
	}
	if quit := service.Quit(); !quit.Done || quit.Question != nil {
		t.Errorf("the quit returned %+v", quit)
	}
}

func TestQuitAsksAgainWithTheWorkOfNow(t *testing.T) {
	workspace, _, connection, _ := openWorkspace(t)
	stageChange(connection.Active())
	service := connections.NewService(workspace)
	if !service.HasQuitQuestion() {
		t.Error("the quit has no question with a staged change")
	}
	first := service.Quit()
	if first.Question == nil {
		t.Fatalf("the quit returned %+v", first)
	}

	connection.Active().DiscardChanges()
	workspace.KeepUnsavedProfile(buildUnsavedProfile("shop"))
	second := service.Quit()

	if second.Question == nil || second.Question.Topic != connections.SaveProfilesTopic {
		t.Fatalf("the second quit returned %+v, wanted the question about the connection", second)
	}
	if outcome := workspace.Answer(first.Question.ID, app.Answer{Choice: app.AnswerYes}); outcome.Done {
		t.Errorf("an answer to the first question returned %+v", outcome)
	}
}

func TestQuitAsksAboutStagedChanges(t *testing.T) {
	workspace, _, connection, _ := openWorkspace(t)
	stageChange(connection.Active())
	service := connections.NewService(workspace)

	asked := service.Quit()
	if asked.Question == nil || asked.Question.Connection != 0 {
		t.Fatalf("the quit returned %+v, wanted a question of the workspace", asked)
	}
	if yes, _ := asked.Question.FindChoice(app.AnswerYes); yes.Label != "quit and discard" {
		t.Errorf("the yes answer reads %q", yes.Label)
	}
	if _, commits := asked.Question.FindChoice(app.AnswerCommit); commits {
		t.Error("the question offers a commit without an open transaction")
	}
	if kept := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerNo}); kept.Done {
		t.Error("a no ended the client")
	}
	asked = service.Quit()
	if kept := workspace.Answer(asked.Question.ID, app.Answer{}); kept.Done {
		t.Error("an empty answer ended the client")
	}
	asked = service.Quit()
	if quit := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes}); !quit.Done {
		t.Errorf("a yes returned %+v", quit)
	}
}

func TestQuitCommitsTheOpenTransactions(t *testing.T) {
	workspace, _, _, session := openWorkspace(t)
	session.transaction = db.TransactionOpen

	asked := connections.NewService(workspace).Quit()
	if yes, _ := asked.Question.FindChoice(app.AnswerYes); yes.Label != "roll back and quit" {
		t.Errorf("the yes answer reads %q", yes.Label)
	}
	if _, commits := asked.Question.FindChoice(app.AnswerCommit); !commits {
		t.Fatal("the question offers no commit")
	}
	quit := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerCommit})

	if !quit.Done || !session.committed.Load() {
		t.Errorf("the commit returned %+v", quit)
	}
}

func TestQuitStaysWhenACommitFails(t *testing.T) {
	workspace, _, _, session := openWorkspace(t)
	session.transaction = db.TransactionOpen
	session.commitErr = errors.New("serialization failure")

	asked := connections.NewService(workspace).Quit()
	quit := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerCommit})

	if quit.Done || !strings.HasPrefix(quit.Problem, "commit failed") {
		t.Errorf("the commit returned %+v", quit)
	}
}

func writeFile(t *testing.T, name, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestQuitAsksAboutUnsavedFiles(t *testing.T) {
	for _, test := range []struct {
		choice string
		done   bool
		text   string
	}{
		{connections.AnswerSaveFiles, true, "select 9"},
		{connections.AnswerDiscardFiles, true, "select 1"},
		{connections.AnswerCancel, false, "select 1"},
		{"", false, "select 1"},
	} {
		t.Run(test.choice, func(t *testing.T) {
			workspace, _, connection, _ := openWorkspace(t)
			path := writeFile(t, "orders.sql", "select 1")
			connection.OpenFileTab(path, "select 1").Editor.SetTextWithCaret("select 9", 0)
			service := connections.NewService(workspace)
			if !service.HasQuitQuestion() {
				t.Error("the quit has no question with an unsaved file")
			}

			asked := service.Quit()
			if asked.Question == nil || asked.Question.Body != "orders.sql has unsaved changes." {
				t.Fatalf("the quit returned %+v", asked)
			}
			quit := workspace.Answer(asked.Question.ID, app.Answer{Choice: test.choice})

			if quit.Done != test.done {
				t.Errorf("the answer returned %+v", quit)
			}
			if text, _ := os.ReadFile(path); string(text) != test.text {
				t.Errorf("the file holds %q, wanted %q", text, test.text)
			}
		})
	}
}

func TestQuitStaysWhenAFileCannotBeWritten(t *testing.T) {
	workspace, _, connection, _ := openWorkspace(t)
	path := filepath.Join(writeFile(t, "blocked", "not a directory"), "orders.sql")
	connection.OpenFileTab(path, "select 1").Editor.SetTextWithCaret("select 9", 0)

	asked := connections.NewService(workspace).Quit()
	quit := workspace.Answer(asked.Question.ID, app.Answer{Choice: connections.AnswerSaveFiles})

	if quit.Done || quit.Problem == "" {
		t.Errorf("the answer returned %+v", quit)
	}
}

func TestQuitAsksAboutUnsavedFilesAfterTheStagedChanges(t *testing.T) {
	workspace, _, connection, _ := openWorkspace(t)
	path := writeFile(t, "orders.sql", "select 1")
	tab := connection.OpenFileTab(path, "select 1")
	tab.Editor.SetTextWithCaret("select 9", 0)
	stageChange(tab)

	asked := connections.NewService(workspace).Quit()
	if asked.Question == nil || asked.Question.Kind != app.ConfirmQuestion {
		t.Fatalf("the quit returned %+v, wanted the question about the staged change", asked)
	}
	files := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})
	if files.Question == nil || files.Question.Kind != app.ChoiceQuestion {
		t.Fatalf("the answer returned %+v, wanted the question about the file", files)
	}
	quit := workspace.Answer(files.Question.ID, app.Answer{Choice: connections.AnswerSaveFiles})

	if !quit.Done {
		t.Errorf("the answer returned %+v", quit)
	}
	if text, _ := os.ReadFile(path); string(text) != "select 9" {
		t.Errorf("the file holds %q", text)
	}
}

func useConfigFile(t *testing.T) string {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := cfg.ResolveConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# a config file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func buildUnsavedProfile(name string) cfg.Profile {
	return cfg.Profile{
		Name: name, Engine: core.EnginePostgres, Host: "db.internal", Port: 5432,
		Database: name, User: "ada", Environment: cfg.EnvironmentDev,
		AccessMode: cfg.AccessWrite, PageSize: cfg.DefaultPageSize,
	}
}

func TestQuitSavesTheUnsavedConnections(t *testing.T) {
	path := useConfigFile(t)
	workspace := app.NewWorkspace()
	workspace.SetConfig(cfg.LoadedConfig{Profiles: []cfg.Profile{buildUnsavedProfile("shop")}})
	workspace.KeepUnsavedProfile(buildUnsavedProfile("shop"))
	saved := make(chan cfg.Profile, 1)
	defer workspace.Subscribe(func(event app.Event) {
		if held, ok := event.(app.ProfileSaved); ok {
			saved <- held.Profile
		}
	})()

	asked := connections.NewService(workspace).Quit()
	if asked.Question == nil || asked.Question.Topic != connections.SaveProfilesTopic {
		t.Fatalf("the quit returned %+v", asked)
	}
	quit := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})

	if !quit.Done || len(workspace.ListUnsavedProfiles()) != 0 {
		t.Errorf("the answer returned %+v", quit)
	}
	select {
	case profile := <-saved:
		if profile.Name != "shop" || !profile.InConfigFile {
			t.Errorf("the event holds %+v", profile)
		}
	case <-time.After(2 * time.Second):
		t.Error("no event reports the saved connection")
	}
	if profiles := cfg.LoadConfig(path).Profiles; len(profiles) != 1 || profiles[0].Name != "shop" {
		t.Errorf("the file holds %v", profiles)
	}
	if listed := workspace.ListProfiles(); len(listed) != 1 || !listed[0].InConfigFile || listed[0].Password != "" {
		t.Errorf("the picker holds %+v, wanted the saved profile", listed)
	}
}

func TestQuitWithoutSavingWritesNothing(t *testing.T) {
	path := useConfigFile(t)
	workspace := app.NewWorkspace()
	workspace.KeepUnsavedProfile(buildUnsavedProfile("shop"))

	asked := connections.NewService(workspace).Quit()
	quit := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerNo})

	if !quit.Done || len(cfg.LoadConfig(path).Profiles) != 0 {
		t.Errorf("the answer returned %+v", quit)
	}
}

func TestQuitStaysWhenTheConfigFileCannotBeWritten(t *testing.T) {
	blocked := writeFile(t, "blocked", "not a directory")
	t.Setenv("XDG_CONFIG_HOME", blocked)
	workspace := app.NewWorkspace()
	workspace.KeepUnsavedProfile(buildUnsavedProfile("shop"))
	workspace.KeepUnsavedProfile(buildUnsavedProfile("ledger"))

	asked := connections.NewService(workspace).Quit()
	if !strings.Contains(asked.Question.Body, "2 connections") {
		t.Errorf("the question reads %q", asked.Question.Body)
	}
	quit := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})

	if quit.Done || !strings.Contains(quit.Problem, "shop") || len(workspace.ListUnsavedProfiles()) != 2 {
		t.Errorf("the answer returned %+v", quit)
	}
}

func TestQuitCancelledKeepsTheClient(t *testing.T) {
	workspace := app.NewWorkspace()
	workspace.KeepUnsavedProfile(buildUnsavedProfile("shop"))

	asked := connections.NewService(workspace).Quit()
	if quit := workspace.Answer(asked.Question.ID, app.Answer{}); quit.Done {
		t.Errorf("a cancel returned %+v", quit)
	}
}
