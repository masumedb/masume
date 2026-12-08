package results_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/results"
	"github.com/masumedb/masume/internal/app/run"
	"github.com/masumedb/masume/internal/format"
)

func TestReadFieldsListsTheColumnsOfTheResult(t *testing.T) {
	workspace, id, _, tab := openResult(t)

	fields := results.NewService(workspace).ReadFields(id, tab.ID)

	if len(fields) != 4 || fields[1].Name != "name" || fields[0].Type == "" {
		t.Errorf("the fields are %+v", fields)
	}
}

func TestTheDocumentTreeOpensAndCopiesAJSONValue(t *testing.T) {
	workspace, id, _, tab := openResult(t)
	service := results.NewService(workspace)
	if tree := service.ReadDocumentTree(id, tab.ID, nil); tree.Offers {
		t.Errorf("a result of no document offers the tree: %+v", tree)
	}
	tab.Editor.SetTextWithCaret(`select '{"a": {"b": 1}}' as doc`, 0)
	if read := run.NewService(workspace).Run(id, tab.ID); !read.Done {
		t.Fatalf("the read returned %+v", read)
	}

	tree := service.ReadDocumentTree(id, tab.ID, nil)
	if !tree.Offers || tree.Count == 0 {
		t.Fatalf("the tree is %+v", tree)
	}
	opened, wider := []string{}, tree
	for range 3 {
		opened = opened[:0]
		for _, node := range wider.Nodes {
			if node.Opens {
				opened = append(opened, node.Path)
			}
		}
		wider = service.ReadDocumentTree(id, tab.ID, opened)
	}
	if wider.Count <= tree.Count {
		t.Errorf("opening the nodes left %d rows of %d", wider.Count, tree.Count)
	}
	last := wider.Count - 1
	if copied := service.CopyDocumentNode(id, tab.ID, opened, last, true); copied.Notice != format.FieldNameCopied || !strings.Contains(copied.Text, "b") {
		t.Errorf("the copy of the path is %+v", copied)
	}
	if copied := service.CopyDocumentNode(id, tab.ID, opened, last, false); copied.Notice != format.ValueCopied || copied.Text != "1" {
		t.Errorf("the copy of the value is %+v", copied)
	}
	if none := service.CopyDocumentNode(id, tab.ID, opened, wider.Count+5, false); none.Problem != format.NoTreeRow {
		t.Errorf("a copy past the rows is %+v", none)
	}
}

func TestTheResultComparesWithThePinnedResult(t *testing.T) {
	workspace, id, _, tab := openResult(t)
	service := results.NewService(workspace)
	if asked := service.CompareResult(id, tab.ID); asked.Done || asked.Notice != format.PinResultFirst {
		t.Errorf("a compare with nothing pinned is %+v", asked)
	}
	if pinned := service.PinResult(id, tab.ID); !pinned.Done || !strings.HasPrefix(pinned.Notice, "result pinned: 3 rows") {
		t.Fatalf("the pin is %+v", pinned)
	}

	tab.Editor.SetTextWithCaret("select * from items where id <> 2", 0)
	if read := run.NewService(workspace).Run(id, tab.ID); !read.Done {
		t.Fatalf("the read returned %+v", read)
	}
	if shown := service.CompareResult(id, tab.ID); !shown.Done || tab.View != app.ViewCompare || !tab.ComparesPinned {
		t.Fatalf("the compare is %+v on the view %q", shown, tab.View)
	}
	diff := service.ReadCompare(id, tab.ID)
	if diff.Reason != "" || len(diff.Rows) != 1 || diff.Rows[0].Change != app.RowRemoved {
		t.Fatalf("the compare is %+v", diff)
	}
	if len(diff.Summary) != 2 || !strings.HasPrefix(diff.Summary[1].Text, "+0 added · -1 removed") {
		t.Errorf("the summary is %+v", diff.Summary)
	}
	password := slices.Index(diff.Columns, "password")
	if password < 0 || diff.Rows[0].Before[password] != format.MaskedDisplay {
		t.Errorf("the compare shows the masked column as %+v", diff.Rows[0].Before)
	}
	service.ToggleMasking(id, tab.ID)
	if shown := service.ReadCompare(id, tab.ID); shown.Rows[0].Before[password] != "x2" {
		t.Errorf("the unmasked compare shows %+v", shown.Rows[0].Before)
	}
}
