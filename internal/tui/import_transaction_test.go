package tui

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/load"
	"github.com/masumedb/masume/internal/query"
	"github.com/masumedb/masume/internal/task"
)

func TestTheImportReviewRefusesExistingTransactions(t *testing.T) {
	for _, state := range []db.TransactionState{db.TransactionOpen, db.TransactionFailed} {
		t.Run(string(state), func(t *testing.T) {
			model := buildOfflineModel(t, 100, 30)
			connection := model.Active()
			connection.Session = &transactionSession{state: state}
			overlay := openTransferCard(connection, app.TransferForm{
				Kind: app.TransferImport, Import: app.ImportRequest{Stage: app.ImportReview},
			})
			settleCommand(model, model.stepTransfer(connection, overlay))
			if connection.Transfer.Import.Running || connection.Transfer.Problem != task.ImportTransactionProblem {
				t.Fatal("the review did not refuse the transaction")
			}
			answered := task.RunImport(context.Background(), 1, connection.Session, load.Plan{}, connection.Session.Dialect(), nil)
			if answered.Problem != task.ImportTransactionProblem || connection.Session.ReadTransactionState() != state {
				t.Fatalf("state %q, answer %+v", connection.Session.ReadTransactionState(), answered)
			}
		})
	}
}

func TestThePathRowOpensThePickerInATransaction(t *testing.T) {
	model := buildOfflineModel(t, 100, 30)
	connection := model.Active()
	connection.Session = &transactionSession{state: db.TransactionOpen}
	overlay := openTransferCard(connection, app.TransferForm{
		Kind: app.TransferImport, Import: app.ImportRequest{Stage: app.ImportFile},
	})

	_, command := model.stepImport(connection, overlay)
	if command == nil || connection.Transfer.Import.Stage != app.ImportPick || connection.Transfer.Problem != "" {
		t.Fatalf("the path row left the form at %+v", connection.Transfer)
	}
}

func TestRunImportRefusesATransactionOpenedBeforeTheWrite(t *testing.T) {
	session := openTransactionSession(t)
	if answered := runTransactionStatement(t, session, "insert into entries values (1)", false); answered.Problem != "" {
		t.Fatal(answered.Problem)
	}
	answered := task.RunImport(context.Background(), 1, session, load.Plan{}, session.Dialect(), nil)
	if answered.Problem != task.ImportTransactionProblem || answered.Written != 0 || session.ReadTransactionState() != db.TransactionOpen {
		t.Fatalf("state %q, answer %+v", session.ReadTransactionState(), answered)
	}
	if err := session.RollbackTransaction(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows := runTransactionStatement(t, session, "select * from entries", true)
	if rows.Problem != "" || len(rows.Result.Rows) != 0 {
		t.Fatalf("the import committed unrelated rows: %+v", rows)
	}
}

func TestRunImportCommitsOrRollsBackItsOwnTransaction(t *testing.T) {
	for _, fail := range []bool{false, true} {
		session := openTransactionSession(t)
		path := filepath.Join(t.TempDir(), "entries.csv")
		if err := os.WriteFile(path, []byte("id\n1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		options := load.DefaultReadOptions()
		sample, err := load.ReadSample(path, options)
		if err != nil {
			t.Fatal(err)
		}
		plan := load.BuildPlan(path, options, sample, query.QualifiedName{Schema: "main", Name: "entries"},
			[]load.TargetColumn{{Name: "id", DataType: "integer"}})
		if fail {
			plan.Table.Name = "missing"
		}
		answered := task.RunImport(context.Background(), 1, session, plan, session.Dialect(), nil)
		if (answered.Problem != "") != fail || session.ReadTransactionState() != db.TransactionNone {
			t.Fatalf("state %q, answer %+v", session.ReadTransactionState(), answered)
		}
		wantRows := 1
		if fail {
			wantRows = 0
		}
		rows := runTransactionStatement(t, session, "select * from entries", true)
		if rows.Problem != "" || len(rows.Result.Rows) != wantRows || answered.Written != wantRows {
			t.Fatalf("rows %+v, import %+v", rows, answered)
		}
	}
}
