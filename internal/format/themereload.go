package format

// DescribeThemeReload returns the readout after the theme files are read again, and true
// where the readout is a fault.
func DescribeThemeReload(files int, problems []string) (string, bool) {
	switch len(problems) {
	case 0:
		return FormatCountOf(int64(files), "theme file", "theme files") + " read", false
	case 1:
		return problems[0], true
	}
	return FormatCount(int64(len(problems))) + " problems · see Config problems in the palette", true
}
