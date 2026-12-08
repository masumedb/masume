package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/task"
)

// startRunOn puts a running statement on the tab of an engine with these capabilities.
func startRunOn(t *testing.T, cancels bool) *Model {
	t.Helper()
	model := buildOfflineModel(t, 120, 30)
	connection := model.Active()
	connection.Session.(*offlineSession).capabilities = core.Capabilities{
		SortsRead: true, CancelsRunningQuery: cancels,
	}
	tab := connection.Active()
	tab.Editor = app.NewEditorBuffer("select 1", 0)
	tab.Results.Start([]string{"select 1"}, 200)
	return model
}

// CockroachDB, PlanetScale and MongoDB take no cancel. The wheel of the
// run shows the note, where the engines that take one show the key.
func TestARunOnAnEngineWithoutCancelShowsTheNote(t *testing.T) {
	frame := stripEscapes(startRunOn(t, false).render())

	if !strings.Contains(frame, noCancelNote) {
		t.Errorf("the frame of the run drew no note for an engine without cancel:\n%s", frame)
	}
	if strings.Contains(frame, "^X stop") {
		t.Errorf("the frame of the run drew a key that stops it:\n%s", frame)
	}
}

// An engine that takes a cancel shows the key beside the wheel, and no note.
func TestARunOnAnEngineWithCancelShowsTheKey(t *testing.T) {
	frame := stripEscapes(startRunOn(t, true).render())

	if !strings.Contains(frame, "^X stop") {
		t.Errorf("the frame of the run drew no key that stops it:\n%s", frame)
	}
	if strings.Contains(frame, noCancelNote) {
		t.Errorf("the frame of the run drew the note beside the key:\n%s", frame)
	}
}

// The bar under the pane shows the cancel key only where the engine takes one.
func TestTheBarShowsTheCancelKeyOnlyWhereTheEngineTakesOne(t *testing.T) {
	if bar := readStatusBar(t, startRunOn(t, true)); !strings.Contains(bar, "stop") {
		t.Errorf("the status bar drew %q, wanted the cancel key", bar)
	}
	if bar := readStatusBar(t, startRunOn(t, false)); strings.Contains(bar, "stop") {
		t.Errorf("the status bar drew %q, wanted no cancel key", bar)
	}
}

func TestCancelOnAContextEngineStopsTheRunContext(t *testing.T) {
	model := buildOfflineModel(t, 120, 30)
	connection := model.Active()
	connection.Session.(*offlineSession).capabilities = core.Capabilities{
		SortsRead: true, CancelsByContext: true,
	}
	connection.Active().Results.Start([]string{"select 1"}, 200)
	running := connection.RunContext(connection.Active())

	model.finishStep(model.cancelQuery(connection))

	if running.Err() != context.Canceled {
		t.Errorf("the run context reads %v, wanted it cancelled", running.Err())
	}
	if connection.RunContext(connection.Active()).Err() != nil {
		t.Error("the next run starts with a cancelled context")
	}
	if connection.Notice == nil || connection.Notice.Text != "cancel signal sent" {
		t.Errorf("the cancel reported %+v, wanted a stop", connection.Notice)
	}
	if bar := readStatusBar(t, model); !strings.Contains(bar, "stop") {
		t.Errorf("the status bar drew %q, wanted the cancel key", bar)
	}
}

func TestStopRunsCancelsARunningSqliteStatement(t *testing.T) {
	session := openTransactionSession(t)
	connection := &app.Connection{}
	statement := task.Statement{
		Ctx: connection.RunContext(nil), Session: session,
		Read: db.ComposedRead{Text: "with recursive n(i) as (select 1 union all " +
			"select i + 1 from n where i < 1000000000) select count(*) from n"},
		RowLimit: 100, ProfileName: "test", Autocommit: true,
	}

	answered := make(chan task.QueryRan, 1)
	go func() { answered <- task.RunStatement(statement) }()
	time.Sleep(200 * time.Millisecond)
	connection.StopRuns()

	select {
	case held := <-answered:
		if held.Problem != "statement cancelled" {
			t.Errorf("the run answered %q, wanted the cancel", held.Problem)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the statement still ran 10 seconds after the cancel")
	}
	next := runTransactionStatement(t, session, "select count(*) from entries", true)
	if next.Problem != "" {
		t.Errorf("the next statement answered %q", next.Problem)
	}
}
