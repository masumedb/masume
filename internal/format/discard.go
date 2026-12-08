package format

// DiscardAction is an action that reads the rows again and drops the staged changes: the
// gerund of the question, and the label of the answer that runs the action.
type DiscardAction struct {
	Gerund string
	Yes    string
}

// The title of the discard question, and the label of the answer that keeps the changes.
const (
	DiscardTitle = "discard changes"
	DiscardNo    = "keep editing"
)

// The actions that read the rows again and drop the staged changes.
var (
	DiscardByRunning  = DiscardAction{"Running the statement", "discard and run"}
	DiscardByRunAll   = DiscardAction{"Running every statement", "discard and run"}
	DiscardBySorting  = DiscardAction{"Sorting", "discard and sort"}
	DiscardByFilter   = DiscardAction{"Filtering", "discard and filter"}
	DiscardByUnfilter = DiscardAction{"Removing the last filter", "discard and remove"}
	DiscardByClearing = DiscardAction{"Clearing the sort and filters", "discard and clear"}
)

// DescribeDiscard returns the body of the question before the action drops the staged changes.
func (action DiscardAction) DescribeDiscard(staged int) string {
	return action.Gerund + " discards " + FormatCountOf(int64(staged), "staged change", "staged changes") + "."
}
