package app

import (
	"strconv"

	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/notebook"
	"github.com/masumedb/masume/internal/present"
)

// A chart cell reads the result of another cell of the same notebook. It holds no rows of
// its own, so it draws nothing until that cell has run. A chart cell holds no text, so it is
// written through a form: the cell it reads, the two columns it draws, the shape and the
// order. The columns offered are the columns of the result of the source cell.

// ChartRowLimit is how many bars one chart draws.
const ChartRowLimit = 12

// ChartRowNumberChoice is the label of a chart that numbers its rows.
const ChartRowNumberChoice = notebook.RowNumberLabel

// The two orders a chart draws its rows in.
const (
	chartFileOrder  = "result order"
	chartValueOrder = "value, highest first"
)

// chartEveryRow is the choice of a chart that draws every row it is given.
const chartEveryRow = "every row"

// chartTopChoices are the row caps the form offers.
var chartTopChoices = []string{chartEveryRow, "5", "10", "20", "50"}

// describeChartTop returns the row cap as the form shows it.
func describeChartTop(top int) string {
	if top <= 0 {
		return chartEveryRow
	}
	return strconv.Itoa(top)
}

// ReadCellChartRows returns the rows of the source cell, and why the chart cannot draw them.
func (tab *Tab) ReadCellChartRows(spec notebook.ChartSpec) ([]present.ChartRow, string) {
	if spec.Source == "" {
		return nil, "this chart names no source cell"
	}
	at := tab.Notebook.FindCellIndex(spec.Source)
	if at < 0 {
		return nil, "no cell named " + spec.Source
	}
	source := tab.Notebook.Cells[at]
	if tab.ReadCellOutcome(source).Kind != CellDone {
		return nil, "run cell " + strconv.Itoa(at+1) + " first"
	}
	held := tab.Results.ResultAt(source.FirstResult)
	if held == nil {
		return nil, "cell " + strconv.Itoa(at+1) + " returned no rows"
	}
	return present.BuildChartRows(held.State.Result.Columns, held.State.Result.Rows,
		spec.Label, spec.Value, spec.SortsByValue)
}

// CapChartRows returns the first rows of a chart, where its fence caps them.
func CapChartRows(points []present.ChartRow, top int) []present.ChartRow {
	if top <= 0 || top >= len(points) {
		return points
	}
	return points[:top]
}

// BuildChartRequest returns the form of a chart cell, from the pairs of its fence.
func BuildChartRequest(cell *NotebookCell) ChartRequest {
	spec := notebook.ReadChart(notebook.Cell{Attrs: cell.Attrs})
	return ChartRequest{
		Cell: cell.ID, Source: spec.Source, Label: spec.Label, Value: spec.Value,
		Shape: string(spec.Shape), SortsByValue: spec.SortsByValue, Top: spec.Top,
	}
}

// OpenChartForm opens the form of the focused chart cell, and returns false where the
// focused cell is no chart.
func (tab *Tab) OpenChartForm() bool {
	book := tab.Notebook
	if book == nil || book.GetFocusedCell().Kind != notebook.CellChart {
		return false
	}
	cell := book.GetFocusedCell()
	cell.Folded = false
	request := BuildChartRequest(cell)
	book.ChartForm = &request
	return true
}

// CloseChartForm closes the open chart form without an apply.
func (tab *Tab) CloseChartForm() {
	if tab.Notebook != nil {
		tab.Notebook.ChartForm = nil
	}
}

// ApplyChartForm writes the open chart form onto its cell and closes the form, and returns
// the message that reports it, or the problem that keeps the form open.
func (tab *Tab) ApplyChartForm() (string, string) {
	if tab.Notebook == nil || tab.Notebook.ChartForm == nil {
		return "", ""
	}
	message, problem := tab.ApplyChartRequest(*tab.Notebook.ChartForm)
	if problem == "" {
		tab.Notebook.ChartForm = nil
	}
	return message, problem
}

// BuildChartFields returns the rows of the form of a chart cell.
func (tab *Tab) BuildChartFields(held ChartRequest) []DialogField {
	label := held.Label
	if label == "" {
		label = ChartRowNumberChoice
	}
	order := chartFileOrder
	if held.SortsByValue {
		order = chartValueOrder
	}
	columns := tab.listSourceColumns(held.Source)
	return []DialogField{
		{
			Key: "source", Label: "source cell", Value: held.Source,
			Choices: tab.listStatementCells(),
		},
		{
			Key: "label", Label: "label column", Value: label,
			Choices: append([]string{ChartRowNumberChoice}, columns...),
		},
		{Key: "value", Label: "value column", Value: held.Value, Choices: columns},
		{
			Key: "shape", Label: "shape", Value: held.Shape,
			Choices: listChartShapes(),
		},
		{
			Key: "order", Label: "order", Value: order,
			Choices: []string{chartFileOrder, chartValueOrder},
		},
		{
			Key: "top", Label: "rows", Value: describeChartTop(held.Top),
			Choices: chartTopChoices,
		},
	}
}

// listChartShapes returns every shape a chart can draw.
func listChartShapes() []string {
	shapes := make([]string, 0, len(notebook.ChartShapes))
	for _, shape := range notebook.ChartShapes {
		shapes = append(shapes, string(shape))
	}
	return shapes
}

// ChartDrawing is a chart cell drawn as SVG.
type ChartDrawing struct {
	SVG string
	// More is the line under a bar chart that draws only its first rows.
	More    string
	Problem string
}

// DrawChart returns the rows of a chart drawn in its shape. A bar chart draws the first rows
// up to the limit, and every row where the limit is zero.
func DrawChart(shape notebook.ChartShape, points []present.ChartRow, limit int) ChartDrawing {
	if len(points) == 0 {
		return ChartDrawing{}
	}
	switch shape {
	case notebook.ChartLine:
		return ChartDrawing{SVG: present.BuildLineSVG(points)}
	case notebook.ChartPie:
		pieces, problem := present.BuildChartSlices(points, present.ChartSliceLimit)
		if problem != "" {
			return ChartDrawing{Problem: problem}
		}
		return ChartDrawing{SVG: present.BuildPieSVG(pieces)}
	}
	drawing := ChartDrawing{}
	if limit > 0 && len(points) > limit {
		drawing.More = format.FormatCount(int64(len(points)-limit)) + " more rows"
		points = points[:limit]
	}
	drawing.SVG = present.BuildBarSVG(points)
	return drawing
}

// DrawCellChart returns a chart cell drawn as SVG, or why it cannot be drawn.
func (tab *Tab) DrawCellChart(spec notebook.ChartSpec) ChartDrawing {
	points, problem := tab.ReadCellChartRows(spec)
	if problem != "" {
		return ChartDrawing{Problem: problem}
	}
	return DrawChart(spec.Shape, CapChartRows(points, spec.Top), ChartRowLimit)
}

// listStatementCells returns the id of every cell a chart can read.
func (tab *Tab) listStatementCells() []string {
	ids := []string{}
	for _, cell := range tab.Notebook.Cells {
		if cell.RunsStatements() {
			ids = append(ids, cell.ID)
		}
	}
	return ids
}

// listSourceColumns returns the columns of the result of the source cell, and nothing where
// that cell has not run.
func (tab *Tab) listSourceColumns(source string) []string {
	at := tab.Notebook.FindCellIndex(source)
	if at < 0 {
		return nil
	}
	cell := tab.Notebook.Cells[at]
	if tab.ReadCellOutcome(cell).Kind != CellDone {
		return nil
	}
	held := tab.Results.ResultAt(cell.FirstResult)
	if held == nil {
		return nil
	}
	names := make([]string, 0, len(held.State.Result.Columns))
	for _, column := range held.State.Result.Columns {
		names = append(names, format.SafeText(column.Name))
	}
	return names
}

// FindChartProblem returns why the form cannot be applied, and nothing where it can.
func (tab *Tab) FindChartProblem(held ChartRequest) string {
	if held.Source == "" {
		if len(tab.listStatementCells()) == 0 {
			return "no statement cell to read"
		}
		return "choose the cell the chart reads"
	}
	at := tab.Notebook.FindCellIndex(held.Source)
	if at < 0 {
		return "no cell named " + held.Source
	}
	if tab.ReadCellOutcome(tab.Notebook.Cells[at]).Kind != CellDone {
		return "run cell " + strconv.Itoa(at+1) + " for its columns"
	}
	if held.Value == "" {
		return "choose the column the chart draws"
	}
	return ""
}

// ChooseChartValue sets the row with that key to one of its choices.
func ChooseChartValue(held *ChartRequest, key, value string) {
	switch key {
	case "source":
		held.Source = value
		// The columns of another cell are other columns, so the two the form held are
		// dropped rather than kept over a result that does not hold them.
		held.Label, held.Value = "", ""
	case "label":
		held.Label = ""
		if value != ChartRowNumberChoice {
			held.Label = value
		}
	case "value":
		held.Value = value
	case "shape":
		held.Shape = value
	case "order":
		held.SortsByValue = value == chartValueOrder
	case "top":
		held.Top = 0
		if count, err := strconv.Atoi(value); err == nil {
			held.Top = count
		}
	}
}

// ApplyChartRequest writes the form onto the cell it was opened for, and returns the message
// that reports it, or the problem that stops it.
func (tab *Tab) ApplyChartRequest(held ChartRequest) (string, string) {
	if problem := tab.FindChartProblem(held); problem != "" {
		return "", problem
	}
	at := tab.Notebook.FindCellIndex(held.Cell)
	if at < 0 {
		return "", ""
	}
	cell := tab.Notebook.Cells[at]
	cell.Attrs = BuildChartAttrs(held, cell.Attrs)
	cell.Folded = false
	tab.Notebook.Dirty = true
	return "chart of " + held.Value + " from cell " +
		strconv.Itoa(tab.Notebook.FindCellIndex(held.Source)+1), ""
}

// BuildChartAttrs returns the pairs of the fence of a chart cell, and keeps every pair the
// form does not hold.
func BuildChartAttrs(held ChartRequest, kept []notebook.Attribute) []notebook.Attribute {
	own := map[string]bool{
		"source": true, "label": true, "value": true, "kind": true, "sort": true,
	}
	attrs := []notebook.Attribute{{Name: "source", Value: held.Source}}
	if held.Label != "" {
		attrs = append(attrs, notebook.Attribute{Name: "label", Value: held.Label})
	}
	attrs = append(attrs,
		notebook.Attribute{Name: "value", Value: held.Value},
		notebook.Attribute{Name: "kind", Value: held.Shape})
	if held.SortsByValue {
		attrs = append(attrs, notebook.Attribute{Name: "sort", Value: "desc"})
	}
	if held.Top > 0 {
		attrs = append(attrs,
			notebook.Attribute{Name: "top", Value: strconv.Itoa(held.Top)})
	}
	for _, attr := range kept {
		if !own[attr.Name] {
			attrs = append(attrs, attr)
		}
	}
	return attrs
}

// SeedChartAttrs gives a new chart cell the nearest statement cell above it as its source,
// and the two columns of the result of that cell where it has already run.
func (tab *Tab) SeedChartAttrs() {
	book := tab.Notebook
	cell := book.GetFocusedCell()
	if _, held := cell.FindAttr("source"); held {
		return
	}
	source := tab.findSourceCell()
	if source == nil {
		return
	}
	held := ChartRequest{
		Cell: cell.ID, Source: source.ID, Shape: string(notebook.ChartBar),
	}
	held.Label, held.Value = tab.pickChartColumns(source)
	if held.Value == "" {
		// A source that has not run offers no column, so only the source is written and
		// the form asks for the rest.
		cell.Attrs = append(cell.Attrs,
			notebook.Attribute{Name: "source", Value: held.Source},
			notebook.Attribute{Name: "kind", Value: held.Shape})
		return
	}
	cell.Attrs = BuildChartAttrs(held, cell.Attrs)
}

// findSourceCell returns the statement cell a new chart reads: the nearest one above it, or
// the first one of the notebook.
func (tab *Tab) findSourceCell() *NotebookCell {
	book := tab.Notebook
	for at := book.Focused - 1; at >= 0; at-- {
		if book.Cells[at].RunsStatements() {
			return book.Cells[at]
		}
	}
	for _, cell := range book.Cells {
		if cell.RunsStatements() {
			return cell
		}
	}
	return nil
}

// pickChartColumns returns the first column that is no number and the first that is one, so
// a chart of a result of a name and a count draws without being written.
func (tab *Tab) pickChartColumns(source *NotebookCell) (string, string) {
	if tab.ReadCellOutcome(source).Kind != CellDone {
		return "", ""
	}
	held := tab.Results.ResultAt(source.FirstResult)
	if held == nil || len(held.State.Result.Rows) == 0 {
		return "", ""
	}
	label, value := "", ""
	row := held.State.Result.Rows[0]
	for at, column := range held.State.Result.Columns {
		if at >= len(row) {
			break
		}
		_, isNumber := present.ReadChartValue(row[at])
		switch {
		case isNumber && value == "":
			value = column.Name
		case !isNumber && label == "":
			label = column.Name
		}
	}
	return label, value
}

// DescribeChartRange returns the first and the last label of a line chart, and its lowest
// and highest value.
func DescribeChartRange(points []present.ChartRow) string {
	lowest, highest := points[0].Value, points[0].Value
	for _, point := range points {
		lowest, highest = min(lowest, point.Value), max(highest, point.Value)
	}
	return points[0].Label + " … " + points[len(points)-1].Label +
		"   low " + format.FormatChartValue(lowest) +
		"   high " + format.FormatChartValue(highest)
}
