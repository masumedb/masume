package present_test

import (
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query"
)

func TestBuildChartRowsGroupsTheDigitsOfAValue(t *testing.T) {
	rows, problem := present.BuildChartRows(
		[]query.ResultColumn{{Name: "country"}, {Name: "revenue"}},
		[][]any{{"NL", "144602.15"}, {"DE", int64(2997)}}, "country", "revenue", false)
	if problem != "" {
		t.Fatalf("the chart is refused: %s", problem)
	}
	for at, want := range []string{"144,602.15", "2,997"} {
		if rows[at].Written != want {
			t.Errorf("row %d reads %q, wanted %q", at, rows[at].Written, want)
		}
	}
	if written := format.FormatChartValue(-1234567.5); written != "-1,234,567.5" {
		t.Errorf("the low value reads %q", written)
	}
}

func TestBuildChartSlicesSharesTheTotalAndFoldsTheRest(t *testing.T) {
	rows := []present.ChartRow{
		{Label: "a", Value: 50, Written: "50"}, {Label: "b", Value: 30, Written: "30"},
		{Label: "c", Value: 15, Written: "15"}, {Label: "d", Value: 5, Written: "5"},
	}
	pieces, problem := present.BuildChartSlices(rows, 3)
	if problem != "" {
		t.Fatalf("the pie is refused: %s", problem)
	}
	if len(pieces) != 3 || pieces[0].Share != 0.5 || pieces[1].Share != 0.3 {
		t.Fatalf("the slices are %+v", pieces)
	}
	if rest := pieces[2]; !rest.Rest || rest.Label != "2 more rows" || rest.Written != "20" || rest.Share != 0.2 {
		t.Errorf("the rest slice is %+v", rest)
	}
	if written := format.FormatChartShare(pieces[2].Share); written != "20.0%" {
		t.Errorf("the share reads %q", written)
	}
	if all, _ := present.BuildChartSlices(rows, 4); len(all) != 4 || all[3].Rest {
		t.Errorf("four rows under a limit of four are %+v", all)
	}
}

func TestBuildChartSlicesRefusesANegativeOrEmptyTotal(t *testing.T) {
	if _, problem := present.BuildChartSlices([]present.ChartRow{{Value: 3}, {Value: -1}}, 7); problem != "a pie chart cannot draw a value below zero" {
		t.Errorf("a negative value answers %q", problem)
	}
	if _, problem := present.BuildChartSlices([]present.ChartRow{{Value: 0}}, 7); problem != "the values add up to zero" {
		t.Errorf("a zero total answers %q", problem)
	}
}

func TestBuildChartShareBarsDrawsTheShareOfEachSlice(t *testing.T) {
	lines := present.BuildChartShareBars([]present.ChartSlice{{Label: "a", Share: 0.75}, {Label: "b", Share: 0.25}}, 4, 8)
	if len(lines) != 2 || lines[0] != "a   ▇▇▇▇▇▇░░  75.0%" || lines[1] != "b   ▇▇░░░░░░  25.0%" {
		t.Errorf("the share bars are %q", lines)
	}
}

func TestChartSVGHoldsOneMarkPerRowAndEscapesLabels(t *testing.T) {
	rows := []present.ChartRow{
		{Label: "<b>", Value: 10, Written: "10"}, {Label: "B", Value: -4, Written: "-4"},
		{Label: "C", Value: 7, Written: "7"},
	}
	bars := present.BuildBarSVG(rows)
	if strings.Count(bars, `class="chart-bar`) != 3 || strings.Count(bars, "chart-bar negative") != 1 {
		t.Errorf("the bar chart is %s", bars)
	}
	if strings.Contains(bars, "<b>") || !strings.Contains(bars, "&lt;b&gt;") {
		t.Errorf("the label is not escaped: %s", bars)
	}
	line := present.BuildLineSVG(rows)
	if strings.Count(line, `class="chart-point"`) != 3 || !strings.Contains(line, `class="chart-line"`) {
		t.Errorf("the line chart is %s", line)
	}
	pieces, _ := present.BuildChartSlices([]present.ChartRow{{Label: "a", Value: 1, Written: "1"}, {Label: "b", Value: 3, Written: "3"}}, 7)
	pie := present.BuildPieSVG(pieces)
	if strings.Count(pie, `class="chart-slice`) != 2 || !strings.Contains(pie, "75.0%") || !strings.Contains(pie, "series-1") {
		t.Errorf("the pie chart is %s", pie)
	}
}
