package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/present"
)

func TestTheObjectMenuCopiesTheDefinition(t *testing.T) {
	capabilities := core.Capabilities{WritesDDL: true}
	for _, held := range [][]app.MenuAction{
		app.BuildObjectActions(present.TreeNode{
			Kind: present.NodeTable, Table: db.TableRef{Name: "orders", Kind: db.RelationTable},
		}, capabilities),
		app.BuildObjectActions(present.TreeNode{
			Kind: present.NodeTable, Table: db.TableRef{Name: "totals", Kind: db.RelationView},
		}, capabilities),
		app.BuildObjectActions(present.TreeNode{Kind: present.NodeObject}, capabilities),
	} {
		found := false
		for _, action := range held {
			found = found || action.ID == app.ObjectCopyDDL
		}
		if !found {
			t.Errorf("the menu %v has no Copy DDL", held)
		}
	}
}

func TestTheTableMenuCopiesTheNameShowsTheDDLAndCountsTheRows(t *testing.T) {
	model, connection, _ := buildTreeDumpModel(t)
	openObjectMenu(t, model, connection, present.NodeTable)
	chooseMenuRow(t, model, connection, app.ObjectCopyName)
	if model.clipboard != "orders" || connection.Notice == nil || connection.Notice.Text != "name copied" {
		t.Errorf("the copy left %q and %+v", model.clipboard, connection.Notice)
	}

	openObjectMenu(t, model, connection, present.NodeTable)
	chooseMenuRow(t, model, connection, app.ObjectShowDDL)
	if tab := connection.Active(); tab.Kind != app.TabTable || tab.Table.Name != "orders" || tab.View != app.ViewDDL {
		t.Errorf("Show DDL opened %s %q on %s", tab.Kind, tab.Table.Name, tab.View)
	}

	openObjectMenu(t, model, connection, present.NodeTable)
	if command := chooseMenuRow(t, model, connection, app.ObjectCountRows); command == nil {
		t.Fatal("Count rows asked the server nothing")
	}
	if connection.Notice == nil || connection.Notice.Text != "counting orders…" {
		t.Errorf("the count shows %+v", connection.Notice)
	}
}

func TestTheTableMenuWritesTheTableCopyIntoTheEditor(t *testing.T) {
	model, connection, session := buildTreeDumpModel(t)
	session.offlineSession.capabilities = core.Capabilities{WritesDDL: true, CopiesTable: true}
	openObjectMenu(t, model, connection, present.NodeTable)
	chooseMenuRow(t, model, connection, app.ObjectCopyTable)
	overlay := connection.Overlay
	if overlay.Prompt != app.PromptTableCopyName || overlay.Draft.Text != "orders_copy" {
		t.Fatalf("the menu row opened %q with %q", overlay.Prompt, overlay.Draft.Text)
	}
	pressKey(t, model, tea.KeyPressMsg{Code: tea.KeyEnter})
	tab := connection.Active()
	if connection.Overlay.IsOpen() || model.readTabView(tab).focus != app.PaneEditor ||
		!strings.Contains(tab.Editor.Text, "\"orders_copy\"") || !strings.Contains(tab.Editor.Text, "\"orders\"") {
		t.Errorf("the editor holds %q", tab.Editor.Text)
	}
}
