package present

import (
	"html"
	"math"
	"strconv"
	"strings"

	"github.com/masumedb/masume/internal/format"
)

// ChartSeries is the theme colours of the slices of a chart, in order. The class
// "series-N" of an SVG chart is the colour at N.
var ChartSeries = []string{"accent", "accent_alt", "accent_warm", "info", "success", "warning", "danger"}

// ChartSliceLimit is how many slices one pie chart draws, the last one for the rest of the
// rows.
var ChartSliceLimit = len(ChartSeries)

// The geometry of an SVG chart, in the units of its view box.
const (
	chartSVGWidth     = 640
	chartSVGCharWidth = 7.2
	chartSVGRowHeight = 24
	chartSVGPlotTall  = 240
	chartSVGMaxLabel  = 18
	chartSVGTickCount = 5
	chartSVGMaxPoints = 60
	chartPieRadius    = 96
)

// svgWriter collects the elements of one SVG chart.
type svgWriter struct {
	parts []string
}

// writeElement adds one element with its attributes, its text and a tooltip.
func (writer *svgWriter) writeElement(name, attrs, text, tip string) {
	inner := html.EscapeString(text)
	if tip != "" {
		inner = "<title>" + html.EscapeString(tip) + "</title>" + inner
	}
	if inner == "" {
		writer.parts = append(writer.parts, "<"+name+" "+attrs+"/>")
		return
	}
	writer.parts = append(writer.parts, "<"+name+" "+attrs+">"+inner+"</"+name+">")
}

// writeText adds one text element.
func (writer *svgWriter) writeText(class string, x, y float64, anchor, text string) {
	writer.writeElement("text", `class="`+class+`" x="`+formatSVGNumber(x)+`" y="`+formatSVGNumber(y)+
		`" text-anchor="`+anchor+`" dominant-baseline="middle"`, text, "")
}

// writeLine adds one line element.
func (writer *svgWriter) writeLine(class string, x1, y1, x2, y2 float64) {
	writer.writeElement("line", `class="`+class+`" x1="`+formatSVGNumber(x1)+`" y1="`+formatSVGNumber(y1)+
		`" x2="`+formatSVGNumber(x2)+`" y2="`+formatSVGNumber(y2)+`"`, "", "")
}

// writeRect adds one rectangle element with a tooltip.
func (writer *svgWriter) writeRect(class string, x, y, width, height float64, tip string) {
	writer.writeElement("rect", `class="`+class+`" x="`+formatSVGNumber(x)+`" y="`+formatSVGNumber(y)+
		`" width="`+formatSVGNumber(max(width, 0))+`" height="`+formatSVGNumber(max(height, 0))+`"`, "", tip)
}

// closeSVG returns the chart as one svg element of that height.
func (writer *svgWriter) closeSVG(height float64) string {
	size := strconv.Itoa(chartSVGWidth) + " " + formatSVGNumber(height)
	return `<svg class="chart-svg" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ` + size +
		`" width="` + strconv.Itoa(chartSVGWidth) + `" height="` + formatSVGNumber(height) +
		`" font-size="12" role="img">` + strings.Join(writer.parts, "") + `</svg>`
}

// formatSVGNumber returns a coordinate with at most one decimal.
func formatSVGNumber(value float64) string {
	return strconv.FormatFloat(math.Round(value*10)/10, 'f', -1, 64)
}

// measureSVGText returns the width of a text in the units of the view box.
func measureSVGText(text string) float64 {
	return float64(len([]rune(text))) * chartSVGCharWidth
}

// chartScale maps the values of an axis onto a run of the view box.
type chartScale struct {
	lowest, highest float64
	from, to        float64
}

// placeValue returns the place of a value on the axis.
func (scale chartScale) placeValue(value float64) float64 {
	if scale.highest == scale.lowest {
		return scale.from
	}
	return scale.from + (value-scale.lowest)/(scale.highest-scale.lowest)*(scale.to-scale.from)
}

// chartTicks is the values an axis marks, and the step between two of them.
type chartTicks struct {
	values []float64
	step   float64
}

// buildChartTicks returns round values that cover the range, about count of them.
func buildChartTicks(lowest, highest float64, count int) chartTicks {
	if math.IsNaN(lowest) || math.IsInf(lowest, 0) || math.IsNaN(highest) || math.IsInf(highest, 0) {
		lowest, highest = 0, 1
	}
	if count <= 0 {
		count = 1
	}
	if highest == lowest {
		spread := math.Abs(highest)
		if spread == 0 {
			spread = 1
		}
		lowest, highest = lowest-spread/2, highest+spread/2
	}
	diff := highest - lowest
	if math.IsNaN(diff) || math.IsInf(diff, 0) || diff <= 0 {
		return chartTicks{values: []float64{0, 1}, step: 1}
	}
	step := resolveTickStep(diff / float64(count))
	if step <= 0 || math.IsNaN(step) || math.IsInf(step, 0) {
		return chartTicks{values: []float64{lowest, highest}, step: diff}
	}
	first := math.Floor(lowest/step) * step
	last := math.Ceil(highest/step) * step
	held := chartTicks{step: step}
	for at := 0; at < 100 && first+float64(at)*step <= last+step/2; at++ {
		held.values = append(held.values, first+float64(at)*step)
	}
	if len(held.values) == 0 {
		held.values = []float64{lowest, highest}
	}
	return held
}

// resolveTickStep returns the round step at or above the raw step: 1, 2 or 5 times a power of ten.
func resolveTickStep(raw float64) float64 {
	power := math.Pow(10, math.Floor(math.Log10(raw)))
	for _, factor := range []float64{1, 2, 5, 10} {
		if raw <= factor*power {
			return factor * power
		}
	}
	return 10 * power
}

// formatChartTick returns a tick value with the decimals its step needs.
func formatChartTick(value, step float64) string {
	decimals := max(0, int(-math.Floor(math.Log10(step))))
	written := strconv.FormatFloat(value, 'f', decimals, 64)
	if strings.Trim(written, "-0.") == "" {
		written = strconv.FormatFloat(0, 'f', decimals, 64)
	}
	return format.GroupDigits(written)
}

// measureTickWidth returns the width of the widest tick label.
func measureTickWidth(ticks chartTicks) float64 {
	widest := 0.0
	for _, value := range ticks.values {
		widest = max(widest, measureSVGText(formatChartTick(value, ticks.step)))
	}
	return widest
}

// buildBarTicks returns the ticks of a bar chart, which always cover zero.
func buildBarTicks(rows []ChartRow) chartTicks {
	bounds := ReadChartBounds(rows)
	return buildChartTicks(min(bounds.Lowest, 0), max(bounds.Highest, 0), chartSVGTickCount)
}

// describeChartTip returns the tooltip of one row.
func describeChartTip(label, written string) string {
	return label + ": " + written
}

// classifyBar returns the class of the bar of a value.
func classifyBar(value float64) string {
	if value < 0 {
		return "chart-bar negative"
	}
	return "chart-bar"
}

// BuildBarSVG returns a bar chart as SVG: columns where every label and value fits the
// width of its column, and rows of bars otherwise.
func BuildBarSVG(rows []ChartRow) string {
	ticks := buildBarTicks(rows)
	left := measureTickWidth(ticks) + 14
	band := (chartSVGWidth - left - 12) / float64(max(len(rows), 1))
	widest := 0.0
	for _, row := range rows {
		widest = max(widest, measureSVGText(row.Label), measureSVGText(row.Written))
	}
	if len(rows) <= 12 && widest <= band-8 {
		return buildColumnSVG(rows, ticks, left, band)
	}
	return buildRowBarSVG(rows, ticks)
}

// buildColumnSVG returns a bar chart with one upright column per row.
func buildColumnSVG(rows []ChartRow, ticks chartTicks, left, band float64) string {
	const top, bottom = 22.0, chartSVGPlotTall - 30.0
	writer := &svgWriter{}
	scale := chartScale{
		lowest: ticks.values[0], highest: ticks.values[len(ticks.values)-1], from: bottom, to: top,
	}
	for _, value := range ticks.values {
		y := scale.placeValue(value)
		writer.writeLine("chart-grid", left, y, chartSVGWidth-12, y)
		writer.writeText("chart-tick", left-8, y, "end", formatChartTick(value, ticks.step))
	}
	zero := scale.placeValue(0)
	width := min(band*0.6, 56)
	for at, row := range rows {
		x := left + float64(at)*band + (band-width)/2
		y := scale.placeValue(row.Value)
		writer.writeRect(classifyBar(row.Value), x, min(y, zero), width, math.Abs(zero-y),
			describeChartTip(row.Label, row.Written))
		valueAt := y - 9
		if row.Value < 0 {
			valueAt = y + 9
		}
		writer.writeText("chart-value", x+width/2, valueAt, "middle", row.Written)
		writer.writeText("chart-label", x+width/2, bottom+16, "middle", row.Label)
	}
	writer.writeLine("chart-axis", left, zero, chartSVGWidth-12, zero)
	return writer.closeSVG(chartSVGPlotTall)
}

// buildRowBarSVG returns a bar chart with one bar per row, the labels at the left and the
// values at the right.
func buildRowBarSVG(rows []ChartRow, ticks chartTicks) string {
	labelWidth, valueWidth := 0.0, 0.0
	for _, row := range rows {
		labelWidth = max(labelWidth, measureSVGText(TruncateText(row.Label, chartSVGMaxLabel)))
		valueWidth = max(valueWidth, measureSVGText(row.Written))
	}
	left, right := labelWidth+16, chartSVGWidth-valueWidth-16
	const top = 6.0
	bottom := top + float64(len(rows)*chartSVGRowHeight)
	writer := &svgWriter{}
	scale := chartScale{
		lowest: ticks.values[0], highest: ticks.values[len(ticks.values)-1], from: left, to: right,
	}
	for _, value := range ticks.values {
		x := scale.placeValue(value)
		writer.writeLine("chart-grid", x, top, x, bottom)
		writer.writeText("chart-tick", x, bottom+12, "middle", formatChartTick(value, ticks.step))
	}
	zero := scale.placeValue(0)
	for at, row := range rows {
		middle := top + float64(at)*chartSVGRowHeight + chartSVGRowHeight/2
		x := scale.placeValue(row.Value)
		writer.writeRect(classifyBar(row.Value), min(x, zero), middle-7, math.Abs(x-zero), 14,
			describeChartTip(row.Label, row.Written))
		writer.writeText("chart-label", left-10, middle, "end", TruncateText(row.Label, chartSVGMaxLabel))
		writer.writeText("chart-value", right+10, middle, "start", row.Written)
	}
	writer.writeLine("chart-axis", zero, top, zero, bottom)
	return writer.closeSVG(bottom + 24)
}

// BuildLineSVG returns a line chart as SVG: one point per row, joined in row order.
func BuildLineSVG(rows []ChartRow) string {
	bounds := ReadChartBounds(rows)
	ticks := buildChartTicks(bounds.Lowest, bounds.Highest, chartSVGTickCount)
	left := measureTickWidth(ticks) + 14
	const top, bottom, right = 14.0, chartSVGPlotTall - 30.0, chartSVGWidth - 20.0
	writer := &svgWriter{}
	scale := chartScale{
		lowest: ticks.values[0], highest: ticks.values[len(ticks.values)-1], from: bottom, to: top,
	}
	for _, value := range ticks.values {
		y := scale.placeValue(value)
		writer.writeLine("chart-grid", left, y, right, y)
		writer.writeText("chart-tick", left-8, y, "end", formatChartTick(value, ticks.step))
	}
	writer.writeLine("chart-axis", left, bottom, right, bottom)

	placeRow := func(at int) float64 {
		if len(rows) == 1 {
			return (left + right) / 2
		}
		return left + float64(at)*(right-left)/float64(len(rows)-1)
	}
	points := make([]string, 0, len(rows))
	for at, row := range rows {
		points = append(points, formatSVGNumber(placeRow(at))+","+formatSVGNumber(scale.placeValue(row.Value)))
	}
	writer.writeElement("polyline", `class="chart-line" points="`+strings.Join(points, " ")+`"`, "", "")
	if len(rows) <= chartSVGMaxPoints {
		for at, row := range rows {
			writer.writeElement("circle", `class="chart-point" cx="`+formatSVGNumber(placeRow(at))+
				`" cy="`+formatSVGNumber(scale.placeValue(row.Value))+`" r="3.5"`, "",
				describeChartTip(row.Label, row.Written))
		}
	}

	widest := 0.0
	for _, row := range rows {
		widest = max(widest, measureSVGText(TruncateText(row.Label, 14)))
	}
	fits := max(int((right-left)/(widest*1.5+16)), 2)
	step := max((len(rows)+fits-1)/fits, 1)
	for at := 0; at < len(rows); at += step {
		anchor := "middle"
		switch {
		case len(rows) > 1 && at == 0:
			anchor = "start"
		case len(rows) > 1 && at == len(rows)-1:
			anchor = "end"
		}
		writer.writeText("chart-label", placeRow(at), bottom+16, anchor, TruncateText(rows[at].Label, 14))
	}
	return writer.closeSVG(chartSVGPlotTall)
}

// classifySlice returns the class of the colour of one slice.
func classifySlice(slice ChartSlice, at int) string {
	if slice.Rest {
		return "series-rest"
	}
	return "series-" + strconv.Itoa(at%len(ChartSeries))
}

// BuildPieSVG returns a pie chart as SVG: the slices, and a key with the value and the share
// of each one.
func BuildPieSVG(pieces []ChartSlice) string {
	height := max(float64(2*chartPieRadius+24), float64(len(pieces)*chartSVGRowHeight+16))
	centerX, centerY := float64(chartPieRadius+12), height/2
	writer := &svgWriter{}
	angle := -math.Pi / 2
	for at, slice := range pieces {
		class := "chart-slice " + classifySlice(slice, at)
		tip := describeChartTip(slice.Label, slice.Written+" · "+format.FormatChartShare(slice.Share))
		if slice.Share >= 0.9999 {
			writer.writeElement("circle", `class="`+class+`" cx="`+formatSVGNumber(centerX)+`" cy="`+
				formatSVGNumber(centerY)+`" r="`+strconv.Itoa(chartPieRadius)+`"`, "", tip)
			continue
		}
		end := angle + slice.Share*2*math.Pi
		large := "0"
		if slice.Share > 0.5 {
			large = "1"
		}
		path := "M" + formatSVGNumber(centerX) + "," + formatSVGNumber(centerY) +
			" L" + formatSVGNumber(centerX+chartPieRadius*math.Cos(angle)) + "," +
			formatSVGNumber(centerY+chartPieRadius*math.Sin(angle)) +
			" A" + strconv.Itoa(chartPieRadius) + "," + strconv.Itoa(chartPieRadius) + " 0 " + large + " 1 " +
			formatSVGNumber(centerX+chartPieRadius*math.Cos(end)) + "," +
			formatSVGNumber(centerY+chartPieRadius*math.Sin(end)) + " Z"
		writer.writeElement("path", `class="`+class+`" d="`+path+`"`, "", tip)
		angle = end
	}

	keyLeft := float64(2*chartPieRadius + 48)
	top := centerY - float64(len(pieces)*chartSVGRowHeight)/2
	for at, slice := range pieces {
		middle := top + float64(at)*chartSVGRowHeight + chartSVGRowHeight/2
		writer.writeRect("chart-key "+classifySlice(slice, at), keyLeft, middle-6, 12, 12, "")
		writer.writeText("chart-label", keyLeft+22, middle, "start", TruncateText(slice.Label, 24))
		writer.writeText("chart-tick", chartSVGWidth-76, middle, "end", slice.Written)
		writer.writeText("chart-value", chartSVGWidth-8, middle, "end", format.FormatChartShare(slice.Share))
	}
	return writer.closeSVG(height)
}
