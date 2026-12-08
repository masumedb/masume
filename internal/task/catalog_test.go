package task

import (
	"context"
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/db"
)

func TestTabOpensRunThePasswordSourceOnlyAfterAFailure(t *testing.T) {
	resolved := 0
	accepted := "old"
	used := []string{}
	opener := &tabSessionOpener{
		password: "old",
		resolve: func(string) (string, error) {
			resolved++
			return "new", nil
		},
		open: func(_ context.Context, password string) (db.Session, error) {
			used = append(used, password)
			if password != accepted {
				return nil, db.NewDatabaseError("password authentication failed")
			}
			return nil, nil
		},
	}
	ctx := context.Background()

	for range 3 {
		if _, err := opener.openTab(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if resolved != 0 {
		t.Errorf("3 tab opens ran the password source %d times, wanted 0", resolved)
	}

	accepted = "new"
	if _, err := opener.openTab(ctx); err != nil {
		t.Fatalf("the open after the password changed answered %v", err)
	}
	if _, err := opener.openTab(ctx); err != nil {
		t.Fatal(err)
	}
	if resolved != 1 {
		t.Errorf("the password source ran %d times, wanted 1", resolved)
	}
	wanted := []string{"old", "old", "old", "old", "new", "new"}
	if strings.Join(used, " ") != strings.Join(wanted, " ") {
		t.Errorf("the opens used %q, wanted %q", used, wanted)
	}
}
