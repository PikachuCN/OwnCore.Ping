package version

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var semverPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

func TestDefaultVersionMatchesRepoFiles(t *testing.T) {
	if !semverPattern.MatchString(Default) {
		t.Fatalf("version.Default = %q, want valid MAJOR.MINOR.PATCH semver", Default)
	}

	repoRoot := filepath.Clean(filepath.Join("..", ".."))

	versionBytes, err := os.ReadFile(filepath.Join(repoRoot, "VERSION"))
	if err != nil {
		t.Fatalf("read root VERSION file: %v", err)
	}
	fileVersion := strings.TrimSpace(string(versionBytes))
	if fileVersion != Default {
		t.Fatalf("root VERSION = %q, want %q (run scripts/bump-version sync)", fileVersion, Default)
	}

	pkgBytes, err := os.ReadFile(filepath.Join(repoRoot, "frontend", "package.json"))
	if err != nil {
		t.Fatalf("read frontend/package.json: %v", err)
	}
	var pkg struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(pkgBytes, &pkg); err != nil {
		t.Fatalf("parse frontend/package.json: %v", err)
	}
	if strings.TrimSpace(pkg.Version) != Default {
		t.Fatalf("frontend/package.json version = %q, want %q (run scripts/bump-version sync)", pkg.Version, Default)
	}
}
