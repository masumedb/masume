package db

import (
	"context"
	"testing"
	"time"
)

// listingSession is a stub session that lists the databases of its server.
type listingSession struct {
	*stubSession
}

func (session *listingSession) ListDatabases(context.Context) ([]string, error) {
	return []string{"sales", "shop"}, nil
}

func TestFindDatabaseListerReachesTheSessionThroughEveryWrapper(t *testing.T) {
	inner := &listingSession{stubSession: &stubSession{profile: buildProfile(time.Minute)}}
	wrapped := MakeReadOnly(MakeTimeLimited(MakeReconnectable(inner, &stubAdapter{}, "")))

	lister, lists := FindDatabaseLister(wrapped)
	if !lists {
		t.Fatal("no database lister was found through the wrappers")
	}
	names, err := lister.ListDatabases(context.Background())
	if err != nil || len(names) != 2 {
		t.Errorf("the lister returned %v, %v", names, err)
	}
}

func TestFindDatabaseListerFindsNoneOnASessionThatListsNothing(t *testing.T) {
	inner := &stubSession{profile: buildProfile(time.Minute)}
	if _, lists := FindDatabaseLister(MakeReconnectable(inner, &stubAdapter{}, "")); lists {
		t.Error("a session that lists nothing returned a lister")
	}
}

func TestReadNameColumnSkipsEmptyNames(t *testing.T) {
	names := ReadNameColumn([]map[string]any{{"name": "shop"}, {"name": ""}, {"name": []byte("sales")}})
	if len(names) != 2 || names[0] != "shop" || names[1] != "sales" {
		t.Errorf("the names are %q", names)
	}
}
