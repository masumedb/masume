package format

import "strings"

// The sentences of the picker and the profile form.
const (
	DeleteConnectionTitle = "delete connection"
	NoProfile             = "no profile "
	NoConnectionNamed     = "no connection named "
	TabsNotRestored       = "cannot restore tabs for this profile: "
)

// DescribePasswordKept returns the notice of a typed password saved in the keyring.
func DescribePasswordKept(name string) string {
	return "password saved in the keyring for " + name
}

// DescribeConnectionTest returns the notice of a test of the profile form that connected.
func DescribeConnectionTest(engine, serverVersion string) string {
	return strings.TrimSpace("connected " + engine + " " + serverVersion)
}
