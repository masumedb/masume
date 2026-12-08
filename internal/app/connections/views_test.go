package connections_test

import (
	"testing"

	"github.com/masumedb/masume/internal/app/connections"
	"github.com/masumedb/masume/internal/db"
)

func TestTheOpenConnectionsAreListedWithTheirProfileAndTheOneOnShow(t *testing.T) {
	workspace, id, _, _ := openWorkspace(t)
	service := connections.NewService(workspace)

	listed := service.ListConnections()

	if len(listed) != 1 || listed[0].ID != id || !listed[0].Active {
		t.Fatalf("the connections are %+v", listed)
	}
	shown := listed[0]
	if shown.Profile.Name != "shop" || shown.Profile.Database != "shop" || shown.Profile.Environment != "dev" ||
		shown.Label != "postgres  shop" || !shown.Capabilities["listsDatabases"] {
		t.Errorf("the connection is %+v", shown)
	}
	if missing := service.ReadConnection(id + 1); missing.ID != 0 {
		t.Errorf("a closed connection reads %+v", missing)
	}
}

func TestTheSessionStateFollowsTheTransactionOfTheSession(t *testing.T) {
	workspace, id, connection, session := openWorkspace(t)
	session.transaction = db.TransactionOpen

	state := connections.NewService(workspace).ReadSessionState(id, connection.Tabs[0].ID)

	if state.Transaction != string(db.TransactionOpen) || state.Undo {
		t.Errorf("the session state is %+v", state)
	}
}
