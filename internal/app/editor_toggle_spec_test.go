package app_test

import (
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/db"
)

func TestEachKindOfTabOpensWithItsEditorState(t *testing.T) {
	table := db.TableRef{Schema: "public", Name: "orders"}
	for _, held := range []struct {
		name    string
		tab     *app.Tab
		shown   bool
		toggles bool
	}{
		{"query", app.NewQueryTab(1, "select 1"), true, true},
		{"table", app.NewTableTab(2, table, "select * from orders"), false, true},
		{"builder", app.NewBuilderTab(3), true, false},
		{"object", app.NewObjectTab(4, db.SchemaObject{Name: "order_totals"}), false, false},
	} {
		t.Run(held.name, func(t *testing.T) {
			if held.tab.EditorVisible() != held.shown || held.tab.TogglesEditor() != held.toggles {
				t.Errorf("the tab shows the editor: %v, toggles it: %v", held.tab.EditorVisible(), held.tab.TogglesEditor())
			}
		})
	}
}

func TestToggleEditorShowsAndHidesTheEditorOfATableTab(t *testing.T) {
	tab := app.NewTableTab(1, db.TableRef{Schema: "public", Name: "orders"}, "select * from orders")

	if !tab.ToggleEditor() || !tab.EditorVisible() || !tab.EditsText() {
		t.Fatalf("the shown editor is drawn: %v, takes text: %v", tab.EditorVisible(), tab.EditsText())
	}
	if tab.Editor.Text != "select * from orders" {
		t.Errorf("the editor holds %q", tab.Editor.Text)
	}
	if !tab.ToggleEditor() || tab.EditorVisible() || tab.EditsText() {
		t.Errorf("the hidden editor is drawn: %v, takes text: %v", tab.EditorVisible(), tab.EditsText())
	}
}

func TestToggleEditorHidesEditsTextOfAQueryTab(t *testing.T) {
	tab := app.NewQueryTab(1, "select 1")
	if !tab.EditorVisible() || !tab.EditsText() {
		t.Fatalf("a query tab starts with editor shown: %v, edits text: %v", tab.EditorVisible(), tab.EditsText())
	}
	if !tab.ToggleEditor() || tab.EditorVisible() || tab.EditsText() {
		t.Errorf("a hidden query editor is drawn: %v, edits text: %v", tab.EditorVisible(), tab.EditsText())
	}
	if !tab.ToggleEditor() || !tab.EditorVisible() || !tab.EditsText() {
		t.Errorf("a re-shown query editor is drawn: %v, edits text: %v", tab.EditorVisible(), tab.EditsText())
	}
}

func TestToggleEditorKeepsThePaneOfABuilderTab(t *testing.T) {
	tab := app.NewBuilderTab(1)

	if tab.ToggleEditor() || !tab.EditorVisible() {
		t.Errorf("the builder toggled its pane, which is drawn: %v", tab.EditorVisible())
	}
}

func TestAHiddenEditorKeepsTheResultShown(t *testing.T) {
	tab := app.NewQueryTab(1, "select 1")
	if tab.ShowsResult(false) {
		t.Errorf("a hidden result is drawn beside the editor")
	}

	tab.ToggleEditor()

	if !tab.ShowsResult(false) {
		t.Errorf("a tab with the editor and the result hidden draws nothing")
	}
}

func TestOpenRelationWithEditorShowsTheEditorOfTheOpenTab(t *testing.T) {
	connection := openConnection(t)
	table := db.TableRef{Schema: "public", Name: "orders"}
	opened := connection.OpenRelation(table, false)
	if opened.EditorVisible() {
		t.Fatalf("a table tab opened with the editor shown")
	}

	again := connection.OpenRelationWithEditor(table)

	if again != opened || !again.EditorVisible() {
		t.Errorf("the open table tab is %p with the editor shown: %v", again, again.EditorVisible())
	}
}
