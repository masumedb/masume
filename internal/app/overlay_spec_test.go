package app_test

import (
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/present"
)

func TestOverlayIsOpenOnlyWhileItOwnsTheKeyboard(t *testing.T) {
	if (app.Overlay{}).IsOpen() || (app.Overlay{Kind: app.OverlayNone}).IsOpen() {
		t.Error("an overlay that is not shown reads as open")
	}
	if !(app.Overlay{Kind: app.OverlayConfirm}).IsOpen() {
		t.Error("a confirm card does not read as open")
	}
}

func TestBuildObjectActionsOffersNothingWithoutDDL(t *testing.T) {
	node := present.TreeNode{Kind: present.NodeTable, Table: db.TableRef{
		Name: "orders", Kind: db.RelationTable,
	}}
	if actions := app.BuildObjectActions(node, core.Capabilities{}); len(actions) != 0 {
		t.Errorf("a server that writes no DDL was offered %v", actions)
	}
}

func TestBuildObjectActionsOffersImportAndSearchOnADocumentServer(t *testing.T) {
	capabilities := core.Capabilities{StoresDocuments: true}
	collection := present.TreeNode{Kind: present.NodeTable, Table: db.TableRef{
		Name: "orders", Kind: db.RelationTable,
	}}
	database := present.TreeNode{Kind: present.NodeSchema, Schema: "shop"}
	listIDs := func(actions []app.MenuAction) string {
		ids := []string{}
		for _, action := range actions {
			ids = append(ids, action.ID)
		}
		return strings.Join(ids, " ")
	}
	if ids := listIDs(app.BuildObjectActions(collection, capabilities)); ids != app.ObjectImportFile {
		t.Errorf("a collection was offered %q", ids)
	}
	if ids := listIDs(app.BuildObjectActions(database, capabilities)); ids !=
		app.ObjectImportNewTable+" "+app.ObjectSearchData {
		t.Errorf("a database was offered %q", ids)
	}
}

func TestBuildObjectActionsDropsImportIntoNewTableWhereItNeedsAKey(t *testing.T) {
	node := present.TreeNode{Kind: present.NodeSchema, Schema: "shop"}
	for _, needsKey := range []bool{false, true} {
		actions := app.BuildObjectActions(node, core.Capabilities{WritesDDL: true, NeedsTableKey: needsKey})
		offered := false
		for _, action := range actions {
			if action.ID == app.ObjectImportNewTable {
				offered = true
			}
		}
		if offered == needsKey {
			t.Errorf("a server that needs a key %v offers the import into a new table: %v", needsKey, offered)
		}
	}
}

func TestBuildObjectActionsDropsTruncateWhereTheServerCannot(t *testing.T) {
	node := present.TreeNode{Kind: present.NodeTable, Table: db.TableRef{
		Name: "orders", Kind: db.RelationTable,
	}}
	actions := app.BuildObjectActions(node, core.Capabilities{WritesDDL: true})
	for _, action := range actions {
		if action.ID == "truncate" {
			t.Fatal("truncate was offered on a server that cannot empty a table")
		}
	}
	actions = app.BuildObjectActions(node, core.Capabilities{
		WritesDDL: true, TruncatesTable: true,
	})
	found := false
	for _, action := range actions {
		if action.ID == "truncate" {
			found = true
		}
	}
	if !found {
		t.Error("truncate was not offered on a server that can empty a table")
	}
}

func TestBuildObjectActionsOffersTheTableCopyWhereTheServerCopiesATable(t *testing.T) {
	node := present.TreeNode{Kind: present.NodeTable, Table: db.TableRef{
		Name: "orders", Kind: db.RelationTable,
	}}
	offers := func(node present.TreeNode, capabilities core.Capabilities) bool {
		for _, action := range app.BuildObjectActions(node, capabilities) {
			if action.ID == app.ObjectCopyTable {
				return true
			}
		}
		return false
	}
	for _, copies := range []bool{false, true} {
		if offered := offers(node, core.Capabilities{WritesDDL: true, CopiesTable: copies}); offered != copies {
			t.Errorf("a server that copies a table %v offers the copy: %v", copies, offered)
		}
	}
	view := present.TreeNode{Kind: present.NodeTable, Table: db.TableRef{Name: "totals", Kind: db.RelationView}}
	if offers(view, core.Capabilities{WritesDDL: true, CopiesTable: true}) {
		t.Error("a view offers the table copy")
	}
}

func TestBuildTableCopyPromptFillsInTheNameOfTheCopy(t *testing.T) {
	prompt := app.BuildTableCopyPrompt(db.TableRef{Schema: "shop", Name: "orders", Kind: db.RelationTable})
	if prompt.Name != "orders_copy" || prompt.Title != "duplicate orders" || !strings.Contains(prompt.Hint, "shop") {
		t.Errorf("the prompt is %+v", prompt)
	}
}

func TestBuildObjectTitleNamesTheNode(t *testing.T) {
	for _, held := range []struct {
		node present.TreeNode
		want string
	}{
		{present.TreeNode{Kind: present.NodeSchema, Schema: "public"}, "schema public"},
		{present.TreeNode{Kind: present.NodeTable, Table: db.TableRef{
			Name: "orders", Kind: db.RelationTable,
		}}, "table orders"},
		{present.TreeNode{Kind: present.NodeObject, Object: db.SchemaObject{
			Name: "total_of", Kind: db.ObjectFunction,
		}}, "function total_of"},
		{present.TreeNode{}, ""},
	} {
		if title := app.BuildObjectTitle(held.node); title != held.want {
			t.Errorf("title reads %q, wanted %q", title, held.want)
		}
	}
}
