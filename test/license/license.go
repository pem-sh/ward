// SPDX-License-Identifier: Apache-2.0

// Package license reads REUSE.toml and reports which license each file in the
// repository falls under.
//
// ward ships two licenses from one repo (see LICENSING.md), and the split is
// only real if something checks it. REUSE.toml is the map; this package turns
// that map into something a test can assert against, so a new file with no
// header — or a client file wearing a server header — fails CI instead of
// quietly shipping under the wrong terms.
package license

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
)

// SPDXTag is the header line the REUSE specification defines. Both the Go
// (`//`) and SQL (`--`) comment forms end in this same text.
//
// The REUSE-Ignore markers stop `reuse lint` from reading the literal below as
// this file's own license declaration.
//
// REUSE-IgnoreStart
const SPDXTag = "SPDX-License-Identifier:"

// REUSE-IgnoreEnd

// headerScanLimit caps how far into a file we look for the SPDX tag. Headers
// live at the top; scanning further would let a stray mention deep in a file
// pass as a license declaration.
const headerScanLimit = 20

// Rule is one path glob from REUSE.toml paired with the license it declares.
type Rule struct {
	Glob    string
	License string

	pattern *regexp.Regexp
}

// Matches reports whether path — slash-separated and relative to the repo
// root — falls under this rule.
func (r Rule) Matches(path string) bool {
	return r.pattern.MatchString(path)
}

// Rules is the ordered set of licensing rules declared by REUSE.toml.
type Rules []Rule

// LicenseFor returns the license declared for path. It returns an error when
// no rule covers the path, and when more than one does: overlapping globs mean
// the file's license depends on which rule you read first, which is exactly the
// ambiguity this check exists to prevent.
func (rs Rules) LicenseFor(path string) (string, error) {
	var matched []Rule
	for _, r := range rs {
		if r.Matches(path) {
			matched = append(matched, r)
		}
	}

	switch len(matched) {
	case 0:
		return "", fmt.Errorf("no REUSE.toml glob covers %q", path)
	case 1:
		return matched[0].License, nil
	default:
		globs := make([]string, 0, len(matched))
		for _, r := range matched {
			globs = append(globs, fmt.Sprintf("%s (%s)", r.Glob, r.License))
		}
		return "", fmt.Errorf("%q is covered by %d overlapping REUSE.toml globs: %s",
			path, len(matched), strings.Join(globs, ", "))
	}
}

// reuseFile mirrors the subset of the REUSE.toml schema this check needs.
type reuseFile struct {
	Version     int          `toml:"version"`
	Annotations []annotation `toml:"annotations"`
}

type annotation struct {
	Path    stringList `toml:"path"`
	License string     `toml:"SPDX-License-Identifier"`
}

// stringList accepts REUSE.toml's `path`, which the spec allows to be either a
// single string or a list of them.
type stringList []string

func (s *stringList) UnmarshalTOML(v any) error {
	switch value := v.(type) {
	case string:
		*s = stringList{value}
	case []any:
		list := make(stringList, 0, len(value))
		for _, item := range value {
			str, ok := item.(string)
			if !ok {
				return fmt.Errorf("path entry %v is %T, want string", item, item)
			}
			list = append(list, str)
		}
		*s = list
	default:
		return fmt.Errorf("path is %T, want string or list of strings", v)
	}
	return nil
}

// LoadRules parses REUSE.toml at path into the license rules it declares.
//
// Annotations that carry no SPDX-License-Identifier are skipped: the repo-wide
// copyright annotation is one of those, and treating it as a license rule would
// make every file match two rules.
func LoadRules(path string) (Rules, error) {
	var parsed reuseFile
	if _, err := toml.DecodeFile(path, &parsed); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if parsed.Version != 1 {
		return nil, fmt.Errorf("%s declares version %d, this check understands version 1", path, parsed.Version)
	}

	var rules Rules
	for _, a := range parsed.Annotations {
		if a.License == "" {
			continue
		}
		for _, glob := range a.Path {
			pattern, err := globToRegexp(glob)
			if err != nil {
				return nil, fmt.Errorf("glob %q: %w", glob, err)
			}
			rules = append(rules, Rule{Glob: glob, License: a.License, pattern: pattern})
		}
	}
	if len(rules) == 0 {
		return nil, fmt.Errorf("%s declares no licenses", path)
	}
	return rules, nil
}

// globToRegexp converts a REUSE path glob into an anchored regular expression.
//
// The spec gives `**` everything-including-slashes and `*` everything-but, so
// `docs/**` reaches nested files while `*.md` stays at the root.
func globToRegexp(glob string) (*regexp.Regexp, error) {
	if strings.Contains(glob, `\`) {
		return nil, fmt.Errorf("escaped globs are not supported")
	}

	var b, literal strings.Builder
	// Literal runs are quoted whole rather than character by character, so
	// multi-byte characters survive the trip.
	flush := func() {
		if literal.Len() > 0 {
			b.WriteString(regexp.QuoteMeta(literal.String()))
			literal.Reset()
		}
	}

	b.WriteString("^")
	for i := 0; i < len(glob); {
		switch {
		case strings.HasPrefix(glob[i:], "**"):
			flush()
			b.WriteString(".*")
			i += 2
		case glob[i] == '*':
			flush()
			b.WriteString("[^/]*")
			i++
		default:
			literal.WriteByte(glob[i])
			i++
		}
	}
	flush()
	b.WriteString("$")

	return regexp.Compile(b.String())
}

// NeedsHeader reports whether a file's own comment header must also state its
// license. Go and SQL both take comments, so they carry the tag and travel
// self-describing; formats that cannot (JSON, images) rely on REUSE.toml alone.
func NeedsHeader(path string) bool {
	switch filepath.Ext(path) {
	case ".go", ".sql":
		return true
	default:
		return false
	}
}

// HeaderLicense returns the SPDX license identifier declared in the file's
// header, or "" when there is none.
func HeaderLicense(content []byte) string {
	scanner := bufio.NewScanner(bytes.NewReader(content))
	for line := 0; line < headerScanLimit && scanner.Scan(); line++ {
		_, tag, found := strings.Cut(scanner.Text(), SPDXTag)
		if found {
			return strings.TrimSpace(tag)
		}
	}
	return ""
}

// HeaderLicenseOf reads path and returns the license its header declares.
func HeaderLicenseOf(path string) (string, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return HeaderLicense(content), nil
}
