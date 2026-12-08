//go:build integration

package engines_test

import (
	"context"
	"slices"
	"testing"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/db/dbtest"
	"github.com/masumedb/masume/internal/db/engines"
)

func TestServerListsItsDatabasesAndOpensAnother(t *testing.T) {
	for _, server := range []struct {
		target dbtest.Target
		other  string
	}{
		{dbtest.Postgres, "postgres"},
		{dbtest.Cockroach, "defaultdb"},
		{dbtest.MySQL, ""},
		{dbtest.Sqlserver, "master"},
		{dbtest.Clickhouse, "default"},
		{dbtest.Mongo, "admin"},
	} {
		t.Run(string(server.target.Engine), func(t *testing.T) {
			session := dbtest.Open(t, server.target)
			if !session.Capabilities().ListsDatabases {
				t.Fatal("the engine does not list its databases")
			}
			lister, lists := db.FindDatabaseLister(session)
			if !lists {
				t.Fatal("the session has no database lister")
			}
			ctx := context.Background()
			names, err := lister.ListDatabases(ctx)
			if err != nil {
				t.Fatal(err)
			}
			current := session.Describe().Profile.Database
			if !slices.Contains(names, current) {
				t.Errorf("the list %q does not hold the current database %q", names, current)
			}

			profile, password := dbtest.BuildProfile(t, server.target)
			profile.Database = server.other
			profile.AccessMode = cfg.AccessReadOnly
			switched, err := engines.CreateAdapters().Open(ctx, profile, password)
			if err != nil {
				t.Fatalf("cannot open %q: %v", server.other, err)
			}
			t.Cleanup(func() { _ = switched.Close() })
			if switched.Describe().Profile.Database != server.other {
				t.Errorf("the session is on %q", switched.Describe().Profile.Database)
			}
			if _, err := switched.ListSchemas(ctx); err != nil {
				t.Errorf("the catalog of %q did not read: %v", server.other, err)
			}
			if _, err := switched.RunQuery(ctx, "drop table masume_never", dbtest.ReadEverything, nil); err == nil {
				t.Error("the read-only session sent a write")
			}
		})
	}
}
