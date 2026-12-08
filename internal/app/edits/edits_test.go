package edits_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/edits"
	"github.com/masumedb/masume/internal/app/run"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/db/engines"
	"github.com/masumedb/masume/internal/format"
)

// openTable returns a workspace with one SQLite connection whose first tab read the table
// items of three rows.
func openTable(t *testing.T, change func(*cfg.Profile)) (*app.Workspace, int, *app.Connection, *app.Tab) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "edits.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	profile := cfg.Profile{
		Name: "edits", Engine: core.EngineSqlite, Database: path,
		AccessMode: cfg.AccessWrite, PageSize: 100, Autocommit: true, WritePlan: cfg.PlanOff,
	}
	adapters := engines.CreateAdapters()
	ctx := context.Background()
	setup, err := adapters.Open(ctx, profile, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, written := range []string{
		"create table items (id integer primary key, name text)",
		"insert into items values (1, 'a'), (2, 'b'), (3, 'c')",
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
	t.Cleanup(func() { _ = session.Close() })
	workspace := app.NewWorkspace()
	id := workspace.AddConnection(connection)
	tab := connection.Tabs[0]
	tab.Editor.SetTextWithCaret("select * from items order by id", 0)
	if read := run.NewService(workspace).Run(id, tab.ID); !read.Done {
		t.Fatalf("the read returned %+v", read)
	}
	return workspace, id, connection, tab
}

// readNames returns the names of the table items in the order of their ids.
func readNames(t *testing.T, connection *app.Connection) string {
	t.Helper()
	answered, err := connection.Session.RunQuery(context.Background(), "select name from items order by id", 100, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, row := range answered.Rows {
		names = append(names, core.FormatCell(row[0], ""))
	}
	return strings.Join(names, ",")
}

func TestStagedCellIsAppliedAndTheTabReadAgain(t *testing.T) {
	workspace, id, connection, tab := openTable(t, nil)
	service := edits.NewService(workspace)

	staged := service.StageCell(id, tab.ID, 1, 1, edits.CellInput{Text: "B"})
	if !staged.Done || staged.Notice != format.FormatStagedChanges(1) {
		t.Fatalf("the stage returned %+v", staged)
	}
	view := service.ReadEdits(id, tab.ID)
	if !view.Editable || view.Count != 1 || len(view.Edits) != 1 || view.Edits[0].Row != 1 || view.Edits[0].Text != "B" {
		t.Fatalf("the edits read %+v", view)
	}
	review := service.ReviewChanges(id, tab.ID)
	if len(review.Changes) != 1 || !strings.Contains(review.Changes[0].Statement, "'B'") {
		t.Errorf("the review read %+v", review)
	}

	applied := service.ApplyChanges(id, tab.ID)
	if !applied.Done || applied.Problem != "" {
		t.Fatalf("the apply returned %+v", applied)
	}
	if names := readNames(t, connection); names != "a,B,c" {
		t.Errorf("the table holds %s", names)
	}
	if core.CountChanges(tab.Pending) != 0 {
		t.Error("the staged changes were kept")
	}
}

func TestStagingIsRefusedOnAReadOnlyConnection(t *testing.T) {
	workspace, id, _, tab := openTable(t, func(profile *cfg.Profile) { profile.AccessMode = cfg.AccessReadOnly })

	staged := edits.NewService(workspace).ToggleDelete(id, tab.ID, []int{0}, nil)

	if staged.Problem != format.ReadOnlyStaging || core.CountChanges(tab.Pending) != 0 {
		t.Errorf("the stage returned %+v", staged)
	}
}

func TestStagingIsRefusedWithoutOneSourceTable(t *testing.T) {
	workspace, id, _, tab := openTable(t, nil)
	tab.Editor.SetTextWithCaret("select 1 as one", 0)
	if read := run.NewService(workspace).Run(id, tab.ID); !read.Done {
		t.Fatalf("the read returned %+v", read)
	}

	staged := edits.NewService(workspace).StageNewRow(id, tab.ID)

	if staged.Done || staged.Notice != format.NoSourceTable {
		t.Errorf("the stage returned %+v", staged)
	}
}

func TestDuplicateRowLeavesThePrimaryKeyOut(t *testing.T) {
	workspace, id, connection, tab := openTable(t, nil)
	service := edits.NewService(workspace)

	if staged := service.DuplicateRow(id, tab.ID, 0); staged.Notice != format.RowCopyStaged {
		t.Fatalf("the stage returned %+v", staged)
	}
	if inserts := tab.Pending.Inserts; len(inserts) != 1 || inserts[0]["name"] != "a" || inserts[0]["id"] != nil {
		t.Fatalf("the staged rows are %+v", inserts)
	}
	service.ApplyChanges(id, tab.ID)

	if names := readNames(t, connection); names != "a,b,c,a" {
		t.Errorf("the table holds %s", names)
	}
}

func TestToggleDeleteMarksAndUnmarksARow(t *testing.T) {
	workspace, id, _, tab := openTable(t, nil)
	service := edits.NewService(workspace)

	service.ToggleDelete(id, tab.ID, []int{2}, nil)
	if !tab.Pending.DeletedRows[2] {
		t.Fatal("the row was not marked")
	}
	service.ToggleDelete(id, tab.ID, []int{2}, nil)

	if core.CountChanges(tab.Pending) != 0 {
		t.Errorf("the staged changes are %+v", tab.Pending)
	}
}

func TestNewRowCellsAreStagedAndDropped(t *testing.T) {
	workspace, id, _, tab := openTable(t, nil)
	service := edits.NewService(workspace)

	service.StageNewRow(id, tab.ID)
	service.StageNewCell(id, tab.ID, 0, 1, edits.CellInput{Text: "d"})
	if tab.Pending.Inserts[0]["name"] != "d" {
		t.Fatalf("the new row is %+v", tab.Pending.Inserts[0])
	}
	service.StageNewCell(id, tab.ID, 0, 1, edits.CellInput{Kind: core.CellDefault})
	if _, held := tab.Pending.Inserts[0]["name"]; held {
		t.Error("the default kept the value")
	}
	service.ToggleDelete(id, tab.ID, nil, []int{0})

	if len(tab.Pending.Inserts) != 0 {
		t.Errorf("the new rows are %+v", tab.Pending.Inserts)
	}
}

func TestRowFormIsStagedAsANewRow(t *testing.T) {
	workspace, id, connection, tab := openTable(t, nil)
	service := edits.NewService(workspace)

	form := tab.Target.BuildRowForm()
	if !strings.Contains(form, `"name"`) {
		t.Fatalf("the form is %q", form)
	}
	if staged := service.StageRowForm(id, tab.ID, `{"id": 9, "name": "z"}`); staged.Notice != format.NewRowStaged {
		t.Fatalf("the stage returned %+v", staged)
	}
	service.ApplyChanges(id, tab.ID)

	if names := readNames(t, connection); names != "a,b,c,z" {
		t.Errorf("the table holds %s", names)
	}
}

func TestUndoAndRedoStepTheStagedChanges(t *testing.T) {
	workspace, id, _, tab := openTable(t, nil)
	service := edits.NewService(workspace)
	service.StageCell(id, tab.ID, 0, 1, edits.CellInput{Kind: core.CellNull})

	if undone := service.UndoChange(id, tab.ID); !undone.Done || core.CountChanges(tab.Pending) != 0 {
		t.Fatalf("the undo returned %+v", undone)
	}
	if again := service.UndoChange(id, tab.ID); again.Notice != format.NoChangeToUndo {
		t.Errorf("the second undo returned %+v", again)
	}
	if redone := service.RedoChange(id, tab.ID); !redone.Done || core.CountChanges(tab.Pending) != 1 {
		t.Errorf("the redo returned %+v", redone)
	}
}

func TestDiscardAsksAndDropsTheStagedChanges(t *testing.T) {
	workspace, id, _, tab := openTable(t, nil)
	service := edits.NewService(workspace)
	service.ToggleDelete(id, tab.ID, []int{0}, nil)

	asked := service.DiscardChanges(id, tab.ID)
	if asked.Question == nil {
		t.Fatalf("the discard returned %+v", asked)
	}
	kept := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerNo})
	if kept.Done || core.CountChanges(tab.Pending) != 1 {
		t.Fatalf("the no returned %+v", kept)
	}
	asked = service.DiscardChanges(id, tab.ID)
	dropped := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})

	if !dropped.Done || core.CountChanges(tab.Pending) != 0 {
		t.Errorf("the yes returned %+v", dropped)
	}
}

func TestApplyIsRefusedOnAReadOnlyConnection(t *testing.T) {
	workspace, id, connection, tab := openTable(t, func(profile *cfg.Profile) { profile.AccessMode = cfg.AccessReadOnly })
	tab.StageChange(func(pending *core.PendingChanges) { pending.DeletedRows[0] = true })

	applied := edits.NewService(workspace).ApplyChanges(id, tab.ID)

	if applied.Problem != format.ReadOnlyApply || readNames(t, connection) != "a,b,c" {
		t.Errorf("the apply returned %+v", applied)
	}
}

func TestUndoWriteRestoresThePlannedRows(t *testing.T) {
	workspace, id, connection, tab := openTable(t, func(profile *cfg.Profile) {
		profile.WritePlan, profile.UndoRows = cfg.PlanUndo, 100
	})
	service := edits.NewService(workspace)
	service.StageCell(id, tab.ID, 0, 1, edits.CellInput{Text: "A"})

	asked := service.ApplyChanges(id, tab.ID)
	if asked.Question == nil || asked.Question.Kind != app.WritePlanQuestion {
		t.Fatalf("the apply returned %+v", asked)
	}
	workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})
	if names := readNames(t, connection); names != "A,b,c" {
		t.Fatalf("the table holds %s", names)
	}
	asked = service.UndoWrite(id)
	if asked.Question == nil {
		t.Fatalf("the undo returned %+v", asked)
	}
	undone := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})

	if undone.Problem != "" || readNames(t, connection) != "a,b,c" || connection.Undo != nil {
		t.Errorf("the undo returned %+v", undone)
	}
}

func TestUndoWriteWithoutAWriteSaysWhy(t *testing.T) {
	workspace, id, _, _ := openTable(t, nil)

	undone := edits.NewService(workspace).UndoWrite(id)

	if undone.Notice != format.DescribeMissingUndo(false, true) {
		t.Errorf("the undo returned %+v", undone)
	}
}

func TestTheEditTargetHoldsTheForeignKeyColumns(t *testing.T) {
	workspace, id, connection, tab := openTable(t, nil)
	if _, err := connection.Session.RunQuery(context.Background(),
		"create table tags (id integer primary key, item integer references items(id))", 0, nil); err != nil {
		t.Fatal(err)
	}
	tables, err := connection.Session.ListTables(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	connection.Catalog.Tables = tables
	tab.Editor.SetTextWithCaret("select id, item as ITEM from tags", 0)
	if read := run.NewService(workspace).Run(id, tab.ID); !read.Done {
		t.Fatalf("the read returned %+v", read)
	}

	view := edits.NewService(workspace).ReadEdits(id, tab.ID)

	if !view.Editable || len(tab.Target.KeyColumns) != 1 || tab.Target.Table.Kind != db.RelationTable {
		t.Errorf("the target is %+v", tab.Target)
	}
	if len(view.ForeignKeys) != 1 || view.ForeignKeys[0] != "ITEM" {
		t.Errorf("the foreign key columns are %v", view.ForeignKeys)
	}
}

// separateSession is a session that applies staged changes one at a time.
type separateSession struct {
	db.Session
}

func (session separateSession) Capabilities() core.Capabilities {
	capabilities := session.Session.Capabilities()
	capabilities.AppliesChangesTogether = false
	return capabilities
}

func TestAnAnswerIsRefusedWhileAnotherApplyRuns(t *testing.T) {
	workspace, id, connection, tab := openTable(t, func(profile *cfg.Profile) {
		profile.WritePlan, profile.UndoRows = cfg.PlanUndo, 100
	})
	service := edits.NewService(workspace)
	service.StageRowForm(id, tab.ID, `{"name": "z"}`)
	asked := service.ApplyChanges(id, tab.ID)
	if asked.Question == nil {
		t.Fatalf("the apply returned %+v", asked)
	}
	connection.Lock()
	tab.Applying = true
	connection.Unlock()

	refused := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})

	if refused.Problem != format.ApplyingChanges || readNames(t, connection) != "a,b,c" {
		t.Errorf("the answer returned %+v", refused)
	}
}

func TestAnAnswerAfterTheChangesWereWrittenWritesNothing(t *testing.T) {
	workspace, id, connection, tab := openTable(t, func(profile *cfg.Profile) {
		profile.WritePlan, profile.UndoRows = cfg.PlanUndo, 100
	})
	service := edits.NewService(workspace)
	service.StageRowForm(id, tab.ID, `{"name": "z"}`)
	asked := service.ApplyChanges(id, tab.ID)
	if asked.Question == nil {
		t.Fatalf("the apply returned %+v", asked)
	}
	connection.Lock()
	tab.DiscardChanges()
	connection.Unlock()

	refused := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})

	if refused.Done || refused.Notice != format.NoStagedChanges || readNames(t, connection) != "a,b,c" {
		t.Errorf("the answer returned %+v", refused)
	}
}

func TestApplyOneAtATimeAsksFirst(t *testing.T) {
	workspace, id, connection, tab := openTable(t, nil)
	connection.Session = separateSession{Session: connection.Session}
	service := edits.NewService(workspace)
	service.StageCell(id, tab.ID, 0, 1, edits.CellInput{Text: "A"})
	service.StageCell(id, tab.ID, 1, 1, edits.CellInput{Text: "B"})

	asked := service.ApplyChanges(id, tab.ID)
	if asked.Question == nil || asked.Question.Title != format.ApplyOneAtATimeTitle {
		t.Fatalf("the apply returned %+v", asked)
	}
	kept := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerNo})
	if kept.Done || readNames(t, connection) != "a,b,c" || core.CountChanges(tab.Pending) != 2 {
		t.Fatalf("the no returned %+v", kept)
	}
	asked = service.ApplyChanges(id, tab.ID)
	applied := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})

	if !applied.Done || readNames(t, connection) != "A,B,c" || core.CountChanges(tab.Pending) != 0 {
		t.Errorf("the yes returned %+v", applied)
	}
}

func TestNoToTheWritePlanSendsNothing(t *testing.T) {
	workspace, id, connection, tab := openTable(t, func(profile *cfg.Profile) {
		profile.WritePlan, profile.UndoRows = cfg.PlanUndo, 100
	})
	service := edits.NewService(workspace)
	service.StageCell(id, tab.ID, 0, 1, edits.CellInput{Text: "A"})

	asked := service.ApplyChanges(id, tab.ID)
	if asked.Question == nil || asked.Question.Kind != app.WritePlanQuestion {
		t.Fatalf("the apply returned %+v", asked)
	}
	kept := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerNo})

	if kept.Done || readNames(t, connection) != "a,b,c" || core.CountChanges(tab.Pending) != 1 {
		t.Errorf("the no returned %+v", kept)
	}
}

func TestNoToTheUndoOfAWriteKeepsTheWrite(t *testing.T) {
	workspace, id, connection, tab := openTable(t, func(profile *cfg.Profile) {
		profile.WritePlan, profile.UndoRows = cfg.PlanUndo, 100
	})
	service := edits.NewService(workspace)
	service.StageCell(id, tab.ID, 0, 1, edits.CellInput{Text: "A"})
	asked := service.ApplyChanges(id, tab.ID)
	workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})

	asked = service.UndoWrite(id)
	if asked.Question == nil {
		t.Fatalf("the undo returned %+v", asked)
	}
	kept := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerNo})

	if kept.Done || readNames(t, connection) != "A,b,c" || connection.Undo == nil {
		t.Errorf("the no returned %+v", kept)
	}
}

func TestToggleDeleteShownMarksTheResultRowsOfTheShownRows(t *testing.T) {
	workspace, id, _, tab := openTable(t, nil)
	connection, _, _ := workspace.FindConnection(id)
	connection.Lock()
	tab.Screen.Search = "c"
	connection.Unlock()

	edits.NewService(workspace).ToggleDeleteShown(id, tab.ID, 0, 0, nil)

	if !tab.Pending.DeletedRows[2] || core.CountChanges(tab.Pending) != 1 {
		t.Errorf("the staged changes are %+v", tab.Pending)
	}
}

func TestCellDraftIsTheStagedValueOrTheLoadedValue(t *testing.T) {
	workspace, id, _, tab := openTable(t, nil)
	service := edits.NewService(workspace)

	if draft := service.ReadCellDraft(id, tab.ID, 1, 1); draft.Text != "b" || draft.Null {
		t.Errorf("the loaded draft is %+v", draft)
	}
	service.StageCell(id, tab.ID, 1, 1, edits.CellInput{Kind: core.CellNull})
	if draft := service.ReadCellDraft(id, tab.ID, 1, 1); draft.Text != "" || !draft.Null {
		t.Errorf("the staged draft is %+v", draft)
	}
	service.StageNewRow(id, tab.ID)
	service.StageNewCell(id, tab.ID, 0, 1, edits.CellInput{Text: "d"})
	if draft := service.ReadNewCellDraft(id, tab.ID, 0, 1); draft.Text != "d" || draft.Null {
		t.Errorf("the new row draft is %+v", draft)
	}
	if draft := service.ReadNewCellDraft(id, tab.ID, 0, 0); !draft.Null {
		t.Errorf("the draft of a left out cell is %+v", draft)
	}
}
