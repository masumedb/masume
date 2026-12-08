package format

import "strconv"

// AgentNotInstalled is the problem of an agent whose command is not found.
const AgentNotInstalled = "not installed"

// DescribeAgentModels returns the notice of the models an agent offers.
func DescribeAgentModels(agent string, count int) string {
	return agent + " offers " + strconv.Itoa(count) + " models"
}

// DescribeUnknownTheme returns the problem of a theme name that no theme has.
func DescribeUnknownTheme(name string) string {
	return "unknown theme: \"" + name + "\""
}

// The titles of the questions before an action row of the settings removes something.
const (
	RemoveAgentTitle     = "remove agent"
	RemoveDirectoryTitle = "remove directory"
)

// DescribeRemoveAgent returns the question before an agent is removed from the config file.
func DescribeRemoveAgent(agent string) string {
	return "Remove " + agent + " from the config file?"
}

// DescribeRemoveDirectory returns the question before a directory is removed from the
// notebook directories.
func DescribeRemoveDirectory(directory string) string {
	return "Remove " + directory + " from the notebook directories?"
}
