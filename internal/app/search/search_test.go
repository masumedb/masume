package search_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/explorer"
	"github.com/masumedb/masume/internal/app/search"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/db/engines"
)

func TestASearchFindsTheTableAndOpensItsMatchingRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shop.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	profile := cfg.Profile{
		Name: "shop", Engine: core.EngineSqlite, Database: path,
		AccessMode: cfg.AccessWrite, PageSize: 100, Autocommit: true, WritePlan: cfg.PlanOff,
	}
	session, err := engines.CreateAdapters().Open(context.Background(), profile, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	for _, written := range []string{
		"create table customers (id integer primary key, name text)",
		"insert into customers values (1, 'Ada Lovelace'), (2, 'Bob')",
	} {
		if _, err := session.RunQuery(context.Background(), written, 0, nil); err != nil {
			t.Fatal(err)
		}
	}
	workspace := app.NewWorkspace()
	connection := app.NewConnection(session, nil, false)
	id := workspace.AddConnection(connection)
	explorer.NewService(workspace).ReadCatalog(id, false)
	service := search.NewService(workspace)

	found := service.SearchData(id, "main", "lovelace")
	opened := service.OpenMatch(id, found.ID, 0)

	if found.Problem != "" || len(found.Matches) != 1 || found.Matches[0].Relation.Name != "customers" ||
		!strings.HasPrefix(found.Summary, "1 table of ") {
		t.Fatalf("the search answered %+v", found)
	}
	tab := connection.Tabs[connection.IndexOfTab(opened.Tab)]
	if !opened.Done || tab.Kind != app.TabTable || len(tab.Filter) != 1 || len(tab.Results.Active().State.Result.Rows) != 1 {
		t.Errorf("the match opened %+v with %+v", opened, tab.Filter)
	}
	if none := service.OpenMatch(id, found.ID, 1); none.Tab != 0 {
		t.Errorf("a missing match opened %+v", none)
	}
	newer := service.SearchData(id, "main", "bob")
	if newer.ID == found.ID || len(newer.Matches) != 1 {
		t.Fatalf("the newer search answered %+v", newer)
	}
	if outdated := service.OpenMatch(id, found.ID, 0); outdated.Tab != 0 {
		t.Errorf("a match of an outdated search opened %+v", outdated)
	}
}

func TestAnOlderSearchThatEndsLastKeepsNothing(t *testing.T) {
	connection := &app.Connection{}
	older, newer := connection.StartDataSearch(), connection.StartDataSearch()
	matches := []app.DataMatch{{Table: db.TableRef{Schema: "main", Name: "customers"}}}

	if !connection.KeepDataSearch(newer, matches) || connection.KeepDataSearch(older, nil) {
		t.Fatal("the older search replaced the matches of the newer one")
	}
	if connection.DataSearch.ID != newer || len(connection.DataSearch.Matches) != 1 {
		t.Errorf("the connection keeps %+v", connection.DataSearch)
	}
}
