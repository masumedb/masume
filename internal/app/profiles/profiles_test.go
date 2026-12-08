package profiles_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/profiles"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/db/engines"
	"github.com/masumedb/masume/internal/secret"
)

func useConfigFile(t *testing.T) string {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := cfg.ResolveConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# a config file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

var keyringGuard sync.Mutex

func useMockKeyring(t *testing.T) {
	t.Helper()
	keyringGuard.Lock()
	held := secret.IsAvailable
	keyring.MockInit()
	secret.IsAvailable = func() bool { return true }
	t.Cleanup(func() {
		secret.IsAvailable = held
		keyringGuard.Unlock()
	})
}

func buildSQLiteProfile(t *testing.T, name string) cfg.Profile {
	t.Helper()
	path := filepath.Join(t.TempDir(), name+".db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return cfg.Profile{
		Name: name, Engine: core.EngineSqlite, Database: path,
		Auth: cfg.AuthPrompt, Environment: cfg.EnvironmentDev, AccessMode: cfg.AccessWrite,
		PageSize: cfg.DefaultPageSize, UndoRows: cfg.DefaultUndoRows, InConfigFile: true,
	}
}

func newService(listed ...cfg.Profile) (*app.Workspace, *profiles.Service) {
	workspace := app.NewWorkspace()
	workspace.SetConfig(cfg.LoadedConfig{Profiles: listed})
	return workspace, profiles.NewService(workspace, engines.CreateAdapters())
}

func closeAll(workspace *app.Workspace) {
	for _, connection := range workspace.CloseAllConnections() {
		_ = connection.Session.Close()
	}
}

func TestConnectAsksForThePasswordOnlyTheUserHas(t *testing.T) {
	useConfigFile(t)
	_, service := newService(cfg.Profile{
		Name: "shop", Engine: core.EnginePostgres, Host: "db.internal", Port: 5432, Database: "shop",
		User: "reader", Auth: cfg.AuthPrompt, InConfigFile: true,
	})
	view := service.Connect(profiles.ConnectRequest{Name: "shop"})
	if !view.NeedsPassword || view.ConnectionID != 0 {
		t.Fatalf("the connect returned %+v, wanted the ask for the password", view)
	}
}

func TestConnectOpensTheProfileWithATypedPassword(t *testing.T) {
	useConfigFile(t)
	workspace, service := newService(buildSQLiteProfile(t, "shop"))
	defer closeAll(workspace)
	view := service.Connect(profiles.ConnectRequest{Name: "shop", Typed: true})
	if view.Problem != "" || view.ConnectionID == 0 {
		t.Fatalf("the connect returned %+v", view)
	}
	if connection, _, found := workspace.FindConnection(view.ConnectionID); !found ||
		connection.Profile().Name != "shop" {
		t.Fatal("the workspace does not hold the opened connection")
	}
}

// A profile a file holds is saved already, so the question of the quit does not offer it.
func TestAConnectOfAProfileInAFileKeepsNoUnsavedProfile(t *testing.T) {
	useConfigFile(t)
	project := buildSQLiteProfile(t, "shop-dev")
	project.InConfigFile, project.ProjectFile = false, "/work/.masume.toml"
	workspace, service := newService(buildSQLiteProfile(t, "shop"), project)
	defer closeAll(workspace)
	service.Connect(profiles.ConnectRequest{Name: "shop", Typed: true})
	service.Connect(profiles.ConnectRequest{Name: "shop-dev", Typed: true})
	if unsaved := workspace.ListUnsavedProfiles(); len(unsaved) != 0 {
		t.Errorf("the quit would offer %v", unsaved)
	}
}

func TestConnectReportsAnUnknownProfile(t *testing.T) {
	_, service := newService()
	if view := service.Connect(profiles.ConnectRequest{Name: "gone"}); view.Problem != "no profile gone" {
		t.Errorf("the connect returned %+v", view)
	}
}

func TestAConnectAfterADropOpensTheConnection(t *testing.T) {
	useConfigFile(t)
	workspace, service := newService(buildSQLiteProfile(t, "shop"))
	defer closeAll(workspace)
	service.DropConnect()
	view := service.Connect(profiles.ConnectRequest{Name: "shop", Typed: true})
	if view.Dropped || view.ConnectionID == 0 {
		t.Fatalf("a connect after the drop returned %+v", view)
	}
	if workspace.CountConnections() != 1 {
		t.Errorf("the workspace holds %d connections", workspace.CountConnections())
	}
}

// gatedAdapter opens SQLite sessions once the test releases each open, and reports each
// close of a session it opened.
type gatedAdapter struct {
	db.Adapter
	entered chan struct{}
	release chan struct{}
	closed  chan struct{}
}

func newGatedService(listed ...cfg.Profile) (*app.Workspace, *profiles.Service, gatedAdapter) {
	adapters := engines.CreateAdapters()
	gated := gatedAdapter{
		Adapter: adapters[core.EngineSqlite], entered: make(chan struct{}, 1),
		release: make(chan struct{}), closed: make(chan struct{}, 4),
	}
	adapters[core.EngineSqlite] = gated
	workspace := app.NewWorkspace()
	workspace.SetConfig(cfg.LoadedConfig{Profiles: listed})
	return workspace, profiles.NewService(workspace, adapters), gated
}

func (adapter gatedAdapter) Connect(ctx context.Context, profile cfg.Profile, password string) (db.Session, error) {
	adapter.entered <- struct{}{}
	<-adapter.release
	session, err := adapter.Adapter.Connect(ctx, profile, password)
	if err != nil {
		return nil, err
	}
	return closeSignal{Session: session, closed: adapter.closed}, nil
}

type closeSignal struct {
	db.Session
	closed chan struct{}
}

func (session closeSignal) Close() error {
	session.closed <- struct{}{}
	return session.Session.Close()
}

func waitForClose(t *testing.T, gated gatedAdapter) {
	t.Helper()
	select {
	case <-gated.closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the session of the dropped connect stays open")
	}
}

func TestADropDuringAConnectClosesItsSession(t *testing.T) {
	useConfigFile(t)
	workspace, service, gated := newGatedService(buildSQLiteProfile(t, "shop"))
	defer closeAll(workspace)
	answered := make(chan profiles.ConnectView, 1)
	go func() { answered <- service.Connect(profiles.ConnectRequest{Name: "shop", Typed: true}) }()
	<-gated.entered
	service.DropConnect()
	close(gated.release)

	if view := <-answered; !view.Dropped || view.ConnectionID != 0 {
		t.Fatalf("the dropped connect returned %+v", view)
	}
	waitForClose(t, gated)
	if workspace.CountConnections() != 0 {
		t.Errorf("the workspace holds %d connections", workspace.CountConnections())
	}
}

func TestANewerConnectDropsTheConnectThatRuns(t *testing.T) {
	useConfigFile(t)
	workspace, service, gated := newGatedService(buildSQLiteProfile(t, "shop"), buildSQLiteProfile(t, "notes"))
	defer closeAll(workspace)
	older := make(chan profiles.ConnectView, 1)
	go func() { older <- service.Connect(profiles.ConnectRequest{Name: "shop", Typed: true}) }()
	<-gated.entered
	newer := make(chan profiles.ConnectView, 1)
	go func() { newer <- service.Connect(profiles.ConnectRequest{Name: "notes", Typed: true}) }()
	gated.release <- struct{}{}
	if view := <-older; !view.Dropped {
		t.Fatalf("the older connect returned %+v", view)
	}
	waitForClose(t, gated)
	<-gated.entered
	gated.release <- struct{}{}
	view := <-newer
	if view.Dropped || view.ConnectionID == 0 {
		t.Fatalf("the newer connect returned %+v", view)
	}
	if connection, _, found := workspace.FindConnection(view.ConnectionID); !found ||
		connection.Profile().Name != "notes" || workspace.CountConnections() != 1 {
		t.Errorf("the workspace holds %d connections", workspace.CountConnections())
	}
}

// A front end that holds the lock of every connection drops a connect whose connection it
// already locked.
func TestADropWhileTheNewConnectionIsLockedReturns(t *testing.T) {
	useConfigFile(t)
	workspace, service := newService(buildSQLiteProfile(t, "shop"))
	defer closeAll(workspace)
	dropped := make(chan struct{})
	var once sync.Once
	defer workspace.Subscribe(func(event app.Event) {
		if _, changed := event.(app.ConnectionsChanged); !changed {
			return
		}
		for _, connection := range workspace.ListConnections() {
			once.Do(func() {
				connection.Lock()
				service.DropConnect()
				connection.Unlock()
				close(dropped)
			})
		}
	})()
	view := service.Connect(profiles.ConnectRequest{Name: "shop", Typed: true})
	select {
	case <-dropped:
	case <-time.After(5 * time.Second):
		t.Fatal("DropConnect waits behind the connect")
	}
	if view.Dropped != (workspace.CountConnections() == 0) {
		t.Errorf("the connect returned %+v with %d connections", view, workspace.CountConnections())
	}
}

func TestDropConnectionClosesALateConnection(t *testing.T) {
	useConfigFile(t)
	workspace, service, gated := newGatedService(buildSQLiteProfile(t, "shop"))
	close(gated.release)
	view := service.Connect(profiles.ConnectRequest{Name: "shop", Typed: true})
	if view.ConnectionID == 0 {
		t.Fatalf("the connect returned %+v", view)
	}
	service.DropConnection(view.ConnectionID)
	waitForClose(t, gated)
	if workspace.CountConnections() != 0 {
		t.Errorf("the workspace holds %d connections", workspace.CountConnections())
	}
}

// The password reaches the keyring only once the server took it, and the profile is written
// back as one that reads the keyring.
func TestATypedPasswordReachesTheKeyringAndTheConfigFile(t *testing.T) {
	useMockKeyring(t)
	configPath := useConfigFile(t)
	workspace, service := newService(buildSQLiteProfile(t, "shop"))
	defer closeAll(workspace)

	view := service.Connect(profiles.ConnectRequest{Name: "shop", Password: "hunter2", Typed: true, Keep: true})
	if view.ConnectionID == 0 {
		t.Fatalf("the connect returned %+v", view)
	}
	password, found, err := secret.FindPassword("shop")
	if err != nil || !found || password != "hunter2" {
		t.Fatalf("the keyring answered %q, found=%v, err=%v", password, found, err)
	}
	if listed, _ := workspace.FindProfile("shop"); listed.Auth != cfg.AuthKeyring {
		t.Errorf("the profile now reads %q", listed.Auth)
	}
	written, readErr := os.ReadFile(configPath)
	if readErr != nil || !strings.Contains(string(written), `auth = "keyring"`) {
		t.Errorf("the config file reads %q, %v", written, readErr)
	}
}

func TestATypedPasswordStaysOutOfTheKeyringWithoutKeep(t *testing.T) {
	useMockKeyring(t)
	useConfigFile(t)
	workspace, service := newService(buildSQLiteProfile(t, "shop"))
	defer closeAll(workspace)

	service.Connect(profiles.ConnectRequest{Name: "shop", Password: "hunter2", Typed: true})
	if _, found, _ := secret.FindPassword("shop"); found {
		t.Error("the keyring holds a password the user did not ask it to keep")
	}
}

// A connection that is in no file keeps the keyring as its source in memory, and the
// question of the quit writes it without a password.
func TestATypedPasswordOfAnUnsavedConnectionMarksItForTheKeyring(t *testing.T) {
	useMockKeyring(t)
	useConfigFile(t)
	profile := buildSQLiteProfile(t, "from-the-command-line")
	profile.InConfigFile = false
	workspace, service := newService(profile)
	defer closeAll(workspace)

	service.Connect(profiles.ConnectRequest{Name: profile.Name, Password: "hunter2", Typed: true, Keep: true})

	if _, found, _ := secret.FindPassword(profile.Name); !found {
		t.Fatal("the keyring does not hold the password")
	}
	unsaved := workspace.ListUnsavedProfiles()
	if len(unsaved) != 1 || unsaved[0].Auth != cfg.AuthKeyring || unsaved[0].Password != "" {
		t.Errorf("the connection would be written as %+v", unsaved)
	}
}

func TestSaveProfileWritesTheFormAndKeepsTheProfile(t *testing.T) {
	configPath := useConfigFile(t)
	workspace, service := newService()
	form := service.NewProfileForm()
	fields := cfg.ApplyFieldChange(form.Fields, "engine", string(core.EngineSqlite))
	fields = cfg.ApplyFieldChange(fields, "name", "notes")
	fields = cfg.ApplyFieldChange(fields, "database", filepath.Join(t.TempDir(), "notes.db"))

	saved := service.SaveProfile(profiles.FormRequest{Fields: fields})
	if saved.Error != "" || saved.Name != "notes" {
		t.Fatalf("the save returned %+v", saved)
	}
	if listed, found := workspace.FindProfile("notes"); !found || !listed.InConfigFile {
		t.Errorf("the picker holds %+v, %v", listed, found)
	}
	if written, err := os.ReadFile(configPath); err != nil || !strings.Contains(string(written), "[profile.notes]") {
		t.Errorf("the config file holds %q, %v", written, err)
	}
}

func TestSaveProfileRefusesANameAnotherProfileHolds(t *testing.T) {
	useConfigFile(t)
	held := buildSQLiteProfile(t, "shop")
	_, service := newService(held, buildSQLiteProfile(t, "notes"))
	form := service.EditProfileForm("notes")
	fields := cfg.ApplyFieldChange(form.Fields, "name", "shop")

	saved := service.SaveProfile(profiles.FormRequest{Fields: fields, Editing: "notes"})
	if saved.Field != "name" || saved.Error != "another connection is named shop" {
		t.Errorf("the save returned %+v", saved)
	}
}

func TestCopyProfileFormNamesACopy(t *testing.T) {
	_, service := newService(buildSQLiteProfile(t, "shop"))
	form := service.CopyProfileForm("shop")
	if form.Copying != "shop" || cfg.ReadField(form.Fields, "name") != "shop-copy" {
		t.Errorf("the form is %+v", form)
	}
}

func TestDeleteProfileAsksAndRemovesTheProfile(t *testing.T) {
	useMockKeyring(t)
	useConfigFile(t)
	profile := buildSQLiteProfile(t, "shop")
	if err := cfg.SaveProfileToFile(profile, "", cfg.ResolveConfigPath()); err != nil {
		t.Fatal(err)
	}
	workspace, service := newService(profile)

	asked := service.DeleteProfile("shop")
	if asked.Question == nil || !asked.Question.Destructive {
		t.Fatalf("the delete returned %+v", asked)
	}
	if kept := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerNo}); kept.Done {
		t.Fatalf("no deleted the profile: %+v", kept)
	}
	asked = service.DeleteProfile("shop")
	deleted := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})
	if !deleted.Done || len(workspace.ListProfiles()) != 0 {
		t.Errorf("the answer returned %+v with %v", deleted, workspace.ListProfiles())
	}
	if profiles := cfg.LoadConfig(cfg.ResolveConfigPath()).Profiles; len(profiles) != 0 {
		t.Errorf("the file holds %v", profiles)
	}
}

func TestDeleteProfileCancelledKeepsTheProfile(t *testing.T) {
	useConfigFile(t)
	profile := buildSQLiteProfile(t, "shop")
	if err := cfg.SaveProfileToFile(profile, "", cfg.ResolveConfigPath()); err != nil {
		t.Fatal(err)
	}
	workspace, service := newService(profile)
	asked := service.DeleteProfile("shop")
	if asked.Question == nil {
		t.Fatalf("the delete returned %+v", asked)
	}
	if kept := workspace.Answer(asked.Question.ID, app.Answer{}); kept.Done || kept.Problem != "" {
		t.Fatalf("the cancel returned %+v", kept)
	}
	if _, found := workspace.FindProfile("shop"); !found {
		t.Error("the cancel removed the profile from the picker")
	}
	if profiles := cfg.LoadConfig(cfg.ResolveConfigPath()).Profiles; len(profiles) != 1 {
		t.Errorf("the file holds %v", profiles)
	}
}

func buildTestForm(t *testing.T, service *profiles.Service, name string) []cfg.FormField {
	t.Helper()
	fields := cfg.ApplyFieldChange(service.NewProfileForm().Fields, "engine", string(core.EngineSqlite))
	fields = cfg.ApplyFieldChange(fields, "name", name)
	return cfg.ApplyFieldChange(fields, "database", buildSQLiteProfile(t, name).Database)
}

func TestTestProfileConnectsAndDescribesTheServer(t *testing.T) {
	_, service := newService()
	tested := service.TestProfile(profiles.FormRequest{Fields: buildTestForm(t, service, "notes")}, "", false)
	if tested.Problem != "" || tested.ServerVersion == "" || tested.Notice == "" {
		t.Errorf("the test returned %+v", tested)
	}
}

func TestTestProfileAsksForThePasswordOnlyTheUserHas(t *testing.T) {
	_, service := newService()
	fields := cfg.ApplyFieldChange(service.NewProfileForm().Fields, "engine", string(core.EnginePostgres))
	fields = cfg.ApplyFieldChange(fields, "name", "shop")
	fields = cfg.ApplyFieldChange(fields, "host", "db.internal")
	fields = cfg.ApplyFieldChange(fields, "database", "shop")
	fields = cfg.ApplyFieldChange(fields, "user", "reader")
	fields = cfg.ApplyFieldChange(fields, "auth", string(cfg.AuthPrompt))
	tested := service.TestProfile(profiles.FormRequest{Fields: fields}, "", false)
	if !tested.NeedsPassword || tested.Profile == nil || tested.Profile.Name != "shop" {
		t.Errorf("the test returned %+v", tested)
	}
}

func TestTestProfileNamesTheFieldOfAProblem(t *testing.T) {
	_, service := newService()
	fields := cfg.ApplyFieldChange(buildTestForm(t, service, "notes"), "color", "not a colour")
	tested := service.TestProfile(profiles.FormRequest{Fields: fields}, "", false)
	if tested.Field != "color" || tested.Problem == "" {
		t.Errorf("the test returned %+v", tested)
	}
}

func useSecretStore(workspace *app.Workspace, command string) {
	loaded := workspace.ReadConfig()
	loaded.Secrets = []cfg.SecretSource{{Name: "vault", Command: command}}
	workspace.SetConfig(loaded)
}

func buildSecretForm(t *testing.T, service *profiles.Service) []cfg.FormField {
	t.Helper()
	fields := cfg.ApplyFieldChange(buildTestForm(t, service, "notes"), "auth", string(cfg.AuthSecret))
	fields = cfg.ApplyFieldChange(fields, "secret", "vault")
	return cfg.ApplyFieldChange(fields, "secretRef", "notes")
}

func TestTestProfileReadsThePasswordOfASecretStore(t *testing.T) {
	workspace, service := newService()
	useSecretStore(workspace, "echo {{ref}}")
	tested := service.TestProfile(profiles.FormRequest{Fields: buildSecretForm(t, service)}, "", false)
	if tested.Problem != "" || tested.Notice == "" {
		t.Errorf("the test returned %+v", tested)
	}
}

func TestTestProfileReportsAFailedSecretStore(t *testing.T) {
	workspace, service := newService()
	useSecretStore(workspace, "false {{ref}}")
	tested := service.TestProfile(profiles.FormRequest{Fields: buildSecretForm(t, service)}, "", false)
	if tested.Problem == "" || tested.Notice != "" {
		t.Errorf("the test returned %+v", tested)
	}
}

func TestTestProfileReportsAMissingSecretStore(t *testing.T) {
	_, service := newService()
	tested := service.TestProfile(profiles.FormRequest{Fields: buildSecretForm(t, service)}, "", false)
	if tested.Problem == "" || tested.Notice != "" {
		t.Errorf("the test returned %+v", tested)
	}
}

func TestDeleteProfileRefusesAProfileOfAProjectFile(t *testing.T) {
	profile := buildSQLiteProfile(t, "shop")
	profile.InConfigFile, profile.ProjectFile = false, "/work/.masume.toml"
	_, service := newService(profile)
	if asked := service.DeleteProfile("shop"); asked.Question != nil || asked.Problem == "" {
		t.Errorf("the delete returned %+v", asked)
	}
}
