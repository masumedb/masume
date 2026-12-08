// Package profiles lists the profiles of the picker, opens connections on them, and edits,
// tests, saves and deletes them with the profile form.
package profiles

import (
	"errors"
	"strings"
	"sync"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/applog"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/db/engines"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/hist"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/secret"
	"github.com/masumedb/masume/internal/task"
)

// Service lists, opens and edits the profiles of the workspace.
type Service struct {
	workspace *app.Workspace
	adapters  engines.Adapters

	mu sync.Mutex
	// attempt counts the connects. A connect that ends after a newer connect started, or
	// after DropConnect, is closed again.
	attempt int
	// writePlan is the write plan of every opened profile where it is set, and undoRows the
	// undo row limit of an opened profile with a limit of 0 where it is above 0.
	writePlan cfg.WritePlan
	undoRows  int
}

// NewService returns the profiles service of a workspace, which opens sessions with the
// adapters.
func NewService(workspace *app.Workspace, adapters engines.Adapters) *Service {
	return &Service{workspace: workspace, adapters: adapters}
}

// SetWriteDefaults sets the write plan of every opened profile, where the plan is set, and
// the undo row limit of an opened profile with a limit of 0, where undoRows is above 0.
func (service *Service) SetWriteDefaults(plan cfg.WritePlan, undoRows int) {
	service.mu.Lock()
	defer service.mu.Unlock()
	service.writePlan, service.undoRows = plan, undoRows
}

// ProfileRowView is one profile of the picker.
type ProfileRowView struct {
	Name        string `json:"name"`
	Engine      string `json:"engine"`
	Target      string `json:"target"`
	Environment string `json:"environment"`
	Group       string `json:"group"`
	Description string `json:"description"`
	ReadOnly    bool   `json:"readOnly"`
	Color       string `json:"color"`
	Icon        string `json:"icon"`
}

// PickerRowView is one row of the picker: a group header, or a profile.
type PickerRowView struct {
	// Group is the path of a group header, and empty for a profile row.
	Group string `json:"group"`
	// Name is the last level of the path of a group.
	Name    string          `json:"name"`
	Depth   int             `json:"depth"`
	Count   int             `json:"count"`
	Folded  bool            `json:"folded"`
	Profile *ProfileRowView `json:"profile"`
}

// PickerView is the path of the config file, the profiles that match the filter, the rows of
// the picker and the problems of the config files.
type PickerView struct {
	Path     string           `json:"path"`
	Profiles []ProfileRowView `json:"profiles"`
	Rows     []PickerRowView  `json:"rows"`
	Problems []string         `json:"problems"`
}

// ReloadPicker reads the config files again and returns the profiles that match the filter.
// Each group level lists its profiles first, then its subgroups by name. Folded is the paths
// of the folded groups; a filter shows every group open.
func (service *Service) ReloadPicker(filter string, folded []string) PickerView {
	loaded := service.workspace.ReloadConfig()
	problems := []string{}
	for _, problem := range loaded.Problems {
		problems = append(problems, problem.Describe())
	}
	applog.RecordConfigProblems(problems)
	view := PickerView{
		Path: cfg.ResolveConfigPath(), Profiles: []ProfileRowView{}, Rows: []PickerRowView{}, Problems: problems,
	}
	term := strings.TrimSpace(filter)
	foldedGroups := map[string]bool{}
	if term == "" {
		for _, group := range folded {
			foldedGroups[group] = true
		}
	}
	kept := present.KeepMatchingRows(loaded.Profiles, term, present.DescribeProfileRow)
	for _, row := range present.BuildPickerRows(kept, foldedGroups) {
		if row.IsGroup() {
			view.Rows = append(view.Rows, PickerRowView{
				Group: row.Group, Name: row.Group[strings.LastIndex(row.Group, "/")+1:], Depth: row.Depth,
				Count: row.Count, Folded: foldedGroups[row.Group],
			})
			continue
		}
		listed := buildProfileRow(row.Profile)
		view.Profiles = append(view.Profiles, listed)
		view.Rows = append(view.Rows, PickerRowView{Depth: row.Depth, Profile: &listed})
	}
	return view
}

func buildProfileRow(profile cfg.Profile) ProfileRowView {
	environment := string(profile.Environment)
	if environment == "" {
		environment = string(cfg.EnvironmentDev)
	}
	return ProfileRowView{
		Name: profile.Name, Engine: string(profile.Engine), Target: cfg.DescribeProfileTarget(profile),
		Environment: environment, Group: cfg.NormalizeGroup(profile.Group), Description: profile.Description,
		ReadOnly: profile.AccessMode == cfg.AccessReadOnly, Color: profile.Color, Icon: profile.Icon,
	}
}

// ConnectRequest is a connect to the profile of a name. Typed is true for a password the
// user typed, which may be empty; Keep saves a typed password in the keyring.
type ConnectRequest struct {
	Name     string `json:"name"`
	Password string `json:"password"`
	Typed    bool   `json:"typed"`
	Keep     bool   `json:"keep"`
}

// ConnectView is the answer of a connect: the ID of the opened connection, the problem, or
// the ask for the password. Restored is true where the connection opened with the tabs its
// profile was left with, and Dropped is true for a connect that a newer connect or
// DropConnect replaced.
type ConnectView struct {
	ConnectionID  int    `json:"connectionId"`
	Problem       string `json:"problem"`
	NeedsPassword bool   `json:"needsPassword"`
	Keyring       bool   `json:"keyring"`
	Restored      bool   `json:"restored"`
	Dropped       bool   `json:"dropped"`
}

// Connect opens the profile of a name and adds the connection to the workspace. A profile
// that asks the user for its password returns the ask until the request carries a typed
// password. The connection opens with the tabs its profile was left with, and keeps a typed
// password in the keyring where the request asks for it.
func (service *Service) Connect(request ConnectRequest) ConnectView {
	service.mu.Lock()
	service.attempt++
	attempt := service.attempt
	writePlan, undoRows := service.writePlan, service.undoRows
	service.mu.Unlock()

	profile, found := service.workspace.FindProfile(request.Name)
	if !found {
		return ConnectView{Problem: format.NoProfile + request.Name}
	}
	profile, err := cfg.ApplySecretCommand(profile, service.workspace.ReadConfig().Secrets)
	if err != nil {
		return ConnectView{Problem: db.DescribeError(err)}
	}
	password := request.Password
	if !request.Typed {
		if cfg.NeedsPasswordPrompt(profile) {
			return ConnectView{NeedsPassword: true, Keyring: secret.IsAvailable()}
		}
		resolved, resolveErr := cfg.ResolveProfilePassword(profile)
		if resolveErr != nil {
			return ConnectView{Problem: resolveErr.Error()}
		}
		password = resolved
	}
	if writePlan != "" {
		profile.WritePlan = writePlan
	}
	if profile.UndoRows == 0 && undoRows > 0 {
		profile.UndoRows = undoRows
	}

	connected := task.Connect(service.adapters, profile, password)
	if !service.isCurrent(attempt) {
		if connected.Session != nil {
			go task.CloseConnection(connected.Session, connected.PreConnect)
		}
		return ConnectView{Dropped: true}
	}
	if connected.Problem != "" {
		return ConnectView{Problem: connected.Problem}
	}
	connection := app.NewConnection(connected.Session, connected.PreConnect,
		service.workspace.ReadConfig().Settings.HideSystemSchemas)
	connection.OpenTabSession = connected.OpenTabSession
	connection.OpenDatabase = connected.OpenDatabase
	opened := connection.Profile()
	kept := keptPassword{}
	if request.Keep && request.Typed && request.Password != "" {
		kept = service.keepTypedPassword(opened, request.Password)
	}
	saved, restoreProblem := service.findSavedTabs(opened.Name)

	service.mu.Lock()
	if attempt != service.attempt {
		service.mu.Unlock()
		go task.CloseConnection(connected.Session, connected.PreConnect)
		return ConnectView{Dropped: true}
	}
	id := service.workspace.AddConnection(connection)
	service.mu.Unlock()
	service.recordUnsavedProfile(opened)

	connection.Lock()
	restored := len(saved.Tabs) > 0
	if restored {
		connection.RestoreTabs(saved, connection.ComposeRelationPreview)
	}
	switch {
	case restoreProblem != "":
		connection.ShowError(restoreProblem)
	case kept.problem != "":
		connection.ShowError(kept.problem)
	case kept.notice != "":
		connection.Show(kept.notice)
	}
	connection.Unlock()

	if !service.isCurrent(attempt) {
		service.closeConnection(id)
		return ConnectView{Dropped: true}
	}
	return ConnectView{ConnectionID: id, Restored: restored}
}

func (service *Service) isCurrent(attempt int) bool {
	service.mu.Lock()
	defer service.mu.Unlock()
	return attempt == service.attempt
}

// DropConnect closes the connection of a connect that has not ended once it ends.
func (service *Service) DropConnect() {
	service.mu.Lock()
	defer service.mu.Unlock()
	service.attempt++
}

// DropConnection closes a connection that Connect opened after the user left the wait for
// it.
func (service *Service) DropConnection(connectionID int) {
	service.closeConnection(connectionID)
}

func (service *Service) closeConnection(connectionID int) {
	connection, found := service.workspace.RemoveConnection(connectionID)
	if !found {
		return
	}
	connection.Lock()
	session, preConnect := connection.Session, connection.PreConnect
	tabSessions := connection.TakeTabSessions()
	connection.StopRuns()
	connection.StopExport()
	connection.StopImport()
	connection.StopDump()
	connection.Chat.Stopped()
	connection.Unlock()
	go task.CloseConnection(session, preConnect, tabSessions...)
}

// keptPassword is the notice of a password kept in the keyring, or the problem that kept it
// out.
type keptPassword struct {
	notice  string
	problem string
}

// keepTypedPassword saves a typed password in the keyring and makes the keyring the password
// source of the profile. A profile a file holds is written back to the config file of the
// user.
func (service *Service) keepTypedPassword(profile cfg.Profile, password string) keptPassword {
	if err := secret.SavePassword(profile.Name, password); err != nil {
		return keptPassword{problem: err.Error()}
	}
	profile.Auth = cfg.AuthKeyring
	profile.Password = ""
	if profile.IsInAFile() {
		if err := cfg.SaveProfileToFile(profile, profile.Name, cfg.ResolveConfigPath()); err != nil {
			return keptPassword{problem: err.Error()}
		}
		profile.InConfigFile, profile.ProjectFile = true, ""
		service.workspace.KeepProfile(profile.Name, profile)
		service.workspace.DropUnsavedProfile(profile.Name)
		return keptPassword{notice: format.DescribePasswordKept(profile.Name)}
	}
	service.workspace.KeepProfile(profile.Name, profile)
	service.workspace.ReplaceUnsavedProfile(profile.Name, profile)
	return keptPassword{notice: format.DescribePasswordKept(profile.Name)}
}

// recordUnsavedProfile keeps a profile in use that no config file holds. One that was opened
// twice is kept one time.
func (service *Service) recordUnsavedProfile(profile cfg.Profile) {
	if profile.IsInAFile() {
		return
	}
	for _, held := range service.workspace.ListUnsavedProfiles() {
		if held.Name == profile.Name {
			return
		}
	}
	service.workspace.KeepUnsavedProfile(profile)
}

// findSavedTabs reads the tabs the profile of a name was left with, or the problem of the
// read.
func (service *Service) findSavedTabs(name string) (hist.SavedWorkspace, string) {
	history := service.workspace.FindHistory()
	if history == nil {
		return hist.SavedWorkspace{}, ""
	}
	saved, held, err := history.FindWorkspace(name)
	if err != nil {
		return hist.SavedWorkspace{}, format.TabsNotRestored + err.Error()
	}
	if !held {
		return hist.SavedWorkspace{}, ""
	}
	return saved, ""
}

// FormView is the profile form: its fields, the keys of the shown ones of the engine first,
// the name of the profile it edits or copies, and the problem that kept it from opening.
type FormView struct {
	Fields []cfg.FormField `json:"fields"`
	Shown  []string        `json:"shown"`
	Error  string          `json:"error"`
	// Editing is the name of the profile the form edits, and empty for a new one.
	Editing string `json:"editing"`
	// Copying is the name of the profile the form copies, and empty for any other form.
	Copying string `json:"copying"`
}

func buildFormView(fields []cfg.FormField) FormView {
	view := FormView{Fields: []cfg.FormField{}, Shown: []string{}}
	for _, field := range fields {
		if field.Choices == nil {
			field.Choices = []string{}
		}
		view.Fields = append(view.Fields, field)
	}
	for _, field := range cfg.FindShownFields(fields) {
		view.Shown = append(view.Shown, field.Key)
	}
	return view
}

func (service *Service) listSecretStoreNames() []string {
	return cfg.ListSecretSourceNames(service.workspace.ReadConfig().Secrets)
}

// NewProfileForm returns the form of a new profile.
func (service *Service) NewProfileForm() FormView {
	return buildFormView(cfg.BuildFormFields(cfg.Profile{}, false, service.listSecretStoreNames()))
}

// EditProfileForm returns the form of the profile of a name.
func (service *Service) EditProfileForm(name string) FormView {
	profile, found := service.workspace.FindProfile(name)
	if !found {
		return FormView{Fields: []cfg.FormField{}, Shown: []string{}, Error: format.NoConnectionNamed + name}
	}
	view := buildFormView(cfg.BuildFormFields(profile, true, service.listSecretStoreNames()))
	view.Editing = name
	return view
}

// CopyProfileForm returns the form of a copy of the profile of a name, under a name no other
// profile holds.
func (service *Service) CopyProfileForm(name string) FormView {
	profile, found := service.workspace.FindProfile(name)
	if !found {
		return FormView{Fields: []cfg.FormField{}, Shown: []string{}, Error: format.NoConnectionNamed + name}
	}
	copied := task.BuildProfileCopy(profile, service.workspace.ListProfiles())
	view := buildFormView(cfg.BuildFormFields(copied, true, service.listSecretStoreNames()))
	view.Copying = name
	return view
}

// ChangeFormField writes one field of the form, and follows a change of the engine.
func (service *Service) ChangeFormField(fields []cfg.FormField, key, value string) FormView {
	return buildFormView(cfg.ApplyFieldChange(fields, key, value))
}

// FormRequest is the fields of the profile form, and the name of the profile the form edits
// or copies.
type FormRequest struct {
	Fields  []cfg.FormField `json:"fields"`
	Editing string          `json:"editing"`
	Copying string          `json:"copying"`
}

// buildProfile returns the profile the form describes.
func (service *Service) buildProfile(request FormRequest) (cfg.Profile, error) {
	source := request.Editing
	if request.Copying != "" {
		source = request.Copying
	}
	held := cfg.Profile{}
	if source != "" {
		held, _ = service.workspace.FindProfile(source)
	}
	return cfg.BuildProfileFromFields(request.Fields, held, source != "")
}

// TestView is the answer of a test of the form: the server version and the notice of a test
// that connected, the problem and the field it is about, or the ask for the password with the
// profile it is for.
type TestView struct {
	ServerVersion string          `json:"serverVersion"`
	Notice        string          `json:"notice"`
	Problem       string          `json:"problem"`
	Field         string          `json:"field"`
	NeedsPassword bool            `json:"needsPassword"`
	Profile       *ProfileRowView `json:"profile"`
}

// TestProfile opens the profile the form describes and closes it again. A profile that asks
// the user for its password returns the ask until the request carries a typed password.
func (service *Service) TestProfile(request FormRequest, password string, typed bool) TestView {
	profile, err := service.buildProfile(request)
	if err == nil {
		profile, err = cfg.ApplySecretCommand(profile, service.workspace.ReadConfig().Secrets)
	}
	if err != nil {
		return describeTestProblem(err)
	}
	if !typed {
		if cfg.NeedsPasswordPrompt(profile) {
			asked := buildProfileRow(profile)
			return TestView{NeedsPassword: true, Profile: &asked}
		}
		resolved, resolveErr := cfg.ResolveProfilePassword(profile)
		if resolveErr != nil {
			return describeTestProblem(resolveErr)
		}
		password = resolved
	}
	version, problem := task.TestProfile(service.adapters, profile, password)
	if problem != "" {
		return TestView{Problem: problem}
	}
	return TestView{ServerVersion: version, Notice: format.DescribeConnectionTest(string(profile.Engine), version)}
}

func describeTestProblem(err error) TestView {
	var problem cfg.FormError
	if errors.As(err, &problem) {
		return TestView{Problem: problem.Reason, Field: problem.Field}
	}
	return TestView{Problem: db.DescribeError(err)}
}

// SaveView is the answer of a save of the form: the saved profile name and a problem after
// the profile was written, or the problem and the field it is about.
type SaveView struct {
	Name   string `json:"name"`
	Error  string `json:"error"`
	Field  string `json:"field"`
	Notice string `json:"notice"`
}

// SaveProfile writes the profile the form describes to the config file of the user, in
// place of the profile it edits, or as a copy. The picker then holds the saved profile, and
// the quit no longer asks about it.
func (service *Service) SaveProfile(request FormRequest) SaveView {
	profile, err := service.buildProfile(request)
	if err != nil {
		return describeSaveProblem(err)
	}
	profiles := service.workspace.ListProfiles()
	secrets := service.workspace.ReadConfig().Secrets
	history := service.workspace.FindHistory()
	var saved task.ProfileSaved
	if request.Copying != "" {
		saved = task.SaveProfileCopy(profile, request.Copying, profiles, secrets, history)
	} else {
		saved = task.SaveProfile(profile, request.Editing, profiles, secrets, history)
	}
	if saved.FormProblem != nil {
		return describeSaveProblem(saved.FormProblem)
	}
	if saved.Problem != "" {
		return SaveView{Error: saved.Problem}
	}
	replacing := ""
	if request.Copying == "" {
		replacing = request.Editing
	}
	service.workspace.KeepProfile(replacing, saved.Profile)
	service.workspace.DropUnsavedProfile(replacing)
	service.workspace.DropUnsavedProfile(saved.Profile.Name)
	return SaveView{Name: saved.Profile.Name, Notice: saved.Notice}
}

func describeSaveProblem(err error) SaveView {
	var problem cfg.FormError
	if errors.As(err, &problem) {
		return SaveView{Error: problem.Reason, Field: problem.Field}
	}
	return SaveView{Error: db.DescribeError(err)}
}

// DeleteProfile asks before it removes the profile of a name from the config file of the
// user, with its keyring item. A profile of a project file is refused.
func (service *Service) DeleteProfile(name string) app.Outcome {
	profile, found := service.workspace.FindProfile(name)
	if !found {
		return app.Outcome{Problem: format.NoConnectionNamed + name}
	}
	if problem := task.FindDeleteProblem(profile); problem != "" {
		return app.Outcome{Problem: problem}
	}
	return service.workspace.Ask(0, app.Question{
		Kind: app.ConfirmQuestion, Title: format.DeleteConnectionTitle,
		Body: task.DescribeDeleteQuestion(profile), Destructive: true,
		Choices: []app.QuestionChoice{{ID: app.AnswerYes}, {ID: app.AnswerNo}},
	}, func(answer app.Answer) app.Outcome {
		if answer.Choice != app.AnswerYes {
			return app.Outcome{}
		}
		problem, notice := task.DeleteProfile(profile)
		if problem != "" {
			return app.Outcome{Problem: problem}
		}
		service.workspace.DropProfile(profile.Name)
		service.workspace.DropUnsavedProfile(profile.Name)
		return app.Outcome{Notice: notice, Done: true}
	})
}
