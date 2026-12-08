package app

import (
	"encoding/json"
	"html"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/notebook"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query"
	"github.com/masumedb/masume/internal/query/result"
	"github.com/masumedb/masume/internal/query/statement"
)

// NotebookFormat is a file format a notebook is written to, apart from its Markdown report.
type NotebookFormat string

// The formats a notebook is written to.
const (
	// NotebookHTML is every cell with its rows as tables and its charts as SVG.
	NotebookHTML NotebookFormat = "html"
	// NotebookJSON is every cell with its source, its kind and its rows.
	NotebookJSON NotebookFormat = "json"
	// NotebookCSV is the rows of the focused cell.
	NotebookCSV NotebookFormat = "csv"
)

// exportHints are the lines under the prompt of each format.
var exportHints = map[NotebookFormat]string{
	NotebookHTML: "every cell with its rows and charts, as one HTML file",
	NotebookJSON: "every cell with its source, kind and rows, as one JSON file",
	NotebookCSV:  "the rows of the focused cell, as one CSV file",
}

// DescribeExportHint returns the line under the prompt of a format.
func DescribeExportHint(format NotebookFormat) string {
	return exportHints[format]
}

// ReadNotebookFormat returns the format a path ends in.
func ReadNotebookFormat(path string) (NotebookFormat, bool) {
	format := NotebookFormat(strings.ToLower(strings.TrimPrefix(filepath.Ext(path), ".")))
	_, found := exportHints[format]
	return format, found
}

// NoExportFormat is the message of a path with an ending no format has.
const NoExportFormat = "the file name must end in .html, .json or .csv"

// ResolveExportPath returns the file a format is written to by default: the notebook file
// with the ending of the format. A CSV file also carries the number of the focused cell.
func (tab *Tab) ResolveExportPath(format NotebookFormat) string {
	base := strings.TrimSuffix(tab.ResolveReportPath(), reportSuffix)
	if format == NotebookCSV {
		base += "-cell-" + strconv.Itoa(tab.Notebook.Focused+1)
	}
	return base + "." + string(format)
}

// BuildNotebookExport returns the text of a notebook in a format, how many rows it holds,
// and why it cannot be written. Colors is the theme colours an HTML file draws with, keyed
// by the names a theme file writes.
func (tab *Tab) BuildNotebookExport(format NotebookFormat, colors map[string]string) (string, int, string) {
	switch format {
	case NotebookHTML:
		blocks, rows := tab.BuildNotebookReport()
		return BuildReportHTML(tab.NotebookName(), blocks, colors), rows, ""
	case NotebookJSON:
		return tab.buildNotebookJSON()
	case NotebookCSV:
		return tab.buildCellCSV()
	}
	return "", 0, NoExportFormat
}

// buildCellCSV returns the rows of the focused cell as CSV: the result the tab shows where
// it belongs to the cell, and the first result of the cell otherwise.
func (tab *Tab) buildCellCSV() (string, int, string) {
	book := tab.Notebook
	cell := book.GetFocusedCell()
	number := strconv.Itoa(book.Focused + 1)
	if !cell.RunsStatements() {
		return "", 0, "cell " + number + " holds no statement"
	}
	if tab.ReadCellOutcome(cell).Kind != CellDone {
		return "", 0, "run cell " + number + " first"
	}
	index := cell.FirstResult
	if active := tab.Results.ActiveIndex(); active >= cell.FirstResult && active < cell.FirstResult+cell.ResultCount {
		index = active
	}
	held := tab.Results.ResultAt(index)
	if held == nil || len(held.State.Result.Columns) == 0 {
		return "", 0, "cell " + number + " returned no rows"
	}
	columns := held.State.Result.Columns
	rows := maskReportRows(held.State.Result, readMaskedColumns(held))
	writer := result.CreateExportWriter(result.ExportCSV, result.DefaultCSVOptions())
	return writer.Begin(columns) + writer.WriteRows(rows, columns) + writer.End(), len(rows), ""
}

// notebookDocument is a notebook as JSON.
type notebookDocument struct {
	Title string         `json:"title"`
	Cells []cellDocument `json:"cells"`
}

// cellDocument is one cell as JSON.
type cellDocument struct {
	Number  int              `json:"number"`
	ID      string           `json:"id"`
	Kind    string           `json:"kind"`
	Name    string           `json:"name,omitempty"`
	Source  string           `json:"source"`
	Outcome string           `json:"outcome,omitempty"`
	Message string           `json:"message,omitempty"`
	Chart   *chartDocument   `json:"chart,omitempty"`
	Results []resultDocument `json:"results,omitempty"`
}

// resultDocument is one result of a statement cell as JSON.
type resultDocument struct {
	Statement string          `json:"statement"`
	Columns   []string        `json:"columns,omitempty"`
	Rows      json.RawMessage `json:"rows,omitempty"`
	Error     string          `json:"error,omitempty"`
}

// chartDocument is the settings of a chart cell as JSON, and the rows it draws.
type chartDocument struct {
	Source string          `json:"source"`
	Label  string          `json:"label,omitempty"`
	Value  string          `json:"value"`
	Shape  string          `json:"shape"`
	Rows   []chartRowValue `json:"rows,omitempty"`
}

// chartRowValue is one row of a chart as JSON.
type chartRowValue struct {
	Label string  `json:"label"`
	Value float64 `json:"value"`
}

// buildNotebookJSON returns every cell of the notebook as one JSON document.
func (tab *Tab) buildNotebookJSON() (string, int, string) {
	document := notebookDocument{Title: tab.NotebookName(), Cells: []cellDocument{}}
	rows := 0
	for at, cell := range tab.Notebook.Cells {
		held := cellDocument{Number: at + 1, ID: cell.ID, Kind: string(cell.Kind), Source: cell.Editor.Text}
		switch cell.Kind {
		case notebook.CellSQL:
			held.Name = statement.FindQueryName(cell.Editor.Text)
			outcome := tab.ReadCellOutcome(cell)
			held.Outcome, held.Message = string(outcome.Kind), outcome.Message
			if outcome.Kind == CellDone || outcome.Kind == CellFailed {
				results, counted := tab.buildResultDocuments(cell)
				held.Results = results
				rows += counted
			}
		case notebook.CellChart:
			held.Chart = tab.buildChartDocument(cell)
		}
		document.Cells = append(document.Cells, held)
	}
	encoded, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return "", 0, "cannot write the notebook as JSON: " + err.Error()
	}
	return string(encoded) + "\n", rows, ""
}

// buildResultDocuments returns every result of a statement cell as JSON, and how many rows
// they hold.
func (tab *Tab) buildResultDocuments(cell *NotebookCell) ([]resultDocument, int) {
	documents := []resultDocument{}
	rows := 0
	for index := cell.FirstResult; index < cell.FirstResult+cell.ResultCount; index++ {
		held := tab.Results.ResultAt(index)
		if held == nil {
			continue
		}
		document := resultDocument{Statement: held.Source}
		if held.State.Kind == QueryFailed {
			document.Error = held.State.Message
			documents = append(documents, document)
			continue
		}
		columns := held.State.Result.Columns
		if len(columns) > 0 {
			masked := maskReportRows(held.State.Result, readMaskedColumns(held))
			writer := result.CreateExportWriter(result.ExportJSON, result.DefaultCSVOptions())
			document.Rows = json.RawMessage(writer.Begin(columns) + writer.WriteRows(masked, columns) + writer.End())
			for _, column := range columns {
				document.Columns = append(document.Columns, column.Name)
			}
			rows += len(masked)
		}
		documents = append(documents, document)
	}
	return documents, rows
}

// buildChartDocument returns the settings of a chart cell and the rows it draws.
func (tab *Tab) buildChartDocument(cell *NotebookCell) *chartDocument {
	spec := notebook.ReadChart(notebook.Cell{Attrs: cell.Attrs})
	document := &chartDocument{Source: spec.Source, Label: spec.Label, Value: spec.Value, Shape: string(spec.Shape)}
	points, problem := tab.ReadCellChartRows(spec)
	if problem != "" {
		return document
	}
	for _, point := range CapChartRows(points, spec.Top) {
		document.Rows = append(document.Rows, chartRowValue{Label: point.Label, Value: point.Value})
	}
	return document
}

// reportStyle is the stylesheet of an HTML report. The colours are the custom properties
// the theme writes above it.
const reportStyle = `
body { margin: 0; background: var(--background); color: var(--text); font: 15px/1.55 system-ui, sans-serif; }
main { max-width: 960px; margin: 0 auto; padding: 32px 24px 48px; }
h1 { margin: 0 0 24px; color: var(--accent); font-size: 24px; font-weight: 600; }
h2 { margin: 32px 0 10px; font-size: 17px; font-weight: 600; }
section { margin: 0 0 16px; }
.prose { margin: 0 0 16px; white-space: pre-wrap; }
pre { margin: 0 0 12px; padding: 10px 14px; overflow-x: auto; background: var(--panel); border: 1px solid var(--border); border-radius: 6px; font: 13px/1.5 ui-monospace, monospace; }
.table { margin: 0 0 12px; overflow-x: auto; border: 1px solid var(--border); border-radius: 6px; }
table { width: 100%; border-collapse: collapse; font: 13px/1.5 ui-monospace, monospace; }
th { position: sticky; top: 0; background: var(--header); color: var(--muted); font-weight: 600; text-align: left; }
th, td { padding: 4px 10px; border-bottom: 1px solid var(--border); white-space: pre; }
tr:nth-child(even) td { background: var(--zebra); }
td.null { color: var(--faint); }
.note { margin: 0 0 12px; color: var(--muted); font-style: italic; }
.chart { margin: 0 0 12px; padding: 12px; background: var(--panel); border: 1px solid var(--border); border-radius: 6px; }
.chart-svg { display: block; max-width: 100%; height: auto; font-family: ui-monospace, monospace; }
.chart-grid { stroke: var(--border); }
.chart-axis { stroke: var(--faint); }
.chart-tick { fill: var(--muted); }
.chart-label { fill: var(--text); }
.chart-value { fill: var(--accent_alt); }
.chart-bar { fill: var(--accent); }
.chart-bar.negative { fill: var(--error); }
.chart-line { fill: none; stroke: var(--accent); stroke-width: 2; stroke-linejoin: round; }
.chart-point { fill: var(--panel); stroke: var(--accent); stroke-width: 2; }
.chart-slice { stroke: var(--panel); stroke-width: 2; }
.series-rest { fill: var(--faint); }
`

// BuildReportHTML returns the blocks of a report as one HTML file that needs no other file.
func BuildReportHTML(title string, blocks []result.ReportBlock, colors map[string]string) string {
	var page strings.Builder
	page.WriteString("<!doctype html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n")
	page.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	page.WriteString("<title>" + html.EscapeString(strings.TrimSpace(title)) + "</title>\n<style>\n:root {")
	for _, name := range slices.Sorted(maps.Keys(colors)) {
		page.WriteString(" --" + name + ": " + colors[name] + ";")
	}
	page.WriteString(" }" + reportStyle)
	for at, name := range present.ChartSeries {
		page.WriteString(".series-" + strconv.Itoa(at) + " { fill: var(--" + name + "); }\n")
	}
	page.WriteString("</style>\n</head>\n<body>\n<main>\n")
	if trimmed := strings.TrimSpace(title); trimmed != "" {
		page.WriteString("<h1>" + html.EscapeString(trimmed) + "</h1>\n")
	}
	for _, block := range blocks {
		page.WriteString(buildReportBlockHTML(block))
	}
	page.WriteString("</main>\n</body>\n</html>\n")
	return page.String()
}

// buildReportBlockHTML returns one block of a report as HTML.
func buildReportBlockHTML(block result.ReportBlock) string {
	parts := []string{}
	if trimmed := strings.TrimSpace(block.Heading); trimmed != "" {
		parts = append(parts, "<h2>"+html.EscapeString(trimmed)+"</h2>")
	}
	if trimmed := strings.TrimSpace(block.Prose); trimmed != "" {
		parts = append(parts, `<div class="prose">`+html.EscapeString(trimmed)+"</div>")
	}
	switch {
	case block.Drawing != "":
		parts = append(parts, `<div class="chart">`+block.Drawing+"</div>")
	case strings.TrimSpace(block.SQL) != "":
		parts = append(parts, "<pre>"+html.EscapeString(strings.TrimSpace(block.SQL))+"</pre>")
	}
	if len(block.Columns) > 0 {
		parts = append(parts, buildTableHTML(block))
	}
	if trimmed := strings.TrimSpace(block.Note); trimmed != "" {
		parts = append(parts, `<p class="note">`+html.EscapeString(trimmed)+"</p>")
	}
	if len(parts) == 0 {
		return ""
	}
	return "<section>\n" + strings.Join(parts, "\n") + "\n</section>\n"
}

// buildTableHTML returns the rows of a block as one HTML table.
func buildTableHTML(block result.ReportBlock) string {
	var table strings.Builder
	table.WriteString(`<div class="table"><table><thead><tr>`)
	for _, column := range block.Columns {
		table.WriteString("<th>" + html.EscapeString(column.Name) + "</th>")
	}
	table.WriteString("</tr></thead><tbody>\n")
	for _, row := range block.Rows {
		table.WriteString("<tr>")
		for at, value := range row {
			if value == nil {
				table.WriteString(`<td class="null">` + format.NullDisplay + "</td>")
				continue
			}
			column := query.ResultColumn{}
			if at < len(block.Columns) {
				column = block.Columns[at]
			}
			table.WriteString("<td>" + html.EscapeString(result.FormatColumnText(value, column)) + "</td>")
		}
		table.WriteString("</tr>\n")
	}
	table.WriteString("</tbody></table></div>")
	return table.String()
}
