package mongo

import (
	"slices"
	"testing"

	"github.com/masumedb/masume/internal/db"
)

func TestTheSessionListsTheDatabasesOfTheServer(t *testing.T) {
	var session any = &mongoSession{}
	if _, lists := session.(db.DatabaseLister); !lists {
		t.Error("the session does not list the databases of the server")
	}
}

func TestTheServerListGetsTheProfileDatabase(t *testing.T) {
	listed := addProfileDatabase([]string{"admin", "shop"}, "orders")
	if !slices.Equal(listed, []string{"admin", "shop", "orders"}) {
		t.Errorf("the list is %v, wanted the profile database added", listed)
	}
	listed = addProfileDatabase([]string{"admin", "shop"}, "shop")
	if !slices.Equal(listed, []string{"admin", "shop"}) {
		t.Errorf("the list is %v, wanted no second shop", listed)
	}
}

func TestTheServerListStaysWithoutAProfileDatabase(t *testing.T) {
	listed := addProfileDatabase([]string{"admin", "shop"}, " ")
	if !slices.Equal(listed, []string{"admin", "shop"}) {
		t.Errorf("the list is %v, wanted the server list only", listed)
	}
}
