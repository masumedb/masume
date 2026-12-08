package app

// DialogField is one row of a form a dialog draws.
type DialogField struct {
	Key   string
	Label string
	Value string
	// Choices are the values the field steps through. A typed field has none.
	Choices []string
}

// YesOrNo is the two answers a yes-or-no field steps through.
var YesOrNo = []string{"yes", "no"}

// DescribeYesOrNo returns a flag as the word a form shows it with.
func DescribeYesOrNo(held bool) string {
	if held {
		return "yes"
	}
	return "no"
}
