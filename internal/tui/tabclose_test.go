package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/masumedb/masume/internal/app"
)

func TestClosingATabStoresTheTabsThatAreLeft(t *testing.T) {
	model := buildOfflineModelWithHistory(t, 160, 48)
	connection := model.Active()
	connection.Tabs = append(connection.Tabs, app.NewQueryTab(connection.Tabs[0].ID+1, "select 2"))

	settleKey(model, tea.Key{Code: 'w', Mod: uv.ModAlt})

	saved, found, err := model.workspace.FindHistory().FindWorkspace("offline")
	if err != nil || !found || len(saved.Tabs) != 1 {
		t.Fatalf("the history file holds %+v (found %v, error %v), wanted one tab", saved, found, err)
	}
}

func TestTheQuitFileQuestionDropsTheQuestionItCovers(t *testing.T) {
	model := buildOfflineModel(t, 160, 48)
	connection := model.Active()
	id := model.workspace.FindConnectionID(connection)
	asked := model.workspace.Ask(id, app.Question{Kind: app.ConfirmQuestion, Title: "close"},
		func(app.Answer) app.Outcome { return app.Outcome{Done: true} })
	model.openQuestion(connection, *asked.Question, func(app.Answer) tea.Cmd { return nil })

	model.askQuitQuestion(app.Question{Kind: app.ChoiceQuestion, Title: "files"})

	if pending, waits := model.workspace.FindPendingQuestion(id); waits {
		t.Errorf("the connection still waits on %q", pending.Title)
	}
}
