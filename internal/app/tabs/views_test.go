package tabs_test

import (
	"path/filepath"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/tabs"
	"github.com/masumedb/masume/internal/cli"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/hist"
)

// openStoredWorkspace returns the workspace of openWorkspace with a history store, and the
// store.
func openStoredWorkspace(t *testing.T) (*app.Workspace, int, *app.Connection, *hist.Store) {
	t.Helper()
	store, err := hist.Open(filepath.Join(t.TempDir(), "history.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	_, _, connection := openWorkspace(t)
	workspace := app.NewClientWorkspace(cli.Client{History: store})
	return workspace, workspace.AddConnection(connection), connection, store
}

func TestTheTabsAreListedWithTheirTextAndTheTabOnShow(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	connection.Tabs = append(connection.Tabs, app.NewTableTab(101, db.TableRef{Schema: "main", Name: "customers", Kind: db.RelationTable}, "select * from customers"))
	connection.ActivateTab(1)

	listed := tabs.NewService(workspace).ListTabs(id)

	if len(listed.Tabs) != 3 || listed.Active != 100 || listed.Tabs[1].Text != "select 2" {
		t.Fatalf("the tabs are %+v", listed)
	}
	if relation := listed.Tabs[2].Relation; relation == nil || relation.Name != "customers" || listed.Tabs[2].Kind != "table" ||
		len(listed.Tabs[2].Views.Views) == 0 {
		t.Errorf("the table tab is %+v", listed.Tabs[2])
	}
}

func TestANewQueryTabIsAppendedAndTheTabsAreStoredOnceTheyChange(t *testing.T) {
	workspace, id, connection, store := openStoredWorkspace(t)
	service := tabs.NewService(workspace)

	opened := service.OpenQueryTab(id, "select 3")
	if opened.ID == 0 || opened.Text != "select 3" || opened.Caret != 0 || connection.Active().ID != opened.ID || len(connection.Tabs) != 3 {
		t.Fatalf("the new tab is %+v among %d tabs", opened, len(connection.Tabs))
	}
	if views := service.SetEditorText(id, opened.ID, "select 33", 9, 9); views.View != "data" {
		t.Errorf("the new tab draws %+v", views)
	}
	service.MoveTab(id, opened.ID, 0)
	service.ShowTab(id, connection.Tabs[1].ID)

	saved, found, err := store.FindWorkspace("tabs")
	if err != nil || !found {
		t.Fatalf("the tabs were not stored: %v", err)
	}
	if len(saved.Tabs) != 3 || saved.Tabs[0].SQL != "select 33" || saved.ActiveIndex != 1 {
		t.Errorf("the stored tabs are %+v", saved)
	}
}

func TestAClosedTabOpensAgainWithItsText(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	service := tabs.NewService(workspace)
	if missing := service.ReopenTab(id); missing.Done || missing.Notice == "" {
		t.Fatalf("a reopen with no closed tab returned %+v", missing)
	}
	closed := connection.Tabs[1]
	if outcome := service.CloseTab(id, closed.ID); !outcome.Done {
		t.Fatalf("the close returned %+v", outcome)
	}

	reopened := service.ReopenTab(id)

	if !reopened.Done || reopened.Tab != closed.ID || connection.Active().Editor.Text != "select 2" {
		t.Errorf("the reopen returned %+v with the tab %d on show", reopened, connection.Active().ID)
	}
}

func TestAReopenOnAConnectionWithNoTabsShowsTheNotice(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	connection.Tabs = nil

	reopened := tabs.NewService(workspace).ReopenTab(id)

	if reopened.Done || reopened.Notice == "" {
		t.Errorf("the reopen returned %+v", reopened)
	}
}

func TestToggleEditorHidesAndShowsTheEditorAndStoresTheTabs(t *testing.T) {
	workspace, id, connection, store := openStoredWorkspace(t)
	service := tabs.NewService(workspace)
	table := app.NewTableTab(101, db.TableRef{Schema: "main", Name: "customers", Kind: db.RelationTable}, "select * from customers")
	connection.Tabs = append(connection.Tabs, table)
	listed := service.ListTabs(id)
	if !listed.Tabs[1].Editor || listed.Tabs[2].Editor {
		t.Fatalf("the query tab shows the editor: %v, the table tab: %v", listed.Tabs[1].Editor, listed.Tabs[2].Editor)
	}

	shown := service.ToggleEditor(id, table.ID)

	if !shown.Done || !shown.Shown || !table.EditorVisible() {
		t.Fatalf("the toggle returned %+v", shown)
	}
	saved, found, err := store.FindWorkspace("tabs")
	if err != nil || !found {
		t.Fatalf("the tabs were not stored: %v", err)
	}
	if state := saved.Tabs[2].State.EditorShown; state == nil || !*state {
		t.Errorf("the stored table tab shows the editor: %v", state)
	}
	if hidden := service.ToggleEditor(id, table.ID); !hidden.Done || hidden.Shown || table.EditorVisible() {
		t.Errorf("the second toggle returned %+v", hidden)
	}
}

func TestToggleEditorKeepsThePaneOfABuilderTab(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	builder := app.NewBuilderTab(102)
	connection.Tabs = append(connection.Tabs, builder)

	toggled := tabs.NewService(workspace).ToggleEditor(id, builder.ID)

	if toggled.Done || !toggled.Shown || toggled.Notice != format.EditorNotToggled || !builder.EditorVisible() {
		t.Errorf("the toggle returned %+v", toggled)
	}
}

func TestNameTabWritesTheNameAsTheFirstLineCommentOfTheQuery(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	service := tabs.NewService(workspace)

	named := service.NameTab(id, 100, "orders")

	if !named.Done || named.Text != "-- orders\nselect 2" || named.Title != "orders" || connection.Tabs[1].Editor.Text != named.Text {
		t.Fatalf("the name returned %+v", named)
	}
	if read := service.ReadTabName(id, 100); read.Name != "orders" {
		t.Errorf("the name card starts from %+v", read)
	}
}

func TestNameTabRefusesATableTab(t *testing.T) {
	workspace, id, connection := openWorkspace(t)
	connection.Tabs = append(connection.Tabs, app.NewTableTab(101, db.TableRef{Schema: "main", Name: "customers", Kind: db.RelationTable}, "select * from customers"))
	service := tabs.NewService(workspace)
	before := connection.Tabs[1].Editor.Text

	if read := service.ReadTabName(id, 101); read.Done || read.Notice == "" {
		t.Errorf("the name card of a table tab returned %+v", read)
	}
	if named := service.NameTab(id, 101, "x"); named.Done || named.Notice == "" || connection.Tabs[1].Editor.Text != before {
		t.Errorf("the name of a table tab returned %+v", named)
	}
}
