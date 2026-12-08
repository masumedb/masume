package explorer_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/explorer"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/cli"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/db/engines"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/hist"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/task"
)

// openSession opens a SQLite file of two related tables and an attached empty file.
func openSession(t *testing.T) db.Session {
	t.Helper()
	directory := t.TempDir()
	path := filepath.Join(directory, "shop.db")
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
		"create table orders (id integer primary key, customer_id integer references customers (id))",
		"attach database '" + filepath.Join(directory, "empty.db") + "' as empty_one",
	} {
		if _, err := session.RunQuery(context.Background(), written, 0, nil); err != nil {
			t.Fatal(err)
		}
	}
	return session
}

// openWorkspace returns a workspace with a history store and one connection on the session.
func openWorkspace(t *testing.T, session db.Session) (*app.Workspace, int, *app.Connection, *hist.Store) {
	t.Helper()
	store, err := hist.Open(filepath.Join(t.TempDir(), "history.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	workspace := app.NewClientWorkspace(cli.Client{History: store})
	connection := app.NewConnection(session, nil, false)
	return workspace, workspace.AddConnection(connection), connection, store
}

// findRow returns the row of the tree with that label.
func findRow(t *testing.T, tree explorer.TreeView, label string) explorer.TreeRowView {
	t.Helper()
	at := slices.IndexFunc(tree.Rows, func(row explorer.TreeRowView) bool { return row.Label == label })
	if at < 0 {
		t.Fatalf("the tree has no %q: %+v", label, tree.Rows)
	}
	return tree.Rows[at]
}

func TestReadCatalogDrawsTheTablesAndASchemaThatHoldsNothing(t *testing.T) {
	workspace, id, connection, store := openWorkspace(t, openSession(t))
	service := explorer.NewService(workspace)

	if read := service.ReadCatalog(id, true); !read.Done || read.Notice != format.ExplorerReloaded {
		t.Fatalf("the read answered %+v", read)
	}
	if connection.Catalog.Loading || len(connection.Catalog.Tables) != 2 {
		t.Errorf("the catalog holds %+v", connection.Catalog.Tables)
	}
	tree := service.ReadTree(id)
	findRow(t, tree, "empty_one")
	main := findRow(t, tree, "main")
	if !main.Favourite {
		t.Errorf("the main row is %+v", main)
	}
	if !main.Expanded {
		service.SetTreeRow(id, main.ID, true)
	}
	orders := findRow(t, service.ReadTree(id), "orders")
	if orders.Relation == nil || orders.Relation.Name != "orders" || !orders.Menu || !orders.Favourite ||
		orders.Role != "accent" {
		t.Errorf("the orders row is %+v", orders)
	}
	if _, saved := task.ReadCachedCatalog(store, "shop"); !saved {
		t.Error("the catalog of the start database was not saved")
	}
}

func TestAnOpenedRelationReadsItsColumns(t *testing.T) {
	workspace, id, _, _ := openWorkspace(t, openSession(t))
	service := explorer.NewService(workspace)
	service.ReadCatalog(id, false)
	if main := findRow(t, service.ReadTree(id), "main"); !main.Expanded {
		service.SetTreeRow(id, main.ID, true)
	}

	service.SetTreeRow(id, findRow(t, service.ReadTree(id), "orders").ID, true)

	column := findRow(t, service.ReadTree(id), "customer_id")
	if column.Icon != "foreign-key" || column.Reference != "orders.customer_id" || column.Table == nil ||
		column.Favourite {
		t.Errorf("the column row is %+v", column)
	}
	service.SetTreeRow(id, findRow(t, service.ReadTree(id), "orders").ID, false)
	if slices.ContainsFunc(service.ReadTree(id).Rows, func(row explorer.TreeRowView) bool { return row.Label == "customer_id" }) {
		t.Error("the closed fold still shows its columns")
	}
}

func TestTheSavedCatalogIsDrawnWhileTheFirstReadRuns(t *testing.T) {
	workspace, id, connection, store := openWorkspace(t, openSession(t))
	orders := db.TableRef{Schema: "main", Name: "saved_orders", Kind: db.RelationTable}
	if err := task.KeepCatalog(store, "shop", []string{"main"}, []db.TableRef{orders}, nil, nil); err != nil {
		t.Fatal(err)
	}
	service := explorer.NewService(workspace)

	connection.Catalog.Loading = true
	service.ReadCachedCatalog(id)
	if len(connection.Catalog.Tables) != 1 || connection.Catalog.Tables[0].Name != "saved_orders" || !connection.Catalog.Loading {
		t.Fatalf("the catalog holds %+v", connection.Catalog.Tables)
	}

	service.ReadCatalog(id, false)
	if err := task.KeepCatalog(store, "shop", []string{"main"}, []db.TableRef{orders}, nil, nil); err != nil {
		t.Fatal(err)
	}
	service.ReadCachedCatalog(id)
	if slices.ContainsFunc(connection.Catalog.Tables, func(table db.TableRef) bool { return table.Name == "saved_orders" }) {
		t.Errorf("the saved catalog replaced the read of the server: %+v", connection.Catalog.Tables)
	}
}

// switchingSession is a session whose catalog read puts another session in place on the
// connection, as a database switch during the read does.
type switchingSession struct {
	db.Session
	switchTo func()
}

func (session *switchingSession) ListTables(ctx context.Context) ([]db.TableRef, error) {
	session.switchTo()
	return session.Session.ListTables(ctx)
}

func TestACatalogReadOfAReplacedSessionKeepsNothing(t *testing.T) {
	base := openSession(t)
	switching := &switchingSession{Session: base}
	workspace, id, connection, _ := openWorkspace(t, switching)
	switching.switchTo = func() {
		connection.Lock()
		connection.Session = base
		connection.Unlock()
	}

	read := explorer.NewService(workspace).ReadCatalog(id, false)

	if read.Done || len(connection.Catalog.Tables) != 0 || !connection.Catalog.Loading {
		t.Errorf("the read answered %+v and the catalog holds %+v", read, connection.Catalog.Tables)
	}
}

// describeSwitchingSession is a session whose read of the columns of a table puts another
// session in place on the connection, as a database switch during the read does.
type describeSwitchingSession struct {
	db.Session
	switchTo func()
}

func (session *describeSwitchingSession) DescribeTable(ctx context.Context, table db.TableRef) (db.TableDetail, error) {
	session.switchTo()
	return session.Session.DescribeTable(ctx, table)
}

func TestAColumnReadOfAReplacedSessionKeepsNothing(t *testing.T) {
	base := openSession(t)
	switching := &describeSwitchingSession{Session: base}
	workspace, id, connection, _ := openWorkspace(t, switching)
	switching.switchTo = func() {
		connection.Lock()
		connection.Session = base
		connection.Unlock()
	}
	service := explorer.NewService(workspace)
	service.ReadCatalog(id, false)
	orders, _ := connection.Catalog.FindTable("main", "orders")

	service.ReadTableDetail(id, orders)

	if len(connection.Catalog.Details) != 0 {
		t.Errorf("the catalog holds the columns %+v", connection.Catalog.Details)
	}
}

func TestACatalogReadReadsTheColumnsOfEveryOpenRelation(t *testing.T) {
	workspace, id, connection, _ := openWorkspace(t, openSession(t))
	service := explorer.NewService(workspace)
	service.ReadCatalog(id, false)
	if main := findRow(t, service.ReadTree(id), "main"); !main.Expanded {
		service.SetTreeRow(id, main.ID, true)
	}
	service.SetTreeRow(id, findRow(t, service.ReadTree(id), "orders").ID, true)
	service.SetTreeRow(id, findRow(t, service.ReadTree(id), "customers").ID, true)

	service.ReadCatalog(id, false)

	for _, tableID := range []string{"table:main.orders", "table:main.customers"} {
		if state := connection.Catalog.Details[tableID]; state.Kind != present.DetailReady {
			t.Errorf("the columns of %s are %+v", tableID, state)
		}
	}
}

// otherDatabaseSession is a session on another database of the server of a session.
type otherDatabaseSession struct {
	db.Session
}

func (session *otherDatabaseSession) Describe() db.SessionDescriptor {
	described := session.Session.Describe()
	described.Profile.Database = "sales"
	return described
}

func TestAFavouriteIsKeptOnTheProfileDatabaseOnly(t *testing.T) {
	session := openSession(t)
	workspace, id, connection, store := openWorkspace(t, session)
	service := explorer.NewService(workspace)
	service.ReadCatalog(id, false)
	main := findRow(t, service.ReadTree(id), "main")
	if !main.Expanded {
		service.SetTreeRow(id, main.ID, true)
	}
	orders := findRow(t, service.ReadTree(id), "orders")

	if marked := service.ToggleFavourite(id, orders.ID); !marked.Done {
		t.Fatalf("the mark answered %+v", marked)
	}
	if favourites, _ := store.ListFavourites("shop"); len(favourites) != 1 || favourites[0].Name != "orders" {
		t.Errorf("the store holds the favourites %+v", favourites)
	}
	connection.Marks.Favourites = nil
	service.ReadMarks(id)
	if len(connection.Marks.Favourites) != 1 {
		t.Errorf("the marks read back %+v", connection.Marks.Favourites)
	}

	connection.Session = &otherDatabaseSession{Session: session}
	connection.Marks.Favourites = nil
	service.ReadMarks(id)
	if len(connection.Marks.Favourites) != 0 {
		t.Errorf("the profile marks reached another database: %+v", connection.Marks.Favourites)
	}
	if refused := service.ToggleFavourite(id, orders.ID); refused.Problem != app.NoFavouriteHere {
		t.Errorf("the mark on another database answered %+v", refused)
	}
}

func TestAnOpenedSchemaIsRecordedAsVisited(t *testing.T) {
	workspace, id, connection, store := openWorkspace(t, openSession(t))
	service := explorer.NewService(workspace)
	service.ReadCatalog(id, false)
	empty := findRow(t, service.ReadTree(id), "empty_one")

	if opened := service.SetTreeRow(id, empty.ID, true); !opened.Done {
		t.Fatalf("the fold answered %+v", opened)
	}

	if recent, _ := store.ListRecentSchemas("shop", core.RecentLimit); len(recent) != 1 || recent[0].Schema != "empty_one" {
		t.Errorf("the store holds the visits %+v", recent)
	}
	if len(connection.Marks.Recent) != 1 {
		t.Errorf("the connection holds the visits %+v", connection.Marks.Recent)
	}
}

func TestARevealedSchemaIsRecordedAsVisitedOnTheProfileDatabaseOnly(t *testing.T) {
	session := openSession(t)
	_, _, connection, _ := openWorkspace(t, session)

	rowID, opened := connection.RevealSchema("empty_one", time.Now())

	if !connection.Tree.Expanded[rowID] || opened.Visited != "empty_one" || len(connection.Marks.Recent) != 1 {
		t.Errorf("the reveal opened %+v and the visits are %+v", opened, connection.Marks.Recent)
	}
	connection.Session = &otherDatabaseSession{Session: session}
	connection.Marks.Recent = nil
	if _, opened := connection.RevealSchema("main", time.Now()); opened.Visited != "" || len(connection.Marks.Recent) != 0 {
		t.Errorf("another database recorded %+v and the visits %+v", opened, connection.Marks.Recent)
	}
}

func TestTheFilterKeepsTheMatchingRows(t *testing.T) {
	workspace, id, _, _ := openWorkspace(t, openSession(t))
	service := explorer.NewService(workspace)
	service.ReadCatalog(id, false)

	tree := service.FilterTree(id, "custom")

	if tree.Filter != "custom" || !strings.Contains(tree.Footer, "custom") ||
		slices.ContainsFunc(tree.Rows, func(row explorer.TreeRowView) bool { return row.Label == "orders" }) {
		t.Errorf("the filtered tree is %+v", tree)
	}
}

func TestNamedTablesReadTheirColumns(t *testing.T) {
	workspace, id, connection, _ := openWorkspace(t, openSession(t))
	service := explorer.NewService(workspace)
	service.ReadCatalog(id, false)

	service.ReadNamedTables(id, "select * from orders")

	if state := connection.Catalog.Details["table:main.orders"]; state.Kind != present.DetailReady {
		t.Errorf("the columns of orders are %+v", state)
	}
}
