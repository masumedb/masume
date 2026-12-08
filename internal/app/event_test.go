package app_test

import (
	"testing"
	"time"

	"github.com/masumedb/masume/internal/app"
)

const eventWait = 5 * time.Second

func receiveEvent(t *testing.T, received <-chan app.Event) app.Event {
	t.Helper()
	select {
	case event := <-received:
		return event
	case <-time.After(eventWait):
		t.Fatal("no event arrived")
		return nil
	}
}

func TestSubscribeDeliversEveryEventInOrder(t *testing.T) {
	workspace := app.NewWorkspace()
	received := make(chan app.Event, 16)
	defer workspace.Subscribe(func(event app.Event) { received <- event })()

	workspace.PublishTabChanged(1, 2)
	workspace.PublishCatalogChanged(1)
	workspace.PublishNotice(1, "3 rows", app.NoticeInfo)
	workspace.AddConnection(&app.Connection{})

	wanted := []app.Event{
		app.TabChanged{Connection: 1, Tab: 2},
		app.CatalogChanged{Connection: 1},
		app.NoticePosted{Connection: 1, Text: "3 rows", Tone: app.NoticeInfo},
		app.ConnectionsChanged{},
	}
	for _, event := range wanted {
		if got := receiveEvent(t, received); got != event {
			t.Fatalf("received %#v, wanted %#v", got, event)
		}
	}
}

func TestEveryEventHasATopic(t *testing.T) {
	topics := map[string]app.Event{
		"connectionsChanged": app.ConnectionsChanged{},
		"tabChanged":         app.TabChanged{},
		"catalogChanged":     app.CatalogChanged{},
		"noticePosted":       app.NoticePosted{},
		"profileSaved":       app.ProfileSaved{},
	}
	for topic, event := range topics {
		if event.ReadTopic() != topic {
			t.Errorf("%T has the topic %q, wanted %q", event, event.ReadTopic(), topic)
		}
	}
}

func TestPublishNeverWaitsForASlowListener(t *testing.T) {
	workspace := app.NewWorkspace()
	release := make(chan struct{})
	received := make(chan app.Event, 1000)
	defer workspace.Subscribe(func(event app.Event) {
		<-release
		received <- event
	})()

	published := make(chan struct{})
	go func() {
		for tab := range 1000 {
			workspace.PublishTabChanged(1, tab)
		}
		close(published)
	}()
	select {
	case <-published:
	case <-time.After(eventWait):
		t.Fatal("Publish waited for the listener")
	}
	close(release)
	for tab := range 1000 {
		if event := receiveEvent(t, received); event != (app.TabChanged{Connection: 1, Tab: tab}) {
			t.Fatalf("event %d is %#v", tab, event)
		}
	}
}

func TestASlowListenerDoesNotDelayAnother(t *testing.T) {
	workspace := app.NewWorkspace()
	release := make(chan struct{})
	defer close(release)
	defer workspace.Subscribe(func(app.Event) { <-release })()
	received := make(chan app.Event, 1)
	defer workspace.Subscribe(func(event app.Event) { received <- event })()

	workspace.PublishCatalogChanged(7)
	if event := receiveEvent(t, received); event != (app.CatalogChanged{Connection: 7}) {
		t.Errorf("received %#v", event)
	}
}

func TestUnsubscribeStopsTheDelivery(t *testing.T) {
	workspace := app.NewWorkspace()
	received := make(chan app.Event, 16)
	unsubscribe := workspace.Subscribe(func(event app.Event) { received <- event })
	workspace.PublishCatalogChanged(1)
	receiveEvent(t, received)

	unsubscribe()
	unsubscribe()
	workspace.PublishCatalogChanged(2)
	select {
	case event := <-received:
		t.Errorf("an event arrived after unsubscribe: %#v", event)
	case <-time.After(50 * time.Millisecond):
	}
}
