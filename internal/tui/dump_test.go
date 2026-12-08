package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/dump"
	"github.com/masumedb/masume/internal/query"
)

// dumpSession answers the catalog reads of a dump and keeps the statements of a restore.
type dumpSession struct {
	*offlineSession
	ran     []string
	failure error
	// transaction is the state the session reports.
	transaction db.TransactionState
	// began counts the transactions the session opened.
	began int
}

func (session *dumpSession) ReadTransactionState() db.TransactionState {
	return session.transaction
}

func (session *dumpSession) BeginTransaction(context.Context) error {
	session.began++
	session.transaction = db.TransactionOpen
	return nil
}

func (session *dumpSession) ListTables(context.Context) ([]db.TableRef, error) {
	return []db.TableRef{
		{Schema: "public", Name: "orders", Kind: db.RelationTable},
	}, nil
}

func (session *dumpSession) ListSchemaObjects(context.Context) ([]db.SchemaObject, error) {
	return nil, nil
}

func (session *dumpSession) ListRelationships(context.Context) ([]db.Relationship, error) {
	return nil, nil
}

func (session *dumpSession) ListSequenceValues(
	context.Context, []query.QualifiedName, []query.QualifiedName,
) ([]db.SequenceValue, error) {
	return nil, nil
}

func (session *dumpSession) BuildObjectDDL(
	context.Context, db.SchemaObject,
) ([]string, error) {
	return nil, nil
}

func (session *dumpSession) BuildTableDDL(
	context.Context, db.TableRef,
) ([]string, error) {
	return []string{"create table public.orders (id integer);"}, nil
}

func (session *dumpSession) DescribeTable(
	context.Context, db.TableRef,
) (db.TableDetail, error) {
	return db.TableDetail{
		Columns: []db.ColumnDetail{{Name: "id", DataType: "integer"}},
	}, nil
}

func (session *dumpSession) StreamQuery(
	_ context.Context, _ string, _ []any, _ int,
	onBatch func(rows [][]any, columns []db.ResultColumn) error,
) (int64, error) {
	rows := [][]any{{int64(1)}}
	if err := onBatch(rows, []db.ResultColumn{{Name: "id", DataType: "integer"}}); err != nil {
		return 0, err
	}
	return int64(len(rows)), nil
}

func (session *dumpSession) RunQuery(
	_ context.Context, sql string, _ int, _ []any,
) (db.QueryResult, error) {
	session.ran = append(session.ran, sql)
	if session.failure != nil {
		return db.QueryResult{}, session.failure
	}
	return db.QueryResult{}, nil
}

// buildDumpModel answers a model whose connection answers the reads of a dump.
func buildDumpModel(t *testing.T) (*Model, *app.Connection, *dumpSession) {
	t.Helper()
	model := buildOfflineModel(t, 160, 48)
	connection := model.Active()
	session := &dumpSession{
		offlineSession: connection.Session.(*offlineSession),
		transaction:    db.TransactionNone,
	}
	connection.Session = session
	return model, connection, session
}

// openDumpCard opens the dump form of the schema public on a connection.
func openDumpCard(connection *app.Connection, path string) *app.Overlay {
	return openTransferCard(connection, app.TransferForm{Kind: app.TransferDump, Dump: app.DumpRequest{
		Mode: app.DumpWrite, Stage: app.DumpForm, Path: path, Target: "public",
		Options: dump.Options{Schema: "public", Content: dump.ContentAll},
	}})
}

func TestDumpFormStepsThroughItsValues(t *testing.T) {
	model, connection, _ := buildDumpModel(t)
	overlay := openDumpCard(connection, "shop.sql")
	model.render()
	fields := app.BuildDumpFields(connection.Transfer.Dump)
	if len(fields) != 3 {
		t.Fatalf("fields: %d, want the file, the content and the drop", len(fields))
	}

	overlay.Field = 1
	StepDumpChoice(overlay, 1)
	if connection.Transfer.Dump.Options.Content != dump.ContentSchema {
		t.Errorf("content: %q, want %q", connection.Transfer.Dump.Options.Content, dump.ContentSchema)
	}
	overlay.Field = 2
	StepDumpChoice(overlay, 1)
	if !connection.Transfer.Dump.Options.DropsFirst {
		t.Error("the drop was not taken")
	}

	overlay.Field = 0
	writeDumpField(overlay, "~/other.sql")
	if connection.Transfer.Dump.Path != "~/other.sql" {
		t.Errorf("path: %q, want the typed one", connection.Transfer.Dump.Path)
	}
}

func TestDumpFormOfARestoreHoldsTheFileAlone(t *testing.T) {
	if fields := app.BuildDumpFields(app.DumpRequest{Mode: app.DumpRestore, Stage: app.DumpForm, Path: "shop.sql"}); len(fields) != 1 {
		t.Fatalf("fields: %d, want the file alone", len(fields))
	}
	if problem := app.FindDumpProblem(app.DumpRequest{}); problem == "" {
		t.Error("an empty path was taken")
	}
}

func TestDumpCardDraws(t *testing.T) {
	model, connection, _ := buildDumpModel(t)
	openDumpCard(connection, "shop.sql")

	drawn := model.View().Content
	if !strings.Contains(drawn, "dump public") || !strings.Contains(drawn, "content") {
		t.Errorf("the card was not drawn:\n%s", drawn)
	}
}

// cancelSession blocks the read of a table until the context of the dump ends, so a test can
// stop a dump that is running.
type cancelSession struct {
	*dumpSession
	reading chan struct{}
}

func (session *cancelSession) StreamQuery(
	ctx context.Context, _ string, _ []any, _ int,
	_ func(rows [][]any, columns []db.ResultColumn) error,
) (int64, error) {
	close(session.reading)
	<-ctx.Done()
	return 0, ctx.Err()
}

// Closing the card ends the dump, and the part file it was writing is taken away.
func TestClosingTheCardEndsTheDumpAndLeavesNoPartFile(t *testing.T) {
	model, connection, session := buildDumpModel(t)
	held := &cancelSession{dumpSession: session, reading: make(chan struct{})}
	connection.Session = held

	directory := t.TempDir()
	overlay := openDumpCard(connection, filepath.Join(directory, "shop.sql"))
	command := model.stepTransfer(connection, overlay)

	finished := make(chan tea.Msg, 1)
	go func() { finished <- command() }()
	<-held.reading
	pressKey(t, model, tea.KeyPressMsg{Code: tea.KeyEscape})
	model.Update(<-finished)

	if connection.Notice == nil || connection.Notice.Tone != app.NoticeError {
		t.Errorf("the stopped dump showed %+v", connection.Notice)
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("the directory holds %v, want no part file", entries)
	}
}

// A schema that holds nothing reports it on the card instead of writing an empty file.
func TestADumpOfAnEmptySchemaReportsIt(t *testing.T) {
	model, connection, _ := buildDumpModel(t)
	path := filepath.Join(t.TempDir(), "shop.sql")
	overlay := openDumpCard(connection, path)
	connection.Transfer.Dump.Options.Schema = "empty"

	_, command := model.stepDump(connection, overlay)
	settleCommand(model, command)

	if _, err := os.Stat(path); err == nil {
		t.Error("the dump left a file behind")
	}
	if connection.Overlay.Kind != app.OverlayDump || connection.Transfer.Problem == "" {
		t.Errorf("the card holds no notice: %+v", connection.Transfer)
	}
}

// The card follows a run: the dump reports the tables and the rows it has written, and the
// card draws the share done.
func TestTheDumpReportsHowFarItHasCome(t *testing.T) {
	server := &dumpSession{
		offlineSession: buildOfflineModel(t, 80, 24).Active().Session.(*offlineSession),
		transaction:    db.TransactionNone,
	}
	held := []dump.Progress{}
	if _, err := dump.Write(context.Background(), server, dump.Options{
		Schema: "public", Content: dump.ContentAll,
		OnProgress: func(progress dump.Progress) { held = append(held, progress) },
	}, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}

	if len(held) < 2 {
		t.Fatalf("reports: %v, want the start and the end", held)
	}
	last := held[len(held)-1]
	if last.Tables != 1 || last.OfTables != 1 || last.Rows != 1 {
		t.Fatalf("the last report is %+v, want one table and one row", last)
	}
}

func TestTheCardDrawsTheBarOfARun(t *testing.T) {
	model, connection, _ := buildDumpModel(t)
	openDumpCard(connection, "shop.sql")
	connection.Transfer.Dump.Running = true
	connection.Transfer.Dump.Progress = app.Progress{
		Done: 3, Total: 12, Label: "tables", Detail: "orders · 1,200 rows",
	}

	drawn := model.View().Content
	for _, wanted := range []string{"▇", "░", "3 of 12 tables", "orders · 1,200 rows"} {
		if !strings.Contains(drawn, wanted) {
			t.Errorf("the card holds no %q:\n%s", wanted, drawn)
		}
	}
}

// A run whose size is not known draws the count and no bar.
func TestACountedRunDrawsNoBar(t *testing.T) {
	model, connection, _ := buildDumpModel(t)
	openTransferCard(connection, app.TransferForm{Kind: app.TransferDump, Dump: app.DumpRequest{
		Mode: app.DumpRestore, Stage: app.DumpForm, Path: "shop.sql", Running: true,
		Progress: app.Progress{Done: 7, Label: "statements"},
	}})

	drawn := model.View().Content
	if !strings.Contains(drawn, "7 statements") {
		t.Errorf("the card holds no count:\n%s", drawn)
	}
	if strings.Contains(drawn, "░") {
		t.Errorf("the card holds a bar of a size it cannot know:\n%s", drawn)
	}
}
