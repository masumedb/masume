package app

import (
	"context"
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
)

// databaseSession is a session on one database of a server that lists its databases.
type databaseSession struct {
	db.Session
	profile     cfg.Profile
	transaction db.TransactionState
	closed      bool
}

func (session *databaseSession) Describe() db.SessionDescriptor {
	return db.SessionDescriptor{Profile: session.profile}
}

func (session *databaseSession) Capabilities() core.Capabilities {
	return core.ResolveEngineInfo(session.profile.Engine).Capabilities
}

func (session *databaseSession) ReadTransactionState() db.TransactionState {
	if session.transaction == "" {
		return db.TransactionNone
	}
	return session.transaction
}

func (session *databaseSession) Close() error {
	session.closed = true
	return nil
}

// openDatabaseConnection returns a connection on the database "shop" of a PostgreSQL server,
// which opens a session to another database on request.
func openDatabaseConnection() (*Connection, *databaseSession) {
	profile := cfg.Profile{Name: "local", Engine: core.EnginePostgres, Database: "shop"}
	session := &databaseSession{profile: profile}
	connection := NewConnection(session, nil, true)
	var open func(database string) (db.SessionSet, error)
	open = func(database string) (db.SessionSet, error) {
		switched := profile
		switched.Database = database
		return db.SessionSet{Session: &databaseSession{profile: switched}, OpenDatabase: open}, nil
	}
	connection.OpenDatabase = open
	return connection, session
}

func TestAConnectionWithoutTheCapabilityCannotSwitchDatabases(t *testing.T) {
	for _, engine := range []core.Engine{
		core.EngineSqlite, core.EngineTurso, core.EngineRedis, core.EngineCassandra,
		core.EnginePlanetscale,
	} {
		session := &databaseSession{profile: cfg.Profile{Engine: engine}}
		connection := NewConnection(session, nil, false)
		connection.OpenDatabase = func(string) (db.SessionSet, error) { return db.SessionSet{}, nil }
		if connection.ListsDatabases() {
			t.Errorf("a %s connection lists databases", engine)
		}
		if _, refused := connection.FindSwitchRefusal(); !refused {
			t.Errorf("a %s connection may switch databases", engine)
		}
	}
}

func TestTheServerEnginesListDatabases(t *testing.T) {
	for _, engine := range []core.Engine{
		core.EnginePostgres, core.EngineCockroach, core.EngineRedshift, core.EngineMysql,
		core.EngineMariadb, core.EngineSqlserver, core.EngineAzureSQL, core.EngineClickhouse,
		core.EngineMongo,
	} {
		if !core.ResolveEngineInfo(engine).Capabilities.ListsDatabases {
			t.Errorf("%s does not list its databases", engine)
		}
	}
}

func TestAConnectionWithNoWayToOpenADatabaseCannotSwitch(t *testing.T) {
	connection, _ := openDatabaseConnection()
	connection.OpenDatabase = nil
	if _, refused := connection.FindSwitchRefusal(); !refused {
		t.Error("a connection with no way to open a database may switch")
	}
}

func TestAnIdleConnectionMaySwitchDatabases(t *testing.T) {
	connection, _ := openDatabaseConnection()
	if refusal, refused := connection.FindSwitchRefusal(); refused {
		t.Errorf("an idle connection may not switch: %s", refusal)
	}
}

func TestASwitchIsRefusedWithStagedChanges(t *testing.T) {
	connection, _ := openDatabaseConnection()
	tab := connection.Active()
	tab.Pending = core.NewPendingChanges()
	tab.Pending.DeletedRows[0] = true
	tab.Pending.DeletedRows[1] = true

	refusal, refused := connection.FindSwitchRefusal()
	if !refused {
		t.Fatal("a connection with staged changes may switch")
	}
	if !strings.Contains(refusal, "2 staged changes") {
		t.Errorf("the refusal %q does not count the staged changes", refusal)
	}
}

func TestASwitchIsRefusedWithAnOpenTransaction(t *testing.T) {
	connection, session := openDatabaseConnection()
	session.transaction = db.TransactionOpen

	refusal, refused := connection.FindSwitchRefusal()
	if !refused {
		t.Fatal("a connection with an open transaction may switch")
	}
	if !strings.Contains(refusal, "1 open transaction") {
		t.Errorf("the refusal %q does not count the transaction", refusal)
	}
}

func TestASwitchIsRefusedWhileAStatementRuns(t *testing.T) {
	connection, _ := openDatabaseConnection()
	connection.Active().Results.Start([]string{"select 1"}, 100)

	if _, refused := connection.FindSwitchRefusal(); !refused {
		t.Error("a connection with a running statement may switch")
	}
}

func TestASwitchIsRefusedWhileAWriteRuns(t *testing.T) {
	connection, _ := openDatabaseConnection()
	connection.BeginWrite(connection.Active(), "commit")

	if _, refused := connection.FindSwitchRefusal(); !refused {
		t.Error("a connection with a running write may switch")
	}
}

func TestReplaceSessionKeepsTheTabsAndStartsTheCatalogOver(t *testing.T) {
	connection, old := openDatabaseConnection()
	connection.Active().Editor.SetText("select * from orders")
	connection.OpenQueryTab("select 2")
	connection.Catalog.Tables = []db.TableRef{{Schema: "public", Name: "orders"}}
	connection.Catalog.Loading = false
	connection.Tree.Expanded["schema:public"] = true
	connection.Undo = &HeldUndo{SQL: "delete from orders"}

	opened, err := connection.OpenDatabase("sales")
	if err != nil {
		t.Fatal(err)
	}
	retired := connection.ReplaceSession(opened)

	if retired.Session != old {
		t.Error("the old session was not returned for closing")
	}
	if retired.OpenDatabase == nil {
		t.Error("the old way to open a database was not returned")
	}
	if connection.Profile().Database != "sales" {
		t.Errorf("the connection is on %q, wanted sales", connection.Profile().Database)
	}
	if connection.IsOnStartDatabase() {
		t.Error("the connection reads as on its start database")
	}
	if len(connection.Tabs) != 2 || connection.Tabs[0].Editor.Text != "select * from orders" ||
		connection.Tabs[1].Editor.Text != "select 2" {
		t.Error("the tabs lost their text")
	}
	if !connection.Catalog.Loading || len(connection.Catalog.Tables) != 0 {
		t.Error("the catalog of the old database was kept")
	}
	if len(connection.Tree.Expanded) != 0 {
		t.Error("the tree kept the folds of the old database")
	}
	if !connection.Tree.HideSystemSchemas {
		t.Error("the tree lost the system schema setting")
	}
	if connection.Undo != nil {
		t.Error("the undo of a write on the old database was kept")
	}
	if old.closed {
		t.Error("the old session was closed before the caller closed it")
	}
}

func TestReplaceSessionReturnsTheTabSessions(t *testing.T) {
	connection, _ := openDatabaseConnection()
	connection.OpenTabSession = func(context.Context) (db.Session, error) {
		return &databaseSession{}, nil
	}
	held, own := connection.ResolveOwnTabSession(connection.Active())
	if !own || held == nil {
		t.Fatal("the tab has no session of its own")
	}

	opened, _ := connection.OpenDatabase("sales")
	retired := connection.ReplaceSession(opened)
	if len(retired.TabSessions) != 1 {
		t.Errorf("%d tab sessions were returned, wanted 1", len(retired.TabSessions))
	}
	if _, found := connection.FindTabSession(connection.Active()); found {
		t.Error("the tab kept the session of the old database")
	}
}

func TestReplaceSessionKeepsTheStartDatabase(t *testing.T) {
	connection, _ := openDatabaseConnection()
	opened, _ := connection.OpenDatabase("sales")
	connection.ReplaceSession(opened)
	back, _ := connection.OpenDatabase("shop")
	connection.ReplaceSession(back)
	if !connection.IsOnStartDatabase() {
		t.Error("the connection back on shop reads as off its start database")
	}
}

func TestBuildDatabaseActionsMarksTheCurrentDatabase(t *testing.T) {
	actions := BuildDatabaseActions([]string{"postgres", "shop"}, "shop", core.EnginePostgres)
	if len(actions) != 2 {
		t.Fatalf("the menu holds %d rows, wanted 2", len(actions))
	}
	if actions[0].Detail != "" || actions[1].Detail != "current" {
		t.Errorf("the marks are %q and %q", actions[0].Detail, actions[1].Detail)
	}
	if database, found := ReadDatabaseChoice(actions[0].ID); !found || database != "postgres" {
		t.Errorf("the first row switches to %q", database)
	}
}

func TestBuildDatabaseActionsListsACurrentDatabaseTheServerLeftOut(t *testing.T) {
	actions := BuildDatabaseActions([]string{"shop"}, "master", core.EngineSqlserver)
	if len(actions) != 2 || actions[1].Label != "master" || actions[1].Detail != "current" {
		t.Errorf("the menu is %+v", actions)
	}
}

func TestBuildDatabaseActionsOffersTheWholeServerWhereNoDatabaseIsNeeded(t *testing.T) {
	actions := BuildDatabaseActions([]string{"shop"}, "", core.EngineMysql)
	if len(actions) != 2 {
		t.Fatalf("the menu holds %d rows, wanted 2", len(actions))
	}
	database, found := ReadDatabaseChoice(actions[0].ID)
	if !found || database != "" || actions[0].Detail != "current" {
		t.Errorf("the first row is %+v", actions[0])
	}
	if withDatabase := BuildDatabaseActions([]string{"shop"}, "shop", core.EnginePostgres); len(withDatabase) != 1 {
		t.Errorf("a PostgreSQL menu holds %d rows, wanted 1", len(withDatabase))
	}
}
