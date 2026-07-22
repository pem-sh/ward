// SPDX-License-Identifier: Apache-2.0

// Package clientconfig locates and reads the ward CLI's on-disk state.
package clientconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// DefaultServerURL is where the CLI looks when nothing else is configured.
// P1 runs against the local compose stack; this changes when the hosted
// service is deployed.
const DefaultServerURL = "http://localhost:8080"

const (
	credentialFile = "credentials"
	configFile     = "config.json"
)

// Config is the effective client configuration after applying precedence.
type Config struct {
	ServerURL  string
	Credential string
}

// fileConfig is the on-disk shape of config.json.
type fileConfig struct {
	ServerURL string `json:"server_url,omitempty"`
}

// Dir returns the ward configuration directory, creating nothing.
func Dir() (string, error) {
	if dir := os.Getenv("WARD_CONFIG_DIR"); dir != "" {
		return dir, nil
	}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "ward"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("clientconfig: locate home directory: %w", err)
	}
	return filepath.Join(home, ".config", "ward"), nil
}

// Load resolves configuration from the environment and the config directory.
// Environment variables win so that agents and CI need no files at all.
func Load() (Config, error) {
	dir, err := Dir()
	if err != nil {
		return Config{}, err
	}

	cfg := Config{ServerURL: DefaultServerURL}

	var onDisk fileConfig
	raw, err := os.ReadFile(filepath.Join(dir, configFile))
	switch {
	case err == nil:
		if err := json.Unmarshal(raw, &onDisk); err != nil {
			return Config{}, fmt.Errorf("clientconfig: parse %s: %w", configFile, err)
		}
		if onDisk.ServerURL != "" {
			cfg.ServerURL = onDisk.ServerURL
		}
	case errors.Is(err, fs.ErrNotExist):
		// Fine — no config file yet.
	default:
		return Config{}, fmt.Errorf("clientconfig: read %s: %w", configFile, err)
	}

	credential, err := os.ReadFile(filepath.Join(dir, credentialFile))
	switch {
	case err == nil:
		cfg.Credential = strings.TrimSpace(string(credential))
	case errors.Is(err, fs.ErrNotExist):
		// Fine — not signed up yet.
	default:
		return Config{}, fmt.Errorf("clientconfig: read %s: %w", credentialFile, err)
	}

	if v := os.Getenv("WARD_SERVER"); v != "" {
		cfg.ServerURL = v
	}
	if v := os.Getenv("WARD_API_KEY"); v != "" {
		cfg.Credential = v
	}

	return cfg, nil
}

// SaveCredential writes the machine credential with owner-only permissions.
func SaveCredential(credential string) error {
	dir, err := ensureDir()
	if err != nil {
		return err
	}
	path := filepath.Join(dir, credentialFile)
	if err := os.WriteFile(path, []byte(credential+"\n"), 0o600); err != nil {
		return fmt.Errorf("clientconfig: write %s: %w", path, err)
	}
	// WriteFile does not narrow the permissions of a file that already
	// exists, so set them explicitly.
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("clientconfig: chmod %s: %w", path, err)
	}
	return nil
}

// SaveServerURL persists the server URL to config.json.
func SaveServerURL(url string) error {
	dir, err := ensureDir()
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(fileConfig{ServerURL: url}, "", "  ")
	if err != nil {
		return fmt.Errorf("clientconfig: encode config: %w", err)
	}
	path := filepath.Join(dir, configFile)
	if err := os.WriteFile(path, append(raw, '\n'), 0o600); err != nil {
		return fmt.Errorf("clientconfig: write %s: %w", path, err)
	}
	return nil
}

func ensureDir() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("clientconfig: create %s: %w", dir, err)
	}
	return dir, nil
}
