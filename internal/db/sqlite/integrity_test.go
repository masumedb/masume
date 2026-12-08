package sqlite_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/db/sqlite"
)

func openMemorySqlite(t *testing.T) db.Session {
	t.Helper()
	adapter := sqlite.NewAdapter(sqlite.BuildSupport(core.EngineSqlite), sqlite.FlavourFile)
	session, err := adapter.Connect(context.Background(), cfg.Profile{
		Name: "mem", Engine: core.EngineSqlite, Database: ":memory:",
		AccessMode: cfg.AccessWrite,
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func TestSqliteMultiStatementSlicesPositionalParams(t *testing.T) {
	ctx := context.Background()
	session := openMemorySqlite(t)
	if _, err := session.RunQuery(ctx, "create table t (id integer, name text)", 0, nil); err != nil {
		t.Fatal(err)
	}
	res, err := session.RunQuery(ctx, "insert into t values (?, ?); select name from t where id = ?", 10, []any{1, "ada", 1})
	if err != nil {
		t.Fatalf("multi-statement with params failed: %v", err)
	}
	if len(res.Rows) != 1 || res.Rows[0][0] != "ada" {
		t.Fatalf("unexpected rows: %#v", res.Rows)
	}
}

func TestSqlitePreservesBlobAsBytes(t *testing.T) {
	ctx := context.Background()
	session := openMemorySqlite(t)
	if _, err := session.RunQuery(ctx, "create table b (data blob)", 0, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := session.RunQuery(ctx, "insert into b values (?)", 0, []any{[]byte("hello")}); err != nil {
		t.Fatal(err)
	}
	res, err := session.RunQuery(ctx, "select data from b", 10, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, ok := res.Rows[0][0].([]byte)
	if !ok || !bytes.Equal(raw, []byte("hello")) {
		t.Fatalf("RunQuery returned %T (%v), want []byte(\"hello\")", res.Rows[0][0], res.Rows[0][0])
	}

	var streamed any
	_, err = session.StreamQuery(ctx, "select data from b", nil, 10, func(rows [][]any, _ []db.ResultColumn) error {
		streamed = rows[0][0]
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if raw, ok := streamed.([]byte); !ok || !bytes.Equal(raw, []byte("hello")) {
		t.Fatalf("StreamQuery returned %T (%v), want []byte(\"hello\")", streamed, streamed)
	}
}

func TestSqliteQueryErrorDoesNotAbortOpenTransaction(t *testing.T) {
	ctx := context.Background()
	session := openMemorySqlite(t)
	if err := session.BeginTransaction(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := session.RunQuery(ctx, "select * from missing_table", 10, nil); err == nil {
		t.Fatal("expected error querying missing table")
	}
	if state := session.ReadTransactionState(); state != db.TransactionOpen {
		t.Errorf("transaction state = %v, want TransactionOpen", state)
	}
	if err := session.RollbackTransaction(ctx); err != nil {
		t.Fatalf("rollback failed: %v", err)
	}
}
