package tabs

import (
	"context"
	"path/filepath"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/compare"
	"github.com/masumedb/masume/internal/app/explorer"
	"github.com/masumedb/masume/internal/format"
)

// TabView is one tab of a connection. Relation, Object and Compare are set for a table tab,
// an object tab and a compare tab. Title is the label of the tab, the whole name of its SQL
// file, or the whole title of its compare. Caret is a byte offset of the text.
type TabView struct {
	ID       int                  `json:"id"`
	Kind     string               `json:"kind"`
	Title    string               `json:"title"`
	Number   int                  `json:"number"`
	Text     string               `json:"text"`
	Caret    int                  `json:"caret"`
	Relation *app.RelationView    `json:"relation"`
	Object   *explorer.ObjectView `json:"object"`
	Compare  *compare.TargetView  `json:"compare"`
	// File is the SQL file of a query tab, and FileText the text of that file.
	File     string `json:"file"`
	FileText string `json:"fileText"`
	// Views is the views the tab offers and the view it draws.
	Views app.ViewListView `json:"views"`
	// Editor is true while the pane above the result is drawn.
	Editor bool `json:"editor"`
}

// TabsView is the tabs of a connection in order, and the tab on show.
type TabsView struct {
	Tabs   []TabView `json:"tabs"`
	Active int       `json:"active"`
}

// ListTabs returns the tabs of a connection.
func (service *Service) ListTabs(connectionID int) TabsView {
	view := TabsView{Tabs: []TabView{}}
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return view
	}
	connection.Lock()
	defer connection.Unlock()
	for _, tab := range connection.Tabs {
		view.Tabs = append(view.Tabs, buildTabView(connection, tab))
	}
	if active := connection.Active(); active != nil {
		view.Active = active.ID
	}
	return view
}

// buildTabView returns the view of a tab. The caller holds the lock of the connection.
func buildTabView(connection *app.Connection, tab *app.Tab) TabView {
	view := TabView{
		ID: tab.ID, Kind: string(tab.Kind), Title: tab.Label(), Number: tab.Number,
		Text: tab.Editor.Text, Caret: min(tab.Editor.Caret, len(tab.Editor.Text)),
		File: tab.File, FileText: tab.FileText, Views: tab.BuildViewList(connection.Session),
		Editor: tab.EditorVisible(),
	}
	switch tab.Kind {
	case app.TabTable:
		relation := app.BuildRelationView(connection.Session.Composer(), tab.Table)
		relation.SQL, relation.Estimate = tab.Editor.Text, ""
		view.Relation = &relation
	case app.TabObject:
		object := explorer.BuildObjectView(tab.Object)
		view.Object = &object
	case app.TabCompare:
		if tab.Compare != nil {
			target := compare.BuildTargetView(*tab.Compare)
			view.Compare, view.Title = &target, target.Title
		}
	}
	if tab.File != "" {
		view.Title = filepath.Base(tab.File)
	}
	return view
}

// storeChangedTabs writes the tabs of a connection where they changed, and posts the problem
// of a write that failed.
func (service *Service) storeChangedTabs(connectionID int) {
	if stored := service.historyService.StoreChangedTabs(connectionID); stored.Problem != "" {
		service.workspace.PublishNotice(connectionID, stored.Problem, app.NoticeError)
	}
}

// OpenQueryTab opens a query tab with the text and the caret at its start, after the other
// tabs, and puts it on show. A tab of its own session starts to connect.
func (service *Service) OpenQueryTab(connectionID int, text string) TabView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return TabView{}
	}
	connection.Lock()
	tab := connection.AppendQueryTab(text)
	tab.Editor.SetTextWithCaret(text, 0)
	view := buildTabView(connection, tab)
	if session, own := connection.ResolveOwnTabSession(tab); own && session.ClaimOpen() {
		go func() { _ = session.OpenAhead(context.Background()) }()
	}
	connection.Unlock()
	service.storeChangedTabs(connectionID)
	return view
}

// SetEditorText keeps the editor text and the selection of a query tab or a table tab, and
// returns the views the tab offers with that text. Anchor and caret are byte offsets of the
// text.
func (service *Service) SetEditorText(connectionID, tabID int, text string, anchor, caret int) app.ViewListView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return app.ViewListView{Views: []string{}}
	}
	connection.Lock()
	tab, held := findTab(connection, tabID)
	if !held {
		connection.Unlock()
		return app.ViewListView{Views: []string{}}
	}
	editable := tab.Kind == app.TabQuery || tab.Kind == app.TabTable
	if editable {
		tab.Editor.SetTextWithCaret(text, max(0, min(caret, len(text))))
		tab.Editor.Anchor = max(0, min(anchor, len(text)))
	}
	views := tab.BuildViewList(connection.Session)
	connection.Unlock()
	return views
}

// EditorView is the outcome of a toggle of the editor, and whether the editor is shown after
// it.
type EditorView struct {
	app.Outcome
	Shown bool `json:"shown"`
}

// ToggleEditor shows or hides the editor of a query tab or a table tab. A tab of another kind
// keeps its pane and returns a notice.
func (service *Service) ToggleEditor(connectionID, tabID int) EditorView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return EditorView{}
	}
	connection.Lock()
	tab, held := findTab(connection, tabID)
	if !held {
		connection.Unlock()
		return EditorView{}
	}
	if !tab.ToggleEditor() {
		shown := tab.EditorVisible()
		connection.Unlock()
		return EditorView{Outcome: app.Outcome{Notice: format.EditorNotToggled}, Shown: shown}
	}
	shown := tab.EditorVisible()
	connection.Unlock()
	service.storeChangedTabs(connectionID)
	return EditorView{Outcome: app.Outcome{Done: true}, Shown: shown}
}

// NameView is the outcome of a tab name: the label of the tab and its editor text after it.
// Name is the name a name card starts from.
type NameView struct {
	app.Outcome
	Name  string `json:"name"`
	Title string `json:"title"`
	Text  string `json:"text"`
}

// ReadTabName returns the name a name card of a tab starts from, or the notice of a tab that
// takes its name from what it shows.
func (service *Service) ReadTabName(connectionID, tabID int) NameView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return NameView{}
	}
	connection.Lock()
	defer connection.Unlock()
	tab, held := findTab(connection, tabID)
	if !held {
		return NameView{}
	}
	if refusal := tab.FindNameRefusal(); refusal != "" {
		return NameView{Outcome: app.Outcome{Notice: refusal}}
	}
	return NameView{Outcome: app.Outcome{Done: true}, Name: tab.ReadName()}
}

// NameTab sets the title of a notebook tab, and writes the name of a query tab as a comment on
// the first line of its query.
func (service *Service) NameTab(connectionID, tabID int, name string) NameView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return NameView{}
	}
	connection.Lock()
	tab, held := findTab(connection, tabID)
	if !held {
		connection.Unlock()
		return NameView{}
	}
	if refusal := tab.FindNameRefusal(); refusal != "" {
		connection.Unlock()
		return NameView{Outcome: app.Outcome{Notice: refusal}}
	}
	tab.ApplyName(name)
	named := NameView{Outcome: app.Outcome{Done: true}, Name: tab.ReadName(), Title: tab.Label(), Text: tab.Editor.Text}
	connection.Unlock()
	service.storeChangedTabs(connectionID)
	return named
}

// ShowTab puts a tab of a connection on show, and is true where the tab must be read: a
// restored tab shown the first time, or a table tab that an undo of a write marked unread.
func (service *Service) ShowTab(connectionID, tabID int) bool {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return false
	}
	connection.Lock()
	unread := false
	if at := connection.IndexOfTab(tabID); at >= 0 {
		connection.ActivateTab(at)
		unread = connection.TakeUnread(connection.Tabs[at])
	}
	connection.Unlock()
	service.storeChangedTabs(connectionID)
	return unread
}

// MoveTab moves a tab of a connection to a place among its tabs.
func (service *Service) MoveTab(connectionID, tabID, index int) {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return
	}
	connection.Lock()
	connection.MoveTab(connection.IndexOfTab(tabID), index)
	connection.Unlock()
	service.storeChangedTabs(connectionID)
}

// ReopenTab opens the tab closed last again, with its text and its results, and returns its
// ID in the view.
func (service *Service) ReopenTab(connectionID int) ReopenView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return ReopenView{Outcome: app.Outcome{Notice: format.NoClosedTab}}
	}
	connection.Lock()
	if !connection.ReopenTab() {
		connection.Unlock()
		return ReopenView{Outcome: app.Outcome{Notice: format.NoClosedTab}}
	}
	tabID := connection.Active().ID
	connection.Unlock()
	service.storeChangedTabs(connectionID)
	return ReopenView{Outcome: app.Outcome{Done: true}, Tab: tabID}
}

// ReopenView is the outcome of a reopen and the tab it opened.
type ReopenView struct {
	app.Outcome
	Tab int `json:"tab"`
}
