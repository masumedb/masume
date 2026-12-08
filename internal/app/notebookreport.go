package app

import (
	"strconv"
	"strings"

	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/notebook"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query/result"
	"github.com/masumedb/masume/internal/query/statement"
)

// A report of a notebook is its prose, its statements and the rows every cell answered. It
// is the one place the rows of a notebook are written to a file, so a masked column stays
// masked in it.

// reportSuffix is the ending of the file a report is written to.
const reportSuffix = ".md"

// The widths of one bar of a chart in a report.
const (
	reportChartLabelWidth = 20
	reportChartBarWidth   = 40
)

// ReportHint is the line under the prompt of a report.
const ReportHint = "the rows of every cell that ran, as one Markdown file"

// NoReportRows is the message of a report of a notebook with no cell that ran.
const NoReportRows = "no cell has run, so the report would hold no rows"

// DescribeReportWritten returns the message of a written report.
func DescribeReportWritten(rows int, path string) string {
	return format.FormatCountOf(int64(rows), "row", "rows") + " written to " + core.ShortenHomePath(path)
}

// BuildNotebookReport returns the blocks of the report and how many rows they hold.
func (tab *Tab) BuildNotebookReport() ([]result.ReportBlock, int) {
	blocks := []result.ReportBlock{}
	rows := 0
	for at, cell := range tab.Notebook.Cells {
		switch cell.Kind {
		case notebook.CellText:
			blocks = append(blocks, result.ReportBlock{Prose: cell.Editor.Text})
			continue
		case notebook.CellParam:
			blocks = append(blocks, result.ReportBlock{
				Prose: "**Parameters** " + notebook.DescribeParameters(cell.Editor.Text),
			})
			continue
		case notebook.CellChart:
			blocks = append(blocks, tab.buildChartReportBlock(cell))
			continue
		case notebook.CellOther:
			blocks = append(blocks, result.ReportBlock{
				Fence: cell.Fence, SQL: cell.Editor.Text,
			})
			continue
		}
		held, counted := tab.buildStatementReportBlocks(cell, at)
		blocks = append(blocks, held...)
		rows += counted
	}
	return blocks, rows
}

// buildStatementReportBlocks returns one block per result of a statement cell.
func (tab *Tab) buildStatementReportBlocks(cell *NotebookCell, at int) ([]result.ReportBlock, int) {
	heading := statement.FindQueryName(cell.Editor.Text)
	if heading == "" {
		heading = "cell " + strconv.Itoa(at+1)
	}
	outcome := tab.ReadCellOutcome(cell)
	if outcome.Kind != CellDone && outcome.Kind != CellFailed {
		return []result.ReportBlock{{
			Heading: heading, SQL: cell.Editor.Text,
			Note: describeReportOutcome(outcome),
		}}, 0
	}

	blocks := []result.ReportBlock{}
	rows := 0
	for index := cell.FirstResult; index < cell.FirstResult+cell.ResultCount; index++ {
		held := tab.Results.ResultAt(index)
		if held == nil {
			continue
		}
		block := result.ReportBlock{SQL: held.Source, Note: describeReportOutcome(outcome)}
		if index == cell.FirstResult {
			block.Heading = heading
		}
		if held.State.Kind == QueryFailed {
			block.Note = held.State.Message
			blocks = append(blocks, block)
			continue
		}
		if len(held.State.Result.Columns) == 0 {
			blocks = append(blocks, block)
			continue
		}
		// A masked column is masked in the report, as it is on the screen.
		block.Columns = held.State.Result.Columns
		block.Rows = maskReportRows(held.State.Result, readMaskedColumns(held))
		block.Note = ""
		rows += len(block.Rows)
		blocks = append(blocks, block)
	}
	return blocks, rows
}

// describeReportOutcome returns the line a block carries in place of rows.
func describeReportOutcome(outcome CellOutcome) string {
	switch outcome.Kind {
	case CellFailed:
		return outcome.Message
	case CellStale:
		return "the rows of this cell were replaced by a later run"
	case CellRunning:
		return "this cell was still running"
	case CellDone:
		return ""
	}
	return "this cell did not run"
}

// buildChartReportBlock returns the block of a chart cell: its bars as a block of text.
func (tab *Tab) buildChartReportBlock(cell *NotebookCell) result.ReportBlock {
	spec := notebook.ReadChart(notebook.Cell{Attrs: cell.Attrs})
	block := result.ReportBlock{
		Heading: notebook.NameChart(spec), Fence: "text",
	}
	rows, problem := tab.ReadCellChartRows(spec)
	if problem != "" {
		block.Note = problem
		return block
	}
	rows = CapChartRows(rows, spec.Top)
	block.Drawing = DrawChart(spec.Shape, rows, 0).SVG
	if spec.Shape == notebook.ChartPie {
		pieces, problem := present.BuildChartSlices(rows, present.ChartSliceLimit)
		if problem != "" {
			block.Note = problem
			return block
		}
		block.SQL = strings.Join(
			present.BuildChartShareBars(pieces, reportChartLabelWidth, reportChartBarWidth), "\n")
		return block
	}
	if spec.Shape == notebook.ChartLine {
		values := make([]float64, 0, len(rows))
		for _, row := range rows {
			values = append(values, row.Value)
		}
		block.SQL = present.BuildSparkline(values)
		return block
	}
	block.SQL = strings.Join(
		present.BuildChartBars(rows, reportChartLabelWidth, reportChartBarWidth), "\n")
	return block
}

// readMaskedColumns returns the columns of a result the grid hides.
func readMaskedColumns(held *StatementResult) map[int]bool {
	names := make([]string, 0, len(held.State.Result.Columns))
	for _, column := range held.State.Result.Columns {
		names = append(names, column.Name)
	}
	return present.FindMaskedColumns(names, present.DefaultMasking())
}

// maskReportRows returns the rows with every masked column hidden, as the grid hides it.
func maskReportRows(held db.QueryResult, masked map[int]bool) [][]any {
	if len(masked) == 0 {
		return held.Rows
	}
	rows := make([][]any, 0, len(held.Rows))
	for _, row := range held.Rows {
		kept := make([]any, 0, len(row))
		for at, value := range row {
			if masked[at] {
				kept = append(kept, format.MaskedDisplay)
				continue
			}
			kept = append(kept, value)
		}
		rows = append(rows, kept)
	}
	return rows
}

// ResolveReportPath returns the file a report is written to by default: the notebook file
// with a Markdown ending, or the name of the notebook in the working directory.
func (tab *Tab) ResolveReportPath() string {
	if path := tab.Notebook.Path; path != "" {
		return strings.TrimSuffix(path, notebook.FileSuffix) + reportSuffix
	}
	return notebook.BuildSlug(tab.NotebookName()) + reportSuffix
}
