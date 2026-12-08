package tui

// isTabOpen returns true while that tab of that connection is open.
func (model *Model) isTabOpen(key tabKey) bool {
	connection, _, open := model.workspace.FindConnection(key.connection)
	if !open {
		return false
	}
	for _, tab := range connection.Tabs {
		if tab.ID == key.tab {
			return true
		}
	}
	return false
}
