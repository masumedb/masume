package tui

import (
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/keymap"
)

// placeTreeCursor puts the cursor of the tree on the row of that id.
func placeTreeCursor(t *testing.T, model *Model, connection *app.Connection, id string) {
	t.Helper()
	for at, row := range model.listTreeRows(connection) {
		if row.ID == id {
			model.readConnectionView(connection).treeCursor = at
			return
		}
	}
	t.Fatalf("the tree has no row %q", id)
}

// assertTreeCursorOn fails unless the cursor of the tree is on the row of that id.
func assertTreeCursorOn(t *testing.T, model *Model, connection *app.Connection, id string) {
	t.Helper()
	row, found := model.findTreeRowAt(connection, model.listTreeRows(connection))
	if !found || row.ID != id {
		t.Errorf("the cursor is on %q, wanted %q", row.ID, id)
	}
}

// Rows inserted above the cursor leave the cursor on its row.
func TestTheTreeCursorStaysOnItsRow(t *testing.T) {
	cases := []struct {
		name   string
		action keymap.ActionID
	}{
		{"unfold a schema", keymap.ActionUnfoldRow},
		{"open a schema", keymap.ActionOpenNode},
		{"mark a favourite", keymap.ActionToggleFavourite},
	}
	for _, each := range cases {
		t.Run(each.name, func(t *testing.T) {
			model := buildLoadedModel(t, 3, 2, 1, 1)
			connection := model.Active()
			schema := core.BuildSchemaID("schema_01")
			placeTreeCursor(t, model, connection, schema)

			model.finishStep(model.runTreeAction(connection, keymap.Match{Action: each.action, Scope: cfg.ScopeTree}))

			assertTreeCursorOn(t, model, connection, schema)
		})
	}
}

// A command of the core that changes the rows of the tree leaves the cursor on its row.
func TestTheTreeCursorStaysOnItsRowWhenMarksArrive(t *testing.T) {
	model := buildLoadedModel(t, 3, 2, 1, 1)
	connection := model.Active()
	schema := core.BuildSchemaID("schema_01")
	placeTreeCursor(t, model, connection, schema)

	finishServices(model, model.runTreeCommand(connection, func() app.Outcome {
		connection.Lock()
		defer connection.Unlock()
		connection.Marks.Recent = []core.RecentSchema{{Schema: "schema_02"}}
		return app.Outcome{}
	}))

	assertTreeCursorOn(t, model, connection, schema)
}
