package schemadiff

import (
	"context"
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/query"
)

func TestStripTextRespectsTokenBoundariesAndStrings(t *testing.T) {
	if got := stripText(`DEFAULT 'v1.0'`, "v1"); got != `DEFAULT 'v1.0'` {
		t.Errorf("stripText corrupted string literal: %q", got)
	}
	if got := stripText(`SELECT * FROM my_app.users JOIN app.orders ON true`, "app"); got != `SELECT * FROM my_app.users JOIN orders ON true` {
		t.Errorf("stripText corrupted partial identifier: %q", got)
	}
	if got := stripText(`REFERENCES "app".customers(id)`, "app"); got != `REFERENCES customers(id)` {
		t.Errorf("stripText failed on quoted schema: %q", got)
	}
	if got := stripText(`nextval('masume_v1.orders_id_seq'::regclass)`, "masume_v1"); got != `nextval('orders_id_seq'::regclass)` {
		t.Errorf("stripText failed on regclass literal: %q", got)
	}
	if got := stripText(`nextval('"masume_v1".orders_id_seq'::regclass)`, "masume_v1"); got != `nextval('orders_id_seq'::regclass)` {
		t.Errorf("stripText failed on quoted regclass literal: %q", got)
	}
}

func TestWriteScriptDropsChildTablesBeforeParentTables(t *testing.T) {
	source := Snapshot{
		Schema: "public",
		Tables: []TableSnapshot{
			{Table: db.TableRef{Schema: "public", Name: "customers", Kind: db.RelationTable}},
			{
				Table: db.TableRef{Schema: "public", Name: "orders", Kind: db.RelationTable},
				Constraints: []db.ConstraintDetail{
					{Name: "orders_customer_fk", Kind: db.ConstraintForeignKey, Definition: "FOREIGN KEY (customer_id) REFERENCES customers(id)"},
				},
			},
		},
	}
	target := Snapshot{Schema: "public"}
	script, err := WriteScript(context.Background(), ScriptRequest{
		Source:        source,
		Target:        target,
		Family:        core.FamilyPostgres,
		Dialect:       &query.Dialect{QuoteIdentifier: func(s string) string { return `"` + s + `"` }},
		SessionSchema: "public",
	})
	if err != nil {
		t.Fatalf("WriteScript failed: %v", err)
	}
	joined := strings.Join(script.Statements, "\n")
	ordersPos := strings.Index(joined, "DROP TABLE orders;")
	customersPos := strings.Index(joined, "DROP TABLE customers;")
	if ordersPos < 0 || customersPos < 0 || ordersPos > customersPos {
		t.Errorf("expected DROP TABLE orders before DROP TABLE customers, got:\n%s", joined)
	}
}
