package results

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/query/result"
	"github.com/masumedb/masume/internal/query/statement"
	"github.com/masumedb/masume/internal/task"
)

// exportStampLayout is the layout of the moment in the name of an export file.
const exportStampLayout = "060102150405"

// ExportRequest is one export of the result on show: the file, the format, the options of a
// CSV file, and whether the statement is read again for every row. Overwrite is true where
// the user already chose to write over an existing file.
type ExportRequest struct {
	Path      string              `json:"path"`
	Format    result.ExportFormat `json:"format"`
	CSV       result.CSVOptions   `json:"csv"`
	WholeRead bool                `json:"wholeRead"`
	Overwrite bool                `json:"overwrite"`
}

// ExportView is the file name an export of the result on show is offered, its extension, the
// rows it holds, and the request of the export with the default options.
type ExportView struct {
	Name      string        `json:"name"`
	Extension string        `json:"extension"`
	Loaded    int           `json:"loaded"`
	Request   ExportRequest `json:"request"`
	Problem   string        `json:"problem"`
}

// ReadExport returns the file name an export of the result on show of a tab is offered in a
// format: the name of the relation or of the tab, and the moment.
func (service *Service) ReadExport(connectionID, tabID int, formatName string) ExportView {
	exportFormat := result.ExportFormat(formatName)
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return ExportView{Problem: format.RunStatementFirst}
	}
	connection.Lock()
	defer connection.Unlock()
	active := tab.Results.Active()
	if active == nil || active.State.Kind != app.QuerySucceeded {
		return ExportView{Problem: format.RunStatementFirst}
	}
	label := tab.Label()
	if tab.Kind == app.TabTable {
		label = tab.Table.Name
	}
	return ExportView{
		Name:      result.BuildExportFilename(label, exportFormat, time.Now().Format(exportStampLayout)),
		Extension: exportFormat.ReadExtension(), Loaded: len(active.State.Result.Rows),
		Request: ExportRequest{Format: exportFormat, CSV: result.DefaultCSVOptions()},
	}
}

// Export writes the result on show of a tab to a file, one batch at a time: the loaded rows,
// or every row of the statement read again. It asks before it writes over a file. A cancel of
// the tab stops it.
func (service *Service) Export(connectionID, tabID int, request ExportRequest) app.Outcome {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	active := tab.Results.Active()
	if active == nil || active.State.Kind != app.QuerySucceeded {
		connection.Unlock()
		return app.Outcome{Notice: format.RunStatementFirst}
	}
	writes := active.Source != "" && connection.Session.Language().ResolveWriteRisk(active.Source) != statement.RiskNone
	connection.Unlock()
	if request.WholeRead && writes {
		return app.Outcome{Problem: format.MayWriteExport}
	}
	path := core.ExpandHomePath(strings.TrimSpace(request.Path))
	if _, err := os.Stat(path); err == nil && !request.Overwrite {
		return service.workspace.Ask(connectionID, app.BuildOverwriteQuestion(path), func(answer app.Answer) app.Outcome {
			if answer.Choice != app.AnswerYes {
				return app.Outcome{}
			}
			return service.writeExport(connectionID, connection, tab, path, request)
		})
	}
	return service.writeExport(connectionID, connection, tab, path, request)
}

// writeExport writes the export to the file.
func (service *Service) writeExport(
	connectionID int, connection *app.Connection, tab *app.Tab, path string, request ExportRequest,
) app.Outcome {
	connection.Lock()
	active := tab.Results.Active()
	if active == nil || active.State.Kind != app.QuerySucceeded {
		connection.Unlock()
		return app.Outcome{Notice: format.RunStatementFirst}
	}
	export := task.Export{
		ConnectionID: connectionID, Path: path, Session: connection.ResolveTabSession(tab), Read: active.Read,
		Loaded: active.State.Result, WholeRead: request.WholeRead, Autocommit: connection.Autocommit,
		Format: request.Format, Options: request.CSV,
	}
	if request.Format == result.ExportInserts {
		table, overrides, held := resolveInsertTable(tab)
		if !held {
			connection.Unlock()
			return app.Outcome{Problem: format.NoInsertTarget}
		}
		export.Inserts = result.CreateInsertWriter(table, connection.Session.Dialect(), overrides)
	}
	ctx, stop := context.WithCancel(context.Background())
	connection.BeginExport(stop)
	connection.Unlock()
	written := task.WriteExport(ctx, export)
	stop()
	connection.Lock()
	connection.EndExport()
	connection.Unlock()
	if written.Problem != "" {
		return app.Outcome{Problem: written.Problem}
	}
	return app.Outcome{Done: true, Notice: format.DescribeExported(written.Rows, written.Path)}
}
