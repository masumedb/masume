package diagram_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/diagram"
	"github.com/masumedb/masume/internal/app/explorer"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db/engines"
	"github.com/masumedb/masume/internal/format"
)

func TestTheDiagramOfATableHoldsTheTablesItsKeysJoin(t *testing.T) {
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
		"create table orders (id integer primary key, customer_id integer references customers (id))",
		"create table lines (id integer primary key, order_id integer references orders (id))",
	} {
		if _, err := session.RunQuery(context.Background(), written, 0, nil); err != nil {
			t.Fatal(err)
		}
	}
	workspace := app.NewWorkspace()
	id := workspace.AddConnection(app.NewConnection(session, nil, false))
	explorer.NewService(workspace).ReadCatalog(id, false)
	service := diagram.NewService(workspace)

	view := service.ReadDiagram(id, "main", "orders")

	roles := map[string]string{}
	for _, table := range view.Tables {
		roles[table.Name] = table.Role
	}
	if view.Problem != "" || view.Title != "main.orders" || len(view.Tables) != 3 || view.Tables[0].Name != "orders" ||
		roles["customers"] != diagram.RoleParent || roles["lines"] != diagram.RoleChild || len(view.Links) != 2 {
		t.Fatalf("the diagram is %+v", view)
	}
	written, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	var sent diagram.DiagramView
	if err := json.Unmarshal(written, &sent); err != nil {
		t.Fatal(err)
	}
	root, related := sent.BuildDrawnTables()
	if root.Name != "orders" || len(related) != 2 || len(root.ForeignKeys) != 1 ||
		root.ForeignKeys[0].TargetTable != "customers" {
		t.Errorf("the drawn tables are %+v and %+v", root, related)
	}
	if missing := service.ReadDiagram(id, "main", "missing"); missing.Problem != format.TableNotInCatalog+"missing" {
		t.Errorf("a missing table answered %+v", missing)
	}
}
