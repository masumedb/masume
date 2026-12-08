package db

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/masumedb/masume/internal/cfg"
)

type closeCountingSession struct {
	Session
	profile cfg.Profile
	closed  atomic.Int32
}

func (s *closeCountingSession) Describe() SessionDescriptor {
	return SessionDescriptor{Profile: s.profile}
}
func (s *closeCountingSession) ReadTransactionState() TransactionState { return TransactionNone }
func (s *closeCountingSession) Close() error {
	s.closed.Add(1)
	return nil
}

type blockingConnectAdapter struct {
	Adapter
	started chan struct{}
	release chan struct{}
	fresh   *closeCountingSession
}

func (a *blockingConnectAdapter) Connect(context.Context, cfg.Profile, string) (Session, error) {
	close(a.started)
	<-a.release
	return a.fresh, nil
}

func TestReconnectingSessionCloseDuringReconnectDoesNotLeakFreshSession(t *testing.T) {
	profile := cfg.Profile{Name: "p", Keepalive: 10}
	old := &closeCountingSession{profile: profile}
	fresh := &closeCountingSession{profile: profile}
	adapter := &blockingConnectAdapter{
		started: make(chan struct{}),
		release: make(chan struct{}),
		fresh:   fresh,
	}
	reconnecting := MakeReconnectable(old, adapter, "").(*ReconnectingSession)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		outcome := reconnecting.Reconnect(context.Background())
		if outcome.Reconnected {
			t.Errorf("Reconnect succeeded after Close")
		}
	}()

	<-adapter.started
	if err := reconnecting.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	close(adapter.release)
	wg.Wait()

	if old.closed.Load() != 1 {
		t.Errorf("old session closed %d times, want 1", old.closed.Load())
	}
	if fresh.closed.Load() != 1 {
		t.Errorf("fresh session closed %d times, want 1", fresh.closed.Load())
	}
}
