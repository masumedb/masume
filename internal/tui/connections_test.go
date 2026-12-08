package tui

import (
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
)

func TestIsTabOpenMatchesOnlyAnOpenTab(t *testing.T) {
	model := Model{workspace: app.NewWorkspace()}
	held := app.NewConnection(&offlineSession{
		profile: cfg.Profile{Name: "only", Engine: "postgres"},
	}, nil, true)
	id := model.workspace.AddConnection(held)
	tab := held.Active()
	if tab == nil {
		t.Fatal("the connection opened with no tab")
	}
	if !model.isTabOpen(tabKey{connection: id, tab: tab.ID}) {
		t.Error("the open tab is not open")
	}
	if model.isTabOpen(tabKey{connection: id, tab: tab.ID + 1}) {
		t.Error("a tab that was never opened is open")
	}
	if model.isTabOpen(tabKey{connection: id + 1, tab: tab.ID}) {
		t.Error("a tab of a connection that is not open is open")
	}
}
