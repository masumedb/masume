package compare_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/compare"
	"github.com/masumedb/masume/internal/app/explorer"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db/engines"
	"github.com/masumedb/masume/internal/format"
)

// openWorkspace returns a workspace with one SQLite connection. The schema main contains
// customers and orders, and the schema other contains customers with one more column.
func openWorkspace(t *testing.T) (*app.Workspace, int, *app.Connection) {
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
		"create table orders (id integer primary key)",
		"attach database '" + filepath.Join(directory, "other.db") + "' as other",
		"create table other.customers (id integer primary key, name text, city text)",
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

func TestACompareListsTheDifferencesAndWritesTheScript(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	service := compare.NewService(workspace)

	targets := service.ListTargets(id, "main")
	at := slices.IndexFunc(targets.Targets, func(target compare.TargetView) bool { return target.TargetSchema == "other" })
	if at < 0 || targets.Targets[at].Detail != "this connection" || targets.Targets[at].Title != "main → other" ||
		!strings.Contains(targets.Legend, "only in main") {
		t.Fatalf("the targets are %+v", targets)
	}
	opened := service.OpenCompare(id, targets.Targets[at].SchemaCompare)
	service.ReadCompare(id, opened.Tab)
	tab := connection.Tabs[connection.IndexOfTab(opened.Tab)]
	texts := []string{}
	for _, line := range tab.ViewData.DiffLines {
		texts = append(texts, line.Text)
	}
	joined := strings.Join(texts, "\n")
	if !opened.Done || tab.ViewData.Kind != app.DataDiff || !strings.Contains(joined, "city") || !strings.Contains(joined, "orders") {
		t.Fatalf("the compare tab holds %s:\n%s", tab.ViewData.Kind, joined)
	}
	if again := service.OpenCompare(id, targets.Targets[at].SchemaCompare); again.Tab != opened.Tab {
		t.Errorf("the second open answered %+v", again)
	}
	if script := service.WriteScript(id, opened.Tab, false); script.Problem != "" || !strings.Contains(strings.ToLower(script.Text), "city") ||
		script.Notice != format.ScriptCopied {
		t.Errorf("the script is %+v", script)
	}
	if script := service.WriteScript(id, opened.Tab, true); script.Notice != format.ScriptInEditor {
		t.Errorf("the script for the editor is %+v", script)
	}
	if none := service.ReadCompare(id, connection.OpenQueryTab("select 1").ID); none.Idle != format.TabComparesNothing {
		t.Errorf("a query tab compared %+v", none)
	}
}

func TestACompareWaitsForTheTargetConnection(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	service := compare.NewService(workspace)
	tab := connection.OpenCompare(app.SchemaCompare{SourceSchema: "main", TargetProfile: "archive", TargetSchema: "main"})

	read := service.ReadCompare(id, tab.ID)

	if read.Idle != "connect to archive to compare" || tab.ViewData.Reason != read.Idle {
		t.Errorf("the compare answered %+v and the tab holds %+v", read, tab.ViewData)
	}
	if script := service.WriteScript(id, tab.ID, false); script.Problem != "connect to archive to write the script" {
		t.Errorf("the script answered %+v", script)
	}
}
