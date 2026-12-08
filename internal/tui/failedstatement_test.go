package tui

import (
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/app"
)

func TestEnterOnAFailedResultSelectsTheStatementInTheEditor(t *testing.T) {
	model := buildOfflineModel(t, 100, 30)
	tab := model.Active().Active()
	tab.Editor = app.NewEditorBuffer("select 1;\nselect * from nope;", 0)
	tab.Results.Start([]string{"select * from nope;"}, 10)
	tab.Results.Fail(0, "no such table: nope")

	model.selectFailedStatement(tab)

	start, end := tab.Editor.SelectionRange()
	if selected := tab.Editor.Text[start:end]; selected != "select * from nope" {
		t.Errorf("the editor selects %q", selected)
	}
	if model.readTabView(tab).focus != app.PaneEditor {
		t.Errorf("the editor does not have the keyboard")
	}
	if drawn := stripEscapes(model.render()); !strings.Contains(drawn, "select the statement") {
		t.Errorf("the result pane draws no key for the statement:\n%s", drawn)
	}
}
