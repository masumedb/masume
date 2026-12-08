package run

import (
	"strings"

	"github.com/masumedb/masume/internal/task"
)

// CheckStatements asks the server about the statements of the editor text of a tab where the
// local check finds no fault and the server has not checked that text. The faults the server
// finds stay on the tab while the editor holds the text. It reports whether the server was
// asked.
func (service *Service) CheckStatements(connectionID, tabID int, text string) bool {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return false
	}
	connection.Lock()
	if tab.Editor.Text != text || !tab.EditsStatements() || strings.TrimSpace(text) == "" ||
		tab.Served.SQL == text || len(connection.FindLocalDiagnostics(tab)) > 0 {
		connection.Unlock()
		return false
	}
	session := connection.ResolveTabSession(tab)
	connection.Unlock()
	faults := task.CheckStatements(session, text)
	connection.Lock()
	defer connection.Unlock()
	if tab.Editor.Text == text {
		tab.KeepServedDiagnostics(text, faults)
	}
	return true
}
