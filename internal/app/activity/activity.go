// Package activity reads what the server of a connection is doing and stops the statements
// and sessions of other clients.
package activity

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/task"
)

// SlowStatementRows is the most statements the panel of the slowest statements holds.
const SlowStatementRows = 5

// Service reads the activity of the servers of a workspace.
type Service struct {
	workspace *app.Workspace

	mu sync.Mutex
	// lastLoads is the last load reading of each connection, the base of the rates.
	lastLoads map[int]loadReading
	// lastSessions is the sessions of the last reading of each connection.
	lastSessions map[int][]db.Activity
}

type loadReading struct {
	load db.ServerLoad
	at   time.Time
}

// NewService returns the activity service of a workspace.
func NewService(workspace *app.Workspace) *Service {
	return &Service{workspace: workspace, lastLoads: map[int]loadReading{}, lastSessions: map[int][]db.Activity{}}
}

// Reading is one reading of the server of a connection: the other sessions, what the server
// answered for the dashboard, and the problem of a session list that failed.
type Reading struct {
	Sessions []db.Activity
	Server   app.ServerReading
	Problem  string
}

// ReadActivity reads the sessions, the lock waits, the load and the slowest statements of
// the server of a connection.
func (service *Service) ReadActivity(connectionID int) Reading {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return Reading{}
	}
	connection.Lock()
	session, own := connection.Session, connection.ListOwnBackends()
	connection.Unlock()
	read := task.ReadActivity(session, SlowStatementRows)
	if read.Problem != "" {
		return Reading{Problem: read.Problem}
	}
	service.mu.Lock()
	service.lastSessions[connectionID] = read.Sessions
	service.mu.Unlock()
	return Reading{Sessions: read.Sessions, Server: app.ServerReading{
		Load: read.Load, Locks: read.Locks, Slow: read.Slow,
		HasLoad: read.HasLoad, HasLocks: read.HasLocks, HasSlow: read.HasSlow,
		ReadAt: time.Now(), Own: own,
	}}
}

// StopTopic is the topic of the question before a session of the server is stopped.
const StopTopic = "stopSession"

// StopSession asks first, then stops the statement of another session of the server of a
// connection, or ends the session.
func (service *Service) StopSession(connectionID int, pid int64, terminate bool) app.Outcome {
	title, yes := format.StopStatementTitle, format.StopStatementYes
	if terminate {
		title, yes = format.EndSessionTitle, format.EndSessionYes
	}
	return service.workspace.Ask(connectionID, app.Question{
		Kind: app.ConfirmQuestion, Topic: StopTopic, Title: title, Destructive: true,
		Body:    format.DescribeStopSession(pid, present.TruncateText(service.findSessionQuery(connectionID, pid), 60), terminate),
		Choices: []app.QuestionChoice{{ID: app.AnswerYes, Label: yes}, {ID: app.AnswerNo}},
	}, func(answer app.Answer) app.Outcome {
		if answer.Choice != app.AnswerYes {
			return app.Outcome{}
		}
		connection, _, found := service.workspace.FindConnection(connectionID)
		if !found {
			return app.Outcome{}
		}
		connection.Lock()
		readOnly := connection.Profile().AccessMode == cfg.AccessReadOnly
		session := connection.Session
		connection.Unlock()
		if readOnly {
			return app.Outcome{Problem: format.ReadOnlyRefusal}
		}
		text, failed := task.StopBackend(session, pid, terminate).Describe()
		if failed {
			return app.Outcome{Problem: text}
		}
		return app.Outcome{Notice: text, Done: true}
	})
}

// findSessionQuery returns the statement of a session in the last reading of a connection.
func (service *Service) findSessionQuery(connectionID int, pid int64) string {
	service.mu.Lock()
	defer service.mu.Unlock()
	for _, session := range service.lastSessions[connectionID] {
		if session.PID == pid {
			return session.Query
		}
	}
	return ""
}

// ActivityView is one reading of the server activity dashboard.
type ActivityView struct {
	Title    string              `json:"title"`
	Error    string              `json:"error"`
	Sessions []SessionView       `json:"sessions"`
	Locks    []LockView          `json:"locks"`
	HasLocks bool                `json:"hasLocks"`
	Slow     []SlowStatementView `json:"slow"`
	HasSlow  bool                `json:"hasSlow"`
	Measures []MeasureView       `json:"measures"`
	Uptime   string              `json:"uptime"`
	Load     float64             `json:"load"`
}

// SessionView is one session of the server.
type SessionView struct {
	PID   int64  `json:"pid"`
	State string `json:"state"`
	Time  string `json:"time"`
	User  string `json:"user"`
	Query string `json:"query"`
}

// LockView is one session waiting for a lock.
type LockView struct {
	BlockedPID    int64  `json:"blockedPID"`
	BlockedQuery  string `json:"blockedQuery"`
	Waiting       string `json:"waiting"`
	Mode          string `json:"mode"`
	Relation      string `json:"relation"`
	BlockingPID   int64  `json:"blockingPID"`
	BlockingQuery string `json:"blockingQuery"`
}

// SlowStatementView is one statement of the statement statistics.
type SlowStatementView struct {
	Query string `json:"query"`
	Calls string `json:"calls"`
	Mean  string `json:"mean"`
	Total string `json:"total"`
	Rows  string `json:"rows"`
}

// MeasureView is one figure of the summary line.
type MeasureView struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Tone  string `json:"tone"`
}

// ReadActivityView reads the server of a connection for the server activity dashboard. The
// rates are measured against the reading before it on the same connection.
func (service *Service) ReadActivityView(connectionID int) ActivityView {
	view := ActivityView{
		Sessions: []SessionView{}, Locks: []LockView{}, Slow: []SlowStatementView{}, Measures: []MeasureView{},
	}
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		service.mu.Lock()
		delete(service.lastLoads, connectionID)
		delete(service.lastSessions, connectionID)
		service.mu.Unlock()
		return view
	}
	connection.Lock()
	profile, capabilities := connection.Profile(), connection.Session.Capabilities()
	connection.Unlock()
	environment := string(profile.Environment)
	if environment == "" {
		environment = string(cfg.EnvironmentDev)
	}
	view.Title = format.DescribeActivityTitle(profile.Name, environment)
	if !capabilities.HasServerSessions {
		view.Error = format.ServerReportsNoSessions
		return view
	}
	read := service.ReadActivity(connectionID)
	if read.Problem != "" {
		view.Error = read.Problem
		return view
	}
	for _, held := range read.Sessions {
		user := held.User
		if held.ApplicationName != "" {
			user += "@" + held.ApplicationName
		}
		view.Sessions = append(view.Sessions, SessionView{
			PID: held.PID, State: held.State, Time: formatClock(held.Duration), User: user,
			Query: joinWords(held.Query),
		})
	}
	server := read.Server
	if server.HasLocks {
		view.HasLocks = true
		for _, held := range server.Locks {
			view.Locks = append(view.Locks, LockView{
				BlockedPID: held.BlockedPID, BlockedQuery: joinWords(held.BlockedQuery),
				Waiting: formatClock(held.Waiting), Mode: held.Mode, Relation: held.Relation,
				BlockingPID: held.BlockingPID, BlockingQuery: joinWords(held.BlockingQuery),
			})
		}
	}
	others := MeasureView{
		Label: format.OtherSessionsLabel, Value: format.FormatCount(int64(app.CountOtherSessions(read.Sessions, server.Own))),
	}
	if server.HasLoad {
		view.Measures = service.measureLoad(connectionID, server, others, &view)
	} else {
		view.Measures = []MeasureView{others}
	}
	if server.HasSlow {
		view.HasSlow = true
		for _, held := range server.Slow {
			view.Slow = append(view.Slow, SlowStatementView{
				Query: joinWords(held.Query), Calls: format.FormatCount(held.Calls),
				Mean: format.FormatDuration(held.MeanTime), Total: format.FormatDuration(held.TotalTime),
				Rows: format.FormatCount(held.Rows),
			})
		}
	}
	return view
}

// measureLoad returns the figures of the summary line of a reading with the load of the
// server, and keeps the load as the base of the next rates of the connection.
func (service *Service) measureLoad(
	connectionID int, server app.ServerReading, others MeasureView, view *ActivityView,
) []MeasureView {
	load, now := server.Load, server.ReadAt
	measures := []MeasureView{}
	if load.MaxConnections > 0 {
		view.Load = float64(load.Connections) / float64(load.MaxConnections)
		measures = append(measures, MeasureView{Label: format.ConnectionsLabel,
			Value: format.FormatCount(load.Connections) + "/" + format.FormatCount(load.MaxConnections)})
	}
	measures = append(measures, others)
	if view.HasLocks {
		tone := ""
		if len(view.Locks) > 0 {
			tone = "warn"
		}
		measures = append(measures, MeasureView{Label: format.LocksLabel, Value: format.DescribeLocksWaiting(len(view.Locks)), Tone: tone})
	}
	service.mu.Lock()
	last, held := service.lastLoads[connectionID]
	service.lastLoads[connectionID] = loadReading{load: load, at: now}
	service.mu.Unlock()
	if held && load.HasCounters && last.load.HasCounters {
		span := now.Sub(last.at)
		if rate, measured := app.ResolveCounterRate(last.load.Transactions, load.Transactions, span); measured {
			measures = append(measures, MeasureView{Label: format.TransactionRateLabel, Value: core.FormatRate(rate)})
		}
		if rate, measured := app.ResolveCounterRate(last.load.WalBytes, load.WalBytes, span); measured && load.HasWalBytes {
			measures = append(measures, MeasureView{Label: format.WalRateLabel, Value: core.FormatByteRate(rate)})
		}
	}
	if load.HasCacheHitRate {
		tone := ""
		if load.CacheHitRate < 0.9 {
			tone = "warn"
		}
		measures = append(measures, MeasureView{Label: format.CacheLabel, Value: core.FormatShare(load.CacheHitRate), Tone: tone})
	}
	if load.HasReplicationLag {
		measures = append(measures, MeasureView{Label: format.LagLabel, Value: core.FormatLargestUnit(load.ReplicationLag)})
	}
	if load.HasCounters {
		tone := ""
		if load.TempFiles > 0 {
			tone = "warn"
		}
		measures = append(measures, MeasureView{Label: format.TempFilesLabel, Value: format.FormatCount(load.TempFiles), Tone: tone})
	}
	if !load.StartedAt.IsZero() {
		view.Uptime = format.DescribeUptime(formatUptime(now.Sub(load.StartedAt)))
	}
	return measures
}

// formatClock writes a duration as minutes and seconds, or hours, minutes and seconds.
func formatClock(elapsed time.Duration) string {
	seconds := int64(elapsed / time.Second)
	if seconds >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}

func formatUptime(elapsed time.Duration) string {
	switch {
	case elapsed >= 24*time.Hour:
		return strconv.Itoa(int(elapsed/(24*time.Hour))) + "d"
	case elapsed >= time.Hour:
		return strconv.Itoa(int(elapsed/time.Hour)) + "h"
	}
	return strconv.Itoa(int(elapsed/time.Minute)) + "m"
}

// joinWords writes the words of a text with one blank between each two.
func joinWords(text string) string {
	return strings.Join(strings.Fields(text), " ")
}
