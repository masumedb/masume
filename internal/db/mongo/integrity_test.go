package mongo

import (
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/masumedb/masume/internal/core"
)

func TestBuildIdentityFilterHandlesCompositeBinaryAndDecimalIDs(t *testing.T) {
	docFilter, err := BuildIdentityFilter(core.DocumentValue{Text: `{"a": 1, "b": "x"}`}, TypeObject)
	if err != nil {
		t.Fatalf("composite _id failed: %v", err)
	}
	if _, ok := docFilter[0].Value.(bson.D); !ok {
		t.Errorf("composite _id value type = %T, want bson.D", docFilter[0].Value)
	}

	decFilter, err := BuildIdentityFilter("12.34", TypeDecimal)
	if err != nil {
		t.Fatalf("decimal _id failed: %v", err)
	}
	if _, ok := decFilter[0].Value.(bson.Decimal128); !ok {
		t.Errorf("decimal _id value type = %T, want bson.Decimal128", decFilter[0].Value)
	}

	binFilter, err := BuildIdentityFilter([]byte{1, 2, 3}, TypeBinary)
	if err != nil {
		t.Fatalf("binary _id failed: %v", err)
	}
	if _, ok := binFilter[0].Value.(bson.Binary); !ok {
		t.Errorf("binary _id value type = %T, want bson.Binary", binFilter[0].Value)
	}
}

func TestRelaxerPreservesUnicodeAndControlEscapes(t *testing.T) {
	val, err := ReadValue(`"a\u0026b \u003cdiv\u003e\b\f"`)
	if err != nil {
		t.Fatalf("ReadValue failed: %v", err)
	}
	if got, ok := val.(string); !ok || got != "a&b <div>\b\f" {
		t.Errorf("ReadValue = %q, want %q", got, "a&b <div>\b\f")
	}
}

func TestMongoWriteAndInsertValuesRejectInt32Overflow(t *testing.T) {
	if _, err := BuildWriteValue(core.CellValue{Kind: core.CellText, Text: "3000000000"}, TypeInt); err == nil {
		t.Error("BuildWriteValue accepted 3000000000 for TypeInt")
	}
	if _, err := BuildInsertValue(float64(3000000000), TypeInt); err == nil {
		t.Error("BuildInsertValue accepted 3000000000 for TypeInt")
	}
}
