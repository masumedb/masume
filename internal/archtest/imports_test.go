// Package archtest checks the import rules of docs/architecture.md.
package archtest

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const modulePath = "github.com/masumedb/masume"

var uiToolkitPrefixes = []string{"charm.land/", "github.com/charmbracelet/"}

var operationsPackages = []string{
	"internal/task", "internal/writeplan", "internal/schemadiff", "internal/resultdiff",
	"internal/dump", "internal/load", "internal/datasearch", "internal/hist",
	"internal/chatrun", "internal/ai", "internal/agent", "internal/mcp",
}

func isWithin(packagePath, root string) bool {
	return packagePath == root || strings.HasPrefix(packagePath, root+"/")
}

func isTerminalUI(packagePath string) bool { return isWithin(packagePath, "internal/tui") }

func isFrontEnd(packagePath string) bool {
	return isTerminalUI(packagePath)
}

func isOperations(packagePath string) bool {
	return slices.ContainsFunc(operationsPackages, func(root string) bool {
		return isWithin(packagePath, root)
	})
}

func isUIToolkit(packagePath string) bool {
	return slices.ContainsFunc(uiToolkitPrefixes, func(prefix string) bool {
		return strings.HasPrefix(packagePath, prefix)
	})
}

// findBrokenRules returns the rules of docs/architecture.md that an import breaks.
func findBrokenRules(importer, imported string) []int {
	broken := []int{}
	if strings.HasPrefix(importer, "internal/") && !isFrontEnd(importer) && isUIToolkit(imported) {
		broken = append(broken, 1)
	}
	if strings.HasPrefix(importer, "internal/") && !isTerminalUI(importer) && isTerminalUI(imported) {
		broken = append(broken, 2)
	}
	if isOperations(importer) && (isWithin(imported, "internal/app") || imported == "internal/keymap") {
		broken = append(broken, 3)
	}
	if isFrontEnd(importer) && isOperations(imported) {
		broken = append(broken, 4)
	}
	return broken
}

func trimModulePath(packagePath string) string {
	if packagePath == modulePath {
		return "."
	}
	return strings.TrimPrefix(packagePath, modulePath+"/")
}

// readRootImports returns the imports of every package of the root module, test files left
// out, by package.
func readRootImports(t *testing.T) map[string][]string {
	t.Helper()
	command := exec.Command("go", "list", "-tags", "integration", "-json=ImportPath,Imports", "./...")
	command.Dir = filepath.Join("..", "..")
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, stderr.String())
	}
	imports := map[string][]string{}
	decoder := json.NewDecoder(bytes.NewReader(output))
	for {
		var listed struct {
			ImportPath string
			Imports    []string
		}
		if err := decoder.Decode(&listed); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatalf("go list output: %v", err)
		}
		importer := trimModulePath(listed.ImportPath)
		for _, imported := range listed.Imports {
			imports[importer] = append(imports[importer], trimModulePath(imported))
		}
	}
	return imports
}

func TestImportsFollowTheArchitectureRules(t *testing.T) {
	imports := readRootImports(t)
	if len(imports["internal/app"]) == 0 {
		t.Fatal("go list returned no imports for internal/app")
	}

	for importer, imported := range imports {
		for _, target := range imported {
			for _, rule := range findBrokenRules(importer, target) {
				t.Errorf("rule %d: %s imports %s", rule, importer, target)
			}
		}
	}
}
