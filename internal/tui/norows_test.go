package tui

import (
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
)

func TestAResultWithNoRowsSaysSoUnderItsHeader(t *testing.T) {
	model := buildOfflineModel(t, 160, 48)
	connection := model.Active()
	tab := connection.Active()
	tab.Results.Start([]string{"select id from users where 1 = 0"}, 200)
	tab.Results.Succeed(0, db.ComposedRead{Text: "select id from users where 1 = 0"},
		db.QueryResult{Columns: []db.ResultColumn{{Name: "id", DataType: "integer"}}})
	model.readTabView(tab).focus = app.PaneResult

	lines := model.renderGrid(connection, tab, model.buildGridShape(connection, tab), 80, 12)
	if !strings.Contains(stripEscapes(lines[0]), "id") {
		t.Errorf("the header reads %q", stripEscapes(lines[0]))
	}
	if drawn := stripEscapes(strings.Join(lines[1:], "\n")); !strings.Contains(drawn, "no rows") {
		t.Errorf("the grid under the header reads\n%s", drawn)
	}
}

func TestTheColumnsViewNamesTheKeysOfEachColumn(t *testing.T) {
	model := buildOfflineModel(t, 160, 48)
	table := model.buildColumnRows([]db.ColumnDetail{
		{Name: "id", DataType: "integer", IsPrimaryKey: true},
		{Name: "customer_id", DataType: "integer", Nullable: true},
	}, []db.ForeignKey{{
		Columns: []string{"customer_id"}, TargetTable: "customers", TargetColumns: []string{"id"},
	}})
	if table.Headers[2] != "nullable" || table.Headers[4] != "key" {
		t.Errorf("the headers read %v", table.Headers)
	}
	if table.Rows[0][4] != "PK" || table.Rows[1][4] != "→ customers.id" {
		t.Errorf("the keys read %q and %q", table.Rows[0][4], table.Rows[1][4])
	}
}

func TestTheEmptyResultOfANotebookListsTheCellKeys(t *testing.T) {
	model, _ := buildNotebookModel(t, "```sql\nselect 1\n```\n")
	screen := stripEscapes(model.render())
	for _, said := range []string{"run a cell to see rows here", "run the cell", "add a cell"} {
		if !strings.Contains(screen, said) {
			t.Errorf("the result pane says nothing of %q:\n%s", said, screen)
		}
	}
}

func TestABannerOfASortAloneDrawsTheSortArrow(t *testing.T) {
	tab := &app.Tab{Sort: []core.SortState{{Column: "status", Direction: core.SortDescending}}}
	if icon := resolveBannerIcon(tab); icon != cfg.IconSortDown {
		t.Errorf("a sort alone draws %q", icon)
	}
	tab.Filter = []core.FilterStep{{Text: "id < 10"}}
	if icon := resolveBannerIcon(tab); icon != cfg.IconBanner {
		t.Errorf("a sort and a filter draw %q", icon)
	}
}
