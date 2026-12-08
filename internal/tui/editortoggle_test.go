package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/present"
)

var toggleEditorKey = tea.KeyPressMsg{Code: 'q', Mod: tea.ModAlt}

func TestAltQHidesTheEditorAndGivesItsHeightToTheResult(t *testing.T) {
	model := buildOfflineModel(t, 160, 48)
	connection := model.Active()
	tab := connection.Active()
	model.readTabView(tab).focus = app.PaneEditor

	finishServices(model, pressKey(t, model, toggleEditorKey))

	if tab.EditorVisible() || model.readTabView(tab).focus != app.PaneResult {
		t.Fatalf("the editor is shown: %v, the focus is on %q", tab.EditorVisible(), model.readTabView(tab).focus)
	}
	if editor, result := model.planPaneHeights(connection, tab, 40); editor != 0 || result != 40 {
		t.Errorf("the panes take %d and %d rows", editor, result)
	}

	finishServices(model, pressKey(t, model, toggleEditorKey))

	if !tab.EditorVisible() || model.readTabView(tab).focus != app.PaneEditor {
		t.Errorf("the editor is shown: %v, the focus is on %q", tab.EditorVisible(), model.readTabView(tab).focus)
	}
}

func TestHidingTheEditorWithTheResultHiddenShowsTheResult(t *testing.T) {
	model := buildOfflineModel(t, 160, 48)
	connection := model.Active()
	tab := connection.Active()
	model.readConnectionView(connection).resultVisible = false

	finishServices(model, pressKey(t, model, toggleEditorKey))

	if !model.readConnectionView(connection).resultVisible {
		t.Errorf("the result stayed hidden with the editor")
	}
	if editor, result := model.planPaneHeights(connection, tab, 40); editor != 0 || result != 40 {
		t.Errorf("the panes take %d and %d rows", editor, result)
	}
}

func TestToggleResultKeepsTheResultOfATabWithTheEditorHidden(t *testing.T) {
	model := buildOfflineModel(t, 160, 48)
	connection := model.Active()
	tab := connection.OpenTable(orderItems, "select * from order_items")
	model.readTabView(tab).focus = app.PaneResult

	pressKey(t, model, tea.KeyPressMsg{Code: 'd', Mod: tea.ModAlt})

	if !model.readConnectionView(connection).resultVisible || model.readTabView(tab).focus != app.PaneResult {
		t.Errorf("the result is shown: %v, the focus is on %q",
			model.readConnectionView(connection).resultVisible, model.readTabView(tab).focus)
	}
}

func TestATableTabDrawsItsReadInTheEditorOnlyWhileTheEditorIsShown(t *testing.T) {
	model := buildOfflineModel(t, 160, 48)
	connection := model.Active()
	tab := connection.OpenTable(orderItems, "select * from order_items")
	model.readTabView(tab).focus = app.PaneResult

	if strings.Contains(stripStyles(model.View().Content), "select * from order_items") {
		t.Fatalf("the table tab draws the editor")
	}
	if !strings.Contains(stripStyles(model.View().Content), "Alt+Q editor") {
		t.Errorf("the bar does not name the key that shows the editor")
	}

	finishServices(model, pressKey(t, model, toggleEditorKey))

	if !strings.Contains(stripStyles(model.View().Content), "select * from order_items") {
		t.Errorf("the editor of the table tab does not draw the read")
	}
	if !strings.Contains(stripStyles(model.View().Content), "Alt+Q hide the editor") {
		t.Errorf("the bar does not name the key that hides the editor")
	}
}

func TestATableTabTakesTypedTextWhileTheEditorIsShown(t *testing.T) {
	model := buildOfflineModel(t, 160, 48)
	connection := model.Active()
	tab := connection.OpenTable(orderItems, "select * from order_items")
	tab.ToggleEditor()
	model.readTabView(tab).focus = app.PaneEditor
	tab.Editor.SetTextWithCaret(tab.Editor.Text, len(tab.Editor.Text))

	pressKey(t, model, tea.KeyPressMsg{Code: 'x', Text: "x"})

	if tab.Editor.Text != "select * from order_itemsx" {
		t.Errorf("the editor holds %q", tab.Editor.Text)
	}
}

func TestOpenWithEditorOpensTheTableWithTheEditorShown(t *testing.T) {
	model, connection, _ := buildTreeDumpModel(t)
	openObjectMenu(t, model, connection, present.NodeTable)

	chooseMenuRow(t, model, connection, app.ObjectOpenWithEditor)

	tab := connection.Active()
	if tab.Kind != app.TabTable || !tab.EditorVisible() || model.readTabView(tab).focus != app.PaneResult {
		t.Errorf("the open tab is %s with the editor shown: %v and the focus on %q",
			tab.Kind, tab.EditorVisible(), model.readTabView(tab).focus)
	}
}

func TestTheTabMenuShowsAndHidesTheEditor(t *testing.T) {
	model := buildOfflineModel(t, 160, 48)
	connection := model.Active()
	tab := connection.Active()

	model.openTabMenu(connection)
	finishServices(model, chooseMenuRow(t, model, connection, "toggle-editor"))

	if tab.EditorVisible() {
		t.Errorf("the tab menu left the editor shown")
	}
}
