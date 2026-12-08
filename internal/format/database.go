package format

// DescribeDatabase returns the database of a connection, and "all databases" for a
// connection that names none.
func DescribeDatabase(database string) string {
	if database == "" {
		return "all databases"
	}
	return database
}

// The problems of the database menu and of a database switch.
const (
	NoConnectionOpen = "no connection is open"
	NoSuchDatabase   = "no such database"
	ConnectionClosed = "the connection closed"
)

// DescribeDatabaseListFailure returns the problem of a database menu that could not be read.
func DescribeDatabaseListFailure(reason string) string {
	return "cannot list databases: " + reason
}

// DescribeAlreadyOnDatabase returns the notice of a switch to the database the connection is
// on.
func DescribeAlreadyOnDatabase(database string) string {
	return "already on " + DescribeDatabase(database)
}

// DescribeDatabaseSwitched returns the notice of a database switch.
func DescribeDatabaseSwitched(database string) string {
	return "switched to " + DescribeDatabase(database)
}

// DescribeDatabaseSwitchFailure returns the problem of a database switch that could not
// connect.
func DescribeDatabaseSwitchFailure(database, reason string) string {
	return "cannot switch to " + DescribeDatabase(database) + ": " + reason
}

// The sentences of the health check of a connection.
const (
	ServerRespondsAgain = "the server responds again"
	ServerDidNotAnswer  = "the server did not answer"
	Reconnected         = "reconnected"
	TransactionLost     = " · the open transaction was lost with the connection"
	CannotReconnect     = "cannot reconnect: "
)
