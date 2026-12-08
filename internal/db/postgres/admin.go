package postgres

import (
	"context"
	"time"

	"github.com/masumedb/masume/internal/db"
)

func (session *postgresSession) ListActivity(ctx context.Context) ([]db.Activity, error) {
	if !session.Support.Capabilities.HasServerSessions {
		return nil, db.NewUnsupportedError("list sessions")
	}
	rows, err := session.readServerRows(ctx, session.flavour.ListActivityStatement)
	if err != nil {
		return nil, err
	}
	activity := make([]db.Activity, 0, len(rows))
	for _, row := range rows {
		activity = append(activity, db.Activity{
			PID: db.ReadNonNegativeCount(row["pid"]), User: db.ReadAnyText(row["usename"]),
			ApplicationName: db.ReadAnyText(row["application_name"]),
			ClientAddress:   db.ReadAnyText(row["client_addr"]),
			State:           db.ReadAnyText(row["state"]),
			Duration:        time.Duration(db.ReadNonNegativeCount(row["duration_ms"])) * time.Millisecond,
			Query:           db.ReadAnyText(row["query"]),
		})
	}
	return activity, nil
}

func (session *postgresSession) ListLockWaits(ctx context.Context) ([]db.LockWait, error) {
	if !session.Support.Capabilities.ReportsLockWaits {
		return nil, db.NewUnsupportedError("report lock waits")
	}
	rows, err := session.readServerRows(ctx, session.flavour.ListLockWaitsStatement)
	if err != nil {
		return nil, err
	}
	waits := make([]db.LockWait, 0, len(rows))
	for _, row := range rows {
		waits = append(waits, db.LockWait{
			BlockedPID:   db.ReadNonNegativeCount(row["blocked_pid"]),
			BlockedQuery: db.ReadAnyText(row["blocked_query"]),
			Waiting: time.Duration(db.ReadNonNegativeCount(row["waiting_ms"])) *
				time.Millisecond,
			Mode:          db.ReadAnyText(row["mode"]),
			Relation:      db.ReadAnyText(row["relation"]),
			BlockingPID:   db.ReadNonNegativeCount(row["blocking_pid"]),
			BlockingQuery: db.ReadAnyText(row["blocking_query"]),
			BlockingFor: time.Duration(db.ReadNonNegativeCount(row["blocking_ms"])) *
				time.Millisecond,
		})
	}
	return waits, nil
}

func (session *postgresSession) ReadServerLoad(ctx context.Context) (db.ServerLoad, error) {
	if !session.Support.Capabilities.ReportsServerLoad {
		return db.ServerLoad{}, db.NewUnsupportedError("report server load")
	}
	rows, err := session.readServerRows(ctx, session.flavour.ReadServerLoadStatement)
	if err != nil {
		return db.ServerLoad{}, err
	}
	if len(rows) == 0 {
		return db.ServerLoad{}, nil
	}
	held := rows[0]
	load := db.ServerLoad{
		Connections:    db.ReadNonNegativeCount(held["connections"]),
		MaxConnections: db.ReadNonNegativeCount(held["max_connections"]),
		StartedAt:      readTimestamp(held["started_at"]),
		Transactions:   db.ReadNonNegativeCount(held["transactions"]),
		WalBytes:       db.ReadNonNegativeCount(held["wal_bytes"]),
		TempFiles:      db.ReadNonNegativeCount(held["temp_files"]),
	}
	// The counters are reported together, so one of them being there means the server counts.
	_, countsTransactions := readOptionalFloat(held["transactions"])
	load.HasCounters = countsTransactions
	_, load.HasWalBytes = readOptionalFloat(held["wal_bytes"])

	hit, hasHit := readOptionalFloat(held["blocks_hit"])
	read, hasRead := readOptionalFloat(held["blocks_read"])
	if hasHit && hasRead && hit+read > 0 {
		load.CacheHitRate, load.HasCacheHitRate = hit/(hit+read), true
	}
	if lag, held := readOptionalFloat(held["replication_lag_s"]); held {
		load.ReplicationLag = time.Duration(max(lag, 0) * float64(time.Second))
		load.HasReplicationLag = true
	}
	return load, nil
}

// ListSlowStatements returns current database statistics, sorted by mean execution time.
func (session *postgresSession) ListSlowStatements(
	ctx context.Context, limit int,
) ([]db.StatementStat, error) {
	if !session.Capabilities().ReportsStatementStats {
		return nil, db.NewUnsupportedError("report slow statements")
	}
	if limit < 1 {
		return nil, nil
	}
	rows, err := session.readServerRows(
		ctx, session.flavour.ListSlowStatementsStatement, limit, DashboardMark)
	if err != nil {
		return nil, err
	}

	held := make([]db.StatementStat, 0, len(rows))
	for _, row := range rows {
		mean, _ := readOptionalFloat(row["mean_ms"])
		total, _ := readOptionalFloat(row["total_ms"])
		held = append(held, db.StatementStat{
			Query:     db.ReadAnyText(row["query"]),
			Calls:     db.ReadNonNegativeCount(row["calls"]),
			MeanTime:  time.Duration(max(mean, 0) * float64(time.Millisecond)),
			TotalTime: time.Duration(max(total, 0) * float64(time.Millisecond)),
			Rows:      db.ReadNonNegativeCount(row["rows_returned"]),
		})
	}
	return held, nil
}

// CancelBackend stops another session through the side connection.
func (session *postgresSession) CancelBackend(
	ctx context.Context, pid int64, terminate bool,
) (bool, error) {
	if !session.Support.Capabilities.HasServerSessions {
		return false, db.NewUnsupportedError("stop another session")
	}
	connection, giveBack, err := session.holdSide(ctx)
	if err != nil {
		return false, err
	}
	defer giveBack()
	tag, execErr := connection.Exec(ctx, session.flavour.BuildCancelStatement(terminate), pid)
	if execErr != nil {
		return false, execErr
	}
	return tag.RowsAffected() > 0, nil
}

// CancelRunningQuery sends cancellation through the side connection.
func (session *postgresSession) CancelRunningQuery(ctx context.Context) (bool, error) {
	if !session.Support.Capabilities.CancelsRunningQuery {
		return false, db.NewUnsupportedError("cancel a running statement")
	}
	backendPID := session.backendPID.Load()
	if backendPID <= 0 {
		return false, db.NewDatabaseError(
			"cannot cancel the statement: the connection ID is unavailable")
	}
	giveBack, waitErr := session.sideQueue.Take(ctx)
	if waitErr != nil {
		return false, waitErr
	}
	defer giveBack()

	connection, err := session.side.Read()
	if err != nil {
		return false, err
	}

	tag, execErr := connection.Exec(
		ctx, session.flavour.BuildCancelStatement(false), backendPID)
	if execErr != nil {
		return false, execErr
	}
	return tag.RowsAffected() > 0, nil
}
