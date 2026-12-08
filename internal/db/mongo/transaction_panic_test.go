package mongo

import (
	"context"
	"testing"
)

func TestChangeRunRollbackHandlesNilSessionWithoutPanic(t *testing.T) {
	run := &changeRun{}
	if err := run.rollback(context.Background()); err != nil {
		t.Fatalf("rollback with nil session returned %v, want nil", err)
	}
}
