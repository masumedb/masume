package task

import (
	"context"
	"slices"
	"strconv"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/db/engines"
	"github.com/masumedb/masume/internal/hist"
	"github.com/masumedb/masume/internal/secret"
)

// ProfileSaved is what a save of the connection form did. FormProblem is a problem of a
// field of the form, Problem the failure of the write, and Notice a problem after the
// profile was written.
type ProfileSaved struct {
	Profile     cfg.Profile
	FormProblem error
	Problem     string
	Notice      string
}

// SaveProfile writes a profile of the connection form to the config file of the user. It
// reads the secret command, refuses a name another connection of the file holds, keeps the
// password out of the file, carries the keyring item of a renamed profile, and forgets the
// tabs kept under a name that now opens another target. Replacing is the name of the profile
// the form edits, and empty for a new one.
func SaveProfile(
	profile cfg.Profile, replacing string, profiles []cfg.Profile, secrets []cfg.SecretSource,
	log *hist.Store,
) ProfileSaved {
	return saveProfile(profile, replacing, "", profiles, secrets, log)
}

// SaveProfileCopy writes the form of a duplicate as a new profile. Copying is the name of the
// profile the form copies. A copy with auth = "keyring" gets its own keyring item, with the
// password of the item of the copied profile, which stays as it is.
func SaveProfileCopy(
	profile cfg.Profile, copying string, profiles []cfg.Profile, secrets []cfg.SecretSource,
	log *hist.Store,
) ProfileSaved {
	return saveProfile(profile, "", copying, profiles, secrets, log)
}

func saveProfile(
	profile cfg.Profile, replacing, copying string, profiles []cfg.Profile,
	secrets []cfg.SecretSource, log *hist.Store,
) ProfileSaved {
	profile, err := cfg.ApplySecretCommand(profile, secrets)
	if err != nil {
		return ProfileSaved{FormProblem: err}
	}
	if taken := FindProfileNameTaken(profiles, profile.Name, replacing); taken != "" {
		return ProfileSaved{FormProblem: cfg.FormError{Reason: taken, Field: "name"}}
	}
	// Passwords use the keyring when available.
	typed := profile.Password != ""
	profile, keyringErr := KeepPasswordOutOfTheFile(profile)
	if keyringErr != nil {
		return ProfileSaved{Problem: keyringErr.Error()}
	}
	if writeErr := cfg.SaveProfileToFile(profile, replacing, cfg.ResolveConfigPath()); writeErr != nil {
		return ProfileSaved{Problem: writeErr.Error()}
	}
	saved := ProfileSaved{}
	// The keyring holds one item per profile name. A rename carries the item with it.
	if moveErr := movePasswordToNewName(replacing, profile, typed); moveErr != nil {
		saved.Notice = moveErr.Error()
	}
	if !typed && profile.Auth == cfg.AuthKeyring {
		if copyErr := copyKeyringPassword(copying, profile.Name); copyErr != nil {
			saved.Notice = copyErr.Error()
		}
	}
	profile.InConfigFile = true
	// The config file of the user now holds it, so the project file no longer provides it.
	profile.ProjectFile = ""
	if problem := forgetStateOfAnotherTarget(profiles, log, replacing, profile); problem != "" {
		saved.Notice = problem
	}
	saved.Profile = profile
	return saved
}

// FindProfileNameTaken returns why this name cannot be saved: another connection of the
// config file holds it. A profile of a project file keeps its name, and the one saved here
// stands in front of it.
func FindProfileNameTaken(profiles []cfg.Profile, name, replacing string) string {
	for _, held := range profiles {
		if !held.InConfigFile || held.Name != name || held.Name == replacing {
			continue
		}
		return "another connection is named " + name
	}
	return ""
}

// KeepPasswordOutOfTheFile returns the profile as it is written to the config file, which
// never carries a password. A password the connection holds goes to the keyring where the
// machine has one; without a keyring the profile asks the user on the next connection.
func KeepPasswordOutOfTheFile(profile cfg.Profile) (cfg.Profile, error) {
	if profile.Password == "" {
		return profile, nil
	}
	password := profile.Password
	profile.Password = ""
	if !secret.IsAvailable() {
		profile.Auth = cfg.AuthPrompt
		return profile, nil
	}
	if err := secret.SavePassword(profile.Name, password); err != nil {
		profile.Auth = cfg.AuthPrompt
		return profile, err
	}
	profile.Auth = cfg.AuthKeyring
	return profile, nil
}

// movePasswordToNewName carries the keyring password of a renamed profile to its new name
// and removes the item under the old name. A password typed into the form is already saved
// under the new name, and is kept.
func movePasswordToNewName(replacing string, profile cfg.Profile, typed bool) error {
	if replacing == "" || replacing == profile.Name || !secret.IsAvailable() {
		return nil
	}
	if !typed && profile.Auth == cfg.AuthKeyring {
		if err := copyKeyringPassword(replacing, profile.Name); err != nil {
			return err
		}
	}
	return secret.DeletePassword(replacing)
}

// copyKeyringPassword writes the keyring password of one profile name under another. A name
// the keyring holds no password for copies nothing.
func copyKeyringPassword(from, to string) error {
	if from == "" || from == to || !secret.IsAvailable() {
		return nil
	}
	password, found, err := secret.FindPassword(from)
	if err != nil || !found {
		return err
	}
	return secret.SavePassword(to, password)
}

// BuildProfileCopy returns the profile under a name no other profile holds, as the form of a
// duplicate opens it. The copy belongs to the config file of the user.
func BuildProfileCopy(profile cfg.Profile, profiles []cfg.Profile) cfg.Profile {
	profile.Name = BuildProfileCopyName(profiles, profile.Name)
	profile.InConfigFile = false
	profile.ProjectFile = ""
	return profile
}

// BuildProfileCopyName returns name-copy, or name-copy2, name-copy3 and up where a profile
// holds that name.
func BuildProfileCopyName(profiles []cfg.Profile, name string) string {
	taken := func(candidate string) bool {
		return slices.ContainsFunc(profiles, func(held cfg.Profile) bool { return held.Name == candidate })
	}
	candidate := name + "-copy"
	for count := 2; taken(candidate); count++ {
		candidate = name + "-copy" + strconv.Itoa(count)
	}
	return candidate
}

// forgetStateOfAnotherTarget drops the tabs, the object tree, the favourites and the visited
// schemas kept under a name that now opens another engine or another database. The stored
// names are the schemas and the tables of the server the name opened before, and the new one
// holds none of them. It reads the list of profiles before the save replaces the profile in
// it, and returns the problem that stopped it.
func forgetStateOfAnotherTarget(
	profiles []cfg.Profile, log *hist.Store, replacing string, saved cfg.Profile,
) string {
	if log == nil {
		return ""
	}
	for _, name := range []string{replacing, saved.Name} {
		if name == "" {
			continue
		}
		at := findProfileIndex(profiles, name)
		if at < 0 || !opensAnotherTarget(profiles[at], saved) {
			continue
		}
		if err := log.ForgetProfileState(name); err != nil {
			return err.Error()
		}
	}
	return ""
}

// findProfileIndex returns the place of the profile of that name, or -1.
func findProfileIndex(profiles []cfg.Profile, name string) int {
	for at, held := range profiles {
		if held.Name == name {
			return at
		}
	}
	return -1
}

// opensAnotherTarget is true where the two profiles read their objects out of different
// places: another engine, or another database of an engine that opens one database.
func opensAnotherTarget(before, after cfg.Profile) bool {
	if before.Engine != after.Engine {
		return true
	}
	return core.NeedsDatabase(after.Engine) && before.Database != after.Database
}

// FindDeleteProblem returns why a profile cannot be deleted, and nothing where it can.
func FindDeleteProblem(profile cfg.Profile) string {
	// A connection of the project file is removed by editing that file, which the whole
	// team shares. The config file of the user does not hold it.
	if profile.ProjectFile != "" {
		return profile.Name + " comes from " + profile.ProjectFile
	}
	return ""
}

// DeleteProfile removes a profile from the config file of the user, and its keyring item
// with it. Problem is why it was not removed, and Notice a problem after it was.
func DeleteProfile(profile cfg.Profile) (string, string) {
	if err := cfg.RemoveProfileFromFile(profile.Name, cfg.ResolveConfigPath()); err != nil {
		return err.Error(), ""
	}
	// The password of the profile goes with it, so the keyring keeps no secret for a
	// connection that is gone.
	if err := secret.DeletePassword(profile.Name); err != nil {
		return "", err.Error()
	}
	return "", ""
}

// DescribeDeleteQuestion returns the body of the question before a profile is deleted.
func DescribeDeleteQuestion(profile cfg.Profile) string {
	return "Remove \"" + profile.Name + "\" from the config file?\n\n" + cfg.DescribeProfileTarget(profile)
}

// TestProfile opens a profile and closes it again, and returns the server version, or the
// problem that stopped the open. The pre-connect command and the SSH tunnel open for the test
// and close with it.
func TestProfile(adapters engines.Adapters, profile cfg.Profile, password string) (string, string) {
	dialed, preConnect, err := cfg.StartPreConnect(profile)
	if err != nil {
		return "", err.Error()
	}
	defer preConnect.Stop()

	ctx, stop := context.WithTimeout(context.Background(), ConnectTimeout)
	defer stop()

	session, err := adapters.Open(ctx, dialed, password)
	if err != nil {
		return "", db.DescribeError(err)
	}
	version := session.Describe().ServerVersion
	_ = session.Close()
	return version, ""
}
