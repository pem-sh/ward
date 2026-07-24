// SPDX-License-Identifier: FSL-1.1-ALv2

package config

import (
	"log/slog"
	"testing"

	"github.com/pem-sh/ward/internal/blob"
)

// setEnv points the required variables at harmless values and lets t.Setenv
// unset everything again when the test ends.
func setRequired(t *testing.T) {
	t.Helper()
	t.Setenv("WARD_DATABASE_URL", "postgres://localhost/ward")
	t.Setenv("WARD_S3_BUCKET", "ward-snapshots")
}

func TestLoadDefaults(t *testing.T) {
	setRequired(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ListenAddr != ":8080" {
		t.Errorf("ListenAddr = %q, want :8080", cfg.ListenAddr)
	}
	if cfg.DatabaseURL != "postgres://localhost/ward" {
		t.Errorf("DatabaseURL = %q", cfg.DatabaseURL)
	}
	if cfg.S3.Bucket != "ward-snapshots" {
		t.Errorf("S3.Bucket = %q", cfg.S3.Bucket)
	}
}

func TestLoadReadsS3Prefix(t *testing.T) {
	setRequired(t)
	t.Setenv("WARD_LISTEN_ADDR", ":9090")
	t.Setenv("WARD_S3_ENDPOINT", "http://seaweedfs:8333")
	t.Setenv("WARD_S3_REGION", "us-west-2")
	t.Setenv("WARD_S3_CHECKSUMS", blob.ChecksumsWhenSupported)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ListenAddr != ":9090" {
		t.Errorf("ListenAddr = %q, want :9090", cfg.ListenAddr)
	}

	bc := cfg.BlobConfig()
	if bc.Endpoint != "http://seaweedfs:8333" {
		t.Errorf("BlobConfig.Endpoint = %q", bc.Endpoint)
	}
	if bc.Region != "us-west-2" {
		t.Errorf("BlobConfig.Region = %q", bc.Region)
	}
	if bc.Checksums != blob.ChecksumsWhenSupported {
		t.Errorf("BlobConfig.Checksums = %q", bc.Checksums)
	}
}

func TestLoadMissingRequired(t *testing.T) {
	// Only DATABASE_URL is set; WARD_S3_BUCKET is required and absent.
	t.Setenv("WARD_DATABASE_URL", "postgres://localhost/ward")

	if _, err := Load(); err == nil {
		t.Fatal("Load succeeded with WARD_S3_BUCKET unset, want error")
	}
}

func TestLoadInvalidChecksums(t *testing.T) {
	setRequired(t)
	t.Setenv("WARD_S3_CHECKSUMS", "sometimes")

	if _, err := Load(); err == nil {
		t.Fatal("Load succeeded with invalid WARD_S3_CHECKSUMS, want error")
	}
}

func TestLoadDefaultsLogLevelToInfo(t *testing.T) {
	setRequired(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.LogLevel != slog.LevelInfo {
		t.Errorf("LogLevel = %v, want %v", cfg.LogLevel, slog.LevelInfo)
	}
}

func TestLoadParsesLogLevel(t *testing.T) {
	// slog's own parser is case-insensitive; confirm we inherit that rather
	// than forcing operators to remember a casing convention.
	for _, tc := range []struct {
		env  string
		want slog.Level
	}{
		{"debug", slog.LevelDebug},
		{"INFO", slog.LevelInfo},
		{"Warn", slog.LevelWarn},
		{"error", slog.LevelError},
	} {
		t.Run(tc.env, func(t *testing.T) {
			setRequired(t)
			t.Setenv("WARD_LOG_LEVEL", tc.env)

			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.LogLevel != tc.want {
				t.Errorf("LogLevel = %v, want %v", cfg.LogLevel, tc.want)
			}
		})
	}
}

func TestLoadInvalidLogLevel(t *testing.T) {
	setRequired(t)
	t.Setenv("WARD_LOG_LEVEL", "bogus")

	if _, err := Load(); err == nil {
		t.Fatal("Load succeeded with invalid WARD_LOG_LEVEL, want error")
	}
}
