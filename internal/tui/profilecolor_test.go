package tui

import (
	"regexp"
	"testing"
)

func TestTheTitleBarDrawsTheProfileNameInTheProfileColour(t *testing.T) {
	model, connection, _ := buildBatchModel(t)
	session := connection.Session.(*offlineSession)
	session.profile.Name = "shop"
	session.profile.Color = "#12ab9f"
	drawn := model.renderTitleBar()
	if !regexp.MustCompile(`38;2;18;171;159;[0-9;]*mshop`).MatchString(drawn) {
		t.Errorf("the title bar draws no text in the profile colour:\n%q", drawn)
	}
}
