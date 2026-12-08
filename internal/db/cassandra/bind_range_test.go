package cassandra

import (
	"testing"

	"github.com/gocql/gocql"
)

func TestCastIntegerRejectsOverflow(t *testing.T) {
	if _, err := castInteger("300", gocql.NewNativeType(4, gocql.TypeTinyInt, "")); err == nil {
		t.Error("castInteger accepted 300 for tinyint")
	}
	if _, err := castInteger("40000", gocql.NewNativeType(4, gocql.TypeSmallInt, "")); err == nil {
		t.Error("castInteger accepted 40000 for smallint")
	}
	if v, err := castInteger("127", gocql.NewNativeType(4, gocql.TypeTinyInt, "")); err != nil || v != int8(127) {
		t.Errorf("castInteger(127, tinyint) = %v, %v", v, err)
	}
}
