package task

import (
	"context"
	"testing"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/db/engines"
	"github.com/masumedb/masume/internal/query/language"
)

// serverSession is a session on one database of a server that lists its databases.
type serverSession struct {
	db.Session
	profile cfg.Profile
	ran     []string
}

func (session *serverSession) Describe() db.SessionDescriptor {
	return db.SessionDescriptor{Profile: session.profile}
}

func (session *serverSession) Language() language.Language { return language.SQL }

func (session *serverSession) Capabilities() core.Capabilities {
	return core.ResolveEngineInfo(session.profile.Engine).Capabilities
}

func (session *serverSession) ListDatabases(context.Context) ([]string, error) {
	return []string{"postgres", "sales", "shop"}, nil
}

func (session *serverSession) RunQuery(
	_ context.Context, sql string, _ int, _ []any,
) (db.QueryResult, error) {
	session.ran = append(session.ran, sql)
	return db.QueryResult{}, nil
}

func (session *serverSession) Close() error { return nil }

// serverAdapter opens a server session for every profile, and keeps what it was given.
type serverAdapter struct {
	profiles  []cfg.Profile
	passwords []string
}

func (adapter *serverAdapter) Connect(
	_ context.Context, profile cfg.Profile, password string,
) (db.Session, error) {
	adapter.profiles = append(adapter.profiles, profile)
	adapter.passwords = append(adapter.passwords, password)
	return &serverSession{profile: profile}, nil
}

func connectToServer(t *testing.T, profile cfg.Profile) (Connected, *serverAdapter) {
	t.Helper()
	adapter := &serverAdapter{}
	connected := Connect(engines.Adapters{core.EnginePostgres: adapter}, profile, "secret")
	if connected.Problem != "" {
		t.Fatal(connected.Problem)
	}
	return connected, adapter
}

func TestOpenDatabaseConnectsToTheOtherDatabaseWithTheSamePassword(t *testing.T) {
	profile := cfg.Profile{Name: "local", Engine: core.EnginePostgres, Host: "db", Database: "shop"}
	connected, adapter := connectToServer(t, profile)

	opened, err := connected.OpenDatabase("sales")
	if err != nil {
		t.Fatal(err)
	}
	if len(adapter.profiles) != 2 {
		t.Fatalf("the adapter opened %d sessions, wanted 2", len(adapter.profiles))
	}
	switched := adapter.profiles[1]
	if switched.Database != "sales" || switched.Host != "db" || switched.Name != "local" {
		t.Errorf("the switch opened %+v", switched)
	}
	if adapter.passwords[1] != "secret" {
		t.Errorf("the switch used the password %q", adapter.passwords[1])
	}
	if opened.Session.Describe().Profile.Database != "sales" {
		t.Error("the opened session is not on sales")
	}
	if opened.OpenDatabase == nil || opened.OpenTabSession == nil {
		t.Error("the opened session cannot open tabs or switch again")
	}
	if _, err := opened.OpenDatabase("shop"); err != nil || adapter.profiles[2].Database != "shop" {
		t.Error("the second switch did not reach shop")
	}
}

func TestAReadOnlyProfileStaysReadOnlyAfterASwitch(t *testing.T) {
	profile := cfg.Profile{
		Name: "local", Engine: core.EnginePostgres, Database: "shop", AccessMode: cfg.AccessReadOnly,
	}
	connected, _ := connectToServer(t, profile)

	opened, err := connected.OpenDatabase("sales")
	if err != nil {
		t.Fatal(err)
	}
	if opened.Session.Describe().Profile.AccessMode != cfg.AccessReadOnly {
		t.Error("the switched profile is not read-only")
	}
	_, err = opened.Session.RunQuery(context.Background(), "delete from orders", 10, nil)
	if err == nil {
		t.Error("the switched session sent a write")
	}
}

func TestListDatabasesReadsTheServerThroughTheWrappers(t *testing.T) {
	profile := cfg.Profile{
		Name: "local", Engine: core.EnginePostgres, Database: "shop", AccessMode: cfg.AccessReadOnly,
	}
	connected, _ := connectToServer(t, profile)

	listed := ListDatabases(7, connected.Session)
	if listed.Problem != "" {
		t.Fatal(listed.Problem)
	}
	if listed.ConnectionID != 7 || len(listed.Names) != 3 {
		t.Errorf("the list is %+v", listed)
	}
}

func TestSwitchDatabaseReportsAFailedOpen(t *testing.T) {
	switched := SwitchDatabase(3, func(string) (db.SessionSet, error) {
		return db.SessionSet{}, db.NewDatabaseError("database \"sales\" does not exist")
	}, "sales")
	if switched.ConnectionID != 3 || switched.Problem == "" || switched.Opened.Session != nil {
		t.Errorf("the switch returned %+v", switched)
	}
}
