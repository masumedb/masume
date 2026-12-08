package app_test

import (
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/notebook"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query"
	"github.com/masumedb/masume/internal/query/result"
)

func TestReadNotebookFormatReadsTheEndingOfThePath(t *testing.T) {
	for path, want := range map[string]app.NotebookFormat{
		"review.html": app.NotebookHTML, "~/out/Review.JSON": app.NotebookJSON, "rows.csv": app.NotebookCSV,
	} {
		if format, found := app.ReadNotebookFormat(path); !found || format != want {
			t.Errorf("%q reads as %q, %v", path, format, found)
		}
	}
	if _, found := app.ReadNotebookFormat("review.md"); found {
		t.Errorf("a Markdown path reads as an export format")
	}
}

func TestBuildReportHTMLEscapesTextAndWritesTheThemeColours(t *testing.T) {
	page := app.BuildReportHTML("a <b> review", []result.ReportBlock{
		{Heading: "counts", SQL: "select '<x>'", Columns: []query.ResultColumn{{Name: "n"}}, Rows: [][]any{{"<y>"}, {nil}}},
		{Prose: "# notes & more"},
	}, map[string]string{"accent": "#112233", "background": "#000000"})
	for _, wanted := range []string{
		"<title>a &lt;b&gt; review</title>", "--accent: #112233;", "--background: #000000;",
		"select &#39;&lt;x&gt;&#39;", "<td>&lt;y&gt;</td>", `<td class="null">` + format.NullDisplay + "</td>",
		"# notes &amp; more", ".series-0 { fill: var(--accent); }",
	} {
		if !strings.Contains(page, wanted) {
			t.Errorf("the page holds no %q:\n%s", wanted, page)
		}
	}
}

func TestDrawChartCapsBarsAndRefusesANegativePie(t *testing.T) {
	points := []present.ChartRow{{Label: "a", Value: 2, Written: "2"}, {Label: "b", Value: -1, Written: "-1"}, {Label: "c", Value: 1, Written: "1"}}
	bars := app.DrawChart(notebook.ChartBar, points, 2)
	if bars.More != "1 more rows" || strings.Count(bars.SVG, `class="chart-bar`) != 2 {
		t.Errorf("the bars are %+v", bars)
	}
	if pie := app.DrawChart(notebook.ChartPie, points, 0); pie.Problem != "a pie chart cannot draw a value below zero" || pie.SVG != "" {
		t.Errorf("the pie is %+v", pie)
	}
}
