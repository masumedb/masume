package results_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/results"
	"github.com/masumedb/masume/internal/app/run"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db/engines"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/query/result"
)

// openResult returns a workspace with one SQLite connection whose first tab read the table
// items, of a parent kinds and a secret column.
func openResult(t *testing.T) (*app.Workspace, int, *app.Connection, *app.Tab) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "results.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	profile := cfg.Profile{
		Name: "results", Engine: core.EngineSqlite, Database: path,
		AccessMode: cfg.AccessWrite, PageSize: 100, Autocommit: true, WritePlan: cfg.PlanOff,
	}
	adapters := engines.CreateAdapters()
	ctx := context.Background()
	setup, err := adapters.Open(ctx, profile, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, written := range []string{
		"create table kinds (id integer primary key, label text)",
		"insert into kinds values (1, 'tool'), (2, 'toy')",
		"create table items (id integer primary key, name text, kind integer references kinds(id), password text)",
		"insert into items values (1, 'saw', 1, 'x1'), (2, 'ball', 2, 'x2'), (3, 'axe', 1, 'x3')",
	} {
		if _, err := setup.RunQuery(ctx, written, 0, nil); err != nil {
			t.Fatal(err)
		}
	}
	_ = setup.Close()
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
	t.Cleanup(func() { _ = session.Close() })
	workspace := app.NewWorkspace()
	id := workspace.AddConnection(connection)
	tab := connection.Tabs[0]
	tab.Editor.SetTextWithCaret("select * from items", 0)
	if read := run.NewService(workspace).Run(id, tab.ID); !read.Done {
		t.Fatalf("the read returned %+v", read)
	}
	return workspace, id, connection, tab
}

// readNames returns the names of the shown rows of the result on show.
func readNames(service *results.Service, id, tabID int) string {
	view := service.ReadRows(id, tabID, 0, 100)
	names := []string{}
	for _, row := range view.Rows {
		names = append(names, row[1].(string))
	}
	return strings.Join(names, ",")
}

func TestResultViewHoldsTheColumnsAndTheFirstRows(t *testing.T) {
	workspace, id, _, tab := openResult(t)

	view := results.NewService(workspace).ReadResult(id, tab.ID)

	if len(view.Columns) != 4 || !view.Columns[0].Numeric || !view.Columns[3].Masked || view.Columns[1].Masked {
		t.Errorf("the columns are %+v", view.Columns)
	}
	if view.Rows.Total != 3 || len(view.Rows.Indexes) != 3 || view.Count != "3 rows" {
		t.Errorf("the rows are %+v", view.Rows)
	}
	if view.Rows.Rows[0][3] == "x1" {
		t.Error("the masked value is shown")
	}
}

func TestSortColumnReadsTheTabInOrder(t *testing.T) {
	workspace, id, _, tab := openResult(t)
	service := results.NewService(workspace)

	if sorted := service.SortColumn(id, tab.ID, "name", false); !sorted.Done {
		t.Fatalf("the sort returned %+v", sorted)
	}

	if names := readNames(service, id, tab.ID); names != "axe,ball,saw" {
		t.Errorf("the rows are %s", names)
	}
	if rewrite := service.ReadRewrite(id, tab.ID); len(rewrite.Sorts) != 1 || rewrite.Sorts[0].Column != "name" {
		t.Errorf("the rewrite is %+v", rewrite)
	}
}

func TestFilterByCellAsksAboutStagedChanges(t *testing.T) {
	workspace, id, _, tab := openResult(t)
	service := results.NewService(workspace)
	tab.StageChange(func(pending *core.PendingChanges) { pending.DeletedRows[0] = true })

	asked := service.FilterByCell(id, tab.ID, 0, 2, false)
	if asked.Question == nil {
		t.Fatalf("the filter returned %+v", asked)
	}
	filtered := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})

	if !filtered.Done || readNames(service, id, tab.ID) != "saw,axe" {
		t.Errorf("the filter returned %+v with %s", filtered, readNames(service, id, tab.ID))
	}
}

func TestNoToTheDiscardQuestionKeepsTheFilterAndTheChanges(t *testing.T) {
	workspace, id, _, tab := openResult(t)
	service := results.NewService(workspace)
	tab.StageChange(func(pending *core.PendingChanges) { pending.DeletedRows[0] = true })

	asked := service.FilterByCell(id, tab.ID, 0, 2, false)
	if asked.Question == nil {
		t.Fatalf("the filter returned %+v", asked)
	}
	kept := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerNo})

	if kept.Done || len(tab.Filter) != 0 || core.CountChanges(tab.Pending) != 1 ||
		readNames(service, id, tab.ID) != "saw,ball,axe" {
		t.Errorf("the no returned %+v with %s", kept, readNames(service, id, tab.ID))
	}
}

func TestFilterWhereReplacesTheConditionAndClearRemovesIt(t *testing.T) {
	workspace, id, _, tab := openResult(t)
	service := results.NewService(workspace)

	service.FilterWhere(id, tab.ID, "id > 1")
	service.FilterWhere(id, tab.ID, "id > 2")
	if names := readNames(service, id, tab.ID); names != "axe" || service.FindWhere(id, tab.ID) != "id > 2" {
		t.Fatalf("the rows are %s", names)
	}
	if cleared := service.ClearRewrites(id, tab.ID); !cleared.Done {
		t.Fatalf("the clear returned %+v", cleared)
	}

	if names := readNames(service, id, tab.ID); names != "saw,ball,axe" {
		t.Errorf("the rows are %s", names)
	}
	if again := service.ClearRewrites(id, tab.ID); again.Notice != format.NoRewriteToClear {
		t.Errorf("the second clear returned %+v", again)
	}
}

func TestScreenFiltersHideLoadedRows(t *testing.T) {
	workspace, id, _, tab := openResult(t)
	service := results.NewService(workspace)

	service.SearchRows(id, tab.ID, "a")
	if names := readNames(service, id, tab.ID); names != "saw,ball,axe" {
		t.Fatalf("the search shows %s", names)
	}
	service.SearchRows(id, tab.ID, "ll")
	view := service.ReadRows(id, tab.ID, 0, 10)
	if view.Total != 1 || view.Indexes[0] != 1 || view.Search != "ll" {
		t.Fatalf("the search shows %+v", view)
	}
	service.ClearScreen(id, tab.ID)
	service.FilterByValues(id, tab.ID, 2, []string{"2"})

	if names := readNames(service, id, tab.ID); names != "ball" {
		t.Errorf("the value filter shows %s", names)
	}
	values := service.ListColumnValues(id, tab.ID, 2)
	if len(values) != 2 || values[0].Kept == values[1].Kept {
		t.Errorf("the values are %+v", values)
	}
}

func TestColumnsAreHiddenMovedAndFrozen(t *testing.T) {
	workspace, id, _, tab := openResult(t)
	service := results.NewService(workspace)

	if hidden := service.HideColumn(id, tab.ID, 0); hidden.Column != 1 || !hidden.Done {
		t.Fatalf("the hide returned %+v", hidden)
	}
	service.MoveColumn(id, tab.ID, 3, -1)
	service.FreezeColumn(id, tab.ID, 2)
	view := service.ReadResult(id, tab.ID)
	if view.Frozen != 1 {
		t.Fatalf("the view is %+v", view)
	}
	if got := view.Order; len(got) != 3 || got[0] != 2 || got[1] != 1 || got[2] != 3 {
		t.Errorf("the order is %v", got)
	}
	if kept := service.ShowColumns(id, tab.ID, 1, nil); kept.Notice != format.KeepOneColumn {
		t.Errorf("the show returned %+v", kept)
	}
}

func TestCopyRangeWritesTheShownCells(t *testing.T) {
	workspace, id, _, tab := openResult(t)
	service := results.NewService(workspace)

	tsv := service.CopyRange(id, tab.ID, results.CopyTSV, 0, 0, 1, 1)
	if tsv.Text != "1\tsaw\n2\tball" || tsv.Rows != 2 {
		t.Errorf("the copy is %+v", tsv)
	}
	csv := service.CopyRange(id, tab.ID, string(result.ExportCSV), 2, 1, 2, 1)
	if !strings.Contains(csv.Text, "axe") || !strings.HasPrefix(csv.Text, "name") {
		t.Errorf("the copy is %+v", csv)
	}
	if outside := service.CopyRange(id, tab.ID, results.CopyTSV, 0, 0, 9, 0); outside.Problem != format.SelectCellsFirst {
		t.Errorf("the copy is %+v", outside)
	}
}

func TestCopyResultWritesInsertsIntoTheSourceTable(t *testing.T) {
	workspace, id, _, tab := openResult(t)

	copied := results.NewService(workspace).CopyResult(id, tab.ID, string(result.ExportInserts))

	if copied.Rows != 3 || !strings.Contains(copied.Text, "insert into") || !strings.Contains(copied.Text, "items") {
		t.Errorf("the copy is %+v", copied)
	}
}

func TestCopyCellAndRow(t *testing.T) {
	workspace, id, _, tab := openResult(t)
	service := results.NewService(workspace)

	if cell := service.CopyCell(id, tab.ID, 1, 1); cell.Text != "ball" {
		t.Errorf("the cell is %+v", cell)
	}
	if row := service.CopyRow(id, tab.ID, 1); !strings.Contains(row.Text, `"name": "ball"`) {
		t.Errorf("the row is %+v", row)
	}
	if values := service.CopyColumnValues(id, tab.ID, 2); !strings.Contains(values.Text, "1") {
		t.Errorf("the values are %+v", values)
	}
}

func TestExportWritesTheFileAndAsksBeforeWritingOverIt(t *testing.T) {
	workspace, id, _, tab := openResult(t)
	service := results.NewService(workspace)
	path := filepath.Join(t.TempDir(), "items.md")

	written := service.Export(id, tab.ID, results.ExportRequest{Path: path, Format: result.ExportMarkdown})
	if !written.Done || written.Notice != format.DescribeExported(3, path) {
		t.Fatalf("the export returned %+v", written)
	}
	text, err := os.ReadFile(path)
	if err != nil || strings.Count(string(text), "\n") != 5 || !strings.Contains(string(text), "| axe |") {
		t.Fatalf("the file holds %q", text)
	}
	asked := service.Export(id, tab.ID, results.ExportRequest{
		Path: path, Format: result.ExportCSV, CSV: result.DefaultCSVOptions(), WholeRead: true,
	})
	if asked.Question == nil {
		t.Fatalf("the second export returned %+v", asked)
	}
	again := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})

	text, _ = os.ReadFile(path)
	if !again.Done || !strings.HasPrefix(string(text), "id,name") {
		t.Errorf("the export returned %+v and wrote %q", again, text)
	}
}

func TestNoToTheOverwriteQuestionKeepsTheFile(t *testing.T) {
	workspace, id, _, tab := openResult(t)
	service := results.NewService(workspace)
	path := filepath.Join(t.TempDir(), "items.csv")
	if err := os.WriteFile(path, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}

	asked := service.Export(id, tab.ID, results.ExportRequest{
		Path: path, Format: result.ExportCSV, CSV: result.DefaultCSVOptions(),
	})
	if asked.Question == nil || asked.Question.Topic != app.OverwriteTopic {
		t.Fatalf("the export returned %+v", asked)
	}
	kept := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerNo})

	if text, _ := os.ReadFile(path); kept.Done || string(text) != "kept" {
		t.Errorf("the no returned %+v and left %q", kept, text)
	}
}

func TestHeaderMarksTheSortOfTheStatement(t *testing.T) {
	workspace, id, _, tab := openResult(t)
	tab.Editor.SetTextWithCaret("select * from items order by name desc", 0)
	if read := run.NewService(workspace).Run(id, tab.ID); !read.Done {
		t.Fatalf("the read returned %+v", read)
	}

	view := results.NewService(workspace).ReadResult(id, tab.ID)

	if view.Columns[1].Sort != "desc" || view.Columns[0].Sort != "" {
		t.Errorf("the columns are %+v", view.Columns)
	}
}

func TestExportNameIsTheTableAndTheMoment(t *testing.T) {
	workspace, id, _, tab := openResult(t)

	view := results.NewService(workspace).ReadExport(id, tab.ID, string(result.ExportInserts))

	if !strings.HasSuffix(view.Name, ".sql") || view.Loaded != 3 {
		t.Errorf("the export is %+v", view)
	}
}

func TestFollowForeignKeyOpensTheFilteredTable(t *testing.T) {
	workspace, id, connection, tab := openResult(t)

	followed := results.NewService(workspace).FollowForeignKey(id, tab.ID, 1, 2)
	if !followed.Done {
		t.Fatalf("the follow returned %+v", followed)
	}

	opened := connection.Active()
	if opened == tab || followed.Tab != opened.ID || opened.Kind != app.TabTable || opened.Table.Name != "kinds" || len(opened.Filter) != 1 {
		t.Fatalf("the active tab is %+v", opened)
	}
	rows := opened.Results.Active().State.Result.Rows
	if len(rows) != 1 || core.FormatCell(rows[0][1], "") != "toy" {
		t.Errorf("the rows are %v", rows)
	}
	if none := results.NewService(workspace).FollowForeignKey(id, tab.ID, 1, 1); none.Notice != format.DescribeNoForeignKey("name") {
		t.Errorf("the follow of a plain column returned %+v", none)
	}
}

func TestToggleMaskingShowsTheValues(t *testing.T) {
	workspace, id, _, tab := openResult(t)
	service := results.NewService(workspace)

	if shown := service.ToggleMasking(id, tab.ID); shown.Notice != format.MaskedShown {
		t.Fatalf("the toggle returned %+v", shown)
	}

	if cell := service.ReadRows(id, tab.ID, 0, 1).Rows[0][3]; cell != "x1" {
		t.Errorf("the cell is %v", cell)
	}
}
