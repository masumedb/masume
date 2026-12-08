package editor_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/editor"
	"github.com/masumedb/masume/internal/app/explorer"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db/engines"
)

// openWorkspace returns a workspace with one SQLite connection of two related tables, the
// connection ID and the ID of its first tab.
func openWorkspace(t *testing.T) (*app.Workspace, int, int) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shop.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	profile := cfg.Profile{
		Name: "shop", Engine: core.EngineSqlite, Database: path,
		AccessMode: cfg.AccessWrite, PageSize: 100, Autocommit: true, WritePlan: cfg.PlanOff,
	}
	session, err := engines.CreateAdapters().Open(context.Background(), profile, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	for _, written := range []string{
		"create table customers (id integer primary key, name text)",
		"create table orders (id integer primary key, customer_id integer references customers (id))",
	} {
		if _, err := session.RunQuery(context.Background(), written, 0, nil); err != nil {
			t.Fatal(err)
		}
	}
	workspace := app.NewWorkspace()
	connection := app.NewConnection(session, nil, false)
	return workspace, workspace.AddConnection(connection), connection.Tabs[0].ID
}

func TestTheEditorFindsStepsAndReplaces(t *testing.T) {
	workspace, id, tab := openWorkspace(t)
	service := editor.NewService(workspace)
	text := "select id, name from customers where name = 'id'"

	opened := service.Find(id, tab, text, 0, 0, "find-in-statement", "")
	if opened.Ask != "find" || opened.Title != "find" {
		t.Fatalf("the find returned %+v", opened)
	}
	found := service.Find(id, tab, text, 0, 0, "answer-find", "id")
	if found.Message != "1 of 2 matches" || found.Anchor != 7 || found.Caret != 9 || !found.Moved {
		t.Fatalf("the first match is %+v", found)
	}
	if next := service.Find(id, tab, text, found.Anchor, found.Caret, "next-match", ""); next.Message != "2 of 2 matches" || next.Anchor != 45 {
		t.Fatalf("the next match is %+v", next)
	}
	if asked := service.Find(id, tab, text, 7, 9, "replace-match", ""); asked.Ask != "replace" || asked.Title != "replace id with" {
		t.Fatalf("the replace returned %+v", asked)
	}
	replaced := service.Find(id, tab, text, 0, 0, "answer-replace", "customer_id")
	if !replaced.Changed || replaced.Message != "2 matches replaced" ||
		replaced.Text != "select customer_id, name from customers where name = 'customer_id'" {
		t.Fatalf("the replace of every match returned %+v", replaced)
	}
	if toggled := service.Find(id, tab, replaced.Text, 0, 0, "toggle-whole-word", ""); !toggled.WholeWord {
		t.Errorf("the whole word toggle returned %+v", toggled)
	}
	if missing := service.Find(id, tab, text, 0, 0, "answer-find", "nothing"); !missing.Faulty {
		t.Errorf("a search with no match returned %+v", missing)
	}
}

func TestTheEditorCheckFindsAnUnknownTableAndStepsToIt(t *testing.T) {
	workspace, id, tab := openWorkspace(t)
	if read := explorer.NewService(workspace).ReadCatalog(id, false); read.Problem != "" {
		t.Fatal(read.Problem)
	}
	service := editor.NewService(workspace)
	text := "select 1;\nselect * from custmers"

	checked := service.CheckEditor(id, tab, text, 0)
	if len(checked.Faults) != 1 || checked.Count != "1 error" || checked.Faults[0].Suggestion != "customers" {
		t.Fatalf("the check returned %+v", checked)
	}
	if !strings.HasPrefix(checked.Shown, "2:15") {
		t.Errorf("the fault line is %q", checked.Shown)
	}
	stepped := service.StepProblem(id, tab, text, 0)
	if stepped.Caret != checked.Faults[0].From || stepped.Message != "1 of 1 error" || stepped.Clean {
		t.Errorf("the step returned %+v", stepped)
	}
	if clean := service.CheckEditor(id, tab, "select * from customers", 0); len(clean.Faults) != 0 {
		t.Errorf("a clean statement has the faults %+v", clean.Faults)
	}
}

func TestTheEditorCompletesTablesAndWritesTheChoice(t *testing.T) {
	workspace, id, tab := openWorkspace(t)
	if read := explorer.NewService(workspace).ReadCatalog(id, false); read.Problem != "" {
		t.Fatal(read.Problem)
	}
	service := editor.NewService(workspace)
	text := "select * from cust"

	completed := service.Complete(id, tab, text, len(text))
	if completed.From != len("select * from ") || len(completed.Options) == 0 || completed.Options[0].Text != "customers" {
		t.Fatalf("the completion returned %+v", completed)
	}
	written := service.ApplyCompletion(id, text, len(text), completed.Options[0])
	if !strings.HasPrefix(written.Text, "select * from customers") || written.Caret <= len(text) {
		t.Errorf("the completion wrote %+v", written)
	}
}

func TestTheEditorColoursCommentsAndEditsLines(t *testing.T) {
	workspace, id, _ := openWorkspace(t)
	service := editor.NewService(workspace)

	tokens := service.Tokenize(id, "select 1 -- one")
	if len(tokens) == 0 || tokens[0].Kind != "keyword" || tokens[len(tokens)-1].Kind != "comment" {
		t.Fatalf("the tokens are %+v", tokens)
	}
	commented := service.EditLines(id, "select 1", 0, 0, "comment-lines")
	if !commented.Changed || !strings.HasPrefix(commented.Text, "--") {
		t.Errorf("the comment returned %+v", commented)
	}
	if formatted := service.FormatStatement(id, "select 1 from customers where id = 1"); !strings.Contains(formatted, "\n") {
		t.Errorf("the formatted statement is %q", formatted)
	}
	if pretty := service.PrettifyJSON(`{"a":1}`); !strings.Contains(pretty, "\n") {
		t.Errorf("the JSON text is %q", pretty)
	}
}
