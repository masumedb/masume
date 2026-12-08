package schemadiff

// DiffLine is one line of the compare view: a table, a difference, or one side of a changed
// item.
type DiffLine struct {
	Text   string
	Change Change
	Header bool
}

// BuildDiffLines lays out the differences: a line per table, a line per item, and the source
// and target definitions of a changed item on lines of their own.
func BuildDiffLines(found []Difference) []DiffLine {
	lines := []DiffLine{}
	table := ""
	for _, difference := range found {
		if difference.Table != table {
			if table != "" {
				lines = append(lines, DiffLine{})
			}
			table = difference.Table
			lines = append(lines, DiffLine{Text: table, Header: true})
		}
		if difference.Change != ChangeAltered || difference.Part == PartTable {
			lines = append(lines, DiffLine{
				Text: "  " + DescribeDifference(difference), Change: difference.Change,
			})
			continue
		}
		lines = append(lines,
			DiffLine{Text: "  ~ " + string(difference.Part) + " " + difference.Name, Change: ChangeAltered},
			DiffLine{Text: "      - " + difference.Source, Change: ChangeRemoved},
			DiffLine{Text: "      + " + difference.Target, Change: ChangeAdded})
	}
	return lines
}
