package palette

import (
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/db/postgres"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/query"
	"github.com/masumedb/masume/internal/query/language"
)

// engineSession is a session that returns its profile and the capabilities of its engine.
type engineSession struct {
	db.Session
	profile cfg.Profile
}

func (session *engineSession) Describe() db.SessionDescriptor {
	return db.SessionDescriptor{Profile: session.profile}
}

func (session *engineSession) Capabilities() core.Capabilities {
	return core.ResolveEngineInfo(session.profile.Engine).Capabilities
}

func (session *engineSession) Dialect() *query.Dialect { return postgres.Dialect }

func (session *engineSession) Language() language.Language { return language.SQL }

func (session *engineSession) Composer() db.Composer { return db.NewSQLComposer(postgres.Dialect) }

func (session *engineSession) ReadTransactionState() db.TransactionState {
	return db.TransactionNone
}

// findSwitchRow returns the switch-database row of the palette of a connection on that engine.
func findSwitchRow(t *testing.T, engine core.Engine, opens bool) (app.PaletteAction, bool) {
	t.Helper()
	session := &engineSession{profile: cfg.Profile{Engine: engine, Database: "shop"}}
	connection := app.NewConnection(session, nil, false)
	if opens {
		connection.OpenDatabase = func(string) (db.SessionSet, error) { return db.SessionSet{}, nil }
	}
	actions := BuildActions(Inputs{
		Scene:    Scene{Connection: connection, Tab: connection.Active()},
		Registry: keymap.NewRegistry(),
	})
	for _, action := range actions {
		if action.ID == string(keymap.ActionSwitchDatabase) {
			return action, true
		}
	}
	return app.PaletteAction{}, false
}

func TestThePaletteOffersADatabaseSwitchWithTheCurrentDatabase(t *testing.T) {
	row, offered := findSwitchRow(t, core.EnginePostgres, true)
	if !offered {
		t.Fatal("the palette offers no database switch")
	}
	if row.Detail != "shop" || row.Group != GroupConnection {
		t.Errorf("the row is %+v", row)
	}
}

func TestThePaletteOffersNoDatabaseSwitchWhereTheConnectionCannotSwitch(t *testing.T) {
	if _, offered := findSwitchRow(t, core.EngineSqlite, true); offered {
		t.Error("a SQLite palette offers a database switch")
	}
	if _, offered := findSwitchRow(t, core.EnginePostgres, false); offered {
		t.Error("a connection that cannot open a database offers a database switch")
	}
}
