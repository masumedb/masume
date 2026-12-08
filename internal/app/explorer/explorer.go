// Package explorer reads the catalog of a connection and runs the object tree: its rows,
// folds, filter, favourites and visited schemas.
package explorer

import (
	"sync"
	"time"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/task"
	"github.com/masumedb/masume/internal/theme"
)

// Service reads the catalog of a connection and runs the object tree.
type Service struct {
	workspace *app.Workspace
}

// NewService returns the explorer service of a workspace.
func NewService(workspace *app.Workspace) *Service {
	return &Service{workspace: workspace}
}

// TreeView is the object tree of a connection: its rows, the line under them, and the state
// of the catalog read.
type TreeView struct {
	Rows    []TreeRowView `json:"rows"`
	Footer  string        `json:"footer"`
	Loading bool          `json:"loading"`
	Problem string        `json:"problem"`
	Filter  string        `json:"filter"`
}

// TreeRowView is one row of the object tree. Icon is the kind of glyph and Role the theme
// colour it is drawn in. Relation is set on the row of a table or a view, Object on the row
// of a schema object, and Table on the row of a column, whose Reference is its
// `table.column` text. Menu is true for a row with an object menu: a relation, a schema
// object, or a row with object actions. Favourite is true for a row that can be a favourite.
type TreeRowView struct {
	ID         string            `json:"id"`
	Depth      int               `json:"depth"`
	Label      string            `json:"label"`
	Detail     string            `json:"detail"`
	Expandable bool              `json:"expandable"`
	Expanded   bool              `json:"expanded"`
	Marked     bool              `json:"marked"`
	Kind       string            `json:"kind"`
	Icon       string            `json:"icon"`
	Role       string            `json:"role"`
	Menu       bool              `json:"menu"`
	Favourite  bool              `json:"favourite"`
	Relation   *app.RelationView `json:"relation"`
	Object     *ObjectView       `json:"object"`
	Table      *app.RelationView `json:"table"`
	Reference  string            `json:"reference"`
}

// ObjectView is one schema object of the tree: a function, a sequence, a type or a trigger.
type ObjectView struct {
	Schema   string `json:"schema"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Identity string `json:"identity"`
}

// BuildObjectView returns the view of a schema object.
func BuildObjectView(object db.SchemaObject) ObjectView {
	return ObjectView{Schema: object.Schema, Name: object.Name, Kind: string(object.Kind), Identity: object.Identity}
}

// BuildObject returns the schema object of the view.
func (view ObjectView) BuildObject() db.SchemaObject {
	return db.SchemaObject{
		Schema: view.Schema, Name: view.Name, Kind: db.SchemaObjectKind(view.Kind), Identity: view.Identity,
	}
}

// ReadCatalog reads the catalog of a connection from the server and keeps it, with the columns
// of every open relation of the tree, read side by side. The catalog of the start database is
// saved to the history store. An announced read has a notice. A read of a session that a
// database switch replaced keeps nothing.
func (service *Service) ReadCatalog(connectionID int, announce bool) app.Outcome {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	session := connection.Session
	connection.Catalog.Loading = true
	connection.Unlock()

	read := task.ReadCatalog(session)

	connection.Lock()
	if !connection.IsCurrentSession(session) {
		connection.Unlock()
		return app.Outcome{}
	}
	connection.Catalog.Loading = false
	connection.Catalog.ReadAt = time.Now()
	if read.Problem != "" {
		connection.Catalog.Problem = read.Problem
		connection.Unlock()
		return app.Outcome{Problem: read.Problem}
	}
	connection.Catalog.Problem = ""
	connection.Catalog.Schemas, connection.Catalog.Tables = read.Schemas, read.Tables
	connection.Catalog.Objects, connection.Catalog.Roles = read.Objects, read.Roles
	connection.Catalog.Details = map[string]present.TableDetailState{}
	connection.SeedTree()
	open := claimOpenTables(connection)
	saves, profileName := connection.IsOnStartDatabase(), connection.Profile().Name
	connection.Unlock()

	outcome := app.Outcome{Done: true}
	switch {
	case read.PartProblem != "":
		outcome.Problem = read.PartProblem
	case announce:
		outcome.Notice = format.ExplorerReloaded
	}
	var reads sync.WaitGroup
	for _, table := range open {
		reads.Go(func() { service.keepTableDetail(connection, session, table) })
	}
	if history := service.workspace.FindHistory(); saves && history != nil {
		written, failed := task.WriteHistory(connectionID, format.CatalogNotSaved, func() error {
			return task.KeepCatalog(history, profileName, read.Schemas, read.Tables, read.Objects, read.Roles)
		})
		if failed && outcome.Problem == "" {
			outcome.Problem = written.Problem
		}
	}
	reads.Wait()
	return outcome
}

// claimOpenTables marks the columns of every open relation of the tree as being read, and
// returns those relations. The caller holds the lock of the connection.
func claimOpenTables(connection *app.Connection) []db.TableRef {
	claimed := []db.TableRef{}
	for _, row := range connection.BuildTree(time.Now()).Rows {
		if row.Node.Kind != present.NodeTable || !connection.Tree.Expanded[row.ID] {
			continue
		}
		tableID := present.BuildTableID(row.Node.Table)
		if _, reading := connection.Catalog.Details[tableID]; reading {
			continue
		}
		connection.Catalog.Details[tableID] = present.TableDetailState{Kind: present.DetailLoading}
		claimed = append(claimed, row.Node.Table)
	}
	return claimed
}

// ReadCachedCatalog keeps the catalog saved by the last read of the profile while the first
// read of the server runs. After an answer of the server, the saved catalog is dropped.
func (service *Service) ReadCachedCatalog(connectionID int) {
	connection, _, found := service.workspace.FindConnection(connectionID)
	history := service.workspace.FindHistory()
	if !found || history == nil {
		return
	}
	connection.Lock()
	profileName := connection.Profile().Name
	connection.Unlock()
	cached, held := task.ReadCachedCatalog(history, profileName)
	if !held {
		return
	}
	connection.Lock()
	defer connection.Unlock()
	if !connection.IsOnStartDatabase() || !connection.Catalog.Loading || len(connection.Catalog.Tables) > 0 {
		return
	}
	connection.Catalog.Schemas, connection.Catalog.Tables = cached.Schemas, cached.Tables
	connection.Catalog.Objects, connection.Catalog.Roles = cached.Objects, cached.Roles
	connection.Catalog.ReadAt = time.Now()
	connection.SeedTree()
}

// ReadMarks keeps the favourites and the visited schemas of the profile. Another database of
// the server has none.
func (service *Service) ReadMarks(connectionID int) {
	connection, _, found := service.workspace.FindConnection(connectionID)
	history := service.workspace.FindHistory()
	if !found || history == nil {
		return
	}
	connection.Lock()
	onStart, profileName := connection.IsOnStartDatabase(), connection.Profile().Name
	connection.Unlock()
	if !onStart {
		return
	}
	marks := task.ReadMarks(history, profileName)
	connection.Lock()
	defer connection.Unlock()
	if !connection.IsOnStartDatabase() {
		return
	}
	connection.Marks.Favourites, connection.Marks.Recent = marks.Favourites, marks.Recent
	connection.SeedTree()
}

// ReadTableDetail reads the columns and the keys of one relation and keeps them.
func (service *Service) ReadTableDetail(connectionID int, table db.TableRef) {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return
	}
	connection.Lock()
	session := connection.Session
	connection.Unlock()
	service.keepTableDetail(connection, session, table)
}

// ReadNamedTables reads the columns of every relation a statement names whose columns are not
// known yet. A read that failed is not asked for again.
func (service *Service) ReadNamedTables(connectionID int, text string) {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return
	}
	connection.Lock()
	session := connection.Session
	claimed := connection.ClaimNamedTables(text)
	connection.Unlock()
	for _, table := range claimed {
		service.keepTableDetail(connection, session, table)
	}
}

// keepTableDetail reads the columns of one relation from a session and keeps them while the
// session is the session of the connection.
func (service *Service) keepTableDetail(connection *app.Connection, session db.Session, table db.TableRef) {
	read := task.ReadTableDetail(session, table)
	connection.Lock()
	defer connection.Unlock()
	if connection.IsCurrentSession(session) {
		connection.KeepTableDetail(read.TableID, read.Detail, read.Problem)
	}
}

// ReadTree returns the object tree of a connection.
func (service *Service) ReadTree(connectionID int) TreeView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return TreeView{Rows: []TreeRowView{}}
	}
	connection.Lock()
	defer connection.Unlock()
	return BuildTreeView(connection)
}

// FilterTree keeps the rows of the tree that match the filter, in every schema.
func (service *Service) FilterTree(connectionID int, filter string) TreeView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return TreeView{Rows: []TreeRowView{}}
	}
	connection.Lock()
	defer connection.Unlock()
	connection.Tree.Filter, connection.Tree.FilterScope = filter, ""
	return BuildTreeView(connection)
}

// SetSystemSchemasHidden hides or shows the system schemas in the tree.
func (service *Service) SetSystemSchemasHidden(connectionID int, hidden bool) {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return
	}
	connection.Lock()
	defer connection.Unlock()
	connection.Tree.HideSystemSchemas = hidden
}

// SetTreeRow opens or closes a fold of the tree. An opened relation reads its columns, and an
// opened schema of the start database is recorded as visited.
func (service *Service) SetTreeRow(connectionID int, rowID string, open bool) app.Outcome {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	opened := connection.SetTreeRowOpen(rowID, open, time.Now())
	connection.Unlock()
	if opened.ReadsTable {
		service.ReadTableDetail(connectionID, opened.Table)
	}
	if opened.Visited != "" {
		return service.KeepSchemaVisit(connectionID, opened.Visited)
	}
	return app.Outcome{Done: true}
}

// KeepSchemaVisit writes the visit of a schema to the history store.
func (service *Service) KeepSchemaVisit(connectionID int, schema string) app.Outcome {
	connection, _, found := service.workspace.FindConnection(connectionID)
	history := service.workspace.FindHistory()
	if !found || history == nil {
		return app.Outcome{Done: found}
	}
	connection.Lock()
	profileName := connection.Profile().Name
	connection.Unlock()
	written, failed := task.WriteHistory(connectionID, format.SchemaVisitNotSaved, func() error {
		return history.VisitSchema(profileName, schema)
	})
	if failed {
		return app.Outcome{Problem: written.Problem}
	}
	return app.Outcome{Done: true}
}

// ToggleFavourite marks the object of a tree row as a favourite, or takes the mark off, and
// writes the mark to the history store. Another database of the server keeps no favourite.
func (service *Service) ToggleFavourite(connectionID int, rowID string) app.Outcome {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	row, held := connection.FindTreeRow(rowID, time.Now())
	favourite, marks := present.FindFavouriteOf(row.Node)
	if !held || !marks {
		connection.Unlock()
		return app.Outcome{}
	}
	if !connection.IsOnStartDatabase() {
		connection.Unlock()
		return app.Outcome{Problem: app.NoFavouriteHere}
	}
	connection.Marks.ToggleFavourite(favourite)
	profileName := connection.Profile().Name
	connection.Unlock()
	history := service.workspace.FindHistory()
	if history == nil {
		return app.Outcome{Done: true}
	}
	written, failed := task.WriteHistory(connectionID, format.FavouriteNotSaved, func() error {
		return history.ToggleFavourite(profileName, favourite)
	})
	if failed {
		return app.Outcome{Problem: written.Problem}
	}
	return app.Outcome{Done: true}
}

// BuildTreeView returns the object tree of a connection. The caller holds the lock of the
// connection.
func BuildTreeView(connection *app.Connection) TreeView {
	built := connection.BuildTree(time.Now())
	view := TreeView{
		Rows: make([]TreeRowView, 0, len(built.Rows)),
		Footer: present.DescribeTreeBorder(built.Summary, connection.Tree.Filter,
			connection.Tree.FilterScope != ""),
		Loading: connection.Catalog.Loading, Problem: connection.Catalog.Problem, Filter: connection.Tree.Filter,
	}
	composer, capabilities := connection.Session.Composer(), connection.Session.Capabilities()
	for _, row := range built.Rows {
		written := TreeRowView{
			ID: row.ID, Depth: row.Depth, Label: row.Label, Detail: row.Detail,
			Expandable: row.Expandable, Expanded: row.Expanded, Marked: row.Marked,
			Kind: string(row.Node.Kind),
		}
		_, written.Favourite = present.FindFavouriteOf(row.Node)
		if row.HasIcon {
			written.Icon, written.Role = string(row.Icon), theme.FindIconRole(row.Icon)
		}
		switch row.Node.Kind {
		case present.NodeTable:
			if row.Selectable {
				relation := app.BuildRelationView(composer, row.Node.Table)
				written.Relation = &relation
			}
		case present.NodeColumn:
			relation := app.BuildRelationView(composer, row.Node.Table)
			written.Table = &relation
			written.Reference = row.Node.Table.Name + "." + row.Node.Column.Name
		case present.NodeObject:
			object := BuildObjectView(row.Node.Object)
			written.Object = &object
		}
		written.Menu = written.Relation != nil || written.Object != nil ||
			len(app.BuildObjectActions(row.Node, capabilities)) > 0
		view.Rows = append(view.Rows, written)
	}
	return view
}
