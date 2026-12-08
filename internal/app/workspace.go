package app

import (
	"sync"
	"time"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/cli"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/hist"
)

// Workspace is the client state of one process: the open connections in order, the
// connection on show, the config files and the profiles of the picker, the profiles in use
// that no config file holds, the history store, the pending questions and the event
// listeners. It is safe for concurrent use.
type Workspace struct {
	mu             sync.Mutex
	entries        []workspaceEntry
	shown          int
	nextID         int
	nextQuestionID int
	// pending is the question of a flow of no connection.
	pending *pendingQuestion
	unsaved []cfg.Profile
	// config is the config files the client read, with the profiles of the picker.
	config cfg.LoadedConfig
	// keyPreset is the key preset chosen without a change to the config file, or empty.
	keyPreset cfg.PresetID
	history   *hist.Store
	// historyFailed is true once a history write failed.
	historyFailed bool
	// zone is the time zone of the moments of the grid. Nil keeps the zone of each value.
	zone *time.Location
	// pinned is the result other results are compared with.
	pinned *PinnedResult
	// ai is the source the chat sends to.
	ai aiSource

	// startedAt is the moment the workspace was created.
	startedAt time.Time

	events eventStream
}

type workspaceEntry struct {
	id         int
	connection *Connection
	pending    *pendingQuestion
}

// NewWorkspace returns a workspace with no open connection and no history store.
func NewWorkspace() *Workspace {
	return &Workspace{startedAt: time.Now()}
}

// NewClientWorkspace returns the workspace of an interactive client, with its history store.
func NewClientWorkspace(client cli.Client) *Workspace {
	workspace := &Workspace{history: client.History, startedAt: time.Now()}
	workspace.SetConfig(client.Config)
	return workspace
}

// SetTimeZone sets the time zone of the moments of the grid. Nil keeps the zone of each
// value.
func (workspace *Workspace) SetTimeZone(zone *time.Location) {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	workspace.zone = zone
}

// FindTimeZone returns the time zone of the moments of the grid, or nil.
func (workspace *Workspace) FindTimeZone() *time.Location {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	return workspace.zone
}

// ReadStartTime returns the moment the workspace was created.
func (workspace *Workspace) ReadStartTime() time.Time {
	return workspace.startedAt
}

// FindHistory returns the history store, or nil.
func (workspace *Workspace) FindHistory() *hist.Store {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	return workspace.history
}

// ReportHistoryFailure returns the problem of the first failed history write of the
// client, and an empty text for every failure after it.
func (workspace *Workspace) ReportHistoryFailure(problem string) string {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	if problem == "" || workspace.historyFailed {
		return ""
	}
	workspace.historyFailed = true
	return format.HistoryNotSaved + problem
}

// KeepUnsavedProfile keeps a profile in use that no config file holds. A profile of the
// same name is replaced.
func (workspace *Workspace) KeepUnsavedProfile(profile cfg.Profile) {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	for at, held := range workspace.unsaved {
		if held.Name == profile.Name {
			workspace.unsaved[at] = profile
			return
		}
	}
	workspace.unsaved = append(workspace.unsaved, profile)
}

// ReplaceUnsavedProfile puts a profile in place of the unsaved profiles of a name and of
// its own name, and keeps it at the end where neither is held.
func (workspace *Workspace) ReplaceUnsavedProfile(name string, profile cfg.Profile) {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	kept := make([]cfg.Profile, 0, len(workspace.unsaved)+1)
	written := false
	for _, held := range workspace.unsaved {
		if held.Name == name || held.Name == profile.Name {
			if !written {
				kept = append(kept, profile)
				written = true
			}
			continue
		}
		kept = append(kept, held)
	}
	if !written {
		kept = append(kept, profile)
	}
	workspace.unsaved = kept
}

// DropUnsavedProfile forgets the unsaved profile of a name.
func (workspace *Workspace) DropUnsavedProfile(name string) {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	kept := workspace.unsaved[:0]
	for _, held := range workspace.unsaved {
		if held.Name != name {
			kept = append(kept, held)
		}
	}
	workspace.unsaved = kept
}

// ListUnsavedProfiles returns the profiles in use that no config file holds.
func (workspace *Workspace) ListUnsavedProfiles() []cfg.Profile {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	return append([]cfg.Profile(nil), workspace.unsaved...)
}

// AddConnection keeps an opened connection, puts it on show and returns its ID.
func (workspace *Workspace) AddConnection(connection *Connection) int {
	workspace.mu.Lock()
	workspace.nextID++
	id := workspace.nextID
	workspace.entries = append(workspace.entries, workspaceEntry{id: id, connection: connection})
	workspace.shown = len(workspace.entries) - 1
	workspace.mu.Unlock()
	workspace.Publish(ConnectionsChanged{})
	return id
}

// RemoveConnection removes the connection with an ID. The connection on show stays on
// show; where it is the removed one, its neighbour comes on show. It returns the removed
// connection, and false for an ID that is not open.
func (workspace *Workspace) RemoveConnection(id int) (*Connection, bool) {
	workspace.mu.Lock()
	at := -1
	for index, entry := range workspace.entries {
		if entry.id == id {
			at = index
		}
	}
	if at < 0 {
		workspace.mu.Unlock()
		return nil, false
	}
	closed := workspace.entries[at]
	workspace.entries = append(workspace.entries[:at], workspace.entries[at+1:]...)
	if workspace.shown > at {
		workspace.shown--
	}
	workspace.shown = min(workspace.shown, max(len(workspace.entries)-1, 0))
	workspace.mu.Unlock()
	workspace.Publish(ConnectionsChanged{})
	return closed.connection, true
}

// CloseAllConnections removes every connection and returns them in order.
func (workspace *Workspace) CloseAllConnections() []*Connection {
	workspace.mu.Lock()
	closed := make([]*Connection, 0, len(workspace.entries))
	for _, entry := range workspace.entries {
		closed = append(closed, entry.connection)
	}
	workspace.entries, workspace.shown = nil, 0
	workspace.mu.Unlock()
	workspace.Publish(ConnectionsChanged{})
	return closed
}

// CountConnections returns the number of open connections.
func (workspace *Workspace) CountConnections() int {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	return len(workspace.entries)
}

// ListConnections returns the open connections in the order they opened.
func (workspace *Workspace) ListConnections() []*Connection {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	connections := make([]*Connection, 0, len(workspace.entries))
	for _, entry := range workspace.entries {
		connections = append(connections, entry.connection)
	}
	return connections
}

// ListConnectionIDs returns the IDs of the open connections in the order they opened.
func (workspace *Workspace) ListConnectionIDs() []int {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	ids := make([]int, 0, len(workspace.entries))
	for _, entry := range workspace.entries {
		ids = append(ids, entry.id)
	}
	return ids
}

// FindConnectionAt returns the connection at a position of the list, or nil.
func (workspace *Workspace) FindConnectionAt(index int) *Connection {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	if index < 0 || index >= len(workspace.entries) {
		return nil
	}
	return workspace.entries[index].connection
}

// FindConnectionIDAt returns the ID of the connection at a position of the list, or 0.
func (workspace *Workspace) FindConnectionIDAt(index int) int {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	if index < 0 || index >= len(workspace.entries) {
		return 0
	}
	return workspace.entries[index].id
}

// FindConnection returns the connection with an ID and its position in the list.
func (workspace *Workspace) FindConnection(id int) (*Connection, int, bool) {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	for at, entry := range workspace.entries {
		if entry.id == id {
			return entry.connection, at, true
		}
	}
	return nil, 0, false
}

// FindConnectionID returns the ID of an open connection, or 0.
func (workspace *Workspace) FindConnectionID(connection *Connection) int {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	for _, entry := range workspace.entries {
		if entry.connection == connection {
			return entry.id
		}
	}
	return 0
}

func (workspace *Workspace) FindTab(connectionID, tabID int) (*Connection, *Tab, bool) {
	connection, _, found := workspace.FindConnection(connectionID)
	if !found {
		return nil, nil, false
	}
	connection.Lock()
	defer connection.Unlock()
	at := connection.IndexOfTab(tabID)
	if at < 0 {
		return nil, nil, false
	}
	return connection, connection.Tabs[at], true
}

// ReadShownIndex returns the position of the connection on show.
func (workspace *Workspace) ReadShownIndex() int {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	return workspace.shown
}

// FindShownConnection returns the connection on show, or nil.
func (workspace *Workspace) FindShownConnection() *Connection {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	if workspace.shown < 0 || workspace.shown >= len(workspace.entries) {
		return nil
	}
	return workspace.entries[workspace.shown].connection
}

// FindShownConnectionID returns the ID of the connection on show, or 0.
func (workspace *Workspace) FindShownConnectionID() int {
	workspace.mu.Lock()
	defer workspace.mu.Unlock()
	if workspace.shown < 0 || workspace.shown >= len(workspace.entries) {
		return 0
	}
	return workspace.entries[workspace.shown].id
}

// ShowConnectionAt puts the connection at a position of the list on show.
func (workspace *Workspace) ShowConnectionAt(index int) {
	workspace.mu.Lock()
	changed := workspace.shown != index
	workspace.shown = index
	workspace.mu.Unlock()
	if changed {
		workspace.Publish(ConnectionsChanged{})
	}
}

// ShowConnection puts the connection with an ID on show, and returns false for an ID that
// is not open.
func (workspace *Workspace) ShowConnection(id int) bool {
	workspace.mu.Lock()
	at := -1
	for index, entry := range workspace.entries {
		if entry.id == id {
			at = index
			break
		}
	}
	changed := at >= 0 && workspace.shown != at
	if at >= 0 {
		workspace.shown = at
	}
	workspace.mu.Unlock()
	if changed {
		workspace.Publish(ConnectionsChanged{})
	}
	return at >= 0
}

// StepShownConnection puts the connection a number of places further on show, and wraps
// round the ends of the list.
func (workspace *Workspace) StepShownConnection(by int) {
	workspace.mu.Lock()
	count := len(workspace.entries)
	next := 0
	if count > 0 {
		next = ((workspace.shown+by)%count + count) % count
	}
	changed := workspace.shown != next
	workspace.shown = next
	workspace.mu.Unlock()
	if changed {
		workspace.Publish(ConnectionsChanged{})
	}
}
