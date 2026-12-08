package tui

import (
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
)

// addOfflineConnection opens one more offline connection in the model and returns it with
// its ID.
func addOfflineConnection(model *Model, name string) (*app.Connection, int) {
	session := &offlineSession{profile: cfg.Profile{Name: name, Engine: "postgres"}}
	connection := app.NewConnection(session, nil, true)
	return connection, model.workspace.AddConnection(connection)
}

func TestForgetClosedViewsKeepsTheViewsOfTabsThatCanOpenAgain(t *testing.T) {
	model := buildOfflineModel(t, 120, 40)
	first := model.Active()
	firstID := model.workspace.FindConnectionID(first)
	second, _ := addOfflineConnection(model, "second")
	gone, goneID := addOfflineConnection(model, "gone")

	evicted := first.OpenQueryTab("")
	model.readTabView(evicted)
	model.readPaneView(evicted)
	first.CloseTab(first.IndexOfTab(evicted.ID))
	for range 10 {
		closed := first.OpenQueryTab("")
		first.CloseTab(first.IndexOfTab(closed.ID))
	}
	reopenable := second.OpenQueryTab("")
	if reopenable.ID != evicted.ID {
		t.Fatalf("the tabs have the IDs %d and %d, wanted the same ID", reopenable.ID, evicted.ID)
	}
	model.readTabView(reopenable)
	second.CloseTab(second.IndexOfTab(reopenable.ID))

	model.readTabView(first.Active())
	model.readConnectionView(gone)
	model.readTabView(gone.Active())
	model.keepDiagramCard(firstID, diagramCard{})
	model.keepDiagramCard(goneID, diagramCard{})
	model.workspace.RemoveConnection(goneID)

	model.forgetClosedViews()

	if _, kept := model.tabViews[evicted]; kept {
		t.Error("a tab that cannot open again keeps its view")
	}
	if _, kept := model.paneViews[paneKey{tab: evicted}]; kept {
		t.Error("a tab that cannot open again keeps its pane view")
	}
	if _, kept := model.tabViews[reopenable]; !kept {
		t.Error("a tab that can open again lost its view")
	}
	if _, kept := model.tabViews[first.Active()]; !kept {
		t.Error("an open tab lost its view")
	}
	if _, kept := model.connectionViews[gone]; kept {
		t.Error("a closed connection keeps its view")
	}
	if _, kept := model.tabViews[gone.Active()]; kept {
		t.Error("a tab of a closed connection keeps its view")
	}
	if _, kept := model.diagramCards[goneID]; kept {
		t.Error("a closed connection keeps its ER diagram")
	}
	if _, kept := model.diagramCards[firstID]; !kept {
		t.Error("an open connection lost its ER diagram")
	}
}
