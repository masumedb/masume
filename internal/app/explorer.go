package app

import (
	"time"

	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/present"
)

// RelationView is a table or a view of the catalog, with the statement that reads it.
type RelationView struct {
	Schema   string `json:"schema"`
	Name     string `json:"name"`
	View     bool   `json:"view"`
	Estimate string `json:"estimate"`
	SQL      string `json:"sql"`
}

// BuildRelationView returns the view of a relation and the statement the composer builds to
// read it.
func BuildRelationView(composer db.Composer, table db.TableRef) RelationView {
	relation := RelationView{
		Schema: table.Schema, Name: table.Name, View: table.Kind != db.RelationTable,
		SQL: composer.ComposeRelationRead(table, core.ReadRewrite{}).Display,
	}
	if table.EstimatedRows > 0 {
		relation.Estimate = format.FormatEstimatedRows(table.EstimatedRows)
	}
	return relation
}

// DiffChange is the change of one line of a schema compare.
type DiffChange string

// The changes of a schema compare line. A line of no change has an empty change.
const (
	DiffAdded   DiffChange = "added"
	DiffRemoved DiffChange = "removed"
	DiffAltered DiffChange = "changed"
)

// DiffLine is one line of a schema compare.
type DiffLine struct {
	Text   string     `json:"text"`
	Change DiffChange `json:"change"`
	Header bool       `json:"header"`
}

// DataMatch is one table a data search matched, and the filter of its matching rows.
type DataMatch struct {
	Table  db.TableRef
	Filter core.FilterStep
}

// DataSearch is a data search of a connection and the tables it matched.
type DataSearch struct {
	ID      int
	Matches []DataMatch
}

// StartDataSearch returns the ID of a new data search.
func (connection *Connection) StartDataSearch() int {
	connection.dataSearchesStarted++
	return connection.dataSearchesStarted
}

// KeepDataSearch keeps the tables a data search matched, unless a newer data search started.
func (connection *Connection) KeepDataSearch(searchID int, matches []DataMatch) bool {
	if searchID != connection.dataSearchesStarted {
		return false
	}
	connection.DataSearch = DataSearch{ID: searchID, Matches: matches}
	return true
}

// OpenDataMatch opens the table of one match of the last data search in a tab of its own,
// filtered to the rows that matched. A match of another data search opens nothing.
func (connection *Connection) OpenDataMatch(searchID, at int) (*Tab, bool) {
	if searchID != connection.DataSearch.ID || at < 0 || at >= len(connection.DataSearch.Matches) {
		return nil, false
	}
	match := connection.DataSearch.Matches[at]
	filter := []core.FilterStep{match.Filter}
	preview := connection.Session.Composer().ComposeRelationRead(
		match.Table, core.ReadRewrite{Filter: filter}).Display
	tab := connection.OpenTableInNewTab(match.Table, preview)
	tab.Filter = filter
	return tab, true
}

// TreeRowOpened is what a tree row that opened needs: the columns of its relation, or the
// record of a visit to its schema.
type TreeRowOpened struct {
	Table      db.TableRef
	ReadsTable bool
	Visited    string
}

// SetTreeRowOpen opens or closes a fold of the tree. An opened relation needs its columns,
// and an opened schema of the start database is recorded as visited.
func (connection *Connection) SetTreeRowOpen(rowID string, open bool, now time.Time) TreeRowOpened {
	if !open {
		delete(connection.Tree.Expanded, rowID)
		return TreeRowOpened{}
	}
	row, found := connection.FindTreeRow(rowID, now)
	if !found || !row.Expandable {
		return TreeRowOpened{}
	}
	connection.Tree.Expanded[rowID] = true
	switch row.Node.Kind {
	case present.NodeTable:
		return TreeRowOpened{Table: row.Node.Table, ReadsTable: true}
	case present.NodeSchema:
		if connection.IsOnStartDatabase() {
			connection.Marks.VisitSchema(row.Node.Schema, now)
			return TreeRowOpened{Visited: row.Node.Schema}
		}
	}
	return TreeRowOpened{}
}

// RevealSchema opens the fold of a schema and returns the ID of its row. A schema of the start
// database is recorded as visited.
func (connection *Connection) RevealSchema(schema string, now time.Time) (string, TreeRowOpened) {
	rowID := core.BuildSchemaID(schema)
	connection.Tree.Expanded[rowID] = true
	if !connection.IsOnStartDatabase() {
		return rowID, TreeRowOpened{}
	}
	connection.Marks.VisitSchema(schema, now)
	return rowID, TreeRowOpened{Visited: schema}
}

// FindTreeRow returns the row of the tree with that ID.
func (connection *Connection) FindTreeRow(rowID string, now time.Time) (present.TreeRow, bool) {
	for _, row := range connection.BuildTree(now).Rows {
		if row.ID == rowID {
			return row, true
		}
	}
	return present.TreeRow{}, false
}
