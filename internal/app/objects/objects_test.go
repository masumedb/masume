package objects_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/explorer"
	"github.com/masumedb/masume/internal/app/objects"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db/engines"
	"github.com/masumedb/masume/internal/format"
)

// openWorkspace returns a workspace with one SQLite connection of two related tables, two
// customers and a trigger, with its catalog read.
func openWorkspace(t *testing.T) (*app.Workspace, int, *app.Connection) {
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
		"create table orders (id integer primary key, customer_id integer references customers (id))",
		"insert into customers values (1, 'Ada'), (2, 'Bob')",
		"create trigger name_check before insert on customers begin select 1; end",
	} {
		if _, err := session.RunQuery(context.Background(), written, 0, nil); err != nil {
			t.Fatal(err)
		}
	}
	workspace := app.NewWorkspace()
	connection := app.NewConnection(session, nil, false)
	id := workspace.AddConnection(connection)
	explorer.NewService(workspace).ReadCatalog(id, false)
	return workspace, id, connection
}

const customersRow = "table:main.customers"

func TestTheObjectMenuOfATableHasItsActions(t *testing.T) {
	workspace, id, _ := openWorkspace(t)
	service := objects.NewService(workspace)

	menu := service.ReadObjectMenu(id, customersRow)

	ids := []string{}
	for _, action := range menu.Actions {
		ids = append(ids, action.ID)
	}
	if menu.Title != "table customers" || !slices.Contains(ids, app.ObjectGenerateInsert) ||
		!slices.Contains(ids, app.ObjectDropRelation) || !slices.Contains(ids, app.ObjectCountRows) {
		t.Errorf("the menu is %q with %v", menu.Title, ids)
	}
	at := slices.IndexFunc(menu.Actions, func(action objects.ActionView) bool { return action.ID == app.ObjectCountRows })
	if at >= 0 && menu.Actions[at].Running != format.DescribeCounting("customers") {
		t.Errorf("the count action is %+v", menu.Actions[at])
	}
	if none := service.ReadObjectMenu(id, "table:main.missing"); len(none.Actions) != 0 {
		t.Errorf("a missing row has the menu %+v", none)
	}
}

func TestTheObjectMenuWritesStatementsAndTheTableCopy(t *testing.T) {
	workspace, id, _ := openWorkspace(t)
	service := objects.NewService(workspace)

	if statement := service.BuildObjectStatement(id, customersRow, app.ObjectGenerateSelect); !strings.Contains(statement.Text, "customers") ||
		statement.Notice != "" {
		t.Errorf("the select is %+v", statement)
	}
	if statement := service.BuildObjectStatement(id, customersRow, app.ObjectDropRelation); statement.Text == "" ||
		statement.Notice != format.StatementInEditor {
		t.Errorf("the drop is %+v", statement)
	}
	if prompt := service.ReadTableCopy(id, customersRow); prompt.Name != "customers_copy" || prompt.Title != "duplicate customers" {
		t.Errorf("the prompt is %+v", prompt)
	}
	if statement := service.BuildTableCopy(id, customersRow, "customers_copy"); !strings.Contains(statement,
		"create table \"main\".\"customers_copy\" as select * from \"main\".\"customers\";") {
		t.Errorf("the table copy is %q", statement)
	}
}

func TestTheDefinitionAndTheCountOfATable(t *testing.T) {
	workspace, id, _ := openWorkspace(t)
	service := objects.NewService(workspace)

	if copied := service.CopyDefinition(id, customersRow); copied.Problem != "" || copied.Notice != format.DefinitionCopied ||
		!strings.Contains(strings.ToLower(copied.Text), "create table") {
		t.Errorf("the copy answered %+v", copied)
	}
	if read := service.ReadDefinition(id, customersRow); read.Notice != "" || read.Text == "" {
		t.Errorf("the read answered %+v", read)
	}
	if counted := service.CountRelation(id, customersRow); counted.Notice != "customers: 2 rows" {
		t.Errorf("the count answered %+v", counted)
	}
}

func TestOpenTableReadsTheRelationInItsTab(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	service := objects.NewService(workspace)

	opened := service.OpenTable(id, "main", "customers", false)
	again := service.OpenTable(id, "main", "customers", false)
	other := service.OpenTable(id, "main", "customers", true)

	if !opened.Done || opened.Tab == 0 || again.Tab != opened.Tab || other.Tab == opened.Tab {
		t.Fatalf("the opens answered %+v, %+v and %+v", opened, again, other)
	}
	tab := connection.Tabs[connection.IndexOfTab(opened.Tab)]
	if tab.Kind != app.TabTable || tab.Results.Active() == nil || len(tab.Results.Active().State.Result.Rows) != 2 {
		t.Errorf("the tab is %s with %+v", tab.Kind, tab.Results.Active())
	}
	if missing := service.OpenTable(id, "main", "missing", false); missing.Tab != 0 || missing.Notice != format.TableNotInCatalog+"missing" {
		t.Errorf("a missing table answered %+v", missing)
	}
}

func TestOpenTableWithEditorShowsTheEditorOfTheTableTab(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	service := objects.NewService(workspace)
	plain := service.OpenTable(id, "main", "customers", false)
	tab := connection.Tabs[connection.IndexOfTab(plain.Tab)]
	if tab.EditorVisible() {
		t.Fatalf("Open showed the editor")
	}

	opened := service.OpenTableWithEditor(id, "main", "customers")

	if !opened.Done || opened.Tab != plain.Tab || !tab.EditorVisible() {
		t.Fatalf("the open answered %+v, and the editor is shown: %v", opened, tab.EditorVisible())
	}
	if tab.Results.Active() == nil || len(tab.Results.Active().State.Result.Rows) != 2 {
		t.Errorf("the tab read %+v", tab.Results.Active())
	}
}

func TestTheViewsOfATableTab(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	service := objects.NewService(workspace)
	tab := connection.OpenTable(connection.Catalog.Tables[0], "")
	tab.View = app.ViewColumns

	columns := service.ReadView(id, tab.ID, app.ViewColumns)
	ddl := service.ReadView(id, tab.ID, app.ViewDDL)

	if len(columns.Headers) != 5 || len(columns.Rows) != 2 || columns.Rows[0][4] != "primary key" {
		t.Errorf("the columns are %+v", columns)
	}
	if tab.ViewData.Kind != app.DataColumns {
		t.Errorf("the tab keeps %s, wanted the columns of the view on show", tab.ViewData.Kind)
	}
	if !strings.Contains(strings.ToLower(ddl.Text), "create table") {
		t.Errorf("the definition is %+v", ddl)
	}
	if query := service.ReadView(id, connection.OpenQueryTab("select 1").ID, app.ViewColumns); query.Reason != format.TabShowsStatement {
		t.Errorf("a query tab answered %+v", query)
	}
}

func TestAnObjectTabReadsTheDefinition(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	service := objects.NewService(workspace)
	object := explorer.ObjectView{Schema: "main", Name: "name_check", Kind: "trigger"}

	opened := service.OpenObject(id, object)
	service.ReadView(id, opened.Tab, app.ViewDDL)

	tab := connection.Tabs[connection.IndexOfTab(opened.Tab)]
	if !opened.Done || tab.Kind != app.TabObject || tab.ViewData.Kind != app.DataDDL ||
		!strings.Contains(strings.ToLower(strings.Join(tab.ViewData.Lines, "\n")), "create trigger name_check") {
		t.Errorf("the object tab holds %+v after %+v", tab.ViewData, opened)
	}
	if again := service.OpenObject(id, object); again.Tab != opened.Tab {
		t.Errorf("the second open answered %+v", again)
	}
}
