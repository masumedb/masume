package tui

import (
	"os"
	"os/exec"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
)

type externalEditorDoneMsg struct {
	connectionID int
	tabID        int
	path         string
	err          error
}

// openInExternalEditor writes the active editor text to a temporary SQL file and launches
// $VISUAL or $EDITOR via Bubble Tea's ExecProcess.
func (model *Model) openInExternalEditor(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	if tab == nil || !tab.EditsText() {
		return model, nil
	}
	written := strings.TrimSpace(os.Getenv("VISUAL"))
	if written == "" {
		written = strings.TrimSpace(os.Getenv("EDITOR"))
	}
	if written == "" {
		connection.ShowError("set $EDITOR or $VISUAL to open an external editor")
		return model, nil
	}
	parts := splitEditorCommand(written)
	if len(parts) == 0 {
		connection.ShowError("set $EDITOR or $VISUAL to open an external editor")
		return model, nil
	}

	file, err := os.CreateTemp("", "masume-*.sql")
	if err != nil {
		connection.ShowError("could not create temporary file: " + err.Error())
		return model, nil
	}
	path := file.Name()
	if _, writeErr := file.WriteString(tab.Editor.Text); writeErr != nil {
		_ = file.Close()
		_ = os.Remove(path)
		connection.ShowError("could not write temporary file: " + writeErr.Error())
		return model, nil
	}
	if closeErr := file.Close(); closeErr != nil {
		_ = os.Remove(path)
		connection.ShowError("could not close temporary file: " + closeErr.Error())
		return model, nil
	}

	connectionID, tabID := model.workspace.FindConnectionID(connection), tab.ID
	args := append(parts[1:], path)
	command := exec.Command(parts[0], args...)
	return model, tea.ExecProcess(command, func(err error) tea.Msg {
		return externalEditorDoneMsg{
			connectionID: connectionID, tabID: tabID, path: path, err: err,
		}
	})
}

// readExternalEditorDone reads the edited temporary SQL file back into the tab buffer.
func (model *Model) readExternalEditorDone(done externalEditorDoneMsg) (tea.Model, tea.Cmd) {
	defer func() { _ = os.Remove(done.path) }()
	connection, _, found := model.workspace.FindConnection(done.connectionID)
	if !found {
		return model, nil
	}
	if done.err != nil {
		connection.ShowError("external editor failed: " + done.err.Error())
		return model, nil
	}
	at := connection.IndexOfTab(done.tabID)
	if at < 0 {
		return model, nil
	}
	content, err := os.ReadFile(done.path)
	if err != nil {
		connection.ShowError("could not read edited file: " + err.Error())
		return model, nil
	}
	tab := connection.Tabs[at]
	updated := string(content)
	if updated == tab.Editor.Text {
		return model, nil
	}
	tab.Editor.SetText(updated)
	connection.Show("updated from external editor")
	return model, model.reportEdit(connection, tab)
}

func splitEditorCommand(written string) []string {
	var parts []string
	var current strings.Builder
	var quote rune
	for _, r := range written {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				current.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
		case r == ' ' || r == '\t':
			if current.Len() > 0 {
				parts = append(parts, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(r)
		}
	}
	if current.Len() > 0 {
		parts = append(parts, current.String())
	}
	return parts
}
