package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
)

// databaseSession is an offline session on one database of a server that lists its
// databases.
type databaseSession struct {
	*offlineSession
	closed bool
}

func (session *databaseSession) ListDatabases(context.Context) ([]string, error) {
	return []string{"sales", "shop"}, nil
}

func (session *databaseSession) Close() error {
	session.closed = true
	return nil
}

// openDatabaseModel returns a model on the database "shop" of a server that lists its
// databases.
func openDatabaseModel(t *testing.T) (*Model, *app.Connection, *databaseSession) {
	t.Helper()
	model := buildOfflineModel(t, 160, 48)
	connection := model.Active()
	open := func(database string) *databaseSession {
		return &databaseSession{offlineSession: &offlineSession{
			profile:      cfg.Profile{Name: "offline", Engine: core.EnginePostgres, Database: database},
			capabilities: core.Capabilities{ListsDatabases: true},
		}}
	}
	session := open("shop")
	connection.Session = session
	var openDatabase func(database string) (db.SessionSet, error)
	openDatabase = func(database string) (db.SessionSet, error) {
		return db.SessionSet{Session: open(database), OpenDatabase: openDatabase}, nil
	}
	connection.OpenDatabase = openDatabase
	return model, connection, session
}

func TestSwitchDatabaseListsTheDatabasesWithTheCurrentOneMarked(t *testing.T) {
	model, connection, _ := openDatabaseModel(t)

	_, command := model.askDatabase(connection)
	if command == nil {
		t.Fatal("the databases were not read")
	}
	model.Update(command())

	overlay := connection.Overlay
	if overlay.Kind != app.OverlayActionMenu || len(overlay.Actions) != 2 {
		t.Fatalf("the card is %q with %d rows", overlay.Kind, len(overlay.Actions))
	}
	if overlay.Actions[0].Label != "sales" || overlay.Actions[1].Detail != "current" {
		t.Errorf("the rows are %+v", overlay.Actions)
	}
}

func TestChoosingADatabaseSwitchesTheConnectionAndKeepsTheTabs(t *testing.T) {
	model, connection, old := openDatabaseModel(t)
	connection.Active().Editor.SetText("select * from orders")

	_, command := model.chooseDatabase(connection, app.DatabasePrefix+"sales")
	if command == nil {
		t.Fatal("no session was opened")
	}
	model.Update(command())

	if connection.Profile().Database != "sales" {
		t.Fatalf("the connection is on %q, wanted sales", connection.Profile().Database)
	}
	if connection.Session == old {
		t.Error("the old session is still in use")
	}
	if connection.Active().Editor.Text != "select * from orders" {
		t.Error("the tab lost its text")
	}
	if !connection.Catalog.Loading {
		t.Error("the catalog of the old database was kept")
	}
	if connection.Notice == nil || !strings.Contains(connection.Notice.Text, "sales") {
		t.Error("the switch was not reported")
	}
}

func TestChoosingTheCurrentDatabaseOpensNothing(t *testing.T) {
	model, connection, old := openDatabaseModel(t)
	_, command := model.chooseDatabase(connection, app.DatabasePrefix+"shop")
	model.Update(command())
	if connection.Session != old {
		t.Error("a session was opened to the database the connection is on")
	}
	if connection.Notice == nil || connection.Notice.Text != "already on shop" {
		t.Errorf("the notice is %+v, wanted already on shop", connection.Notice)
	}
}

func TestSwitchDatabaseIsRefusedWithStagedChanges(t *testing.T) {
	model, connection, _ := openDatabaseModel(t)
	tab := connection.Active()
	tab.Pending = core.NewPendingChanges()
	tab.Pending.DeletedRows[0] = true

	_, command := model.askDatabase(connection)
	model.Update(command())
	if connection.Overlay.Kind == app.OverlayActionMenu {
		t.Error("the databases were listed with a staged change")
	}
	if connection.Notice == nil || connection.Notice.Tone != app.NoticeError {
		t.Error("the refusal was not reported")
	}
	old := connection.Session
	_, command = model.chooseDatabase(connection, app.DatabasePrefix+"sales")
	model.Update(command())
	if connection.Session != old {
		t.Error("a session was opened with a staged change")
	}
}
