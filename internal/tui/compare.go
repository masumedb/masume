package tui

import (
	"fmt"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/compare"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/present"
)

// compareChoiceKeys are the letters of the targets of the compare card.
const compareChoiceKeys = "abcdefghijklmnopqrstuvwxyz"

// openCompareChoice opens the card of compare targets for one schema: the other schemas of
// this connection, and the other open connections.
func (model *Model) openCompareChoice(
	connection *app.Connection, source string,
) (tea.Model, tea.Cmd) {
	targets := model.listCompareTargets(connection, source)
	if len(targets) == 0 {
		connection.Show(format.NoCompareTarget)
		return model, nil
	}
	choices := make([]app.Choice, 0, len(targets))
	for at, target := range targets {
		label, detail := target.DescribeTarget()
		key := ""
		if at < len(compareChoiceKeys) {
			key = compareChoiceKeys[at : at+1]
		}
		choices = append(choices, app.Choice{
			Key:        key,
			MenuAction: app.MenuAction{ID: fmt.Sprint(at), Label: label, Detail: detail},
		})
	}
	connection.Open(app.Overlay{
		Kind: app.OverlayChoice, Title: " compare " + source + " with ",
		Body:    app.DescribeCompareLegend(source),
		Choices: choices,
		Answers: app.OverlayAnswers{ID: func(chosen string) app.AnswerCommand {
			at := slices.IndexFunc(choices, func(choice app.Choice) bool { return choice.ID == chosen })
			if at < 0 {
				return nil
			}
			tab := connection.OpenCompare(targets[at])
			model.readTabView(tab).focus = app.PaneResult
			_, command := model.readCompare(connection, tab)
			return carryAnswer(command)
		}},
	})
	return model, nil
}

// listCompareTargets returns the targets of Connection.ListCompareTargets for one schema.
func (model *Model) listCompareTargets(
	connection *app.Connection, source string,
) []app.SchemaCompare {
	others := []app.CompareSide{}
	for _, other := range model.workspace.ListConnections() {
		if other != connection {
			others = append(others, other.DescribeCompareSide())
		}
	}
	return connection.ListCompareTargets(source, others)
}

// readCompare reads both schemas of a compare tab. The target connection must be open.
func (model *Model) readCompare(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	tab.View = app.ViewDiff
	tab.ViewData = app.PaneContent{Kind: app.DataLoading, StartedAt: time.Now()}
	id, service := model.workspace.FindConnectionID(connection), model.compareService
	return model, runService(func() compare.DiffView { return service.ReadCompare(id, tab.ID) },
		func(compare.DiffView) tea.Cmd { return nil })
}

// renderDiff draws the differences of a compare tab.
func (model *Model) renderDiff(
	tab *app.Tab, held []app.DiffLine, width, height int,
) []string {
	theme := model.styles.Theme
	if len(held) == 0 {
		return model.renderEmptyState(width, height, "no differences", nil)
	}
	paneState := model.readPaneView(tab)
	paneState.detailOffset = clampOffset(paneState.detailOffset, height, len(held))
	lines := make([]string, 0, height)
	for at := model.readPaneView(tab).detailOffset; at < len(held) && len(lines) < height; at++ {
		line := held[at]
		ink := theme.Text
		switch {
		case line.Header:
			ink = theme.Accent
		case line.Change == app.DiffAdded:
			ink = theme.Success
		case line.Change == app.DiffRemoved:
			ink = theme.Error
		case line.Change == app.DiffAltered:
			ink = theme.Warning
		}
		lines = append(lines, paintText(ink, theme.Panel,
			present.FitText(" "+present.TruncateText(line.Text, max(width-2, 1)), width)))
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return model.drawScrollTrack(lines, scrollView{
		offset: model.readPaneView(tab).detailOffset, rows: height, total: len(held),
		moveTo: func(offset int) tea.Cmd { model.readPaneView(tab).detailOffset = offset; return nil },
	}, model.layout.detailTop, model.editorLeft+1, width, theme.Panel)
}

// writeCompareScript reads both schemas again and writes the ALTER script that changes the
// source schema to the target. Edits opens the script in a query tab, and otherwise copies
// it.
func (model *Model) writeCompareScript(
	connection *app.Connection, tab *app.Tab, edits bool,
) (tea.Model, tea.Cmd) {
	id, service := model.workspace.FindConnectionID(connection), model.compareService
	return model, runService(func() compare.ScriptView { return service.WriteScript(id, tab.ID, edits) },
		func(script compare.ScriptView) tea.Cmd {
			if script.Problem != "" {
				connection.ShowError(script.Problem)
				return nil
			}
			connection.Show(script.Notice)
			if !edits {
				return model.keepOnClipboard(script.Text)
			}
			opened := connection.OpenQueryTab(script.Text)
			model.readTabView(opened).focus = app.PaneEditor
			return nil
		})
}
