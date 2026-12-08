package files_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/files"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db/engines"
)

func openWorkspace(t *testing.T) (*app.Workspace, int, *app.Connection) {
	t.Helper()
	database := writeFile(t, "files.db", "")
	profile := cfg.Profile{
		Name: "files", Engine: core.EngineSqlite, Database: database,
		AccessMode: cfg.AccessWrite, PageSize: 100, Autocommit: true,
	}
	session, err := engines.CreateAdapters().Open(context.Background(), profile, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	workspace := app.NewWorkspace()
	connection := app.NewConnection(session, nil, false)
	return workspace, workspace.AddConnection(connection), connection
}

func writeFile(t *testing.T, name, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func TestOpenFileBindsAQueryTabToTheFile(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	path := writeFile(t, "orders.sql", "select 1")

	opened := files.NewService(workspace).OpenFile(id, path)

	if opened.Problem != "" || opened.Name != "orders.sql" || opened.Text != "select 1" {
		t.Fatalf("the open returned %+v", opened)
	}
	tab := connection.Active()
	if tab.ID != opened.Tab || tab.File != path || tab.Editor.Text != "select 1" {
		t.Errorf("the tab on show is %d bound to %q with %q", tab.ID, tab.File, tab.Editor.Text)
	}
}

func TestOpenFileBringsAnOpenFileForward(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	service := files.NewService(workspace)
	path := writeFile(t, "orders.sql", "select 1")
	first := service.OpenFile(id, path)
	connection.OpenQueryTab("select 2")
	count := len(connection.Tabs)

	second := service.OpenFile(id, path)

	if second.Tab != first.Tab || len(connection.Tabs) != count {
		t.Errorf("the second open returned tab %d with %d tabs, wanted tab %d and %d tabs",
			second.Tab, len(connection.Tabs), first.Tab, count)
	}
	if connection.Active().ID != first.Tab {
		t.Error("the tab of the file is not on show")
	}
}

func TestOpenFileReportsAFileThatCannotBeRead(t *testing.T) {
	workspace, id, connection := openWorkspace(t)

	opened := files.NewService(workspace).OpenFile(id, filepath.Join(t.TempDir(), "none.sql"))

	if opened.Problem == "" {
		t.Error("a missing file was opened")
	}
	if len(connection.Tabs) != 1 {
		t.Errorf("%d tabs are open, wanted 1", len(connection.Tabs))
	}
}

func TestSaveFileWritesTheBoundFile(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	service := files.NewService(workspace)
	path := writeFile(t, "orders.sql", "select 1")
	tab := connection.OpenFileTab(path, "select 1")
	tab.Editor.SetTextWithCaret("select 2", 0)

	saved := service.SaveFile(id, tab.ID)

	if !saved.Done || saved.Question != nil || saved.Notice == "" {
		t.Fatalf("the save returned %+v", saved)
	}
	if text := readFile(t, path); text != "select 2" {
		t.Errorf("the file holds %q", text)
	}
	if tab.HasUnsavedFile() {
		t.Error("the tab still has unsaved changes")
	}
}

func TestSaveFileAsksForThePathOfATabWithoutAFile(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	tab := connection.Active()
	tab.Editor.SetTextWithCaret("select 3", 0)

	asked := files.NewService(workspace).SaveFile(id, tab.ID)

	if asked.Question == nil || asked.Question.Kind != app.FormQuestion {
		t.Fatalf("the save returned %+v, wanted a question for the path", asked)
	}
	field, found := asked.Question.FindField(files.PathField)
	if !found || filepath.Base(field.Value) != "query.sql" {
		t.Errorf("the path field is %+v", field)
	}
	path := filepath.Join(t.TempDir(), "new.sql")
	saved := workspace.Answer(asked.Question.ID, app.Answer{
		Choice: app.AnswerYes, Values: map[string]string{files.PathField: path}})
	if !saved.Done {
		t.Fatalf("the answer returned %+v", saved)
	}
	if text := readFile(t, path); text != "select 3" || tab.File != path {
		t.Errorf("the file holds %q and the tab is bound to %q", text, tab.File)
	}
}

func TestSaveFileWithAnEmptyPathWritesNothing(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	tab := connection.Active()

	asked := files.NewService(workspace).SaveFile(id, tab.ID)
	answered := workspace.Answer(asked.Question.ID, app.Answer{})

	if answered.Done || answered.Problem != "" || tab.File != "" {
		t.Errorf("a cancelled save returned %+v and bound %q", answered, tab.File)
	}
}

func TestSaveFileWithACancelWritesNothing(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	tab := connection.Active()
	path := filepath.Join(t.TempDir(), "new.sql")

	asked := files.NewService(workspace).SaveFile(id, tab.ID)
	answered := workspace.Answer(asked.Question.ID, app.Answer{Values: map[string]string{files.PathField: path}})

	if answered.Done || tab.File != "" {
		t.Errorf("a cancelled save returned %+v and bound %q", answered, tab.File)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("a cancelled save wrote the file")
	}
}

// buildBlockedPath returns a path under a file. A write to the path fails.
func buildBlockedPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(writeFile(t, "blocked", "not a directory"), "orders.sql")
}

func TestSaveFileReportsAFileThatCannotBeWritten(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	path := buildBlockedPath(t)
	tab := connection.OpenFileTab(path, "select 1")
	tab.Editor.SetTextWithCaret("select 2", 0)

	saved := files.NewService(workspace).SaveFile(id, tab.ID)

	if saved.Done || saved.Problem == "" {
		t.Errorf("the save returned %+v", saved)
	}
	if !tab.HasUnsavedFile() {
		t.Error("the tab lost its unsaved changes")
	}
}

func TestSaveFileAsReportsAPathThatCannotBeWritten(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	tab := connection.Active()
	tab.Editor.SetTextWithCaret("select 3", 0)

	asked := files.NewService(workspace).SaveFileAs(id, tab.ID)
	saved := workspace.Answer(asked.Question.ID, app.Answer{
		Choice: app.AnswerYes, Values: map[string]string{files.PathField: buildBlockedPath(t)}})

	if saved.Done || saved.Problem == "" || tab.File != "" {
		t.Errorf("the answer returned %+v and bound %q", saved, tab.File)
	}
}

func TestSaveFileAsAsksEvenForABoundTab(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	path := writeFile(t, "orders.sql", "select 1")
	tab := connection.OpenFileTab(path, "select 1")

	asked := files.NewService(workspace).SaveFileAs(id, tab.ID)

	if asked.Question == nil {
		t.Fatal("the save as asked nothing")
	}
	if field, _ := asked.Question.FindField(files.PathField); field.Value != path {
		t.Errorf("the path field holds %q, wanted the bound file", field.Value)
	}
}

func TestSaveFileRefusesATabWithoutAQuery(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	tab := connection.Active()
	tab.Kind = app.TabNotebook

	saved := files.NewService(workspace).SaveFile(id, tab.ID)

	if saved.Notice != app.NoQueryTab || saved.Question != nil {
		t.Errorf("the save returned %+v", saved)
	}
}

func TestSaveFileAsksBeforeItWritesOverAnotherFile(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	tab := connection.Active()
	tab.Editor.SetTextWithCaret("select 4", 0)
	path := writeFile(t, "old.sql", "select 1")

	asked := files.NewService(workspace).SaveFile(id, tab.ID)
	overwrite := workspace.Answer(asked.Question.ID, app.Answer{
		Choice: app.AnswerYes, Values: map[string]string{files.PathField: path}})
	if overwrite.Question == nil || overwrite.Question.Topic != app.OverwriteTopic {
		t.Fatalf("the answer returned %+v, wanted the overwrite question", overwrite)
	}
	if text := readFile(t, path); text != "select 1" {
		t.Fatalf("the file holds %q before the overwrite answer", text)
	}
	if kept := workspace.Answer(overwrite.Question.ID, app.Answer{Choice: app.AnswerNo}); kept.Done {
		t.Errorf("a no returned %+v", kept)
	}
	if text := readFile(t, path); text != "select 1" {
		t.Errorf("a no wrote %q", text)
	}
}
