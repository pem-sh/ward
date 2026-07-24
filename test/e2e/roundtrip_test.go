// SPDX-License-Identifier: Apache-2.0

//go:build e2e

// Package e2e proves the full ward round trip against a running stack.
//
// Run it with `make e2e`, which brings up docker compose first. It shells out
// to the real ward binary rather than calling packages directly — the point
// is to exercise what a user actually runs.
package e2e

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const serverURL = "http://localhost:8080"

// runWard executes the ward binary with an isolated config directory so the
// test never reads or writes a developer's real credentials.
func runWard(t *testing.T, binary, configDir string, args ...string) string {
	t.Helper()

	cmd := exec.Command(binary, args...)
	cmd.Env = append(os.Environ(),
		"WARD_CONFIG_DIR="+configDir,
		"WARD_SERVER="+serverURL,
		"WARD_API_KEY=", // never inherit a real credential
	)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		t.Fatalf("ward %s failed: %v\nstdout: %s\nstderr: %s",
			strings.Join(args, " "), err, stdout.String(), stderr.String())
	}
	return stdout.String()
}

func buildWard(t *testing.T) string {
	t.Helper()

	binary := filepath.Join(t.TempDir(), "ward")
	build := exec.Command("go", "build", "-o", binary, "../../cmd/ward")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build ward: %v\n%s", err, out)
	}
	return binary
}

// TestSignupBackupRestoreRoundTrip is P1's exit criterion.
func TestSignupBackupRestoreRoundTrip(t *testing.T) {
	binary := buildWard(t)
	configDir := t.TempDir()

	source := filepath.Join(t.TempDir(), "precious.txt")
	want := []byte("the bytes that must survive\n")
	if err := os.WriteFile(source, want, 0o644); err != nil {
		t.Fatalf("write source file: %v", err)
	}

	signupOut := runWard(t, binary, configDir, "signup", "--email", "e2e@example.com")
	if !strings.Contains(signupOut, "Account created") {
		t.Fatalf("signup output = %q, want a confirmation", signupOut)
	}

	credential, err := os.ReadFile(filepath.Join(configDir, "credentials"))
	if err != nil {
		t.Fatalf("read stored credential: %v", err)
	}
	if !strings.HasPrefix(string(credential), "ward_") {
		t.Fatalf("stored credential = %q, want a ward_ prefix", credential)
	}

	backupOut := runWard(t, binary, configDir, "backup", source)
	if !strings.Contains(backupOut, "snapshot ") {
		t.Fatalf("backup output = %q, want a snapshot id", backupOut)
	}

	restoreDir := t.TempDir()
	runWard(t, binary, configDir, "restore", "--out", restoreDir)

	got, err := os.ReadFile(filepath.Join(restoreDir, "precious.txt"))
	if err != nil {
		t.Fatalf("read restored file: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("restored %q, want %q", got, want)
	}
}

// TestUnauthenticatedBackupFails proves the credential is actually required.
func TestUnauthenticatedBackupFails(t *testing.T) {
	binary := buildWard(t)
	configDir := t.TempDir() // no signup, so no credential

	source := filepath.Join(t.TempDir(), "precious.txt")
	if err := os.WriteFile(source, []byte("x"), 0o644); err != nil {
		t.Fatalf("write source file: %v", err)
	}

	cmd := exec.Command(binary, "backup", source)
	cmd.Env = append(os.Environ(),
		"WARD_CONFIG_DIR="+configDir,
		"WARD_SERVER="+serverURL,
		"WARD_API_KEY=",
	)
	if err := cmd.Run(); err == nil {
		t.Fatal("backup succeeded without a credential")
	}
}
