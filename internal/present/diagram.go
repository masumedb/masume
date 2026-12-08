package present

import (
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/query"
)

// DiagramColumn is one column of a box of the diagram.
type DiagramColumn struct {
	Name    string
	Type    string
	Primary bool
	Foreign bool
}

// DiagramTable is one table of a diagram.
type DiagramTable struct {
	Schema      string
	Name        string
	Columns     []DiagramColumn
	ForeignKeys []query.ForeignKey
}

// QualifyDiagramTable joins the schema and the name of a table into one name.
func QualifyDiagramTable(schema, name string) string {
	return schema + "." + name
}

// CollectDiagramNeighbours returns the names of the tables at both ends of a foreign key of
// this table.
func CollectDiagramNeighbours(
	root DiagramTable, relationships []db.Relationship,
) map[string]bool {
	rootName := QualifyDiagramTable(root.Schema, root.Name)
	names := map[string]bool{}
	for _, key := range root.ForeignKeys {
		names[QualifyDiagramTable(key.TargetSchema, key.TargetTable)] = true
	}
	for _, relationship := range relationships {
		if QualifyDiagramTable(
			relationship.TargetSchema, relationship.TargetTable) == rootName {
			names[QualifyDiagramTable(relationship.Schema, relationship.Table)] = true
		}
	}
	return names
}
