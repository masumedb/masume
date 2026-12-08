package format

import "strconv"

// The labels and sentences of the server activity dashboard.
const (
	ServerReportsNoSessions = "this server reports no sessions"
	OtherSessionsLabel      = "other sessions"
	ConnectionsLabel        = "connections"
	LocksLabel              = "locks"
	TransactionRateLabel    = "txn/s"
	WalRateLabel            = "wal"
	CacheLabel              = "cache"
	LagLabel                = "lag"
	TempFilesLabel          = "temp files"
)

// DescribeActivityTitle returns the title of the dashboard of a profile in an environment.
func DescribeActivityTitle(profile, environment string) string {
	return "server activity · " + profile + " · " + environment + " · refresh every 2s"
}

// DescribeLocksWaiting returns the figure of the sessions that wait for a lock.
func DescribeLocksWaiting(count int) string {
	return FormatCount(int64(count)) + " waiting"
}

// DescribeUptime returns the uptime of a server, written as a count and a unit.
func DescribeUptime(elapsed string) string {
	return "uptime " + elapsed
}

// The titles and the answers of the questions before a session of the server is stopped.
const (
	StopStatementTitle = "stop the statement"
	EndSessionTitle    = "end the session"
	StopStatementYes   = "stop statement"
	EndSessionYes      = "end session"
)

// DescribeStopSession returns the question before the statement of a session stops, or
// before the session ends, with the statement of the session under it.
func DescribeStopSession(pid int64, query string, ends bool) string {
	named := strconv.FormatInt(pid, 10)
	question := "Stop the statement in session " + named + "?"
	if ends {
		question = "End session " + named + "? Its statement stops and its connection closes."
	}
	return question + "\n\n" + query
}
