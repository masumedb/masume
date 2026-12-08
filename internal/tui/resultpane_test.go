package tui

import (
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/app"
)

func TestTheResultTitleMarksAResultThatTakesEdits(t *testing.T) {
	model, connection, tab := buildBatchModel(t)
	tab.Target.Editable = true

	if title := model.describeResultTitle(connection, tab, app.ViewData); !strings.Contains(title, "editable") {
		t.Errorf("the title of an editable result is %q", title)
	}
	tab.Target.Editable = false
	if title := model.describeResultTitle(connection, tab, app.ViewData); strings.Contains(title, "editable") {
		t.Errorf("the title of a result without edits is %q", title)
	}
}

func TestTheFieldsTableNamesTheKeyAndTheSourceOfEachField(t *testing.T) {
	table := buildResultFieldRows([]app.ResultField{
		{Name: "id", Type: "integer", Source: "orders", Nullable: "not null", PrimaryKey: true},
		{Name: "customer_id", Type: "integer", Source: "orders", Nullable: "not null", ForeignKey: "customers.id"},
	})

	if strings.Join(table.Headers, ",") != "#,column,type,nullable,key,source" {
		t.Fatalf("the headers are %v", table.Headers)
	}
	if table.Rows[0][4] != "PK" || table.Rows[1][4] != "→ customers.id" || table.Rows[1][5] != "orders" {
		t.Errorf("the rows are %v", table.Rows)
	}
}
