package connections_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/connections"
)

// pingSession is a session whose server answers a ping while answering is true.
type pingSession struct {
	*fakeSession
	answering bool
}

func (session *pingSession) Ping(context.Context) error {
	if session.answering {
		return nil
	}
	return errors.New("no route to host")
}

func TestCheckHealthReportsAServerThatStoppedAnsweringAndCameBack(t *testing.T) {
	session := &pingSession{fakeSession: buildSession("shop")}
	session.profile.Keepalive = 30 * time.Second
	workspace := app.NewWorkspace()
	connection := app.NewConnection(session, nil, false)
	id := workspace.AddConnection(connection)
	service := connections.NewService(workspace)

	if wait := service.CheckHealth(id); wait != 30*time.Second {
		t.Errorf("the first failure waits %s", wait)
	}
	if connection.Health != app.HealthDown || connection.Notice == nil ||
		connection.Notice.Text != "the server did not answer: no route to host" {
		t.Fatalf("the connection is %v with %+v", connection.Health, connection.Notice)
	}
	if wait := service.CheckHealth(id); wait != time.Minute {
		t.Errorf("the second failure waits %s", wait)
	}
	session.answering = true
	service.CheckHealth(id)
	if connection.Health != app.HealthOk || connection.HealthFailures != 0 ||
		connection.Notice.Text != "the server responds again" {
		t.Errorf("the connection is %v after %d failures with %+v", connection.Health, connection.HealthFailures, connection.Notice)
	}
}

func TestCloseAllClosesEveryConnection(t *testing.T) {
	workspace, _, _, session := openWorkspace(t)
	other := buildSession("sales")
	workspace.AddConnection(app.NewConnection(other, nil, false))

	connections.NewService(workspace).CloseAll()
	if workspace.CountConnections() != 0 || !session.closed.Load() || !other.closed.Load() {
		t.Errorf("%d connections stay open", workspace.CountConnections())
	}
}
