package app

import (
	"strings"

	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query/build"
)

// BuildObjectStatement returns the statement an entry of the object menu writes into the
// editor, and an empty string for an entry that writes none.
func (connection *Connection) BuildObjectStatement(id string, node present.TreeNode) string {
	dialect := connection.Session.Dialect()
	switch id {
	case ObjectGenerateSelect:
		return build.GenerateSelect(node.Table.Qualified(), dialect)
	case ObjectGenerateInsert:
		return connection.buildInsertTemplate(node.Table)
	case ObjectAddColumn:
		return build.GenerateAddColumn(node.Table.Qualified(), dialect)
	case ObjectCreateIndex:
		return build.GenerateCreateIndex(node.Table.Qualified(), dialect)
	case ObjectRenameTable:
		return build.GenerateRenameTable(node.Table.Qualified(), dialect)
	case ObjectCreateTable:
		return build.GenerateCreateTable(node.Schema, dialect)
	case ObjectCreateView:
		return build.GenerateCreateView(node.Schema, dialect)
	case ObjectTruncate:
		return build.GenerateTruncate(node.Table.Qualified(), dialect)
	case ObjectDropRelation:
		return build.GenerateDrop(node.Table.Qualified(), string(node.Table.Kind), dialect)
	case ObjectDropSchema:
		return build.GenerateDropSchema(node.Schema, dialect)
	case ObjectDropObject:
		object := node.Object
		return build.GenerateDropObject(build.TemplateObject{
			Schema: object.Schema, Name: object.Name, Kind: string(object.Kind),
			Detail: object.Detail, Identity: object.Identity,
		}, dialect)
	}
	return ""
}

// TableCopyPrompt is the prompt for the name of the copy of a table.
type TableCopyPrompt struct {
	Title string
	Hint  string
	// Name is the name the field opens with.
	Name string
}

// BuildTableCopyPrompt returns the prompt for the name of the copy of the table.
func BuildTableCopyPrompt(table db.TableRef) TableCopyPrompt {
	return TableCopyPrompt{
		Title: "duplicate " + table.Name,
		Hint:  "new table in " + table.Schema + " with every row · opens in the editor",
		Name:  table.Name + "_copy",
	}
}

// BuildTableCopy returns the statements that copy the table under that name, and an empty
// string for an empty name or a server that copies no table.
func (connection *Connection) BuildTableCopy(table db.TableRef, name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	return build.GenerateCopyTable(table.Qualified(), name, connection.Session.Dialect())
}

// buildInsertTemplate writes an INSERT for the relation, from the columns the catalog
// already read. A relation that has not been read names one column, so the user has a
// statement to change rather than an empty one.
func (connection *Connection) buildInsertTemplate(table db.TableRef) string {
	dialect := connection.Session.Dialect()
	state, read := connection.Catalog.Details[present.BuildTableID(table)]
	if !read || state.Kind != present.DetailReady {
		return build.GenerateInsert(table.Qualified(),
			[]build.TemplateColumn{{Name: "column_name"}}, dialect)
	}

	columns := make([]build.TemplateColumn, 0, len(state.Detail.Columns))
	for _, column := range state.Detail.Columns {
		if column.IsGenerated || column.IsIdentityAlways {
			continue
		}
		columns = append(columns, build.TemplateColumn{
			Name: column.Name, HasDefault: column.HasDefault,
		})
	}
	return build.GenerateInsert(table.Qualified(), columns, dialect)
}
