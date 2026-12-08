package app

import (
	"sync"

	"github.com/masumedb/masume/internal/cfg"
)

// Event is a change that the core publishes after a command returned.
type Event interface {
	// ReadTopic returns the event name in lowerCamelCase.
	ReadTopic() string
}

// ConnectionsChanged is a change to the list of open connections or to the connection on
// show.
type ConnectionsChanged struct{}

// TabChanged is a change to the state of one tab.
type TabChanged struct {
	Connection int `json:"connection"`
	Tab        int `json:"tab"`
}

// CatalogChanged is a change to the catalog of a connection.
type CatalogChanged struct {
	Connection int `json:"connection"`
}

// NoticePosted is a notice for the user.
type NoticePosted struct {
	Connection int        `json:"connection"`
	Text       string     `json:"text"`
	Tone       NoticeTone `json:"tone"`
}

// ProfileSaved is a profile that the client wrote to the config file.
type ProfileSaved struct {
	Profile cfg.Profile `json:"profile"`
}

// RunStarted is a run of a tab that replaced the results of the tab.
type RunStarted struct {
	Connection int `json:"connection"`
	Tab        int `json:"tab"`
}

// StatementAnswered is one statement of a run that the server answered. Its result is in the
// tab.
type StatementAnswered struct {
	Connection int `json:"connection"`
	Tab        int `json:"tab"`
	Index      int `json:"index"`
}

// PageArrived is a page of rows or a row count that a result of a tab received.
type PageArrived struct {
	Connection int `json:"connection"`
	Tab        int `json:"tab"`
	Index      int `json:"index"`
}

// WriteMeasuring is a write that the client measures before the write plan question.
type WriteMeasuring struct {
	Connection int    `json:"connection"`
	Tab        int    `json:"tab"`
	Statement  string `json:"statement"`
}

// TransferStep is a change to the transfer form of a connection while a step of the form
// runs.
type TransferStep struct {
	Connection int `json:"connection"`
}

// ReadTopic returns "connectionsChanged".
func (ConnectionsChanged) ReadTopic() string { return "connectionsChanged" }

// ReadTopic returns "tabChanged".
func (TabChanged) ReadTopic() string { return "tabChanged" }

// ReadTopic returns "catalogChanged".
func (CatalogChanged) ReadTopic() string { return "catalogChanged" }

// ReadTopic returns "noticePosted".
func (NoticePosted) ReadTopic() string { return "noticePosted" }

// ReadTopic returns "profileSaved".
func (ProfileSaved) ReadTopic() string { return "profileSaved" }

// ReadTopic returns "runStarted".
func (RunStarted) ReadTopic() string { return "runStarted" }

// ReadTopic returns "statementAnswered".
func (StatementAnswered) ReadTopic() string { return "statementAnswered" }

// ReadTopic returns "pageArrived".
func (PageArrived) ReadTopic() string { return "pageArrived" }

// ReadTopic returns "writeMeasuring".
func (WriteMeasuring) ReadTopic() string { return "writeMeasuring" }

// ChatChanged is a change to the chat of a connection: a part of a reply that arrived, a
// statement that waits for an answer, the end of a reply.
type ChatChanged struct {
	Connection int `json:"connection"`
}

// ChatWrote is a write that a reply of the chat ran. Its undo is the undo of the connection.
type ChatWrote struct {
	Connection int `json:"connection"`
}

// ReadTopic returns "chatChanged".
func (ChatChanged) ReadTopic() string { return "chatChanged" }

// ReadTopic returns "chatWrote".
func (ChatWrote) ReadTopic() string { return "chatWrote" }

// ReadTopic returns "transferStep".
func (TransferStep) ReadTopic() string { return "transferStep" }

// Subscribe registers a listener for every event published after the call, and returns
// the function that removes it. Each listener receives the events in the order of
// publication, on a goroutine of its own. A slow listener delays only its own events.
func (workspace *Workspace) Subscribe(listener func(Event)) func() {
	return workspace.events.subscribe(listener)
}

// Publish delivers an event to every listener. It never waits for a listener.
func (workspace *Workspace) Publish(event Event) {
	workspace.events.publish(event)
}

// PublishTabChanged publishes a TabChanged event.
func (workspace *Workspace) PublishTabChanged(connectionID, tabID int) {
	workspace.Publish(TabChanged{Connection: connectionID, Tab: tabID})
}

// PublishCatalogChanged publishes a CatalogChanged event.
func (workspace *Workspace) PublishCatalogChanged(connectionID int) {
	workspace.Publish(CatalogChanged{Connection: connectionID})
}

// PublishNotice publishes a NoticePosted event.
func (workspace *Workspace) PublishNotice(connectionID int, text string, tone NoticeTone) {
	workspace.Publish(NoticePosted{Connection: connectionID, Text: text, Tone: tone})
}

type eventStream struct {
	mu          sync.Mutex
	subscribers []*eventSubscriber
}

type eventSubscriber struct {
	listener func(Event)
	mu       sync.Mutex
	queue    []Event
	wake     chan struct{}
	done     chan struct{}
}

func (stream *eventStream) subscribe(listener func(Event)) func() {
	subscriber := &eventSubscriber{
		listener: listener, wake: make(chan struct{}, 1), done: make(chan struct{}),
	}
	stream.mu.Lock()
	stream.subscribers = append(stream.subscribers, subscriber)
	stream.mu.Unlock()
	go subscriber.deliverEvents()
	var once sync.Once
	return func() {
		once.Do(func() {
			stream.mu.Lock()
			for at, held := range stream.subscribers {
				if held == subscriber {
					stream.subscribers = append(stream.subscribers[:at], stream.subscribers[at+1:]...)
					break
				}
			}
			stream.mu.Unlock()
			close(subscriber.done)
		})
	}
}

func (stream *eventStream) publish(event Event) {
	stream.mu.Lock()
	subscribers := append([]*eventSubscriber(nil), stream.subscribers...)
	stream.mu.Unlock()
	for _, subscriber := range subscribers {
		subscriber.mu.Lock()
		subscriber.queue = append(subscriber.queue, event)
		subscriber.mu.Unlock()
		select {
		case subscriber.wake <- struct{}{}:
		default:
		}
	}
}

func (subscriber *eventSubscriber) deliverEvents() {
	for {
		select {
		case <-subscriber.done:
			return
		case <-subscriber.wake:
		}
		subscriber.mu.Lock()
		queued := subscriber.queue
		subscriber.queue = nil
		subscriber.mu.Unlock()
		for _, event := range queued {
			select {
			case <-subscriber.done:
				return
			default:
			}
			subscriber.listener(event)
		}
	}
}
