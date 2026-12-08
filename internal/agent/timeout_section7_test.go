package agent

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
)

type outOfBandCancelSession struct {
	StoppableSession
	cancelled atomic.Bool
}

func (s *outOfBandCancelSession) Capabilities() core.Capabilities {
	return core.Capabilities{CancelsByContext: false}
}
func (s *outOfBandCancelSession) CancelRunningQuery(context.Context) (bool, error) {
	s.cancelled.Store(true)
	return true, nil
}

func TestRunStatementWithinZeroTimeoutDoesNotImmediatelyExpire(t *testing.T) {
	res, err := RunStatementWithin(context.Background(), &outOfBandCancelSession{}, 0, func(context.Context) (db.QueryResult, error) {
		time.Sleep(15 * time.Millisecond)
		return db.QueryResult{Command: "SELECT"}, nil
	})
	if err != nil || res.Command != "SELECT" {
		t.Fatalf("RunStatementWithin(timeout=0) returned %+v, %v", res, err)
	}
}

func TestRunStatementWithinCancelsOutOfBandOnParentContextCancel(t *testing.T) {
	session := &outOfBandCancelSession{}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	_, err := RunStatementWithin(ctx, session, 10*time.Second, func(running context.Context) (db.QueryResult, error) {
		<-running.Done()
		return db.QueryResult{}, running.Err()
	})
	if err == nil {
		t.Fatal("expected error on parent context cancel")
	}
	if !session.cancelled.Load() {
		t.Error("expected CancelRunningQuery to be invoked on parent context cancel")
	}
}
