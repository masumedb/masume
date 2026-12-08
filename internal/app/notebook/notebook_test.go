package notebook_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/notebook"
	"github.com/masumedb/masume/internal/app/run"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db/engines"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
)

// openWorkspace returns a workspace with one SQLite connection of one table of two rows.
func openWorkspace(t *testing.T) (*app.Workspace, int, *app.Connection) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shop.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	profile := cfg.Profile{
		Name: "shop", Engine: core.EngineSqlite, Database: path,
		AccessMode: cfg.AccessWrite, PageSize: 100, Autocommit: true, WritePlan: cfg.PlanOff,
	}
	session, err := engines.CreateAdapters().Open(context.Background(), profile, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	for _, written := range []string{
		"create table countries (name text, revenue integer)",
		"insert into countries values ('NL', 10), ('DE', 20)",
	} {
		if _, err := session.RunQuery(context.Background(), written, 0, nil); err != nil {
			t.Fatal(err)
		}
	}
	workspace := app.NewWorkspace()
	connection := app.NewConnection(session, nil, false)
	return workspace, workspace.AddConnection(connection), connection
}

const reviewNotebook = "# review\n\n```sql id=countries\nselect name, revenue from countries\n```\n\n" +
	"```sql id=wipe write=confirm\ndelete from countries\n```\n"

// writeNotebook writes a notebook file into a directory of the test and returns its path.
func writeNotebook(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "review.masume.md")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOpenNotebookReadsTheFileAndReportsTheWriteCells(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	service := notebook.NewService(workspace)
	path := writeNotebook(t, reviewNotebook)

	opened := service.OpenNotebook(id, path, false)

	if !opened.Done || opened.Problem != "" || opened.Tab == 0 {
		t.Fatalf("the open is %+v", opened)
	}
	if opened.Notice != "1 write cell; nothing ran yet" {
		t.Errorf("the notice is %q", opened.Notice)
	}
	if len(opened.Notebook.Cells) != 3 {
		t.Errorf("the open returned %d cells", len(opened.Notebook.Cells))
	}
	view := service.ReadNotebook(id, opened.Tab)
	if len(view.Cells) != 3 || view.Path != path || view.Dirty {
		t.Errorf("the notebook is %+v", view)
	}
	tabs := len(connection.Tabs)
	again := service.OpenNotebook(id, path, false)
	if again.Tab != opened.Tab || len(connection.Tabs) != tabs {
		t.Errorf("a second open made the tab %d of %d tabs", again.Tab, len(connection.Tabs))
	}
	if missing := service.OpenNotebook(id, path+".gone", false); missing.Problem == "" || missing.Done {
		t.Errorf("a missing file opened as %+v", missing)
	}

	broken := writeNotebook(t, "+++\n[run]\non_error = \"later\"\n+++\n\n```sql id=wipe write=confirm\ndelete from countries\n```\n")
	both := service.OpenNotebook(id, broken, true)
	if both.Problem == "" || both.Notice != "1 write cell; nothing ran yet" {
		t.Errorf("a notebook with a problem and a write cell opened as %+v", both.Outcome)
	}
}

func TestSaveNotebookAsksForANameAndWritesTheFile(t *testing.T) {
	workspace, id, _ := openWorkspace(t)
	service := notebook.NewService(workspace)
	opened := service.NewNotebook(id)
	if opened.Notice != format.NewNotebookOpened {
		t.Errorf("the new notebook says %q", opened.Notice)
	}

	asked := service.SaveNotebook(id, opened.Tab, "")
	if !asked.AskName || asked.Hint == "" || asked.Done {
		t.Fatalf("the save of a new notebook is %+v", asked)
	}
	path := filepath.Join(t.TempDir(), "weekly.masume.md")
	saved := service.SaveNotebook(id, opened.Tab, path)
	if !saved.Done || saved.Problem != "" || saved.Notebook.Path != path || saved.Notebook.Dirty {
		t.Fatalf("the save is %+v", saved)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the file was not written: %v", err)
	}
}

func TestRenameNotebookMovesTheFileAndTheTabFollows(t *testing.T) {
	workspace, id, _ := openWorkspace(t)
	service := notebook.NewService(workspace)
	path := writeNotebook(t, reviewNotebook)
	opened := service.OpenNotebook(id, path, false)

	renamed := service.RenameNotebook(path, "earnings")

	if !renamed.Done || renamed.Notice != "renamed to earnings" {
		t.Fatalf("the rename is %+v", renamed)
	}
	if view := service.ReadNotebook(id, opened.Tab); filepath.Base(view.Path) != "earnings.masume.md" {
		t.Errorf("the tab holds %q", view.Path)
	}
	if same := service.RenameNotebook(filepath.Join(filepath.Dir(path), "earnings.masume.md"), "earnings"); same.Done {
		t.Errorf("a rename to the same name did %+v", same)
	}
}

func TestDeleteNotebookAsksFirst(t *testing.T) {
	workspace, id, _ := openWorkspace(t)
	service := notebook.NewService(workspace)
	path := writeNotebook(t, reviewNotebook)

	asked := service.DeleteNotebook(id, path)
	if asked.Question == nil || asked.Question.Topic != notebook.DeleteTopic || !asked.Question.Destructive {
		t.Fatalf("the delete asked %+v", asked)
	}
	if refused := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerNo}); refused.Done {
		t.Errorf("no deleted the file: %+v", refused)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("no removed the file: %v", err)
	}

	asked = service.DeleteNotebook(id, path)
	deleted := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})
	if !deleted.Done || deleted.Notice != "review deleted" {
		t.Errorf("yes answered %+v", deleted)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the file is still there: %v", err)
	}
}

func TestListNotebooksFiltersTheRows(t *testing.T) {
	workspace, _, _ := openWorkspace(t)
	service := notebook.NewService(workspace)
	path := writeNotebook(t, reviewNotebook)
	directory := filepath.Dir(path)

	config := workspace.ReadConfig()
	config.Notebooks.Paths = []string{directory}
	workspace.SetConfig(config)
	listed := service.ListNotebooks("")
	found := false
	for _, entry := range listed {
		if entry.Path == path {
			found = entry.Name == "review" && strings.Contains(entry.Detail, "3 cells")
		}
	}
	if !found {
		t.Errorf("the list is %+v", listed)
	}
	if kept := service.ListNotebooks("nothing-matches"); len(kept) != 0 {
		t.Errorf("the filter kept %+v", kept)
	}
}

func TestAChartCellOpensItsFormAndWritesIt(t *testing.T) {
	workspace, id, _ := openWorkspace(t)
	service := notebook.NewService(workspace)
	opened := service.OpenNotebook(id, writeNotebook(t, reviewNotebook), false)
	service.FocusCell(id, opened.Tab, 1)
	if outcome := run.NewService(workspace).RunNotebook(id, opened.Tab, string(app.RunCell)); outcome.Problem != "" {
		t.Fatalf("the cell did not run: %+v", outcome)
	}

	added := service.RunCellAction(id, opened.Tab, string(keymap.ActionAddCellBelow))
	if added.Follow != string(app.CellFollowAskNewKind) {
		t.Fatalf("the new cell follows %q", added.Follow)
	}
	chosen := service.SetCellKind(id, opened.Tab, app.NewCellKindPrefix+"chart")
	if chosen.Follow != string(app.CellFollowChart) {
		t.Fatalf("the chart kind follows %q", chosen.Follow)
	}
	if edit := service.SetCellEditing(id, opened.Tab, true); edit.Follow != string(app.CellFollowChart) {
		t.Errorf("the edit of a chart cell follows %q", edit.Follow)
	}
	if closed := service.SetChartField(id, opened.Tab, "shape", "line"); len(closed.Fields) != 0 {
		t.Errorf("the edit of a chart cell opened the form %+v", closed)
	}

	service.OpenChartForm(id, opened.Tab)
	service.CloseChartForm(id, opened.Tab)
	if closed := service.SetChartField(id, opened.Tab, "shape", "line"); len(closed.Fields) != 0 {
		t.Errorf("the closed form is %+v", closed)
	}
	form := service.OpenChartForm(id, opened.Tab)
	if len(form.Fields) != 6 || form.Problem != "" {
		t.Fatalf("the form is %+v", form)
	}
	form = service.SetChartField(id, opened.Tab, "shape", "line")
	if form.Fields[3].Value != "line" {
		t.Errorf("the shape is %q", form.Fields[3].Value)
	}
	applied := service.ApplyChartForm(id, opened.Tab)
	if !applied.Done || applied.Problem != "" || !strings.HasPrefix(applied.Notice, "chart of revenue") {
		t.Fatalf("the apply is %+v", applied)
	}
	chart := applied.Notebook.Cells[applied.Notebook.Focused].Chart
	if chart == nil || chart.Shape != "line" || chart.SVG == "" {
		t.Errorf("the chart cell draws %+v", chart)
	}
}

func TestReportAndExportWriteTheRowsOfTheCells(t *testing.T) {
	workspace, id, _ := openWorkspace(t)
	service := notebook.NewService(workspace)
	opened := service.OpenNotebook(id, writeNotebook(t, reviewNotebook), false)
	directory := t.TempDir()

	report := filepath.Join(directory, "review.md")
	if none := service.WriteReport(id, opened.Tab, report); none.Done || none.Notice != app.NoReportRows {
		t.Errorf("a report of no run is %+v", none)
	}
	service.FocusCell(id, opened.Tab, 1)
	run.NewService(workspace).RunNotebook(id, opened.Tab, string(app.RunCell))

	if written := service.WriteReport(id, opened.Tab, report); !written.Done || written.Problem != "" {
		t.Errorf("the report is %+v", written)
	}
	if target := service.ReadExportPath(id, opened.Tab, "csv"); !strings.HasSuffix(target.Path, "-cell-2.csv") {
		t.Errorf("the CSV goes to %q", target.Path)
	}
	if refused := service.WriteExport(id, opened.Tab, filepath.Join(directory, "review.txt"), "", nil); refused.Problem != app.NoExportFormat {
		t.Errorf("an unknown ending is %+v", refused)
	}
	csv := filepath.Join(directory, "rows.csv")
	if written := service.WriteExport(id, opened.Tab, csv, "", nil); !written.Done {
		t.Fatalf("the CSV is %+v", written)
	}
	if text, _ := os.ReadFile(csv); !strings.Contains(string(text), "NL,10") {
		t.Errorf("the CSV holds %q", text)
	}
}
