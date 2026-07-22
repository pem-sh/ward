// SPDX-License-Identifier: FSL-1.1-ALv2

// Package credential generates and verifies ward machine credentials.
//
// A credential is formatted as ward_<tokenID>_<secret>, where tokenID is a
// plaintext lookup key and secret is the part that is hashed. Splitting the
// two lets authentication be a single indexed query followed by one hash
// comparison, rather than a hash comparison against every device.
package credential

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// argon2id parameters. These are the OWASP low-memory recommendation. The
// secret is 256 bits of entropy rather than a human password, so the work
// factor exists to slow an offline attacker with the database, not to make
// guessing infeasible — guessing already is.
const (
	argonTime    uint32 = 2
	argonMemory  uint32 = 19 * 1024 // KiB
	argonThreads uint8  = 1
	argonKeyLen  uint32 = 32
	saltLen             = 16

	tokenIDBytes = 8
	secretBytes  = 32
	tokenIDLen   = tokenIDBytes * 2 // hex
)

// Credential is a freshly minted machine credential. Raw is shown to the
// caller exactly once and never persisted; only TokenID and Hash are stored.
type Credential struct {
	Raw     string
	TokenID string
	Hash    string
}

// Generate mints a new credential.
func Generate() (Credential, error) {
	idBytes := make([]byte, tokenIDBytes)
	if _, err := rand.Read(idBytes); err != nil {
		return Credential{}, fmt.Errorf("credential: read random token id: %w", err)
	}
	secBytes := make([]byte, secretBytes)
	if _, err := rand.Read(secBytes); err != nil {
		return Credential{}, fmt.Errorf("credential: read random secret: %w", err)
	}

	tokenID := hex.EncodeToString(idBytes)
	secret := base64.RawURLEncoding.EncodeToString(secBytes)

	hash, err := hashSecret(secret)
	if err != nil {
		return Credential{}, err
	}

	return Credential{
		Raw:     "ward_" + tokenID + "_" + secret,
		TokenID: tokenID,
		Hash:    hash,
	}, nil
}

// Parse splits a raw credential into its lookup key and its secret.
func Parse(raw string) (tokenID, secret string, err error) {
	parts := strings.SplitN(raw, "_", 3)
	if len(parts) != 3 {
		return "", "", errors.New("credential: malformed token")
	}
	if parts[0] != "ward" || len(parts[1]) != tokenIDLen || parts[2] == "" {
		return "", "", errors.New("credential: malformed token")
	}
	if _, err := hex.DecodeString(parts[1]); err != nil {
		return "", "", errors.New("credential: malformed token id")
	}
	return parts[1], parts[2], nil
}

// Verify reports whether secret matches encoded, an argon2id hash string.
func Verify(secret, encoded string) (bool, error) {
	parts := strings.Split(encoded, "$")
	// A well-formed encoding splits into: "", "argon2id", "v=19",
	// "m=..,t=..,p=..", salt, hash
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errors.New("credential: malformed hash")
	}

	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, errors.New("credential: unsupported argon2 version")
	}

	var memory, timeCost uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &timeCost, &threads); err != nil {
		return false, errors.New("credential: malformed hash parameters")
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, errors.New("credential: malformed salt")
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false, errors.New("credential: malformed hash digest")
	}

	got := argon2.IDKey([]byte(secret), salt, timeCost, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

func hashSecret(secret string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("credential: read random salt: %w", err)
	}
	key := argon2.IDKey([]byte(secret), salt, argonTime, argonMemory, argonThreads, argonKeyLen)

	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	), nil
}
