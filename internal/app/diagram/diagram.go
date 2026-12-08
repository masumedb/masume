// Package diagram reads the ER diagram of a table: the table, the tables it points at and the
// tables that point at it.
package diagram

import (
	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/task"
)

// Service reads the ER diagram of a table.
type Service struct {
	workspace *app.Workspace
}

// NewService returns the diagram service of a workspace.
func NewService(workspace *app.Workspace) *Service {
	return &Service{workspace: workspace}
}

// The roles of the tables of a diagram.
const (
	RoleCenter = "center"
	RoleParent = "parent"
	RoleChild  = "child"
)

// DiagramView is a table and the tables its foreign keys join to it, the table first, and the
// foreign keys between them.
type DiagramView struct {
	Title   string         `json:"title"`
	Tables  []DiagramTable `json:"tables"`
	Links   []DiagramLink  `json:"links"`
	Problem string         `json:"problem"`
}

// DiagramTable is one table of a diagram. Role is center for the table of the diagram,
// parent for a table it points at and child for a table that points at it.
type DiagramTable struct {
	Schema      string              `json:"schema"`
	Name        string              `json:"name"`
	Role        string              `json:"role"`
	Columns     []DiagramColumn     `json:"columns"`
	ForeignKeys []DiagramForeignKey `json:"foreignKeys"`
}

// DiagramForeignKey is one foreign key of a table of a diagram.
type DiagramForeignKey struct {
	Name          string   `json:"name"`
	Columns       []string `json:"columns"`
	TargetSchema  string   `json:"targetSchema"`
	TargetTable   string   `json:"targetTable"`
	TargetColumns []string `json:"targetColumns"`
}

// DiagramColumn is one column of a table of a diagram.
type DiagramColumn struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	PrimaryKey bool   `json:"primaryKey"`
	ForeignKey bool   `json:"foreignKey"`
}

// DiagramLink is one column of a foreign key between two tables of a diagram.
type DiagramLink struct {
	From       string `json:"from"`
	FromColumn string `json:"fromColumn"`
	To         string `json:"to"`
	ToColumn   string `json:"toColumn"`
}

// ReadDiagram reads the diagram of a relation of the catalog.
func (service *Service) ReadDiagram(connectionID int, schema, name string) DiagramView {
	view := DiagramView{Tables: []DiagramTable{}, Links: []DiagramLink{}}
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return view
	}
	connection.Lock()
	table, known := connection.Catalog.FindTable(schema, name)
	session, tables := connection.Session, connection.Catalog.Tables
	connection.Unlock()
	view.Title = present.QualifyDiagramTable(schema, name)
	if !known {
		view.Problem = format.TableNotInCatalog + name
		return view
	}
	read := task.ReadDiagram(session, table, tables)
	if read.Problem != "" {
		view.Problem = read.Problem
		return view
	}
	built := BuildDiagramView(read.Root, read.Related)
	view.Tables, view.Links = built.Tables, built.Links
	return view
}

// BuildDiagramView returns the tables and the links of the diagram of a table and the tables
// joined to it.
func BuildDiagramView(root present.DiagramTable, related []present.DiagramTable) DiagramView {
	view := DiagramView{Tables: []DiagramTable{buildTable(root, RoleCenter)}, Links: []DiagramLink{}}
	for _, table := range related {
		role := RoleChild
		if pointsAt(root, table) {
			role = RoleParent
		}
		view.Tables = append(view.Tables, buildTable(table, role))
		view.Links = append(view.Links, buildLinks(root, table)...)
		view.Links = append(view.Links, buildLinks(table, root)...)
	}
	return view
}

// BuildDrawnTables returns the table of the diagram and the tables joined to it, as the
// drawing of a diagram takes them.
func (view DiagramView) BuildDrawnTables() (present.DiagramTable, []present.DiagramTable) {
	drawn := make([]present.DiagramTable, 0, len(view.Tables))
	for _, table := range view.Tables {
		columns := make([]present.DiagramColumn, 0, len(table.Columns))
		for _, column := range table.Columns {
			columns = append(columns, present.DiagramColumn{
				Name: column.Name, Type: column.Type, Primary: column.PrimaryKey, Foreign: column.ForeignKey,
			})
		}
		keys := make([]db.ForeignKey, 0, len(table.ForeignKeys))
		for _, key := range table.ForeignKeys {
			keys = append(keys, db.ForeignKey{
				Name: key.Name, Columns: key.Columns, TargetSchema: key.TargetSchema,
				TargetTable: key.TargetTable, TargetColumns: key.TargetColumns,
			})
		}
		drawn = append(drawn, present.DiagramTable{
			Schema: table.Schema, Name: table.Name, Columns: columns, ForeignKeys: keys,
		})
	}
	if len(drawn) == 0 {
		return present.DiagramTable{}, nil
	}
	return drawn[0], drawn[1:]
}

func buildTable(table present.DiagramTable, role string) DiagramTable {
	built := DiagramTable{
		Schema: table.Schema, Name: table.Name, Role: role, Columns: []DiagramColumn{},
		ForeignKeys: []DiagramForeignKey{},
	}
	for _, key := range table.ForeignKeys {
		built.ForeignKeys = append(built.ForeignKeys, DiagramForeignKey{
			Name: key.Name, Columns: key.Columns, TargetSchema: key.TargetSchema,
			TargetTable: key.TargetTable, TargetColumns: key.TargetColumns,
		})
	}
	for _, column := range table.Columns {
		built.Columns = append(built.Columns, DiagramColumn{
			Name: column.Name, Type: column.Type, PrimaryKey: column.Primary, ForeignKey: column.Foreign,
		})
	}
	return built
}

// pointsAt is true where a foreign key of one table points at the other.
func pointsAt(from, to present.DiagramTable) bool {
	for _, key := range from.ForeignKeys {
		if key.TargetSchema == to.Schema && key.TargetTable == to.Name {
			return true
		}
	}
	return false
}

// buildLinks returns a link per column of every foreign key of one table that points at the
// other.
func buildLinks(from, to present.DiagramTable) []DiagramLink {
	links := []DiagramLink{}
	for _, key := range from.ForeignKeys {
		if key.TargetSchema != to.Schema || key.TargetTable != to.Name {
			continue
		}
		for at, column := range key.Columns {
			target := ""
			if at < len(key.TargetColumns) {
				target = key.TargetColumns[at]
			}
			links = append(links, DiagramLink{From: from.Name, FromColumn: column, To: to.Name, ToColumn: target})
		}
	}
	return links
}
