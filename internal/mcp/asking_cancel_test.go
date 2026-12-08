package mcp

import (
	"context"
	"testing"
	"time"
)

func TestAskerAskConfirmationUnblocksOnContextCancel(t *testing.T) {
	asker := CreateAsker(func(string) {})
	asker.answerTimeout = 30 * time.Second
	asker.write = func(any) {}
	asker.clientCanAsk = true

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	started := time.Now()
	if asker.AskConfirmation(ctx, "confirm", "body") {
		t.Fatal("AskConfirmation returned true after context cancel")
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Errorf("AskConfirmation blocked for %s after context cancel", elapsed)
	}
}
