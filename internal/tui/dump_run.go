package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
)

// stepDump writes the dump, or runs the file of a restore, with the transfer service.
func (model *Model) stepDump(
	connection *app.Connection, overlay *app.Overlay,
) (tea.Model, tea.Cmd) {
	if overlay.Draft != nil {
		writeDumpField(overlay, overlay.Draft.Text)
	}
	return model, model.stepTransfer(connection, overlay)
}
