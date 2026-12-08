package format

// The notices and the problems of a run, a page read, a count, a plan and a transaction step.
const (
	RunningInTab        = "a query is running in this tab; stop the query first, or open another tab"
	NoStatementToRun    = "no statement to run"
	ReadOnlyRefusal     = "this connection is read-only; the statements were not sent"
	SkippedStatement    = "not run: an earlier statement failed"
	HistoryNotSaved     = "query history not saved: "
	EveryRowLoaded      = "every row is already loaded"
	NotCountable        = "this result cannot be counted without running it again"
	NoStatementToPlan   = "write a statement first"
	NoPlanForStatement  = "query plans are not available for this statement"
	EstimatedPlanOnly   = "this statement may write; requesting an estimated plan without running the statement"
	NothingToCancel     = "nothing to cancel"
	CancelSent          = "cancel signal sent"
	TransactionOpened   = "a transaction is open"
	TransactionCommit   = "committed"
	TransactionRollback = "rolled back"
	AutocommitOn        = "autocommit is on"
	AutocommitOff       = "autocommit is off: a write needs a commit"
	NoWriteSent         = "cancel"
	CheckingWrite       = "checking affected rows…"
	WritePlanTitle      = "write plan · "
)

// DescribeParameterTitle returns the title of the question about the values of the `:name`
// marks of a statement.
func DescribeParameterTitle(count int) string {
	return FormatCountOf(int64(count), "parameter", "parameters")
}

// DescribeNotPageable returns the notice of a request for more rows of a statement that
// cannot be paged.
func DescribeNotPageable(loaded int) string {
	return "this statement cannot be paged; the first " + FormatCount(int64(loaded)) + " rows are loaded"
}
