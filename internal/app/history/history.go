// Package history reads and writes the history store of the workspace: the statements that
// ran, the saved queries, the palette rows run last and the tabs of each profile.
package history

import (
	"strings"
	"time"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/hist"
	"github.com/masumedb/masume/internal/palette"
)

// Service reads and writes the history store of a workspace.
type Service struct {
	workspace *app.Workspace
}

// NewService returns the history service of a workspace.
func NewService(workspace *app.Workspace) *Service {
	return &Service{workspace: workspace}
}

// findProfileName returns the profile name of a connection.
func (service *Service) findProfileName(connectionID int) (string, bool) {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return "", false
	}
	connection.Lock()
	defer connection.Unlock()
	return connection.Profile().Name, true
}

// ListHistory returns the statements that ran on the profile of a connection, newest first,
// at most limit of them.
func (service *Service) ListHistory(connectionID, limit int) []hist.HistoryEntry {
	store := service.workspace.FindHistory()
	name, found := service.findProfileName(connectionID)
	if store == nil || !found {
		return nil
	}
	entries, _ := store.ListRecent(name, limit)
	return entries
}

// HistoryView is one statement of the history panel.
type HistoryView struct {
	SQL     string `json:"sql"`
	RanAt   string `json:"ranAt"`
	Elapsed string `json:"elapsed"`
	Rows    string `json:"rows"`
	Error   string `json:"error"`
}

// sessionHistoryLimit is the most statements the history panel reads.
const sessionHistoryLimit = 500

// ListSessionHistory returns the statements that ran on the profile of a connection since
// the workspace started, newest first.
func (service *Service) ListSessionHistory(connectionID int) []HistoryView {
	listed := []HistoryView{}
	since := service.workspace.ReadStartTime().Truncate(time.Millisecond)
	for _, entry := range service.ListHistory(connectionID, sessionHistoryLimit) {
		if entry.RanAt.Before(since) {
			continue
		}
		view := HistoryView{
			SQL: entry.SQL, RanAt: entry.RanAt.Format("15:04:05"),
			Elapsed: format.FormatDuration(entry.Elapsed), Error: entry.ErrorMessage,
		}
		if entry.HasRowCount {
			view.Rows = format.FormatRowCount(entry.RowCount)
		}
		listed = append(listed, view)
	}
	return listed
}

// ListSavedRows returns the statements saved under a name for the profile of a connection,
// and the queries of the project file for that profile.
func (service *Service) ListSavedRows(connectionID int) []app.SavedRow {
	name, found := service.findProfileName(connectionID)
	if !found {
		return nil
	}
	saved := []hist.SavedQuery{}
	if store := service.workspace.FindHistory(); store != nil {
		saved, _ = store.ListSaved(name)
	}
	return app.BuildSavedRows(saved, service.workspace.ReadConfig().Project, name)
}

// SavedQueryView is one row of the saved queries dialog.
type SavedQueryView struct {
	Name        string `json:"name"`
	SQL         string `json:"sql"`
	Description string `json:"description"`
	Project     string `json:"project"`
	SavedAt     string `json:"savedAt"`
}

// ListSavedQueries returns the rows of the saved queries dialog for a connection.
func (service *Service) ListSavedQueries(connectionID int) []SavedQueryView {
	rows := []SavedQueryView{}
	for _, row := range service.ListSavedRows(connectionID) {
		view := SavedQueryView{Name: row.Name, SQL: row.SQL, Description: row.Description, Project: row.ProjectFile}
		if !row.SavedAt.IsZero() {
			view.SavedAt = row.SavedAt.Local().Format("2006-01-02 15:04")
		}
		rows = append(rows, view)
	}
	return rows
}

// SaveQuery writes a statement under a name for the profile of a connection.
func (service *Service) SaveQuery(connectionID int, name, statement string) app.Outcome {
	name = strings.TrimSpace(name)
	if name == "" {
		return app.Outcome{Problem: format.SavedQueryNeedsName}
	}
	if strings.TrimSpace(statement) == "" {
		return app.Outcome{Problem: format.EditorHoldsNoStatement}
	}
	profile, found := service.findProfileName(connectionID)
	store := service.workspace.FindHistory()
	if !found || store == nil {
		return app.Outcome{}
	}
	if err := store.SaveQuery(profile, name, statement); err != nil {
		return app.Outcome{Problem: format.QueryNotSaved + db.DescribeError(err)}
	}
	return app.Outcome{Notice: format.DescribeQuerySaved(name), Done: true}
}

// DeleteSavedQuery removes a statement the user saved under a name. A query of the project
// file is refused.
func (service *Service) DeleteSavedQuery(connectionID int, name string) app.Outcome {
	for _, row := range service.ListSavedRows(connectionID) {
		if row.Name == name && row.IsFromProject() {
			return app.Outcome{Problem: format.DescribeProjectSource(row.Name, row.ProjectFile)}
		}
	}
	profile, found := service.findProfileName(connectionID)
	store := service.workspace.FindHistory()
	if !found || store == nil {
		return app.Outcome{}
	}
	if err := store.DeleteSaved(profile, name); err != nil {
		return app.Outcome{Problem: format.SavedQueryNotDeleted + db.DescribeError(err)}
	}
	return app.Outcome{Notice: format.DescribeQueryDeleted(name), Done: true}
}

// ListRecentCommands returns the IDs of the palette rows run last, newest first.
func (service *Service) ListRecentCommands() []string {
	store := service.workspace.FindHistory()
	if store == nil {
		return []string{}
	}
	commands, err := store.ListRecentCommands(palette.RecentLimit)
	if err != nil || commands == nil {
		return []string{}
	}
	return commands
}

// UseCommand writes a palette row as the row run last.
func (service *Service) UseCommand(id string) app.Outcome {
	store := service.workspace.FindHistory()
	if store == nil {
		return app.Outcome{}
	}
	if err := store.UseCommand(id); err != nil {
		return app.Outcome{Problem: format.RecentCommandNotSaved + db.DescribeError(err)}
	}
	return app.Outcome{Done: true}
}

// StoreChangedTabs writes the tabs of a connection under its profile where they changed since
// StoreChangedTabs wrote them last.
func (service *Service) StoreChangedTabs(connectionID int) app.Outcome {
	connection, _, found := service.workspace.FindConnection(connectionID)
	store := service.workspace.FindHistory()
	if !found || store == nil {
		return app.Outcome{}
	}
	connection.Lock()
	signature := connection.DescribeTabs()
	if connection.IsStoredTabs(signature) {
		connection.Unlock()
		return app.Outcome{}
	}
	name, snapshot := connection.Profile().Name, connection.BuildWorkspaceSnapshot()
	connection.Unlock()
	if err := store.SaveWorkspace(name, snapshot); err != nil {
		return app.Outcome{Problem: format.TabsNotStored + db.DescribeError(err)}
	}
	connection.Lock()
	connection.KeepStoredTabs(signature)
	connection.Unlock()
	return app.Outcome{Done: true}
}

// StoreTabs writes the tabs of a connection under its profile.
func (service *Service) StoreTabs(connectionID int) app.Outcome {
	connection, _, found := service.workspace.FindConnection(connectionID)
	store := service.workspace.FindHistory()
	if !found || store == nil {
		return app.Outcome{}
	}
	connection.Lock()
	name, snapshot := connection.Profile().Name, connection.BuildWorkspaceSnapshot()
	connection.Unlock()
	if err := store.SaveWorkspace(name, snapshot); err != nil {
		return app.Outcome{Problem: format.TabsNotStored + db.DescribeError(err)}
	}
	return app.Outcome{Done: true}
}
