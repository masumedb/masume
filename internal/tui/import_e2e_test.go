// A functional test of the whole import: it opens a real SQLite file through the real
// adapter, walks the stages the card walks, and reads back the rows the import wrote.
package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/db/engines"
	"github.com/masumedb/masume/internal/load"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query/result"
)

// openImportModel answers a model on a real SQLite file that holds an empty orders table.
func openImportModel(t *testing.T) (*Model, *app.Connection, db.Session) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shop.db")
	// The adapter refuses a path with no file, so the file is made before it opens.
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	session, err := engines.CreateAdapters().Open(ctx, cfg.Profile{
		Name: "shop", Engine: core.EngineSqlite, Database: path,
		AccessMode: cfg.AccessWrite, PageSize: cfg.DefaultPageSize, Autocommit: true,
	}, "")
	if err != nil {
		t.Fatalf("the file cannot be opened: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	if _, err := session.RunQuery(ctx,
		"create table orders (id integer primary key, status text, note text)",
		10, nil); err != nil {
		t.Fatal(err)
	}

	model := buildOfflineModel(t, 160, 48)
	connection := model.Active()
	connection.Session = session
	return model, connection, session
}

// writeCSV writes a file of that text and answers its path.
func writeCSV(t *testing.T, name, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// runImportStages walks the card from the file to the written rows, the way the keys of the
// card walk it, and returns the notice of the write.
func runImportStages(
	t *testing.T, model *Model, connection *app.Connection, plan load.Plan,
) string {
	t.Helper()
	overlay := openTransferCard(connection, app.TransferForm{
		Kind: app.TransferImport, Import: app.ImportRequest{Stage: app.ImportFile, Plan: plan},
	})
	for _, stage := range []app.ImportStage{app.ImportMapping, app.ImportReview} {
		settleCommand(model, model.stepTransfer(connection, overlay))
		if form := connection.Transfer; form == nil || form.Import.Stage != stage || form.Problem != "" {
			t.Fatalf("the step to %s left the form at %+v", stage, form)
		}
	}
	if len(connection.Transfer.Import.Statements) == 0 {
		t.Fatal("the review holds no statement")
	}
	settleCommand(model, model.stepTransfer(connection, overlay))
	if connection.Transfer != nil {
		t.Fatalf("the write left the form with %q", connection.Transfer.Problem)
	}
	if connection.Overlay.IsOpen() || connection.Notice == nil {
		t.Fatalf("the write left the card %q and the notice %+v", connection.Overlay.Kind, connection.Notice)
	}
	return connection.Notice.Text
}

// readImportedRows returns the note of every row of that relation, by id.
func readImportedRows(t *testing.T, session db.Session, target string) map[int64]string {
	t.Helper()
	answered, err := session.RunQuery(context.Background(),
		"select id, note from "+target+" order by id", 100, nil)
	if err != nil {
		t.Fatalf("the read answered %v", err)
	}
	held := map[int64]string{}
	for _, row := range answered.Rows {
		held[db.ReadNonNegativeCount(row[0])] = db.ReadAnyText(row[1])
	}
	return held
}

func TestImportWritesTheRowsOfACSVIntoATable(t *testing.T) {
	model, connection, session := openImportModel(t)
	path := writeCSV(t, "orders.csv",
		"id,status,note\n1,open,first\n2,sent,\n3,open,\"a ; note\"\n")

	notice := runImportStages(t, model, connection, load.Plan{
		Path: path, Options: load.DefaultReadOptions(),
		Table: db.TableRef{Schema: "main", Name: "orders"}.Qualified(),
	})
	if notice != "imported 3 rows" {
		t.Fatalf("the import reported %q", notice)
	}

	rows := readImportedRows(t, session, "orders")
	if len(rows) != 3 || rows[1] != "first" || rows[3] != "a ; note" {
		t.Fatalf("rows: %v, want the three rows of the file", rows)
	}
}

func TestImportMakesTheTableItWritesInto(t *testing.T) {
	model, connection, session := openImportModel(t)
	path := writeCSV(t, "notes.csv", "id,note\n1,first\n2,second\n")

	notice := runImportStages(t, model, connection, load.Plan{
		Path: path, Options: load.DefaultReadOptions(), CreatesTable: true,
		Table: db.TableRef{Schema: "main", Name: "notes"}.Qualified(),
	})
	if notice != "imported 2 rows" {
		t.Fatalf("the import reported %q", notice)
	}

	rows := readImportedRows(t, session, "notes")
	if len(rows) != 2 || rows[2] != "second" {
		t.Fatalf("rows: %v, want the two rows of the file", rows)
	}
}

func TestImportRefusesARowTheTableCannotHold(t *testing.T) {
	model, connection, session := openImportModel(t)
	// The second row holds a word where the column holds a number, and the check of the
	// file refuses it.
	path := writeCSV(t, "orders.csv", "id,status,note\n1,open,first\nabc,sent,second\n")

	notice := runImportStages(t, model, connection, load.Plan{
		Path: path, Options: load.DefaultReadOptions(),
		Table: db.TableRef{Schema: "main", Name: "orders"}.Qualified(),
	})
	if notice != "imported 1 row" {
		t.Fatalf("the import reported %q, want the one row the table holds", notice)
	}
	if rows := readImportedRows(t, session, "orders"); len(rows) != 1 {
		t.Fatalf("rows: %v, want the one row of the file", rows)
	}
}

func TestImportOfAJSONFileWritesItsDocuments(t *testing.T) {
	model, connection, session := openImportModel(t)
	path := writeCSV(t, "orders.json",
		`[{"id":1,"status":"open","note":"first"},{"id":2,"status":"sent","note":null}]`)

	notice := runImportStages(t, model, connection, load.Plan{
		Path: path, Options: load.BuildReadOptions(path),
		Table: db.TableRef{Schema: "main", Name: "orders"}.Qualified(),
	})
	if notice != "imported 2 rows" {
		t.Fatalf("the import reported %q", notice)
	}
	if rows := readImportedRows(t, session, "orders"); len(rows) != 2 {
		t.Fatalf("rows: %v, want both documents", rows)
	}
}

// The file picker is shared by the import and the restore, so a picked file must reach the
// card that opened it.
func TestThePickedFileReachesTheCardThatOpenedThePicker(t *testing.T) {
	model, connection, _ := openImportModel(t)
	connection.Catalog.Tables = []db.TableRef{{Schema: "main", Name: "orders", Kind: db.RelationTable}}
	connection.Catalog.Loading = false
	path := writeCSV(t, "orders.csv", "id,status\n1,open\n")
	schema := present.TreeRow{ID: "schema:main"}

	model.openTransfer(connection, schema, app.ObjectImportNewTable)
	if connection.Overlay.Kind != app.OverlayImport || !connection.Transfer.IsPicking() {
		t.Fatalf("the import opened %q", connection.Overlay.Kind)
	}
	if picker := model.findFilePicker(model.ActiveID()); picker == nil {
		t.Fatal("the import holds no picker")
	} else if !strings.Contains(strings.Join(picker.Extensions, " "), ".csv") {
		t.Errorf("the picker of an import offers %v", picker.Extensions)
	}

	model.readPickedFile(connection, path)
	if connection.Transfer.Import.Plan.Path != path {
		t.Errorf("the import holds %q, want the picked file", connection.Transfer.Import.Plan.Path)
	}

	model.openTransfer(connection, schema, app.ObjectRestoreFile)
	if picker := model.findFilePicker(model.ActiveID()); picker == nil {
		t.Fatal("the restore holds no picker")
	} else if strings.Join(picker.Extensions, " ") != ".sql" {
		t.Errorf("the picker of a restore offers %v", picker.Extensions)
	}
	model.readPickedFile(connection, "/tmp/shop.sql")
	if connection.Transfer.Dump.Path != "/tmp/shop.sql" {
		t.Errorf("the restore holds %q", connection.Transfer.Dump.Path)
	}
}

// Typing into the path row of each card writes into that card and into no other.
func TestTypingIntoAFormRowWritesIntoItsOwnCard(t *testing.T) {
	model, connection, _ := openImportModel(t)

	openTransferCard(connection, app.TransferForm{Kind: app.TransferImport, Import: app.ImportRequest{
		Stage: app.ImportFile, Plan: load.Plan{Options: load.DefaultReadOptions()},
	}})
	pressKey(t, model, tea.KeyPressMsg{Code: 'a', Text: "a"})
	if connection.Transfer.Import.Plan.Path != "a" {
		t.Errorf("the import holds %q", connection.Transfer.Import.Plan.Path)
	}

	openTransferCard(connection, app.TransferForm{Kind: app.TransferDump, Dump: app.DumpRequest{
		Mode: app.DumpWrite, Stage: app.DumpForm,
	}})
	pressKey(t, model, tea.KeyPressMsg{Code: 'b', Text: "b"})
	if connection.Transfer.Dump.Path != "b" {
		t.Errorf("the dump holds %q", connection.Transfer.Dump.Path)
	}

	connection.Overlay = app.Overlay{
		Kind:   app.OverlayExport,
		Export: app.ExportRequest{Format: result.ExportCSV, CSV: result.DefaultCSVOptions()},
		Draft:  app.NewEditorBuffer("", 0),
	}
	pressKey(t, model, tea.KeyPressMsg{Code: 'c', Text: "c"})
	if connection.Overlay.Export.Path != "c" {
		t.Errorf("the export holds %q", connection.Overlay.Export.Path)
	}
}

// The card follows the write: the import of many rows reports them, and the card draws the
// count of a run.
func TestTheImportReportsTheRowsItWrites(t *testing.T) {
	model, connection, _ := openImportModel(t)
	rows := strings.Builder{}
	rows.WriteString("id,status,note\n")
	for at := 1; at <= 2500; at++ {
		rows.WriteString(fmt.Sprintf("%d,open,note %d\n", at, at))
	}
	path := writeCSV(t, "many.csv", rows.String())

	notice := runImportStages(t, model, connection, load.Plan{
		Path: path, Options: load.DefaultReadOptions(),
		Table: db.TableRef{Schema: "main", Name: "orders"}.Qualified(),
	})
	if notice != "imported 2,500 rows" {
		t.Fatalf("the import reported %q", notice)
	}

	openTransferCard(connection, app.TransferForm{Kind: app.TransferImport, Import: app.ImportRequest{
		Stage: app.ImportReview, Running: true,
		Progress: app.Progress{Done: 2500, Total: 2500, Label: "rows"},
	}})
	if drawn := model.View().Content; !strings.Contains(drawn, "2,500 of 2,500 rows") {
		t.Errorf("the card draws no count:\n%s", drawn)
	}
}

func TestImportIntoANewTableReadsTheCatalogAgain(t *testing.T) {
	model, connection, session := openImportModel(t)
	changes := make(chan app.Event, 64)
	t.Cleanup(model.workspace.Subscribe(func(event app.Event) {
		if _, changed := event.(app.CatalogChanged); changed {
			changes <- event
		}
	}))
	path := writeCSV(t, "people.csv", "id,note\n1,first\n")

	runImportStages(t, model, connection, load.Plan{
		Path: path, Options: load.DefaultReadOptions(), CreatesTable: true,
		Table: db.TableRef{Schema: "main", Name: "people"}.Qualified(),
	})
	if rows := readImportedRows(t, session, "people"); len(rows) != 1 {
		t.Fatalf("rows: %v, want the row of the file", rows)
	}
	_, command := model.Update(coreEventMsg{event: <-changes})
	for _, message := range drainCommand(command) {
		model.Update(message)
	}
	names := []string{}
	for _, table := range connection.Catalog.Tables {
		names = append(names, table.Name)
	}
	if strings.Join(names, " ") != "orders people" {
		t.Errorf("after the import the catalog holds %v", names)
	}
}
