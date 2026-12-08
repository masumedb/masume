package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/notebook"
)

// A report of a notebook is its prose, its statements and the rows every cell answered. It
// is the one place the rows of a notebook are written to a file, so a masked column stays
// masked in it.

// askNotebookReport asks where the report of this notebook is written.
func (model *Model) askNotebookReport(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	id, tabID, service := model.workspace.FindConnectionID(connection), tab.ID, model.notebookService
	return model, runService(func() notebook.PathView {
		return service.ReadReportPath(id, tabID)
	}, func(target notebook.PathView) tea.Cmd {
		if target.Problem != "" {
			connection.Show(target.Problem)
			return nil
		}
		connection.Open(app.Overlay{
			Kind: app.OverlayPrompt, Prompt: app.PromptNotebookReport,
			Title: "write a report",
			Hint:  app.ReportHint,
			Draft: app.NewEditorBuffer(target.Path, len(target.Path)),
		})
		return nil
	})
}

// answerNotebookReport writes the report to the path the prompt took.
func (model *Model) answerNotebookReport(
	connection *app.Connection, tab *app.Tab, written string,
) (tea.Model, tea.Cmd) {
	if written == "" {
		return model, nil
	}
	id, tabID, service := model.workspace.FindConnectionID(connection), tab.ID, model.notebookService
	return model, model.runOutcome(connection, func() app.Outcome {
		return service.WriteReport(id, tabID, written)
	}, nil)
}

// askNotebookExport asks where the notebook is written in one format.
func (model *Model) askNotebookExport(
	connection *app.Connection, tab *app.Tab, format app.NotebookFormat,
) (tea.Model, tea.Cmd) {
	id, tabID, service := model.workspace.FindConnectionID(connection), tab.ID, model.notebookService
	return model, runService(func() notebook.PathView {
		return service.ReadExportPath(id, tabID, string(format))
	}, func(target notebook.PathView) tea.Cmd {
		if target.Problem != "" {
			connection.Show(target.Problem)
			return nil
		}
		connection.Open(app.Overlay{
			Kind: app.OverlayPrompt, Prompt: app.PromptNotebookExport,
			Title: "write as " + strings.ToUpper(string(format)),
			Hint:  app.DescribeExportHint(format),
			Draft: app.NewEditorBuffer(target.Path, len(target.Path)),
		})
		return nil
	})
}

// answerNotebookExport writes the notebook in the format the ending of the path names.
func (model *Model) answerNotebookExport(
	connection *app.Connection, tab *app.Tab, written string,
) (tea.Model, tea.Cmd) {
	if written == "" {
		return model, nil
	}
	id, tabID, service := model.workspace.FindConnectionID(connection), tab.ID, model.notebookService
	colors := model.styles.Theme.ListHexColors()
	return model, model.runOutcome(connection, func() app.Outcome {
		return service.WriteExport(id, tabID, written, "", colors)
	}, nil)
}
