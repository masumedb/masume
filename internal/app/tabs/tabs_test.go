package tabs_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/edits"
	"github.com/masumedb/masume/internal/app/run"
	"github.com/masumedb/masume/internal/app/tabs"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/db/engines"
)

func writeFile(t *testing.T, name, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// openWorkspace returns a workspace with one SQLite connection of two query tabs, each on
// a session of its own.
func openWorkspace(t *testing.T) (*app.Workspace, int, *app.Connection) {
	t.Helper()
	profile := cfg.Profile{
		Name: "tabs", Engine: core.EngineSqlite, Database: writeFile(t, "tabs.db", ""),
		AccessMode: cfg.AccessWrite, PageSize: 100, Autocommit: true,
	}
	adapters := engines.CreateAdapters()
	session, err := adapters.Open(context.Background(), profile, "")
	if err != nil {
		t.Fatal(err)
	}
	connection := app.NewConnection(session, nil, false)
	connection.OpenTabSession = func(ctx context.Context) (db.Session, error) {
		return adapters.Open(ctx, profile, "")
	}
	connection.Tabs = append(connection.Tabs, app.NewQueryTab(100, "select 2"))
	t.Cleanup(func() {
		for _, held := range connection.TakeTabSessions() {
			_ = held.Close()
		}
		_ = session.Close()
	})
	workspace := app.NewWorkspace()
	return workspace, workspace.AddConnection(connection), connection
}

func stageChange(tab *app.Tab) {
	tab.Pending = core.NewPendingChanges()
	tab.Pending.DeletedRows[0] = true
}

func TestCloseTabClosesATabWithNoWork(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	tab := connection.Tabs[1]

	closed := tabs.NewService(workspace).CloseTab(id, tab.ID)

	if !closed.Done || closed.Question != nil {
		t.Fatalf("the close returned %+v", closed)
	}
	if connection.IndexOfTab(tab.ID) >= 0 || len(connection.Tabs) != 1 {
		t.Errorf("the tab is still open among %d tabs", len(connection.Tabs))
	}
}

func TestCloseTabGivesTheLastTabWayToANewTab(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	service := tabs.NewService(workspace)
	service.CloseTab(id, connection.Tabs[1].ID)
	last := connection.Tabs[0]

	closed := service.CloseTab(id, last.ID)

	if !closed.Done || len(connection.Tabs) != 1 || connection.Tabs[0] == last {
		t.Errorf("the close returned %+v with %d tabs", closed, len(connection.Tabs))
	}
}

func TestCloseTabAsksAboutAnUnsavedFileAndSaves(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	path := writeFile(t, "orders.sql", "select 1")
	tab := connection.OpenFileTab(path, "select 1")
	tab.Editor.SetTextWithCaret("select 9", 0)

	asked := tabs.NewService(workspace).CloseTab(id, tab.ID)
	if asked.Question == nil || asked.Question.Kind != app.ChoiceQuestion {
		t.Fatalf("the close returned %+v, wanted a question", asked)
	}
	closed := workspace.Answer(asked.Question.ID, app.Answer{Choice: tabs.AnswerSave})

	if !closed.Done || closed.Notice == "" {
		t.Fatalf("the answer returned %+v", closed)
	}
	if text, _ := os.ReadFile(path); string(text) != "select 9" {
		t.Errorf("the file holds %q", text)
	}
	if connection.IndexOfTab(tab.ID) >= 0 {
		t.Error("the tab is still open")
	}
}

func TestCloseTabDiscardsAnUnsavedFile(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	path := writeFile(t, "orders.sql", "select 1")
	tab := connection.OpenFileTab(path, "select 1")
	tab.Editor.SetTextWithCaret("select 9", 0)

	asked := tabs.NewService(workspace).CloseTab(id, tab.ID)
	closed := workspace.Answer(asked.Question.ID, app.Answer{Choice: tabs.AnswerDiscard})

	if !closed.Done || connection.IndexOfTab(tab.ID) >= 0 {
		t.Errorf("the answer returned %+v", closed)
	}
	if text, _ := os.ReadFile(path); string(text) != "select 1" {
		t.Errorf("the file holds %q", text)
	}
}

func TestCloseTabKeepsAnUnsavedFileOnCancel(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	tab := connection.OpenFileTab(writeFile(t, "orders.sql", "select 1"), "select 1")
	tab.Editor.SetTextWithCaret("select 9", 0)

	asked := tabs.NewService(workspace).CloseTab(id, tab.ID)
	kept := workspace.Answer(asked.Question.ID, app.Answer{Choice: tabs.AnswerCancel})

	if kept.Done || connection.IndexOfTab(tab.ID) < 0 {
		t.Errorf("the cancel returned %+v", kept)
	}
}

func TestCloseTabKeepsTheTabWhenTheFileCannotBeWritten(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	path := filepath.Join(writeFile(t, "blocked", "not a directory"), "orders.sql")
	tab := connection.OpenFileTab(path, "select 1")
	tab.Editor.SetTextWithCaret("select 9", 0)

	asked := tabs.NewService(workspace).CloseTab(id, tab.ID)
	kept := workspace.Answer(asked.Question.ID, app.Answer{Choice: tabs.AnswerSave})

	if kept.Done || kept.Problem == "" || connection.IndexOfTab(tab.ID) < 0 {
		t.Errorf("the answer returned %+v", kept)
	}
}

func TestCloseTabAsksAboutStagedChangesAfterTheFile(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	tab := connection.OpenFileTab(writeFile(t, "orders.sql", "select 1"), "select 1")
	tab.Editor.SetTextWithCaret("select 9", 0)
	stageChange(tab)

	asked := tabs.NewService(workspace).CloseTab(id, tab.ID)
	if asked.Question == nil || asked.Question.Body != "orders.sql has unsaved changes." {
		t.Fatalf("the close returned %+v, wanted the question about the file", asked)
	}
	next := workspace.Answer(asked.Question.ID, app.Answer{Choice: tabs.AnswerDiscard})
	if next.Question == nil || len(next.Question.Choices) != 3 || next.Question.Choices[0].ID != tabs.AnswerApply {
		t.Fatalf("the answer returned %+v, wanted the question about the staged change", next)
	}
	closed := workspace.Answer(next.Question.ID, app.Answer{Choice: tabs.AnswerDiscard})

	if !closed.Done || connection.IndexOfTab(tab.ID) >= 0 {
		t.Errorf("the answer returned %+v", closed)
	}
}

func TestCloseTabAsksAboutAnOpenTransactionAfterTheFile(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	path := writeFile(t, "orders.sql", "select 1")
	tab := connection.OpenFileTab(path, "select 1")
	tab.Editor.SetTextWithCaret("select 9", 0)
	if err := connection.ResolveTabSession(tab).BeginTransaction(context.Background()); err != nil {
		t.Fatal(err)
	}

	asked := tabs.NewService(workspace).CloseTab(id, tab.ID)
	next := workspace.Answer(asked.Question.ID, app.Answer{Choice: tabs.AnswerSave})
	if next.Question == nil || next.Question.Kind != app.ConfirmQuestion {
		t.Fatalf("the answer returned %+v, wanted the question about the transaction", next)
	}
	if text, _ := os.ReadFile(path); string(text) != "select 9" {
		t.Errorf("the file holds %q", text)
	}
	closed := workspace.Answer(next.Question.ID, app.Answer{Choice: app.AnswerYes})

	if !closed.Done || connection.IndexOfTab(tab.ID) >= 0 {
		t.Errorf("the answer returned %+v", closed)
	}
}

func TestCloseTabKeepsTheTabOnAnEmptyAnswer(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	service := tabs.NewService(workspace)
	file := connection.OpenFileTab(writeFile(t, "orders.sql", "select 1"), "select 1")
	file.Editor.SetTextWithCaret("select 9", 0)
	staged := connection.Tabs[1]
	stageChange(staged)
	open := connection.OpenQueryTab("select 3")
	if err := connection.ResolveTabSession(open).BeginTransaction(context.Background()); err != nil {
		t.Fatal(err)
	}

	for _, tab := range []*app.Tab{file, staged, open} {
		asked := service.CloseTab(id, tab.ID)
		if asked.Question == nil {
			t.Fatalf("the close of tab %d returned %+v, wanted a question", tab.ID, asked)
		}
		kept := workspace.Answer(asked.Question.ID, app.Answer{})
		if kept.Done || connection.IndexOfTab(tab.ID) < 0 {
			t.Errorf("an empty answer for tab %d returned %+v", tab.ID, kept)
		}
	}
}

func TestCloseTabAsksAboutStagedChangesAndDiscards(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	tab := connection.Tabs[1]
	stageChange(tab)

	asked := tabs.NewService(workspace).CloseTab(id, tab.ID)
	if asked.Question == nil || len(asked.Question.Choices) != 3 {
		t.Fatalf("the close returned %+v, wanted a question of three answers", asked)
	}
	closed := workspace.Answer(asked.Question.ID, app.Answer{Choice: tabs.AnswerDiscard})

	if !closed.Done || connection.IndexOfTab(tab.ID) >= 0 {
		t.Errorf("the answer returned %+v", closed)
	}
	if core.CountChanges(tab.Pending) != 0 {
		t.Error("the staged changes were kept")
	}
}

func TestCloseTabKeepsTheTabWhenTheApplyIsRefused(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	tab := connection.Tabs[1]
	stageChange(tab)

	asked := tabs.NewService(workspace).CloseTab(id, tab.ID)
	applied := workspace.Answer(asked.Question.ID, app.Answer{Choice: tabs.AnswerApply})

	if applied.Problem == "" || applied.Done {
		t.Errorf("the answer returned %+v", applied)
	}
	if connection.IndexOfTab(tab.ID) < 0 || core.CountChanges(tab.Pending) != 1 {
		t.Error("the tab closed before its changes were written")
	}
}

func TestCloseTabAppliesTheStagedChangesAndCloses(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	ctx := context.Background()
	for _, written := range []string{
		"create table items (id integer primary key, name text)", "insert into items values (1, 'a'), (2, 'b')",
	} {
		if _, err := connection.Session.RunQuery(ctx, written, 0, nil); err != nil {
			t.Fatal(err)
		}
	}
	tables, err := connection.Session.ListTables(ctx)
	if err != nil {
		t.Fatal(err)
	}
	connection.Catalog.Tables = tables
	tab := connection.Tabs[1]
	tab.Editor.SetTextWithCaret("select * from items order by id", 0)
	if read := run.NewService(workspace).Run(id, tab.ID); !read.Done {
		t.Fatalf("the read returned %+v", read)
	}
	if staged := edits.NewService(workspace).ToggleDelete(id, tab.ID, []int{0}, nil); !staged.Done {
		t.Fatalf("the stage returned %+v", staged)
	}

	asked := tabs.NewService(workspace).CloseTab(id, tab.ID)
	if asked.Question == nil {
		t.Fatalf("the close returned %+v", asked)
	}
	planned := workspace.Answer(asked.Question.ID, app.Answer{Choice: tabs.AnswerApply})
	if planned.Question == nil || planned.Question.Kind != app.WritePlanQuestion {
		t.Fatalf("the apply returned %+v", planned)
	}
	closed := workspace.Answer(planned.Question.ID, app.Answer{Choice: app.AnswerYes})

	if !closed.Done || connection.IndexOfTab(tab.ID) >= 0 {
		t.Errorf("the answer returned %+v", closed)
	}
	left, err := connection.Session.RunQuery(ctx, "select count(*) from items", 100, nil)
	if err != nil || len(left.Rows) != 1 || core.FormatCell(left.Rows[0][0], "") != "1" {
		t.Errorf("the table holds %v rows, %v", left.Rows, err)
	}
}

func TestCloseTabKeepsStagedChangesOnCancel(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	tab := connection.Tabs[1]
	stageChange(tab)

	asked := tabs.NewService(workspace).CloseTab(id, tab.ID)
	kept := workspace.Answer(asked.Question.ID, app.Answer{Choice: tabs.AnswerCancel})

	if kept.Done || connection.IndexOfTab(tab.ID) < 0 || core.CountChanges(tab.Pending) != 1 {
		t.Errorf("the cancel returned %+v", kept)
	}
}

func TestCloseTabAsksAboutAnOpenTransactionAndRollsBack(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	tab := connection.Tabs[1]
	session := connection.ResolveTabSession(tab)
	ctx := context.Background()
	if _, err := session.RunQuery(ctx, "create table entries (id integer primary key)", 100, nil); err != nil {
		t.Fatal(err)
	}
	if err := session.BeginTransaction(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := session.RunQuery(ctx, "insert into entries values (1)", 100, nil); err != nil {
		t.Fatal(err)
	}

	asked := tabs.NewService(workspace).CloseTab(id, tab.ID)
	if asked.Question == nil || asked.Question.Kind != app.ConfirmQuestion || !asked.Question.Destructive {
		t.Fatalf("the close returned %+v, wanted a destructive confirm question", asked)
	}
	closed := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})

	if !closed.Done || connection.IndexOfTab(tab.ID) >= 0 {
		t.Errorf("the answer returned %+v", closed)
	}
}

func TestCloseTabKeepsAnOpenTransactionOnNo(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	tab := connection.Tabs[1]
	if err := connection.ResolveTabSession(tab).BeginTransaction(context.Background()); err != nil {
		t.Fatal(err)
	}

	asked := tabs.NewService(workspace).CloseTab(id, tab.ID)
	kept := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerNo})

	if kept.Done || connection.IndexOfTab(tab.ID) < 0 {
		t.Errorf("the answer returned %+v", kept)
	}
}
