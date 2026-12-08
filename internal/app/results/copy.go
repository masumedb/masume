package results

import (
	"bytes"
	"strings"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/query"
	"github.com/masumedb/masume/internal/query/result"
	"github.com/masumedb/masume/internal/query/statement"
)

// CopyTSV is the copy format of tab separated values, the format of a copy with no other
// format.
const CopyTSV = "tsv"

// CopyView is the text a copy writes to the clipboard and the rows it holds, or the reason
// there is none.
type CopyView struct {
	Text    string `json:"text"`
	Rows    int    `json:"rows"`
	Problem string `json:"problem"`
}

// copyRows builds the text of a copy from the result on show of a tab. build returns the text
// and the rows it holds, or the reason there is none. The caller of build holds the lock of
// the connection.
func (service *Service) copyRows(
	connectionID, tabID int,
	build func(connection *app.Connection, tab *app.Tab, rows app.GridRows) (string, int, string),
) CopyView {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return CopyView{Problem: format.NothingToCopy}
	}
	zone := service.workspace.FindTimeZone()
	connection.Lock()
	defer connection.Unlock()
	rows := tab.ReadGridRows(zone)
	if len(rows.Columns) == 0 {
		return CopyView{Problem: format.NothingToCopy}
	}
	text, count, problem := build(connection, tab, rows)
	if problem == "" && text == "" {
		problem = format.NothingToCopy
	}
	if problem != "" {
		return CopyView{Problem: problem}
	}
	return CopyView{Text: text, Rows: count}
}

// CopyRange returns a range of the shown rows in a format: tsv, csv, json, markdown or
// inserts. Top and bottom are places among the shown rows, left and right places among the
// columns the grid draws.
func (service *Service) CopyRange(connectionID, tabID int, copyFormat string, top, left, bottom, right int) CopyView {
	return service.copyRows(connectionID, tabID, func(connection *app.Connection, tab *app.Tab, rows app.GridRows) (string, int, string) {
		drawn := tab.ListDrawnColumns(len(rows.Columns))
		if top < 0 || bottom >= len(rows.Text) || left < 0 || right >= len(drawn) || top > bottom || left > right {
			return "", 0, format.SelectCellsFirst
		}
		indexes := drawn[left : right+1]
		columns := make([]db.ResultColumn, 0, len(indexes))
		for _, index := range indexes {
			columns = append(columns, rows.Columns[index])
		}
		values := make([][]any, 0, bottom-top+1)
		for at := top; at <= bottom; at++ {
			row := rows.Values[rows.Indexes[at]]
			cells := make([]any, 0, len(indexes))
			for _, index := range indexes {
				if index < len(row) {
					cells = append(cells, row[index])
				} else {
					cells = append(cells, nil)
				}
			}
			values = append(values, cells)
		}
		if copyFormat == CopyTSV {
			return buildTSV(columns, values), len(values), ""
		}
		return buildCopy(connection, tab, result.ExportFormat(copyFormat), columns, values)
	})
}

// CopyResult returns every loaded row of the result on show in a format: csv, json, markdown
// or inserts.
func (service *Service) CopyResult(connectionID, tabID int, copyFormat string) CopyView {
	return service.copyRows(connectionID, tabID, func(connection *app.Connection, tab *app.Tab, rows app.GridRows) (string, int, string) {
		return buildCopy(connection, tab, result.ExportFormat(copyFormat), rows.Columns, rows.Values)
	})
}

// CopyCell returns the value of one cell of a loaded row as the cell viewer writes it.
func (service *Service) CopyCell(connectionID, tabID, row, column int) CopyView {
	return service.copyRows(connectionID, tabID, func(_ *app.Connection, tab *app.Tab, _ app.GridRows) (string, int, string) {
		value, resultColumn, found := findCell(tab, row, column)
		if !found {
			return "", 0, format.NoSuchCell
		}
		return format.FormatForViewer(value, resultColumn.DataType), 1, ""
	})
}

// CopyRow returns one loaded row as a JSON object.
func (service *Service) CopyRow(connectionID, tabID, row int) CopyView {
	return service.copyRows(connectionID, tabID, func(_ *app.Connection, _ *app.Tab, rows app.GridRows) (string, int, string) {
		if row < 0 || row >= len(rows.Values) {
			return "", 0, format.NoSuchRow
		}
		names := result.BuildRecordKeys(rows.Columns)
		values := map[string]any{}
		for at, name := range names {
			if at < len(rows.Values[row]) {
				values[name] = core.FormatCell(rows.Values[row][at], rows.Columns[at].DataType)
			}
		}
		return statement.BuildParameterForm(names, values), 1, ""
	})
}

// CopyColumnValues returns the distinct values of a column of the loaded rows as the list of
// an IN condition.
func (service *Service) CopyColumnValues(connectionID, tabID, column int) CopyView {
	return service.copyRows(connectionID, tabID, func(connection *app.Connection, _ *app.Tab, rows app.GridRows) (string, int, string) {
		return result.BuildInClause(rows.Columns, rows.Values, column, connection.Session.Dialect()), len(rows.Values), ""
	})
}

// buildCopy returns rows in a format: csv, json, markdown or inserts. The caller holds the
// lock of the connection.
func buildCopy(
	connection *app.Connection, tab *app.Tab, copyFormat result.ExportFormat, columns []db.ResultColumn, rows [][]any,
) (string, int, string) {
	switch copyFormat {
	case result.ExportCSV, result.ExportJSON:
		var buffer bytes.Buffer
		writer := result.CreateRowWriter(copyFormat, result.DefaultCSVOptions(), &buffer)
		if err := writer.WriteRows(rows, columns); err != nil {
			return "", 0, err.Error()
		}
		if err := writer.Close(columns); err != nil {
			return "", 0, err.Error()
		}
		return buffer.String(), len(rows), ""
	case result.ExportMarkdown:
		return result.BuildMarkdown(columns, rows), len(rows), ""
	case result.ExportInserts:
		table, overrides, found := resolveInsertTable(tab)
		if !found {
			return "", 0, format.NoInsertTarget
		}
		return result.BuildInsertScript(columns, rows, table, connection.Session.Dialect(), overrides), len(rows), ""
	}
	return "", 0, format.NothingToCopy
}

// resolveInsertTable returns the table the INSERT statements of a copy or an export write
// into, and whether they write into the columns the server fills itself.
func resolveInsertTable(tab *app.Tab) (query.QualifiedName, bool, bool) {
	if !tab.Target.Editable && tab.Kind != app.TabTable {
		return query.QualifiedName{}, false, false
	}
	return tab.Target.Table.Qualified(), db.HoldsIdentityAlways(tab.Target.Columns), true
}

// buildTSV returns rows as tab separated values with the exact values. A tab or a line break
// in a value is a space.
func buildTSV(columns []db.ResultColumn, rows [][]any) string {
	replacer := strings.NewReplacer("\t", " ", "\n", " ", "\r", " ")
	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		cells := make([]string, 0, len(columns))
		for at, column := range columns {
			if at >= len(row) || row[at] == nil {
				cells = append(cells, "")
				continue
			}
			cells = append(cells, replacer.Replace(result.FormatColumnText(row[at], column)))
		}
		lines = append(lines, strings.Join(cells, "\t"))
	}
	return strings.Join(lines, "\n")
}
