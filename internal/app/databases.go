package app

import (
	"strings"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
)

// DatabasePrefix starts the menu ID of one database of the database menu.
const DatabasePrefix = "database:"

// ListsDatabases is true where the connection can list the databases of the server and
// switch to another one.
func (connection *Connection) ListsDatabases() bool {
	return connection.OpenDatabase != nil &&
		connection.Session.Capabilities().ListsDatabases
}

// FindSwitchRefusal returns why the connection cannot switch to another database now, and
// false where it can.
func (connection *Connection) FindSwitchRefusal() (string, bool) {
	if !connection.ListsDatabases() {
		return string(connection.Profile().Engine) + " cannot switch databases", true
	}
	if connection.IsBusy() {
		return "cannot switch database while a statement runs", true
	}
	staged, transactions := connection.CountUnwrittenWork()
	if staged == 0 && transactions == 0 {
		return "", false
	}
	parts := make([]string, 0, 2)
	if staged > 0 {
		parts = append(parts, format.FormatCountOf(int64(staged), "staged change", "staged changes"))
	}
	if transactions > 0 {
		parts = append(parts,
			format.FormatCountOf(int64(transactions), "open transaction", "open transactions"))
	}
	return "cannot switch database with " + strings.Join(parts, " and "), true
}

// IsBusy is true while a statement, a write, an export, an import or a dump runs.
func (connection *Connection) IsBusy() bool {
	if len(connection.writes) > 0 || connection.IsExporting() ||
		(connection.Transfer != nil && connection.Transfer.IsRunning()) {
		return true
	}
	for _, tab := range connection.Tabs {
		if tab.Results.IsRunning() {
			return true
		}
	}
	return false
}

// NoFavouriteHere is the message of a favourite on another database than the profile database.
const NoFavouriteHere = "favourites work only on the profile database"

// IsCurrentSession is true for the session the connection runs on, and for no session. A
// session that a database switch replaced is false.
func (connection *Connection) IsCurrentSession(reader db.CatalogReader) bool {
	return reader == nil || reader == db.CatalogReader(connection.Session)
}

// IsOnStartDatabase is true while the connection is on the database the profile names.
func (connection *Connection) IsOnStartDatabase() bool {
	return connection.Profile().Database == connection.startDatabase
}

// ReplaceSession puts the session of another database in place of the session of the
// connection. The tabs keep their text and their results. The catalog, the tree, the marks and
// the undo start over. It returns the old session with its tab sessions, for closing.
func (connection *Connection) ReplaceSession(next db.SessionSet) db.SessionSet {
	retired := db.SessionSet{
		Session: connection.Session, OpenTabSession: connection.OpenTabSession,
		OpenDatabase: connection.OpenDatabase, PreConnect: connection.PreConnect,
		TabSessions: connection.TakeTabSessions(),
	}
	connection.StopRuns()
	connection.Session, connection.OpenTabSession = next.Session, next.OpenTabSession
	connection.OpenDatabase, connection.PreConnect = next.OpenDatabase, next.PreConnect
	connection.Catalog = NewCatalog()
	connection.Marks.Favourites, connection.Marks.Recent = nil, nil
	connection.Tree = TreeState{
		Expanded: map[string]bool{}, HideSystemSchemas: connection.Tree.HideSystemSchemas,
	}
	connection.treeBuilt, connection.namesBuilt, connection.lookups = false, false, nil
	connection.Undo = nil
	connection.Health, connection.HealthProblem, connection.HealthFailures = HealthOk, "", 0
	for _, tab := range connection.Tabs {
		tab.Target = EditTarget{}
		tab.DiscardChanges()
		for _, held := range tab.Results.Results() {
			held.Read = db.ComposedRead{}
			held.State.Result.Truncated = false
		}
	}
	return retired
}

// BuildDatabaseActions returns the rows of the database menu. The current database carries
// a mark, and is listed even where the server did not return it. An engine that connects
// without a database has a first row for the whole server.
func BuildDatabaseActions(names []string, current string, engine core.Engine) []MenuAction {
	actions := []MenuAction{}
	mark := func(name string) string {
		if name == current {
			return "current"
		}
		return ""
	}
	if !core.NeedsDatabase(engine) {
		actions = append(actions, MenuAction{
			ID: DatabasePrefix, Label: "All databases", Detail: mark(""), Icon: cfg.IconSchema,
		})
	}
	listed := false
	for _, name := range names {
		listed = listed || name == current
		actions = append(actions, MenuAction{
			ID: DatabasePrefix + name, Label: name, Detail: mark(name), Icon: cfg.IconSchema,
		})
	}
	if !listed && current != "" {
		actions = append(actions, MenuAction{
			ID: DatabasePrefix + current, Label: current, Detail: mark(current), Icon: cfg.IconSchema,
		})
	}
	return actions
}

// ReadDatabaseChoice returns the database a row of the database menu switches to.
func ReadDatabaseChoice(id string) (string, bool) {
	return strings.CutPrefix(id, DatabasePrefix)
}
