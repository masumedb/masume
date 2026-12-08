package format

// DescribeQuestionNotShown returns the problem of a question that a front end cannot draw.
func DescribeQuestionNotShown(title string) string {
	return "cannot show the question " + title
}
