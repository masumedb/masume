package format

import (
	"fmt"
	"slices"
	"strings"

	"github.com/masumedb/masume/internal/cfg"
)

// The title and the answers of the question about the connections that no config file holds.
const (
	SaveConnectionTitle = "save connection"
	SaveConnectionYes   = "save and quit"
	SaveConnectionNo    = "quit without saving"
)

// DescribeSaveOnExit returns the body of the question about the connections that no config
// file holds.
func DescribeSaveOnExit(unsaved []cfg.Profile, keyringAvailable bool) string {
	asked := "Save \"" + unsaved[0].Name + "\" to the config file?"
	if len(unsaved) > 1 {
		asked = fmt.Sprintf("Save %d connections to the config file?", len(unsaved))
	}

	lines := []string{asked, ""}
	for _, profile := range unsaved {
		lines = append(lines, profile.Name+"  "+cfg.DescribeProfileTarget(profile))
	}
	if slices.ContainsFunc(unsaved, func(profile cfg.Profile) bool { return profile.Password != "" }) {
		if keyringAvailable {
			stored := "the password"
			if len(unsaved) > 1 {
				stored = "the passwords"
			}
			lines = append(lines, "",
				"The keyring stores "+stored+", and the config file does not.")
		} else {
			lines = append(lines, "",
				"No keyring is available. Passwords will not be saved. "+
					"Each connection will ask for a password.")
		}
	}
	return strings.Join(lines, "\n")
}

// DescribeKeyringFailure returns the problem of a connection whose password the keyring did
// not take, after a number of connections were saved.
func DescribeKeyringFailure(name, reason string, saved int) string {
	return name + ": " + reason + describeSavedSoFar(saved)
}

// DescribeProfileWriteFailure returns the problem of a connection that could not be written
// to the config file, after a number of connections were saved.
func DescribeProfileWriteFailure(name, reason string, saved int) string {
	return "cannot save " + name + ": " + reason + describeSavedSoFar(saved)
}

func describeSavedSoFar(saved int) string {
	if saved == 0 {
		return ""
	}
	return " (" + FormatCountOf(int64(saved), "connection", "connections") + " already saved)"
}
