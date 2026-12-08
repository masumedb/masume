package hist

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/masumedb/masume/internal/core"
)

// The client holds a nil store if the history file could not be opened. Every call must
// return and not stop the client, because a user who cannot write a history can still open
// every connection.
func TestANilStoreAnswersEveryCall(t *testing.T) {
	var store *Store

	if err := store.Record(HistoryEntry{ProfileName: "shop", SQL: "select 1"}); err != nil {
		t.Errorf("Record answered %v", err)
	}
	if err := store.SaveQuery("shop", "held", "select 1"); err != nil {
		t.Errorf("SaveQuery answered %v", err)
	}
	if err := store.Close(); err != nil {
		t.Errorf("Close answered %v", err)
	}
	if held, err := store.ListRecent("shop", 10); err != nil || len(held) != 0 {
		t.Errorf("ListRecent answered %v and %d entries", err, len(held))
	}
	if held, err := store.ListSaved("shop"); err != nil || len(held) != 0 {
		t.Errorf("ListSaved answered %v and %d entries", err, len(held))
	}
	if _, held, err := store.FindWorkspace("shop"); held || err != nil {
		t.Errorf("FindWorkspace answered %v out of no file", err)
	}
	if _, held := store.FindCatalog("shop"); held {
		t.Error("FindCatalog answered a catalog out of no file")
	}
}

func TestRecordAndListRecentKeepTheNewestFirst(t *testing.T) {
	store := openTestStore(t)
	base := time.Now().Add(-time.Hour)

	for at, sql := range []string{"select 1", "select 2", "select 3"} {
		if err := store.Record(HistoryEntry{
			ProfileName: "shop", SQL: sql,
			RanAt:   base.Add(time.Duration(at) * time.Minute),
			Elapsed: time.Millisecond, RowCount: int64(at), HasRowCount: true,
		}); err != nil {
			t.Fatalf("the record answered %v", err)
		}
	}

	held, err := store.ListRecent("shop", 10)
	if err != nil {
		t.Fatalf("the list answered %v", err)
	}
	if len(held) != 3 {
		t.Fatalf("the file holds %d entries, wanted 3", len(held))
	}
	if held[0].SQL != "select 3" {
		t.Errorf("the first entry is %q, wanted the one that ran last", held[0].SQL)
	}
	if held[0].ID == 0 {
		t.Error("the entry carries no id from the file")
	}
	if !held[0].HasRowCount || held[0].RowCount != 2 {
		t.Errorf("the count of rows reads %d", held[0].RowCount)
	}
}

// The history of one profile is separate from the history of another, or the user would see
// statements that ran on a different server.
func TestListRecentKeepsTheProfilesApart(t *testing.T) {
	store := openTestStore(t)

	for _, profile := range []string{"shop", "warehouse"} {
		if err := store.Record(HistoryEntry{
			ProfileName: profile, SQL: "select from " + profile, RanAt: time.Now(),
		}); err != nil {
			t.Fatalf("the record answered %v", err)
		}
	}

	held, err := store.ListRecent("shop", 10)
	if err != nil {
		t.Fatalf("the list answered %v", err)
	}
	if len(held) != 1 {
		t.Fatalf("the profile holds %d entries, wanted its own", len(held))
	}
	if held[0].SQL != "select from shop" {
		t.Errorf("the entry reads %q", held[0].SQL)
	}
}

func TestListRecentHoldsToItsLimit(t *testing.T) {
	store := openTestStore(t)
	for range 5 {
		if err := store.Record(HistoryEntry{
			ProfileName: "shop", SQL: "select 1", RanAt: time.Now(),
		}); err != nil {
			t.Fatalf("the record answered %v", err)
		}
	}
	held, err := store.ListRecent("shop", 2)
	if err != nil {
		t.Fatalf("the list answered %v", err)
	}
	if len(held) != 2 {
		t.Errorf("a limit of 2 gave %d entries", len(held))
	}
}

// A statement that failed is stored with its error message, so the user can see the
// reason.
func TestRecordKeepsTheMessageOfAStatementThatFailed(t *testing.T) {
	store := openTestStore(t)
	if err := store.Record(HistoryEntry{
		ProfileName: "shop", SQL: "select * from nothing", RanAt: time.Now(),
		ErrorMessage: "relation does not exist",
	}); err != nil {
		t.Fatalf("the record answered %v", err)
	}

	held, err := store.ListRecent("shop", 10)
	if err != nil {
		t.Fatalf("the list answered %v", err)
	}
	if len(held) != 1 || held[0].ErrorMessage != "relation does not exist" {
		t.Errorf("the entry reads %+v", held)
	}
}

// A query saved under a name is replaced by the next save with that name, so the user never
// has two queries with one name and never has to delete one first.
func TestSaveQueryReplacesTheOneOfThatName(t *testing.T) {
	store := openTestStore(t)

	if err := store.SaveQuery("shop", "totals", "select 1"); err != nil {
		t.Fatalf("the save answered %v", err)
	}
	if err := store.SaveQuery("shop", "totals", "select 2"); err != nil {
		t.Fatalf("the second save answered %v", err)
	}

	held, err := store.ListSaved("shop")
	if err != nil {
		t.Fatalf("the list answered %v", err)
	}
	if len(held) != 1 {
		t.Fatalf("the file holds %d queries, wanted the one name once", len(held))
	}
	if held[0].SQL != "select 2" {
		t.Errorf("the query reads %q, wanted the one kept last", held[0].SQL)
	}
}

func TestDeleteSavedRemovesOnlyThatQuery(t *testing.T) {
	store := openTestStore(t)
	for _, name := range []string{"totals", "counts"} {
		if err := store.SaveQuery("shop", name, "select 1"); err != nil {
			t.Fatalf("the save answered %v", err)
		}
	}
	if err := store.DeleteSaved("shop", "totals"); err != nil {
		t.Fatalf("the delete answered %v", err)
	}

	held, err := store.ListSaved("shop")
	if err != nil {
		t.Fatalf("the list answered %v", err)
	}
	if len(held) != 1 || held[0].Name != "counts" {
		t.Errorf("the file holds %+v, wanted counts alone", held)
	}
}

// The tabs are read back unchanged, because the next connection opens them again.
func TestSaveAndFindWorkspaceRoundTrip(t *testing.T) {
	store := openTestStore(t)

	saved := SavedWorkspace{
		ActiveIndex: 1,
		Tabs: []SavedTab{
			{Kind: "query", SQL: "select 1", Identity: "/tmp/report.sql", State: SavedTabState{Caret: 4, FileText: "select 0"}},
			{Kind: "table", Schema: "public", Name: "orders", TableKind: "table"},
		},
	}
	if err := store.SaveWorkspace("shop", saved); err != nil {
		t.Fatalf("the save answered %v", err)
	}

	held, found, err := store.FindWorkspace("shop")
	if err != nil {
		t.Fatalf("the read answered %v", err)
	}
	if !found {
		t.Fatal("the workspace was not read back")
	}
	if len(held.Tabs) != 2 {
		t.Fatalf("the workspace holds %d tabs, wanted 2", len(held.Tabs))
	}
	if held.ActiveIndex != 1 {
		t.Errorf("the active tab reads %d, wanted 1", held.ActiveIndex)
	}
	if held.Tabs[0].SQL != "select 1" || held.Tabs[0].State.Caret != 4 ||
		held.Tabs[0].Identity != "/tmp/report.sql" || held.Tabs[0].State.FileText != "select 0" {
		t.Errorf("the first tab reads %+v", held.Tabs[0])
	}
	if held.Tabs[1].Name != "orders" || held.Tabs[1].Kind != "table" {
		t.Errorf("the second tab reads %+v", held.Tabs[1])
	}
}

// A second save replaces the tabs, so a workspace never collects the tabs of an earlier
// run.
func TestSaveWorkspaceReplacesWhatWasThere(t *testing.T) {
	store := openTestStore(t)

	if err := store.SaveWorkspace("shop", SavedWorkspace{
		Tabs: []SavedTab{{Kind: "query", SQL: "one"}, {Kind: "query", SQL: "two"}},
	}); err != nil {
		t.Fatalf("the save answered %v", err)
	}
	if err := store.SaveWorkspace("shop", SavedWorkspace{
		Tabs: []SavedTab{{Kind: "query", SQL: "only"}},
	}); err != nil {
		t.Fatalf("the second save answered %v", err)
	}

	held, _, _ := store.FindWorkspace("shop")
	if len(held.Tabs) != 1 || held.Tabs[0].SQL != "only" {
		t.Errorf("the workspace holds %+v, wanted the one tab saved last", held.Tabs)
	}
}

// Every save runs in its own goroutine, so an older save can reach the file after a newer
// one. The snapshot number decides which one is stored, or a key press would restore the
// tabs of an earlier snapshot.
func TestSaveWorkspaceDropsASnapshotOlderThanTheOneWritten(t *testing.T) {
	store := openTestStore(t)

	if err := store.SaveWorkspace("shop", SavedWorkspace{
		Change: 2, Tabs: []SavedTab{{Kind: "query", SQL: "newer"}},
	}); err != nil {
		t.Fatalf("the save answered %v", err)
	}
	if err := store.SaveWorkspace("shop", SavedWorkspace{
		Change: 1, Tabs: []SavedTab{{Kind: "query", SQL: "older"}},
	}); err != nil {
		t.Fatalf("the late save answered %v", err)
	}

	held, _, _ := store.FindWorkspace("shop")
	if len(held.Tabs) != 1 || held.Tabs[0].SQL != "newer" {
		t.Errorf("the workspace holds %+v, wanted the newer snapshot", held.Tabs)
	}

	// A newer snapshot is still written.
	if err := store.SaveWorkspace("shop", SavedWorkspace{
		Change: 3, Tabs: []SavedTab{{Kind: "query", SQL: "newest"}},
	}); err != nil {
		t.Fatalf("the third save answered %v", err)
	}
	held, _, _ = store.FindWorkspace("shop")
	if len(held.Tabs) != 1 || held.Tabs[0].SQL != "newest" {
		t.Errorf("the workspace holds %+v, wanted the newest snapshot", held.Tabs)
	}

	// Each profile has its own snapshot number.
	if err := store.SaveWorkspace("other", SavedWorkspace{
		Change: 1, Tabs: []SavedTab{{Kind: "query", SQL: "first"}},
	}); err != nil {
		t.Fatalf("the save of the other profile answered %v", err)
	}
	other, found, _ := store.FindWorkspace("other")
	if !found || len(other.Tabs) != 1 {
		t.Errorf("the other profile holds %+v", other.Tabs)
	}
}

// A file the client cannot read gives an error. Without the error the tabs are returned as
// empty, which looks like a profile that was never opened.
func TestFindWorkspaceReportsAFileItCannotRead(t *testing.T) {
	store := openTestStore(t)
	if err := store.SaveWorkspace("shop", SavedWorkspace{
		Tabs: []SavedTab{{Kind: "query", SQL: "select 1"}},
	}); err != nil {
		t.Fatalf("the save answered %v", err)
	}
	if _, err := store.file.Exec("DROP TABLE workspace_tab"); err != nil {
		t.Fatalf("the table was not dropped: %v", err)
	}

	held, found, err := store.FindWorkspace("shop")
	if err == nil {
		t.Errorf("a file that cannot be read answered %+v and %v", held, found)
	}
}

func TestFindWorkspaceAnswersNothingForAProfileNeverSaved(t *testing.T) {
	store := openTestStore(t)
	if _, found, _ := store.FindWorkspace("never"); found {
		t.Error("a profile never saved answered a workspace")
	}
}

// The catalog is cached, so a reconnect draws the tree immediately. A payload from an older
// version has another format, so the version is checked and an old payload is discarded.
func TestSaveAndFindCatalogRoundTrip(t *testing.T) {
	store := openTestStore(t)

	tables, err := json.Marshal([]string{"orders", "customers"})
	if err != nil {
		t.Fatalf("cannot write the tables: %v", err)
	}
	if err := store.SaveCatalog("shop", CatalogSnapshot{Tables: tables}); err != nil {
		t.Fatalf("the save answered %v", err)
	}

	held, found := store.FindCatalog("shop")
	if !found {
		t.Fatal("the catalog was not read back")
	}
	var names []string
	if err := json.Unmarshal(held.Tables, &names); err != nil {
		t.Fatalf("the tables do not read back: %v", err)
	}
	if len(names) != 2 || names[0] != "orders" {
		t.Errorf("the tables read %v", names)
	}
}

// One call adds and removes the mark, so one key does both.
func TestToggleFavouriteMarksAndUnmarks(t *testing.T) {
	store := openTestStore(t)
	favourite := core.Favourite{Kind: core.FavouriteTable, Schema: "public", Name: "orders"}

	if err := store.ToggleFavourite("shop", favourite); err != nil {
		t.Fatalf("the mark answered %v", err)
	}
	held, err := store.ListFavourites("shop")
	if err != nil {
		t.Fatalf("the list answered %v", err)
	}
	if len(held) != 1 || held[0].Name != "orders" {
		t.Fatalf("the marks read %+v, wanted the one relation", held)
	}

	if err := store.ToggleFavourite("shop", favourite); err != nil {
		t.Fatalf("the second call answered %v", err)
	}
	held, err = store.ListFavourites("shop")
	if err != nil {
		t.Fatalf("the list answered %v", err)
	}
	if len(held) != 0 {
		t.Errorf("the mark stayed on: %+v", held)
	}
}

// A profile that opens another server keeps none of the names of the old one. The statements
// it ran and the queries it saved are text of the user, so they stay.
func TestForgetProfileStateDropsTheNamesOfTheOldServer(t *testing.T) {
	store := openTestStore(t)

	if err := store.SaveWorkspace("shop", SavedWorkspace{
		Tabs: []SavedTab{{Kind: "table", Schema: "public", Name: "orders"}},
	}); err != nil {
		t.Fatalf("the tabs were not saved: %v", err)
	}
	if err := store.SaveCatalog("shop", CatalogSnapshot{
		Version: cacheVersion, Tables: json.RawMessage(`[]`),
	}); err != nil {
		t.Fatalf("the catalog was not saved: %v", err)
	}
	if err := store.ToggleFavourite("shop", core.Favourite{
		Kind: core.FavouriteTable, Schema: "public", Name: "orders",
	}); err != nil {
		t.Fatalf("the favourite was not marked: %v", err)
	}
	if err := store.VisitSchema("shop", "public"); err != nil {
		t.Fatalf("the visit was not recorded: %v", err)
	}
	if err := store.Record(HistoryEntry{ProfileName: "shop", SQL: "select 1"}); err != nil {
		t.Fatalf("the statement was not recorded: %v", err)
	}
	if err := store.SaveQuery("shop", "held", "select 2"); err != nil {
		t.Fatalf("the query was not saved: %v", err)
	}

	if err := store.ForgetProfileState("shop"); err != nil {
		t.Fatalf("the removal answered %v", err)
	}

	if _, found, err := store.FindWorkspace("shop"); found || err != nil {
		t.Errorf("the tabs are still there, and the read answered %v", err)
	}
	if _, found := store.FindCatalog("shop"); found {
		t.Error("the object tree of the old server is still cached")
	}
	if held, err := store.ListFavourites("shop"); err != nil || len(held) != 0 {
		t.Errorf("the favourites read %+v, and the list answered %v", held, err)
	}
	if held, err := store.ListRecentSchemas("shop", 10); err != nil || len(held) != 0 {
		t.Errorf("the visited schemas read %+v, and the list answered %v", held, err)
	}
	if held, err := store.ListRecent("shop", 10); err != nil || len(held) != 1 {
		t.Errorf("the statements read %+v, and the list answered %v", held, err)
	}
	if held, err := store.ListSaved("shop"); err != nil || len(held) != 1 {
		t.Errorf("the saved queries read %+v, and the list answered %v", held, err)
	}
}

// A store the client could not open takes the removal and does nothing.
func TestForgetProfileStateOnANilStoreAnswers(t *testing.T) {
	var store *Store
	if err := store.ForgetProfileState("shop"); err != nil {
		t.Errorf("ForgetProfileState answered %v", err)
	}
}

// The recent schemas are ordered by a counter and not by a timestamp, because two visits in
// the same millisecond have the same timestamp and the order is the purpose of the list.
func TestVisitSchemaKeepsTheOrderOfTwoVisitsInOneMoment(t *testing.T) {
	store := openTestStore(t)

	for _, schema := range []string{"first", "second", "third"} {
		if err := store.VisitSchema("shop", schema); err != nil {
			t.Fatalf("the visit answered %v", err)
		}
	}

	held, err := store.ListRecentSchemas("shop", 10)
	if err != nil {
		t.Fatalf("the list answered %v", err)
	}
	if len(held) != 3 {
		t.Fatalf("the list holds %d schemas, wanted 3", len(held))
	}
	if held[0].Schema != "third" {
		t.Errorf("the first is %q, wanted the one visited last", held[0].Schema)
	}
}

// A second visit to a schema moves it to the front and does not add a second entry.
func TestVisitSchemaAgainMovesItToTheFront(t *testing.T) {
	store := openTestStore(t)
	for _, schema := range []string{"first", "second", "first"} {
		if err := store.VisitSchema("shop", schema); err != nil {
			t.Fatalf("the visit answered %v", err)
		}
	}

	held, err := store.ListRecentSchemas("shop", 10)
	if err != nil {
		t.Fatalf("the list answered %v", err)
	}
	if len(held) != 2 {
		t.Fatalf("the list holds %d schemas, wanted 2", len(held))
	}
	if held[0].Schema != "first" {
		t.Errorf("the first is %q, wanted the one visited again", held[0].Schema)
	}
}

// The file is created together with its directory, because the first run of the client has
// neither.
func TestOpenMakesTheDirectoryOfTheFile(t *testing.T) {
	path := t.TempDir() + "/state/masume/history.sqlite"
	store, err := Open(path)
	if err != nil {
		t.Fatalf("the file did not open: %v", err)
	}
	defer func() { _ = store.Close() }()

	if err := store.Record(HistoryEntry{
		ProfileName: "shop", SQL: "select 1", RanAt: time.Now(),
	}); err != nil {
		t.Errorf("the file cannot be written: %v", err)
	}
}

// The file holds every statement that ran, and with it the values in those statements. On a
// machine with several users, a readable file gives that data to another user.
func TestOpenKeepsTheFilePrivateToItsOwner(t *testing.T) {
	directory := t.TempDir() + "/state/masume"
	path := directory + "/history.sqlite"
	store, err := Open(path)
	if err != nil {
		t.Fatalf("the file did not open: %v", err)
	}
	defer func() { _ = store.Close() }()

	found, err := os.Stat(directory)
	if err != nil {
		t.Fatalf("the directory cannot be read: %v", err)
	}
	if found.Mode().Perm() != 0o700 {
		t.Errorf("the directory reads %o, wanted 700", found.Mode().Perm())
	}

	for _, beside := range []string{path, path + "-wal", path + "-shm"} {
		held, err := os.Stat(beside)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatalf("%s cannot be read: %v", beside, err)
		}
		if held.Mode().Perm() != 0o600 {
			t.Errorf("%s reads %o, wanted 600", beside, held.Mode().Perm())
		}
	}
}

// A file that an earlier run left readable by everyone is restricted at the next open.
func TestOpenNarrowsAFileAnEarlierRunLeftOpen(t *testing.T) {
	path := t.TempDir() + "/history.sqlite"
	first, err := Open(path)
	if err != nil {
		t.Fatalf("the file did not open: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("the file did not close: %v", err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatalf("the mode did not change: %v", err)
	}

	second, err := Open(path)
	if err != nil {
		t.Fatalf("the file did not open again: %v", err)
	}
	defer func() { _ = second.Close() }()

	found, err := os.Stat(path)
	if err != nil {
		t.Fatalf("the file cannot be read: %v", err)
	}
	if found.Mode().Perm() != 0o600 {
		t.Errorf("the file reads %o, wanted 600", found.Mode().Perm())
	}
}

// A file from an earlier version is opened unchanged, so an upgrade never deletes a
// history.
func TestOpenReadsAFileWrittenByAnEarlierRun(t *testing.T) {
	path := t.TempDir() + "/history.sqlite"

	first, err := Open(path)
	if err != nil {
		t.Fatalf("the file did not open: %v", err)
	}
	if err := first.Record(HistoryEntry{
		ProfileName: "shop", SQL: "select 1", RanAt: time.Now(),
	}); err != nil {
		t.Fatalf("the record answered %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("the file did not close: %v", err)
	}

	second, err := Open(path)
	if err != nil {
		t.Fatalf("the file did not open again: %v", err)
	}
	defer func() { _ = second.Close() }()

	held, err := second.ListRecent("shop", 10)
	if err != nil {
		t.Fatalf("the list answered %v", err)
	}
	if len(held) != 1 {
		t.Errorf("the file holds %d entries after opening again, wanted 1", len(held))
	}
}

func TestUseCommandListsTheLastCommandFirst(t *testing.T) {
	store := openTestStore(t)
	for _, id := range []string{"show-help", "format-sql", "show-help"} {
		if err := store.UseCommand(id); err != nil {
			t.Fatalf("the use answered %v", err)
		}
	}
	held, err := store.ListRecentCommands(5)
	if err != nil {
		t.Fatalf("the list answered %v", err)
	}
	if !slices.Equal(held, []string{"show-help", "format-sql"}) {
		t.Errorf("the recent commands read %v", held)
	}
}

func TestTwoStoresOnOneFileWriteAtTheSameTime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.sqlite")
	stores := make([]*Store, 2)
	for index := range stores {
		store, err := Open(path)
		if err != nil {
			t.Fatalf("the history file did not open: %v", err)
		}
		t.Cleanup(func() { _ = store.Close() })
		stores[index] = store
	}

	const recordsPerStore = 200
	failures := make(chan error, 2*recordsPerStore)
	var writers sync.WaitGroup
	for _, store := range stores {
		writers.Go(func() {
			for range recordsPerStore {
				if err := store.Record(HistoryEntry{ProfileName: "shop", SQL: "select 1"}); err != nil {
					failures <- err
				}
			}
		})
	}
	writers.Wait()
	close(failures)
	for err := range failures {
		t.Fatalf("a concurrent record failed: %v", err)
	}

	held, err := stores[0].ListRecent("shop", 1000)
	if err != nil {
		t.Fatalf("the list answered %v", err)
	}
	if len(held) != 2*recordsPerStore {
		t.Errorf("the file has %d entries, wanted %d", len(held), 2*recordsPerStore)
	}
}
