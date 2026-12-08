package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/db"
)

// openJSONEditor opens the cell editor on a JSON value, with no table behind it.
func openJSONEditor(t *testing.T, text string) (*Model, *app.Connection) {
	t.Helper()
	model := buildOfflineModel(t, 100, 30)
	connection := model.Active()
	connection.Open(app.Overlay{
		Kind: app.OverlayCellEdit, Cell: app.CellTarget{Column: db.ResultColumn{Name: "doc", DataType: "json"}},
		Draft: app.NewEditorBuffer(text, len(text)),
	})
	return model, connection
}

func pressKeys(model *Model, connection *app.Connection, keys ...tea.Key) {
	for _, key := range keys {
		model.readOverlayKey(connection, key)
	}
}

func TestTheCellEditorChangesAJSONValueThroughItsTree(t *testing.T) {
	model, connection := openJSONEditor(t, `{"name":"Ada","age":36}`)
	overlay := &connection.Overlay

	pressKeys(model, connection, tea.Key{Code: 't', Mod: tea.ModCtrl})
	if overlay.JSONTree == nil {
		t.Fatalf("the toggle drew no tree, and the card reports %q", overlay.Notice)
	}
	if drawn := stripEscapes(model.render()); !strings.Contains(drawn, "name: \"Ada\"") {
		t.Fatalf("the tree is not drawn:\n%s", drawn)
	}

	pressKeys(model, connection, tea.Key{Code: tea.KeyDown}, tea.Key{Code: tea.KeyDown},
		tea.Key{Code: tea.KeyEnter})
	for range 4 {
		model.readOverlayKey(connection, tea.Key{Code: tea.KeyBackspace})
	}
	typeInto(model, "37")
	pressKeys(model, connection, tea.Key{Code: tea.KeyEnter})
	if overlay.Draft.Text != `{"name":"Ada","age":37}` {
		t.Fatalf("the field holds %s, and the card reports %q", overlay.Draft.Text, overlay.Notice)
	}

	pressKeys(model, connection, tea.Key{Code: 'n', Text: "n"})
	typeInto(model, "city")
	pressKeys(model, connection, tea.Key{Code: tea.KeyTab})
	typeInto(model, `"Riga"`)
	pressKeys(model, connection, tea.Key{Code: tea.KeyEnter})
	if overlay.Draft.Text != `{"name":"Ada","age":37,"city":"Riga"}` {
		t.Fatalf("the field holds %s, and the card reports %q", overlay.Draft.Text, overlay.Notice)
	}

	pressKeys(model, connection, tea.Key{Code: 't', Mod: tea.ModCtrl})
	if overlay.JSONTree != nil || model.jsonTreeMode {
		t.Errorf("the second toggle kept the tree")
	}
}

func TestACellCardThatHoldsNoObjectSaysWhyItDrawsNoTree(t *testing.T) {
	model, connection := openJSONEditor(t, `42`)

	pressKeys(model, connection, tea.Key{Code: 't', Mod: tea.ModCtrl})

	if connection.Overlay.JSONTree != nil || connection.Overlay.Notice != "not an object or array" {
		t.Errorf("the toggle on a number drew a tree, or reports %q", connection.Overlay.Notice)
	}
}

func TestTheCellViewerTreeOfAOneLineValueShowsEveryRow(t *testing.T) {
	model := buildOfflineModel(t, 100, 30)
	connection := model.Active()
	connection.Open(app.Overlay{
		Kind: app.OverlayCell,
		Cell: app.CellTarget{Column: db.ResultColumn{Name: "payload", DataType: "text"},
			Value: `{"items":[{"sku":"A1"}],"note":"gift"}`},
	})

	pressKeys(model, connection, tea.Key{Code: 't', Mod: tea.ModCtrl})

	drawn := stripEscapes(model.render())
	if !strings.Contains(drawn, "items: [1]") || !strings.Contains(drawn, `note: "gift"`) {
		t.Errorf("the tree is not drawn whole:\n%s", drawn)
	}
}

func TestTheCellViewerOfANullCountsNoCharacters(t *testing.T) {
	model := buildOfflineModel(t, 100, 30)
	model.Active().Open(app.Overlay{
		Kind: app.OverlayCell, Cell: app.CellTarget{Column: db.ResultColumn{Name: "payload", DataType: "text"}},
	})

	if drawn := stripEscapes(model.render()); strings.Contains(drawn, "4 chars") {
		t.Errorf("the viewer of a NULL counts its characters:\n%s", drawn)
	}
}
