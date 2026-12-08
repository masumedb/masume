package builder_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/builder"
	"github.com/masumedb/masume/internal/app/explorer"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/db/engines"
	"github.com/masumedb/masume/internal/keymap"
)

// openWorkspace returns a workspace with one SQLite connection of two related tables.
func openWorkspace(t *testing.T, readsCatalog bool) (*app.Workspace, int, *app.Connection) {
	t.Helper()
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
		"create table customers (id integer primary key, name text not null)",
		"create table orders (id integer primary key, customer_id integer references customers (id), total integer)",
	} {
		if _, err := session.RunQuery(context.Background(), written, 0, nil); err != nil {
			t.Fatal(err)
		}
	}
	workspace := app.NewWorkspace()
	connection := app.NewConnection(session, nil, false)
	id := workspace.AddConnection(connection)
	if readsCatalog {
		explorer.NewService(workspace).ReadCatalog(id, false)
	}
	return workspace, id, connection
}

func TestOpenBuilderAsksForATableOfTheCatalog(t *testing.T) {
	workspace, id, _ := openWorkspace(t, false)
	service := builder.NewService(workspace)
	empty := service.OpenBuilder(id)
	if empty.Tab == 0 || empty.Problem != app.NoBuilderTable || empty.Follow != "" {
		t.Errorf("a builder of no catalog opened %+v", empty)
	}

	workspace, id, _ = openWorkspace(t, true)
	service = builder.NewService(workspace)
	opened := service.OpenBuilder(id)
	if opened.Follow != string(app.BuilderFollowTables) || opened.Problem != "" {
		t.Errorf("the builder opened %+v", opened)
	}
	if tables := service.ListTables(id); len(tables) != 2 || tables[0].Label != "main.customers" {
		t.Errorf("the tables are %+v", tables)
	}
}

func TestAddTableOnAnEmptyCatalogShowsTheProblem(t *testing.T) {
	workspace, id, _ := openWorkspace(t, false)
	service := builder.NewService(workspace)
	tab := service.OpenBuilder(id).Tab

	added := service.RunAction(id, tab, string(keymap.ActionAddBuilderTable))
	if added.Problem != app.NoBuilderTable || added.Follow != "" {
		t.Errorf("the add of a table on an empty catalog is %+v", added)
	}
}

func TestAddTableJoinsOnTheForeignKeyAndWritesTheSQL(t *testing.T) {
	workspace, id, _ := openWorkspace(t, true)
	service := builder.NewService(workspace)
	tab := service.OpenBuilder(id).Tab

	first := service.AddTable(id, tab, "main", "orders")
	if first.Join != nil || len(first.Builder.Tables) != 1 || len(first.Builder.Tables[0].Columns) != 3 {
		t.Fatalf("the first table is %+v", first)
	}
	second := service.AddTable(id, tab, "main", "customers")
	if second.Join == nil || second.Join.Note != app.DescribeJoinSource(true) {
		t.Fatalf("the second table joined %+v", second.Join)
	}

	service.MoveCursor(id, tab, 0, 2)
	picked := service.RunAction(id, tab, string(keymap.ActionPickColumn))
	if len(picked.Builder.Fields) != 1 || picked.Builder.Fields[0].Name != "o.total" {
		t.Errorf("the fields are %+v", picked.Builder.Fields)
	}
	edited := service.RunAction(id, tab, string(keymap.ActionEditBuilderRow))
	if edited.Follow != string(app.BuilderFollowField) || edited.Field == nil || edited.Field.Title != "o.total" {
		t.Fatalf("the edit of a column is %+v", edited)
	}
	service.SetField(id, tab, "sum", "spent", "desc")
	view := service.SetFilter(id, tab, -1, "c.name <> ''")
	if !strings.Contains(view.SQL, "sum(o.total) as spent") || !strings.Contains(view.SQL, "c.name <> ''") {
		t.Errorf("the SQL is %s", view.SQL)
	}
	sent := service.RunAction(id, tab, string(keymap.ActionSendToEditor))
	if sent.Follow != string(app.BuilderFollowEditor) || sent.SQL != view.SQL {
		t.Errorf("the send is %+v", sent)
	}
	filter := service.MoveCursor(id, tab, -1, 0)
	if filter.Section != string(app.BuilderFilters) {
		t.Errorf("the cursor stands in %q", filter.Section)
	}
	if asked := service.RunAction(id, tab, string(keymap.ActionEditBuilderRow)); asked.Follow != string(app.BuilderFollowFilter) || asked.Filter != "c.name <> ''" {
		t.Errorf("the edit of a filter is %+v", asked)
	}
}

func TestAnEmptyBuilderSendsNothing(t *testing.T) {
	workspace, id, _ := openWorkspace(t, true)
	service := builder.NewService(workspace)
	tab := service.OpenBuilder(id).Tab
	if sent := service.RunAction(id, tab, string(keymap.ActionSendToEditor)); sent.Problem != app.EmptyBuilderProblem {
		t.Errorf("an empty builder sent %+v", sent)
	}
}

func TestReadBuilderReadsTheTablesOfARestoredBuilder(t *testing.T) {
	workspace, id, connection := openWorkspace(t, true)
	service := builder.NewService(workspace)
	tab := service.OpenBuilder(id).Tab
	connection.Lock()
	connection.Tabs[connection.IndexOfTab(tab)].Builder.AddTable(db.TableRef{Schema: "main", Name: "customers"})
	connection.Unlock()

	view := service.ReadBuilder(id, tab)
	if len(view.Tables) != 1 || len(view.Tables[0].Columns) != 2 {
		t.Errorf("the restored builder is %+v", view.Tables)
	}
}

// describeHookSession runs a hook before it describes a table.
type describeHookSession struct {
	db.Session
	hook func()
}

func (session *describeHookSession) DescribeTable(ctx context.Context, ref db.TableRef) (db.TableDetail, error) {
	session.hook()
	return session.Session.DescribeTable(ctx, ref)
}

func TestReadTableReturnsThePaneAfterTheTableWasDropped(t *testing.T) {
	workspace, id, connection := openWorkspace(t, true)
	service := builder.NewService(workspace)
	tab := service.OpenBuilder(id).Tab
	service.AddTable(id, tab, "main", "orders")

	connection.Lock()
	held := connection.Tabs[connection.IndexOfTab(tab)].Builder
	at, joins := held.AddTable(db.TableRef{Schema: "main", Name: "customers"})
	connection.Session = &describeHookSession{Session: connection.Session, hook: func() {
		connection.Lock()
		held.DropTable(at)
		connection.Unlock()
	}}
	connection.Unlock()

	read := service.ReadTable(id, tab, at, joins)
	if len(read.Builder.Tables) != 1 || read.Builder.Tables[0].Title != "main.orders" || read.Join != nil {
		t.Errorf("the read of a dropped table returned %+v", read)
	}
}
