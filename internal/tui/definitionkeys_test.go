package tui

import (
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/keymap"
)

func TestTheDefinitionOpensInAQueryTab(t *testing.T) {
	model := buildOfflineModel(t, 120, 30)
	connection := model.Active()
	tab := connection.Active()
	tab.ViewData = app.PaneContent{
		Kind: app.DataDDL, Lines: []string{"CREATE TABLE public.orders (", "    id integer", ");"},
	}

	model.runDefinitionAction(connection, tab, keymap.Match{Action: keymap.ActionEditDefinition})
	opened := connection.Active()
	if opened.Editor.Text != "CREATE TABLE public.orders (\n    id integer\n);" {
		t.Errorf("the editor holds %q", opened.Editor.Text)
	}
	if model.readTabView(opened).focus != app.PaneEditor {
		t.Errorf("the focus is on %q", model.readTabView(opened).focus)
	}
}
