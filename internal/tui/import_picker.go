package tui

import (
	"os"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/tui/layout"
)

// The import file picker uses the current directory and theme.

// fileSizeWidth is the room the size of a file takes, which is enough for `1.1GB`.
const fileSizeWidth = 7

// pickerRows is how many rows of files the picker draws.
const pickerRows = 12

// buildFilePicker returns a picker opened in the directory the client was started in,
// offering the files of those extensions.
func (model *Model) buildFilePicker(extensions []string) filePicker {
	directory, err := os.Getwd()
	if err != nil {
		directory = "."
	}
	picker := newFilePicker(directory, extensions)
	picker.keymap = model.keymap
	return picker
}

// buildDirectoryPicker returns a folder-only picker opened in startDir (falling back to the
// home directory or working directory).
func (model *Model) buildDirectoryPicker(startDir string) filePicker {
	directory := startDir
	if directory == "" {
		directory = core.HomeDirectory()
	}
	if directory == "" {
		if wd, err := os.Getwd(); err == nil {
			directory = wd
		} else {
			directory = "."
		}
	}
	picker := newDirectoryPicker(directory)
	picker.keymap = model.keymap
	return picker
}

// openFilePicker gives this connection a picker of those files, and returns the command that
// reads the directory it opens in.
func (model *Model) openFilePicker(connectionID int, extensions []string) tea.Cmd {
	if model.filePickers == nil {
		model.filePickers = map[int]*filePicker{}
	}
	picker := model.buildFilePicker(extensions)
	model.filePickers[connectionID] = &picker
	return picker.Init()
}

// findFilePicker returns the picker open on this connection, and nothing where no card is
// picking a file.
func (model *Model) findFilePicker(connectionID int) *filePicker {
	return model.filePickers[connectionID]
}

func findPromptFileExtensions(overlay app.Overlay) ([]string, bool) {
	if overlay.Kind != app.OverlayPrompt {
		return nil, false
	}
	switch overlay.Prompt {
	case app.PromptOpenSQLFile:
		return []string{".sql"}, true
	case app.PromptThemeImport:
		return []string{".json"}, true
	case app.PromptNotebookReport:
		return []string{".html", ".md"}, true
	case app.PromptNotebookExport:
		return nil, true
	case app.PromptQuestion:
		lower := strings.ToLower(overlay.Title + " " + overlay.Placeholder)
		if strings.Contains(lower, "file") || strings.Contains(lower, "path") {
			return nil, true
		}
	}
	return nil, false
}

// picksFile is true while the card of this connection is picking a file.
func picksFile(overlay app.Overlay) bool {
	return (overlay.Kind == app.OverlayImport || overlay.Kind == app.OverlayDump) &&
		overlay.Transfer != nil && overlay.Transfer.IsPicking()
}

func (model *Model) picksPromptFile(connection *app.Connection, connectionID int) bool {
	if connection == nil || connection.Overlay.Kind != app.OverlayPrompt {
		return false
	}
	return model.findFilePicker(connectionID) != nil
}

func (model *Model) closePromptFilePicker(connectionID int) {
	delete(model.filePickers, connectionID)
}

// readPickerMessage hands a message to the picker of the card that is picking a file, which
// reads a directory with a command of its own.
func (model *Model) readPickerMessage(message tea.Msg) (tea.Model, tea.Cmd, bool) {
	connection, id := model.Active(), model.ActiveID()
	promptPicking := model.picksPromptFile(connection, id)
	if connection == nil || (!picksFile(connection.Overlay) && !promptPicking) {
		return model, nil, false
	}
	picker := model.findFilePicker(id)
	if picker == nil {
		return model, nil, false
	}

	held, command, path := picker.Update(message)
	*picker = held
	if path == "" {
		return model, command, true
	}
	if promptPicking {
		connection.Overlay.Draft = app.NewEditorBuffer(path, len(path))
		model.closePromptFilePicker(id)
		return model, nil, true
	}
	return model, model.readPickedFile(connection, path), true
}

// readPickedFile takes the file the user picked into the form. The file of an import is read
// at once.
func (model *Model) readPickedFile(connection *app.Connection, path string) tea.Cmd {
	overlay := &connection.Overlay
	form := overlay.Transfer
	// The row is written to directly, because the step of a cursor writes what the row it
	// leaves held and this row was never typed into.
	overlay.Field = 0
	overlay.Draft = app.NewEditorBuffer(path, len(path))
	form.PickFile(path)
	if form.Kind == app.TransferDump {
		return nil
	}
	return model.stepTransfer(connection, overlay)
}

// renderFilePicker draws the picker of the import, or the reason there is none to draw.
func (model *Model) renderFilePicker(connectionID int, width int) []string {
	picker := model.findFilePicker(connectionID)
	if picker == nil {
		return []string{model.styles.Muted().Render("the picker is not open")}
	}

	return model.buildPickerLines(picker, width)
}

// buildPickerLines draws the directory a picker stands in and its rows.
func (model *Model) buildPickerLines(picker *filePicker, width int) []string {
	theme := model.styles.Theme
	rows := picker.listVisibleRows()
	// The directory stands at the left and the filter / hidden badge / place at the right.
	rightParts := []string{}
	if picker.filtering || picker.filter != "" {
		rightParts = append(rightParts, "/"+picker.filter)
	}
	if picker.showHidden {
		rightParts = append(rightParts, "hidden")
	}
	if len(rows) > pickerRows {
		rightParts = append(rightParts, strconv.Itoa(picker.cursor+1)+" of "+strconv.Itoa(len(rows)))
	}
	place := strings.Join(rightParts, " · ")
	directory := present.TruncatePath(picker.Directory,
		max(width-present.MeasureText(place)-1, 1))
	heading := model.styles.Muted().Render(directory)
	if place != "" {
		heading = model.styles.Muted().Render(present.PadText(directory,
			width-present.MeasureText(place))) + model.styles.Faint().Render(place)
	}
	lines := []string{heading, ""}
	cursor := model.icons.Icon(cfg.IconField)
	blank := strings.Repeat(" ", present.MeasureText(cursor))
	for at := picker.offset; at < len(rows) && at < picker.offset+pickerRows; at++ {
		row := rows[at]
		size, name, ink := "", row.name, theme.Text
		switch {
		case row.current:
			ink = theme.Success
		case row.directory:
			name, ink = name+"/", theme.Accent
		default:
			size = format.FormatFileSize(row.size)
		}
		text := layout.FitTextRight(size, fileSizeWidth) + " " + name
		if at == picker.cursor {
			lines = append(lines, truncateStyled(paintText(theme.Accent, nil, cursor)+
				paintText(theme.OnAccent, theme.Accent, text), width))
			continue
		}
		lines = append(lines, truncateStyled(blank+
			paintText(theme.Muted, nil, layout.FitTextRight(size, fileSizeWidth))+
			paintText(ink, nil, " "+name), width))
	}
	if picker.problem != "" {
		lines = append(lines, model.styles.Error().Render(present.TruncateText(picker.problem, width)))
	} else if len(rows) == 0 || (len(rows) == 1 && rows[0].parent) {
		empty := "no file of that kind here"
		if picker.filter != "" {
			empty = "no matching file (Esc to clear)"
		}
		lines = append(lines, model.styles.Muted().Render(empty))
	}
	for len(lines) < pickerRows+2 {
		lines = append(lines, "")
	}
	return lines
}
