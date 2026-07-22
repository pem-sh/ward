// SPDX-License-Identifier: Apache-2.0

package clientconfig

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadReturnsDefaultsWhenNothingIsSet(t *testing.T) {
	t.Setenv("WARD_CONFIG_DIR", t.TempDir())
	t.Setenv("WARD_API_KEY", "")
	t.Setenv("WARD_SERVER", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ServerURL != DefaultServerURL {
		t.Fatalf("ServerURL = %q, want %q", cfg.ServerURL, DefaultServerURL)
	}
	if cfg.Credential != "" {
		t.Fatalf("Credential = %q, want empty", cfg.Credential)
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WARD_CONFIG_DIR", dir)
	t.Setenv("WARD_API_KEY", "")
	t.Setenv("WARD_SERVER", "")

	if err := SaveCredential("ward_0123456789abcdef_secret"); err != nil {
		t.Fatalf("SaveCredential: %v", err)
	}
	if err := SaveServerURL("https://api.example.com"); err != nil {
		t.Fatalf("SaveServerURL: %v", err)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Credential != "ward_0123456789abcdef_secret" {
		t.Fatalf("Credential = %q, want the saved value", cfg.Credential)
	}
	if cfg.ServerURL != "https://api.example.com" {
		t.Fatalf("ServerURL = %q, want the saved value", cfg.ServerURL)
	}
}

func TestCredentialFileIsNotWorldReadable(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WARD_CONFIG_DIR", dir)

	if err := SaveCredential("ward_0123456789abcdef_secret"); err != nil {
		t.Fatalf("SaveCredential: %v", err)
	}

	info, err := os.Stat(filepath.Join(dir, "credentials"))
	if err != nil {
		t.Fatalf("stat credentials: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("permissions = %04o, want 0600", perm)
	}
}

func TestEnvironmentOverridesFiles(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WARD_CONFIG_DIR", dir)
	t.Setenv("WARD_API_KEY", "")
	t.Setenv("WARD_SERVER", "")

	if err := SaveCredential("from-file"); err != nil {
		t.Fatalf("SaveCredential: %v", err)
	}
	if err := SaveServerURL("https://file.example.com"); err != nil {
		t.Fatalf("SaveServerURL: %v", err)
	}

	t.Setenv("WARD_API_KEY", "from-env")
	t.Setenv("WARD_SERVER", "https://env.example.com")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Credential != "from-env" {
		t.Fatalf("Credential = %q, want the environment value", cfg.Credential)
	}
	if cfg.ServerURL != "https://env.example.com" {
		t.Fatalf("ServerURL = %q, want the environment value", cfg.ServerURL)
	}
}
