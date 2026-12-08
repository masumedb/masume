package tui

import (
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/notebook"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/present"
)

// The notebooks card lists the notebooks of the project and of the user. Opening one reads
// the file; it runs no cell.

// findTabOf returns the tab of a connection with an ID.
func findTabOf(connection *app.Connection, tabID int) (*app.Tab, bool) {
	at := connection.IndexOfTab(tabID)
	if at < 0 {
		return nil, false
	}
	return connection.Tabs[at], true
}

// listNotebooks reads the notebook directories into the notebooks card.
func (model *Model) listNotebooks(connection *app.Connection) tea.Cmd {
	service := model.notebookService
	return runService(func() []app.NotebookEntry {
		return service.ListNotebooks("")
	}, func(entries []app.NotebookEntry) tea.Cmd {
		if connection.Overlay.Kind != app.OverlayNotebooks {
			return nil
		}
		connection.Overlay.Notebooks = entries
		connection.Overlay.List.Cursor = 0
		connection.Overlay.ContentRows = len(entries) + 1
		return nil
	})
}

// openNotebookFile opens the notebook of a file, in the tab that holds it already or in a
// tab of its own with inNewTab.
func (model *Model) openNotebookFile(connection *app.Connection, path string, inNewTab bool) tea.Cmd {
	id, service := model.workspace.FindConnectionID(connection), model.notebookService
	return runService(func() notebook.OpenedView {
		return service.OpenNotebook(id, path, inNewTab)
	}, func(opened notebook.OpenedView) tea.Cmd {
		return model.showOpenedNotebook(connection, opened)
	})
}

// showOpenedNotebook shows the outcome of a command that opened a notebook tab, and gives the
// cell list of that tab the keyboard.
func (model *Model) showOpenedNotebook(connection *app.Connection, opened notebook.OpenedView) tea.Cmd {
	return model.showOutcome(connection, opened.Outcome, func(app.Outcome) tea.Cmd {
		if opened.Problem != "" && opened.Notice != "" {
			connection.Show(opened.Notice)
		}
		tab, found := findTabOf(connection, opened.Tab)
		if !found {
			return nil
		}
		model.readTabView(tab).focus = app.PaneEditor
		return model.saveWorkspace(connection)
	})
}

// openNewNotebook opens an empty notebook in a tab of its own.
func (model *Model) openNewNotebook(connection *app.Connection) (tea.Model, tea.Cmd) {
	id, service := model.workspace.FindConnectionID(connection), model.notebookService
	return model, runService(func() notebook.OpenedView {
		return service.NewNotebook(id)
	}, func(opened notebook.OpenedView) tea.Cmd {
		return model.showOpenedNotebook(connection, opened)
	})
}

// showNotebooks opens the card that lists the notebooks.
func (model *Model) showNotebooks(connection *app.Connection) (tea.Model, tea.Cmd) {
	connection.Open(app.Overlay{
		Kind: app.OverlayNotebooks, Draft: app.NewEditorBuffer("", 0),
	})
	return model, model.listNotebooks(connection)
}

// filterNotebooks returns the rows the term of the card keeps. A term that names a place
// keeps the notebooks kept there, so `project` lists the notebooks of the team.
func (model *Model) filterNotebooks(overlay app.Overlay) []app.NotebookEntry {
	return app.FilterNotebookEntries(overlay.Notebooks, model.readOverlayTerm(overlay))
}

// renameNotebookRow asks for the new name of the notebook the cursor stands on.
func (model *Model) renameNotebookRow(
	connection *app.Connection, overlay *app.Overlay,
) (tea.Model, tea.Cmd) {
	entries := model.filterNotebooks(*overlay)
	if overlay.List.Cursor >= len(entries) {
		return model, nil
	}
	entry := entries[overlay.List.Cursor]
	connection.OpenOver(app.Overlay{
		Kind: app.OverlayPrompt, Prompt: app.PromptNotebookRename,
		Title: "rename " + entry.Name,
		Hint:  "the file is renamed in " + core.ShortenHomePath(filepath.Dir(entry.Path)),
		// The file the rename acts on. No card draws this line.
		Body:  entry.Path,
		Draft: app.NewEditorBuffer(entry.Name, len(entry.Name)),
	})
	return model, nil
}

// answerNotebookRename renames the file the prompt was opened for, and lists the notebooks
// again.
func (model *Model) answerNotebookRename(
	connection *app.Connection, overlay app.Overlay, written string,
) (tea.Model, tea.Cmd) {
	if overlay.Body == "" {
		return model, nil
	}
	service, path := model.notebookService, overlay.Body
	return model, model.runOutcome(connection, func() app.Outcome {
		return service.RenameNotebook(path, written)
	}, func(renamed app.Outcome) tea.Cmd {
		if !renamed.Done {
			return nil
		}
		return model.listNotebooks(connection)
	})
}

// The widths of one row of the notebooks card.
const (
	notebookNameWidth = 24
	notebookLeadWidth = 9
)

// renderNotebooks draws the notebooks of the project and of the user.
func (model *Model) renderNotebooks(overlay app.Overlay, width int) string {
	widest := 0
	for _, entry := range overlay.Notebooks {
		widest = max(widest, present.MeasureText(entry.Detail))
	}
	keys := model.buildCardKeys(app.OverlayNotebooks, keyScene{overlay: overlay})
	title := " notebooks · " + format.FormatCount(int64(len(overlay.Notebooks))) + " "
	width = fitCardWidth(width, rowPaddingLeft+notebookLeadWidth+notebookNameWidth+widest+
		rowScrollbarWidth, model.measureKeyButtons(keys), title, "")

	entries := model.filterNotebooks(overlay)
	rows := make([]string, 0, len(entries))
	for at, entry := range entries {
		rows = append(rows, model.renderListRow(ListRowSpec{
			Lead: entry.Origin, LeadWidth: notebookLeadWidth,
			Label: entry.Name, LabelWidth: notebookNameWidth,
			Detail:   entry.Detail,
			Selected: at == overlay.List.Cursor, Width: width,
		}))
	}
	return model.renderListCard(ListCard{
		Kind:   app.OverlayNotebooks,
		Title:  title,
		Filter: model.renderFilterFieldOf(overlay, width, "filter notebooks", len(rows)), Rows: rows,
		Cursor: overlay.List.Cursor, Offset: overlay.List.Offset,
		Rolled: overlay.List.Rolled, Width: width,
		ReportsNoMatch: true, Keys: keys, ContentRows: len(overlay.Notebooks) + 1,
	})
}

// openNotebookRow opens the notebook the cursor of the card stands on.
func (model *Model) openNotebookRow(
	connection *app.Connection, overlay *app.Overlay, inNewTab bool,
) (tea.Model, tea.Cmd) {
	entries := model.filterNotebooks(*overlay)
	if overlay.List.Cursor >= len(entries) {
		return model, nil
	}
	entry := entries[overlay.List.Cursor]
	connection.CloseEveryOverlay()
	return model, model.openNotebookFile(connection, entry.Path, inNewTab)
}

// deleteNotebookRow asks before it deletes the notebook the cursor of the card stands on,
// and lists the notebooks again.
func (model *Model) deleteNotebookRow(
	connection *app.Connection, overlay *app.Overlay,
) (tea.Model, tea.Cmd) {
	entries := model.filterNotebooks(*overlay)
	if overlay.List.Cursor >= len(entries) {
		return model, nil
	}
	id, service, path := model.workspace.FindConnectionID(connection), model.notebookService, entries[overlay.List.Cursor].Path
	return model, model.runOutcome(connection, func() app.Outcome {
		return service.DeleteNotebook(id, path)
	}, func(deleted app.Outcome) tea.Cmd {
		if !deleted.Done {
			return nil
		}
		return model.listNotebooks(connection)
	})
}

// saveNotebook writes the notebook of a tab. One that was never saved is asked for a name.
func (model *Model) saveNotebook(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	return model, model.writeNotebook(connection, tab, "")
}

// writeNotebook writes the notebook of a tab under its file, or under the name the prompt
// took, and opens the prompt for a name where the notebook was never saved.
func (model *Model) writeNotebook(connection *app.Connection, tab *app.Tab, name string) tea.Cmd {
	if tab.Notebook == nil {
		return nil
	}
	id, tabID, service := model.workspace.FindConnectionID(connection), tab.ID, model.notebookService
	return runService(func() notebook.SaveView {
		return service.SaveNotebook(id, tabID, name)
	}, func(saved notebook.SaveView) tea.Cmd {
		if !saved.AskName {
			return model.showOutcome(connection, saved.Outcome, func(app.Outcome) tea.Cmd {
				return model.saveWorkspace(connection)
			})
		}
		connection.Open(app.Overlay{
			Kind: app.OverlayPrompt, Prompt: app.PromptNotebookName, Title: "save as",
			Hint: saved.Hint, Draft: app.NewEditorBuffer(saved.Name, len(saved.Name)),
		})
		return nil
	})
}

// answerNotebookName writes the notebook under the name the prompt took.
func (model *Model) answerNotebookName(
	connection *app.Connection, tab *app.Tab, written string,
) (tea.Model, tea.Cmd) {
	if written == "" {
		return model, nil
	}
	return model, model.writeNotebook(connection, tab, written)
}
