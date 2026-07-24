// SPDX-License-Identifier: Apache-2.0

package license

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// repoRoot is two levels up from test/license.
const repoRoot = "../.."

// licensesDir holds the license texts themselves. REUSE tooling treats it
// specially and so does this check: the Apache text is not itself Apache
// licensed.
const licensesDir = "LICENSES/"

func TestGlobToRegexp(t *testing.T) {
	tests := []struct {
		name  string
		glob  string
		match []string
		miss  []string
	}{
		{
			name:  "double star crosses directories",
			glob:  "internal/server/**",
			match: []string{"internal/server/auth.go", "internal/server/sub/deep/file.go"},
			miss:  []string{"internal/serverx/auth.go", "cmd/internal/server/auth.go"},
		},
		{
			name:  "single star stops at a slash",
			glob:  "*.md",
			match: []string{"README.md", "LICENSING.md"},
			miss:  []string{"docs/plan.md", "a/b/c.md"},
		},
		{
			name:  "literal path matches only itself",
			glob:  "Dockerfile",
			match: []string{"Dockerfile"},
			miss:  []string{"Dockerfile.dev", "deploy/Dockerfile"},
		},
		{
			name:  "star mid-pattern",
			glob:  "internal/store/queries/*.sql",
			match: []string{"internal/store/queries/insert_account.sql"},
			miss:  []string{"internal/store/queries/nested/x.sql", "internal/store/queries/x.go"},
		},
		{
			name:  "dots are literal, not any-character",
			glob:  ".golangci.yml",
			match: []string{".golangci.yml"},
			miss:  []string{"xgolangci.yml"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			re, err := globToRegexp(tt.glob)
			if err != nil {
				t.Fatalf("globToRegexp(%q): %v", tt.glob, err)
			}
			for _, path := range tt.match {
				if !re.MatchString(path) {
					t.Errorf("glob %q should match %q, pattern was %s", tt.glob, path, re)
				}
			}
			for _, path := range tt.miss {
				if re.MatchString(path) {
					t.Errorf("glob %q should not match %q, pattern was %s", tt.glob, path, re)
				}
			}
		})
	}
}

func TestGlobToRegexpRejectsEscapes(t *testing.T) {
	if _, err := globToRegexp(`weird\*name`); err == nil {
		t.Fatal("expected an error for an escaped glob, got none")
	}
}

// The fixtures below contain SPDX tags as data. REUSE-Ignore markers keep
// `reuse lint` from reading them as this file's own license declaration.
//
// REUSE-IgnoreStart

func TestHeaderLicense(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{
			name:    "go header",
			content: "// SPDX-License-Identifier: Apache-2.0\n\npackage main\n",
			want:    "Apache-2.0",
		},
		{
			name:    "sql header",
			content: "-- SPDX-License-Identifier: FSL-1.1-ALv2\n\nSELECT 1;\n",
			want:    "FSL-1.1-ALv2",
		},
		{
			name:    "below a build constraint",
			content: "//go:build e2e\n\n// SPDX-License-Identifier: Apache-2.0\n\npackage e2e\n",
			want:    "Apache-2.0",
		},
		{
			name:    "no header",
			content: "package main\n",
			want:    "",
		},
		{
			name:    "too far down the file to be a header",
			content: strings.Repeat("// filler\n", headerScanLimit) + "// SPDX-License-Identifier: Apache-2.0\n",
			want:    "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := HeaderLicense([]byte(tt.content)); got != tt.want {
				t.Errorf("HeaderLicense() = %q, want %q", got, tt.want)
			}
		})
	}
}

// REUSE-IgnoreEnd

func TestLicenseForRejectsOverlappingGlobs(t *testing.T) {
	first, err := globToRegexp("internal/**")
	if err != nil {
		t.Fatal(err)
	}
	second, err := globToRegexp("**/config.go")
	if err != nil {
		t.Fatal(err)
	}
	rules := Rules{
		{Glob: "internal/**", License: "FSL-1.1-ALv2", pattern: first},
		{Glob: "**/config.go", License: "Apache-2.0", pattern: second},
	}

	if _, err := rules.LicenseFor("internal/config/config.go"); err == nil {
		t.Fatal("expected overlapping globs to be an error, got none")
	}
}

// TestEveryFileIsLicensed is the check the whole package exists for: every
// tracked file falls under exactly one REUSE.toml glob, and every file that can
// carry a header carries one that agrees.
func TestEveryFileIsLicensed(t *testing.T) {
	rules, err := LoadRules(filepath.Join(repoRoot, "REUSE.toml"))
	if err != nil {
		t.Fatalf("load REUSE.toml: %v", err)
	}

	for _, path := range trackedFiles(t) {
		if strings.HasPrefix(path, licensesDir) {
			continue
		}

		t.Run(path, func(t *testing.T) {
			want, err := rules.LicenseFor(path)
			if err != nil {
				t.Fatalf("%v\n\nAdd this path to a glob in REUSE.toml.", err)
			}
			if !NeedsHeader(path) {
				return
			}

			got, err := HeaderLicenseOf(filepath.Join(repoRoot, path))
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			switch got {
			case want:
			case "":
				t.Errorf("no %s header; REUSE.toml puts this file under %s", SPDXTag, want)
			default:
				t.Errorf("header says %s but REUSE.toml puts this file under %s", got, want)
			}
		})
	}
}

// TestRootLicenseMatchesLicensesDir guards a deliberate duplication: the REUSE
// spec wants license texts in LICENSES/, and GitHub only reads a root LICENSE
// when labelling the repository, so the FSL text lives in both places.
func TestRootLicenseMatchesLicensesDir(t *testing.T) {
	root, err := os.ReadFile(filepath.Join(repoRoot, "LICENSE"))
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := os.ReadFile(filepath.Join(repoRoot, licensesDir, "FSL-1.1-ALv2.txt"))
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(root, canonical) {
		t.Errorf("LICENSE and %sFSL-1.1-ALv2.txt have drifted apart; they must hold the same text", licensesDir)
	}
}

// trackedFiles lists the repository's tracked files. Asking git rather than
// walking the tree keeps build output and other ignored files out of the check,
// and matches what "every file in the repo" means to anyone reading it.
func trackedFiles(t *testing.T) []string {
	t.Helper()

	cmd := exec.Command("git", "ls-files", "-z")
	cmd.Dir = repoRoot
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}

	var files []string
	for _, path := range strings.Split(string(out), "\x00") {
		if path == "" {
			continue
		}
		// Submodules and deleted-but-staged paths list without a file behind
		// them; a license check has nothing to say about those.
		if info, err := os.Stat(filepath.Join(repoRoot, path)); err != nil || info.IsDir() {
			continue
		}
		files = append(files, path)
	}

	if len(files) == 0 {
		t.Fatal("git ls-files returned nothing; the check would pass vacuously")
	}
	return files
}
