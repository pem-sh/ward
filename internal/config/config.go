// SPDX-License-Identifier: FSL-1.1-ALv2

// Package config centralizes every environment variable the server reads.
//
// The server calls Load exactly once at startup. Load reads the environment,
// applies defaults, validates the result, and either returns a fully-valid
// Config or an error. If it returns an error the server must stop; if it
// returns a Config the configuration is known-good and nothing downstream
// needs to re-check the environment.
package config

import (
	"fmt"
	"log/slog"

	"github.com/caarlos0/env/v11"

	"github.com/pem-sh/ward/internal/blob"
)

// Config is the server's fully-resolved configuration.
//
// Struct tags map each field to an environment variable. caarlos0/env handles
// the parsing, so richer types (ints, bools, durations, slices, JSON) can be
// added later as plain fields with the right type — no extra plumbing in main.
type Config struct {
	// ListenAddr is the address the HTTP server binds to.
	ListenAddr string `env:"WARD_LISTEN_ADDR" envDefault:":8080"`
	// DatabaseURL is the Postgres DSN. Required: the server cannot run without it.
	DatabaseURL string `env:"WARD_DATABASE_URL,required"`

	// LogLevel is the minimum severity that reaches stderr. slog.Level
	// implements encoding.TextUnmarshaler, so env parses "debug", "INFO",
	// "warn", "error" (any case) with no help from us, and rejects anything
	// else before the server starts.
	LogLevel slog.Level `env:"WARD_LOG_LEVEL" envDefault:"info"`

	// S3 configures the object store that holds snapshots.
	S3 S3Config `envPrefix:"WARD_S3_"`
}

// S3Config holds the object-store settings. The envPrefix on Config.S3 means
// each env tag here is prefixed with WARD_S3_ (e.g. Bucket reads WARD_S3_BUCKET).
type S3Config struct {
	// Endpoint is what ward-server itself connects to.
	Endpoint string `env:"ENDPOINT"`
	// PresignEndpoint is the host baked into presigned URLs handed to clients.
	// Defaults to Endpoint when empty (resolved by blob.New).
	PresignEndpoint string `env:"PRESIGN_ENDPOINT"`
	// Region defaults to us-east-1 when empty (resolved by blob.New).
	Region string `env:"REGION"`
	// Bucket is required: the server has nowhere to store snapshots without it.
	Bucket string `env:"BUCKET,required"`
	// AccessKeyID and SecretAccessKey authenticate to the store.
	AccessKeyID     string `env:"ACCESS_KEY_ID"`
	SecretAccessKey string `env:"SECRET_ACCESS_KEY"`
	// Checksums selects the SDK's integrity-checksum behavior. Empty means
	// blob.ChecksumsWhenRequired.
	Checksums string `env:"CHECKSUMS"`
}

// Load reads and validates the configuration from the environment.
//
// A nil error means the returned Config is valid and safe to use as-is; a
// non-nil error means the process should exit rather than serve traffic.
func Load() (*Config, error) {
	var cfg Config
	if err := env.Parse(&cfg); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// validate checks values that env parsing alone can't catch.
func (c *Config) validate() error {
	switch c.S3.Checksums {
	case "", blob.ChecksumsWhenRequired, blob.ChecksumsWhenSupported:
	default:
		return fmt.Errorf("config: WARD_S3_CHECKSUMS: unknown mode %q (want %q or %q)",
			c.S3.Checksums, blob.ChecksumsWhenRequired, blob.ChecksumsWhenSupported)
	}
	return nil
}

// BlobConfig adapts the S3 settings to the blob package's own Config, keeping
// blob free of any knowledge about environment variables.
func (c *Config) BlobConfig() blob.Config {
	return blob.Config{
		Endpoint:        c.S3.Endpoint,
		PresignEndpoint: c.S3.PresignEndpoint,
		Region:          c.S3.Region,
		Bucket:          c.S3.Bucket,
		AccessKeyID:     c.S3.AccessKeyID,
		SecretAccessKey: c.S3.SecretAccessKey,
		Checksums:       c.S3.Checksums,
	}
}
