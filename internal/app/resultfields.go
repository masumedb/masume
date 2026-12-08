package app

import (
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
)

// ResultField is one column of a result, with what the catalog holds of the table column it
// reads: the table, whether it takes NULL, and its keys. Source is empty for a column the
// catalog does not place.
type ResultField struct {
	Name       string
	Type       string
	Source     string
	Nullable   string
	PrimaryKey bool
	// ForeignKey is the target of a foreign key, as `table.column`.
	ForeignKey string
}

// DescribeResultFields returns the fields of the columns of a result of a tab, from the
// relations its statement reads. The caller holds the lock of the connection.
func (connection *Connection) DescribeResultFields(tab *Tab, columns []db.ResultColumn) []ResultField {
	source := ""
	if active := tab.Results.Active(); active != nil {
		source = active.Source
	}
	relations := connection.FindStatementRelations(source)
	fields := make([]ResultField, 0, len(columns))
	for _, column := range columns {
		field := ResultField{Name: column.Name, Type: column.DescribeType()}
		for _, relation := range relations {
			for _, detail := range relation.Detail.Columns {
				if detail.Name != column.Name {
					continue
				}
				field.Source = relation.Detail.Table.Name
				field.PrimaryKey = detail.IsPrimaryKey
				field.Nullable = "not null"
				if detail.Nullable {
					field.Nullable = "null"
				}
				for _, key := range relation.Detail.ForeignKeys {
					for at, held := range key.Columns {
						if held == column.Name && at < len(key.TargetColumns) {
							field.ForeignKey = key.TargetTable + "." + key.TargetColumns[at]
						}
					}
				}
			}
			if field.Source != "" {
				break
			}
		}
		fields = append(fields, field)
	}
	return fields
}

// ResolveEditable returns whether the result on show of a tab takes edits, and the reason
// where it does not. The caller holds the lock of the connection.
func (connection *Connection) ResolveEditable(tab *Tab) (bool, string) {
	if connection.Profile().AccessMode == cfg.AccessReadOnly {
		return false, format.ReadOnlyStaging
	}
	return tab.Target.Editable, tab.Target.Reason
}
