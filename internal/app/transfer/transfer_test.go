package transfer_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/explorer"
	"github.com/masumedb/masume/internal/app/transfer"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db/engines"
	"github.com/masumedb/masume/internal/dump"
)

const (
	customersRow = "table:main.customers"
	schemaRow    = "schema:main"
)

// openWorkspace returns a workspace with one SQLite connection of the access mode, with one
// table of two customers and its catalog read.
func openWorkspace(t *testing.T, access cfg.AccessMode) (*app.Workspace, int, *app.Connection) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shop.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	profile := cfg.Profile{
		Name: "shop", Engine: core.EngineSqlite, Database: path,
		AccessMode: access, PageSize: 100, Autocommit: true, WritePlan: cfg.PlanOff,
	}
	session, err := engines.CreateAdapters().Open(context.Background(), profile, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	if access == cfg.AccessWrite {
		for _, written := range []string{
			"create table customers (id integer primary key, name text not null)",
			"insert into customers values (1, 'Ada'), (2, 'Bob')",
		} {
			if _, err := session.RunQuery(context.Background(), written, 0, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	workspace := app.NewWorkspace()
	connection := app.NewConnection(session, nil, false)
	id := workspace.AddConnection(connection)
	explorer.NewService(workspace).ReadCatalog(id, false)
	return workspace, id, connection
}

// writeFile writes a file in a directory of the test and returns its path.
func writeFile(t *testing.T, name, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// countRows returns the rows of a table.
func countRows(t *testing.T, connection *app.Connection, table string) int {
	t.Helper()
	read, err := connection.Session.RunQuery(context.Background(), "select count(*) from "+table, 10, nil)
	if err != nil {
		t.Fatal(err)
	}
	count, _ := read.Rows[0][0].(int64)
	return int(count)
}

// watchEvents returns the events the workspace publishes from now on.
func watchEvents(t *testing.T, workspace *app.Workspace) func() []app.Event {
	t.Helper()
	held := make(chan app.Event, 256)
	stop := workspace.Subscribe(func(event app.Event) { held <- event })
	t.Cleanup(stop)
	return func() []app.Event {
		events := []app.Event{}
		deadline := time.After(200 * time.Millisecond)
		for {
			select {
			case event := <-held:
				events = append(events, event)
			case <-deadline:
				return events
			}
		}
	}
}

func TestOpenTransferOffersADumpFileInTheDirectory(t *testing.T) {
	workspace, id, _ := openWorkspace(t, cfg.AccessWrite)
	service := transfer.NewService(workspace)
	directory := t.TempDir()

	opened := service.OpenTransfer(id, customersRow, app.ObjectDumpTable, directory)

	form := opened.Form
	if !opened.Done || form.Kind != "dump" || form.Title != "dump customers" {
		t.Fatalf("the open returned %+v", opened)
	}
	path := form.Fields[0].Value
	if filepath.Dir(path) != directory || !strings.HasSuffix(path, ".sql") {
		t.Errorf("the file is %q, want a .sql file in %s", path, directory)
	}
	if form.Fields[1].Value != string(dump.ContentAll) {
		t.Errorf("the content is %q", form.Fields[1].Value)
	}
}

func TestOpenTransferRefusesARestoreOnAReadOnlyConnection(t *testing.T) {
	workspace, id, connection := openWorkspace(t, cfg.AccessReadOnly)

	opened := transfer.NewService(workspace).OpenTransfer(id, schemaRow, app.ObjectRestoreFile, "")

	if opened.Done || opened.Problem != app.RestoreReadOnlyProblem || connection.Transfer != nil {
		t.Errorf("the open returned %+v", opened)
	}
}

func TestOpenTransferRefusesImportOnAReadOnlyConnection(t *testing.T) {
	workspace, id, connection := openWorkspace(t, cfg.AccessReadOnly)

	for _, action := range []string{app.ObjectImportFile, app.ObjectImportNewTable} {
		opened := transfer.NewService(workspace).OpenTransfer(id, schemaRow, action, "")
		if opened.Done || opened.Problem != app.ImportReadOnlyProblem || connection.Transfer != nil {
			t.Errorf("OpenTransfer(%s) on read-only returned %+v", action, opened)
		}
	}
}

func TestOpenTransferOfAnUnknownRowOpensNothing(t *testing.T) {
	workspace, id, connection := openWorkspace(t, cfg.AccessWrite)

	opened := transfer.NewService(workspace).OpenTransfer(id, "table:main.missing", app.ObjectDumpTable, "")

	if opened.Done || opened.Problem == "" || connection.Transfer != nil {
		t.Errorf("the open returned %+v", opened)
	}
}

func TestDumpWritesTheFileAndClosesTheForm(t *testing.T) {
	workspace, id, connection := openWorkspace(t, cfg.AccessWrite)
	service := transfer.NewService(workspace)
	service.OpenTransfer(id, customersRow, app.ObjectDumpTable, "")
	path := filepath.Join(t.TempDir(), "backups", "shop.sql")
	service.SetField(id, "path", path)

	stepped := service.StepTransfer(id)

	if !stepped.Done || !strings.HasPrefix(stepped.Notice, "dumped ") || stepped.Form.Kind != "" {
		t.Fatalf("the step returned %+v", stepped)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(written), "customers") || !strings.Contains(strings.ToLower(string(written)), "insert into") {
		t.Errorf("the file holds neither the table nor its rows:\n%s", written)
	}
	if connection.Transfer != nil {
		t.Error("the form stayed open")
	}
}

func TestDumpAsksBeforeItWritesOverAFile(t *testing.T) {
	workspace, id, _ := openWorkspace(t, cfg.AccessWrite)
	service := transfer.NewService(workspace)
	service.OpenTransfer(id, customersRow, app.ObjectDumpTable, "")
	path := writeFile(t, "shop.sql", "-- old\n")
	service.SetField(id, "path", path)

	asked := service.StepTransfer(id)
	if asked.Question == nil || asked.Question.Topic != app.OverwriteTopic {
		t.Fatalf("the step returned %+v", asked)
	}
	if kept := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerNo}); kept.Done {
		t.Fatalf("the no returned %+v", kept)
	}
	if written, _ := os.ReadFile(path); string(written) != "-- old\n" {
		t.Fatalf("the no wrote the file:\n%s", written)
	}

	asked = service.StepTransfer(id)
	written := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})
	if !written.Done {
		t.Fatalf("the yes returned %+v", written)
	}
	if held, _ := os.ReadFile(path); strings.Contains(string(held), "-- old") {
		t.Errorf("the file was not written over:\n%s", held)
	}
}

func TestADumpThatFailsKeepsTheProblemOnTheForm(t *testing.T) {
	workspace, id, connection := openWorkspace(t, cfg.AccessWrite)
	service := transfer.NewService(workspace)
	service.OpenTransfer(id, schemaRow, app.ObjectDumpSchema, "")
	if _, err := connection.Session.RunQuery(context.Background(), "drop table customers", 0, nil); err != nil {
		t.Fatal(err)
	}
	service.SetField(id, "path", filepath.Join(t.TempDir(), "shop.sql"))

	stepped := service.StepTransfer(id)

	if stepped.Done || stepped.Problem != "" || stepped.Form.Kind != "dump" || stepped.Form.Problem == "" {
		t.Errorf("the step returned %+v", stepped)
	}
}

func TestRestoreRunsTheFileAndReadsTheCatalogAgain(t *testing.T) {
	workspace, id, connection := openWorkspace(t, cfg.AccessWrite)
	service := transfer.NewService(workspace)
	readEvents := watchEvents(t, workspace)
	opened := service.OpenTransfer(id, schemaRow, app.ObjectRestoreFile, "")
	if opened.Form.Kind != "restore" || !connection.Transfer.IsPicking() {
		t.Fatalf("the open returned %+v", opened)
	}
	path := writeFile(t, "restore.sql", "create table notes (id integer);\ninsert into notes values (1);\n")
	service.ChooseFile(id, path)

	stepped := service.StepTransfer(id)

	if !stepped.Done || stepped.Notice != "ran 2 statements" {
		t.Fatalf("the step returned %+v", stepped)
	}
	if countRows(t, connection, "notes") != 1 {
		t.Error("the restore wrote no row")
	}
	changed, stepEvents := false, 0
	for _, event := range readEvents() {
		switch event.(type) {
		case app.CatalogChanged:
			changed = true
		case app.TransferStep:
			stepEvents++
		}
	}
	if !changed || stepEvents < 2 {
		t.Errorf("the events hold the catalog change %v and %d steps", changed, stepEvents)
	}
}

func TestARestoreThatFailsNamesTheStatement(t *testing.T) {
	workspace, id, _ := openWorkspace(t, cfg.AccessWrite)
	service := transfer.NewService(workspace)
	service.OpenTransfer(id, schemaRow, app.ObjectRestoreFile, "")
	service.ChooseFile(id, writeFile(t, "restore.sql", "select 1;\nselect from nowhere;\n"))

	stepped := service.StepTransfer(id)

	if stepped.Done || !strings.Contains(stepped.Form.Problem, "statement 2 failed") {
		t.Errorf("the step returned %+v", stepped)
	}
}

func TestImportReadsChecksAndWritesTheFile(t *testing.T) {
	workspace, id, connection := openWorkspace(t, cfg.AccessWrite)
	service := transfer.NewService(workspace)
	service.OpenTransfer(id, customersRow, app.ObjectImportFile, "")

	read := service.ChooseFile(id, writeFile(t, "customers.csv", "id,name\n3,Cy\n4,Di\n"))
	if read.Form.Stage != "mapping" || read.Form.Running {
		t.Fatalf("the read returned %+v", read)
	}
	checked := service.StepTransfer(id)
	if checked.Form.Stage != "review" || len(checked.Form.Statements) == 0 {
		t.Fatalf("the check returned %+v", checked)
	}
	if back := service.LeaveReview(id); back.Stage != "mapping" {
		t.Fatalf("the step back returned %+v", back)
	}
	service.StepTransfer(id)
	written := service.StepTransfer(id)

	if !written.Done || written.Notice != "imported 2 rows" || connection.Transfer != nil {
		t.Fatalf("the write returned %+v", written)
	}
	if countRows(t, connection, "customers") != 4 {
		t.Error("the import wrote no rows")
	}
}

func TestImportRefusesAnOpenTransaction(t *testing.T) {
	workspace, id, connection := openWorkspace(t, cfg.AccessWrite)
	service := transfer.NewService(workspace)
	service.OpenTransfer(id, customersRow, app.ObjectImportFile, "")
	service.ChooseFile(id, writeFile(t, "customers.csv", "id,name\n3,Cy\n"))
	if err := connection.Session.BeginTransaction(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Session.RollbackTransaction(context.Background()) })

	stepped := service.StepTransfer(id)

	if stepped.Form.Problem == "" || stepped.Form.Stage != "mapping" {
		t.Errorf("the step returned %+v", stepped)
	}
}

func TestSetFieldWritesTheValueAndClearsTheProblem(t *testing.T) {
	workspace, id, connection := openWorkspace(t, cfg.AccessWrite)
	service := transfer.NewService(workspace)
	service.OpenTransfer(id, customersRow, app.ObjectDumpTable, "")
	connection.Transfer.Problem = "old problem"

	view := service.SetField(id, "drop", "yes")

	if view.Problem != "" || view.Fields[2].Value != "yes" {
		t.Errorf("the form is %+v", view)
	}
}

func TestAClosedFormStopsItsStep(t *testing.T) {
	workspace, id, connection := openWorkspace(t, cfg.AccessWrite)
	service := transfer.NewService(workspace)
	service.OpenTransfer(id, customersRow, app.ObjectDumpTable, "")
	form := connection.Transfer

	service.CloseTransfer(id)

	if connection.Transfer != nil || service.ReadTransfer(id).Kind != "" {
		t.Error("the form stayed open")
	}
	if stepped := service.StepTransfer(id); stepped.Done || form.IsRunning() {
		t.Errorf("a closed form stepped: %+v", stepped)
	}
}
