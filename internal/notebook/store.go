package notebook

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/masumedb/masume/internal/core"
)

// Origin is where a notebook file is kept.
type Origin string

// The three places a notebook comes from.
const (
	// OriginProject is the directory beside the project file, shared through git.
	OriginProject Origin = "project"
	// OriginPersonal is the state directory, beside the history file.
	OriginPersonal Origin = "personal"
	// OriginExtra is a directory the config file adds.
	OriginExtra Origin = "extra"
)

// projectDirectory is the notebook directory inside a project.
var projectDirectory = filepath.Join(".masume", "notebooks")

// stateDirectory is the notebook directory of one user.
const stateDirectory = "notebooks"

// Entry is one notebook the picker lists.
type Entry struct {
	Name   string
	Path   string
	Origin Origin
	Title  string
	Cells  int
	// The cells whose fence asks for a write confirmation.
	Writes    int
	ChangedAt time.Time
}

// ResolveProjectDirectory returns the notebook directory of the project file.
func ResolveProjectDirectory(projectFile string) string {
	if projectFile == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(projectFile), projectDirectory)
}

// ResolvePersonalDirectory returns the notebook directory of the user.
func ResolvePersonalDirectory() string {
	return core.ResolveStatePath(stateDirectory)
}

// ResolvePath returns the path of a notebook of that name in that directory.
func ResolvePath(directory, name string) string {
	return filepath.Join(directory, BuildSlug(name)+FileSuffix)
}

// ReadName returns the name of the notebook a path holds.
func ReadName(path string) string {
	base := filepath.Base(path)
	if trimmed, held := strings.CutSuffix(base, FileSuffix); held {
		return trimmed
	}
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// ResolveOrigin returns where a path is kept.
func ResolveOrigin(projectFile, path string) Origin {
	directory := filepath.Dir(path)
	if project := ResolveProjectDirectory(projectFile); project != "" && directory == project {
		return OriginProject
	}
	if directory == ResolvePersonalDirectory() {
		return OriginPersonal
	}
	return OriginExtra
}

// ResolveSaveDirectory returns the directory a notebook of a plain name is written to.
func ResolveSaveDirectory(projectFile string) string {
	if project := ResolveProjectDirectory(projectFile); project != "" {
		return project
	}
	return ResolvePersonalDirectory()
}

// ResolveWrittenPath reads a typed name as a name or as a path.
func ResolveWrittenPath(projectFile, written string) string {
	expanded := core.ExpandHomePath(written)
	if strings.ContainsRune(expanded, filepath.Separator) {
		if !strings.HasSuffix(expanded, FileSuffix) {
			expanded += FileSuffix
		}
		return expanded
	}
	return ResolvePath(ResolveSaveDirectory(projectFile), written)
}
