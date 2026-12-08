package mysql

import (
	"testing"

	"github.com/masumedb/masume/internal/db"
)

func TestTheSessionListsTheDatabasesOfTheServer(t *testing.T) {
	var session any = &mysqlSession{}
	if _, lists := session.(db.DatabaseLister); !lists {
		t.Error("the session does not list the databases of the server")
	}
}
