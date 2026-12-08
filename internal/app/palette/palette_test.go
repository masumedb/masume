package palette_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/palette"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db/engines"
)

func TestListRowsListsTheRowsOfATab(t *testing.T) {
	database := filepath.Join(t.TempDir(), "shop.db")
	if err := os.WriteFile(database, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	session, err := engines.CreateAdapters().Open(context.Background(), cfg.Profile{
		Name: "shop", Engine: core.EngineSqlite, Database: database, PageSize: 100,
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	workspace := app.NewWorkspace()
	connection := app.NewConnection(session, nil, false)
	id := workspace.AddConnection(connection)

	rows := palette.NewService(workspace).ListRows(palette.RowsRequest{
		Connection: id, Tab: connection.Tabs[0].ID, Text: "select 1",
	})
	if len(rows) == 0 {
		t.Error("the palette lists no row")
	}
	if connection.Tabs[0].Editor.Text != "" || connection.Tabs[0].ViewData.Kind != app.DataIdle {
		t.Errorf("the palette changed the tab to %q, %v", connection.Tabs[0].Editor.Text, connection.Tabs[0].ViewData.Kind)
	}
}

func TestChooseKeyPresetRefusesAnUnknownPreset(t *testing.T) {
	workspace := app.NewWorkspace()
	service := palette.NewService(workspace)
	if service.ChooseKeyPreset("no-such-preset") {
		t.Error("an unknown preset was chosen")
	}
	if len(service.ReadHelp("")) == 0 {
		t.Error("the help lists no row")
	}
}
