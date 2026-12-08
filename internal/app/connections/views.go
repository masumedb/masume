package connections

import (
	"path/filepath"
	"strconv"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
)

// ProfileView is the profile of a connection, with the database it is on and the version of
// the server.
type ProfileView struct {
	Name        string `json:"name"`
	Engine      string `json:"engine"`
	Version     string `json:"version"`
	Environment string `json:"environment"`
	Host        string `json:"host"`
	File        string `json:"file"`
	Database    string `json:"database"`
	User        string `json:"user"`
	TLS         string `json:"tls"`
	ReadOnly    bool   `json:"readOnly"`
	Color       string `json:"color"`
	Icon        string `json:"icon"`
}

// ConnectionView is one open connection. Label is the engine and the place of the database,
// PageSize the rows of a page, and Capabilities the capabilities of the server by name.
type ConnectionView struct {
	ID           int             `json:"id"`
	Profile      ProfileView     `json:"profile"`
	Label        string          `json:"label"`
	PageSize     int             `json:"pageSize"`
	Capabilities map[string]bool `json:"capabilities"`
	Active       bool            `json:"active"`
}

// ListConnections returns the open connections in the order they opened.
func (service *Service) ListConnections() []ConnectionView {
	views := []ConnectionView{}
	for _, id := range service.workspace.ListConnectionIDs() {
		if view, found := service.buildConnectionView(id); found {
			views = append(views, view)
		}
	}
	return views
}

// ReadConnection returns an open connection.
func (service *Service) ReadConnection(connectionID int) ConnectionView {
	view, _ := service.buildConnectionView(connectionID)
	return view
}

// ShowConnection puts an open connection on show and returns it.
func (service *Service) ShowConnection(connectionID int) ConnectionView {
	service.workspace.ShowConnection(connectionID)
	return service.ReadConnection(connectionID)
}

func (service *Service) buildConnectionView(connectionID int) (ConnectionView, bool) {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return ConnectionView{Capabilities: map[string]bool{}}, false
	}
	connection.Lock()
	profile, session := connection.Profile(), connection.Session
	connection.Unlock()
	where := profile.Database
	if profile.Host != "" {
		where = profile.Host + "/" + profile.Database
	}
	return ConnectionView{
		ID: connectionID, Profile: buildProfileView(profile, session.Describe().ServerVersion),
		Label: string(profile.Engine) + "  " + where, PageSize: profile.PageSize,
		Capabilities: buildCapabilities(session.Capabilities()),
		Active:       service.workspace.FindShownConnectionID() == connectionID,
	}, true
}

func buildProfileView(profile cfg.Profile, version string) ProfileView {
	view := ProfileView{
		Name: profile.Name, Engine: string(profile.Engine), Version: version,
		Environment: string(profile.Environment), Database: profile.Database, User: profile.User,
		TLS: string(profile.SSLMode), ReadOnly: profile.AccessMode == cfg.AccessReadOnly,
		Color: profile.Color, Icon: profile.Icon,
	}
	if view.Environment == "" {
		view.Environment = string(cfg.EnvironmentDev)
	}
	if core.OpensFile(profile.Engine) {
		view.File = profile.Database
		view.Database = filepath.Base(profile.Database)
	} else if profile.Host != "" {
		view.Host = profile.Host
		if profile.Port != 0 {
			view.Host += ":" + strconv.Itoa(profile.Port)
		}
	}
	if view.Name == "" {
		view.Name = view.Database
	}
	return view
}

// buildCapabilities returns the capabilities of a server by the names the actions of a
// front end need.
func buildCapabilities(held core.Capabilities) map[string]bool {
	return map[string]bool{
		"plansStatement": held.PlansStatement, "measuresPlan": held.MeasuresPlan,
		"hasServerSessions": held.HasServerSessions, "cancelsRunningQuery": held.CancelsRunningQuery || held.CancelsByContext,
		"hasTransactions": held.HasTransactions, "sortsRead": held.SortsRead, "truncatesTable": held.TruncatesTable,
		"writesDdl": held.WritesDDL, "joinsTables": held.JoinsTables, "plansWrites": held.PlansWrites,
		"listsDatabases": held.ListsDatabases,
	}
}

// SessionStateView is the transaction state of the session of a tab, the autocommit switch
// and whether the last write left an undo.
type SessionStateView struct {
	Transaction string `json:"transaction"`
	Autocommit  bool   `json:"autocommit"`
	Undo        bool   `json:"undo"`
}

// ReadSessionState returns the session state of a tab of a connection.
func (service *Service) ReadSessionState(connectionID, tabID int) SessionStateView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return SessionStateView{Transaction: string(db.TransactionNone), Autocommit: true}
	}
	connection.Lock()
	defer connection.Unlock()
	var tab *app.Tab
	if at := connection.IndexOfTab(tabID); at >= 0 {
		tab = connection.Tabs[at]
	}
	return SessionStateView{
		Transaction: string(connection.ReadTabTransactionState(tab)), Autocommit: connection.Autocommit,
		Undo: connection.Undo != nil && connection.Undo.Undo.IsHeld(),
	}
}
