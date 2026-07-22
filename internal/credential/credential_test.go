// SPDX-License-Identifier: FSL-1.1-ALv2

package credential

import (
	"strings"
	"testing"
)

func TestGenerateProducesParseableCredential(t *testing.T) {
	c, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	if !strings.HasPrefix(c.Raw, "ward_") {
		t.Fatalf("Raw = %q, want a ward_ prefix", c.Raw)
	}
	if len(c.TokenID) != 16 {
		t.Fatalf("TokenID = %q, want 16 hex chars", c.TokenID)
	}

	tokenID, secret, err := Parse(c.Raw)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if tokenID != c.TokenID {
		t.Fatalf("parsed tokenID = %q, want %q", tokenID, c.TokenID)
	}
	if secret == "" {
		t.Fatal("parsed secret is empty")
	}
}

func TestVerifyAcceptsCorrectSecret(t *testing.T) {
	c, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	_, secret, err := Parse(c.Raw)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	ok, err := Verify(secret, c.Hash)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !ok {
		t.Fatal("Verify rejected the correct secret")
	}
}

func TestVerifyRejectsWrongSecret(t *testing.T) {
	c, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	ok, err := Verify("not-the-secret", c.Hash)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if ok {
		t.Fatal("Verify accepted an incorrect secret")
	}
}

// The secret is base64url, whose alphabet includes '_'. Parsing must not
// assume the credential contains exactly two underscores.
func TestParseHandlesUnderscoresInSecret(t *testing.T) {
	tokenID, secret, err := Parse("ward_0123456789abcdef_aa_bb_cc")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if tokenID != "0123456789abcdef" {
		t.Fatalf("tokenID = %q, want %q", tokenID, "0123456789abcdef")
	}
	if secret != "aa_bb_cc" {
		t.Fatalf("secret = %q, want %q", secret, "aa_bb_cc")
	}
}

func TestGenerateIsUnique(t *testing.T) {
	seen := make(map[string]bool, 100)
	for i := 0; i < 100; i++ {
		c, err := Generate()
		if err != nil {
			t.Fatalf("Generate: %v", err)
		}
		if seen[c.TokenID] {
			t.Fatalf("duplicate TokenID %q after %d iterations", c.TokenID, i)
		}
		seen[c.TokenID] = true
	}
}

func TestParseRejectsMalformed(t *testing.T) {
	for _, raw := range []string{
		"",
		"ward_",
		"ward_short_secret",
		"nope_0123456789abcdef_secret",
		"0123456789abcdef_secret",
	} {
		if _, _, err := Parse(raw); err == nil {
			t.Fatalf("Parse(%q) returned nil error, want a failure", raw)
		}
	}
}

func TestVerifyRejectsMalformedHash(t *testing.T) {
	for _, hash := range []string{
		"",
		"not-a-hash",
		"$argon2i$v=19$m=19456,t=2,p=1$c2FsdA$aGFzaA",
	} {
		if _, err := Verify("secret", hash); err == nil {
			t.Fatalf("Verify with hash %q returned nil error, want a failure", hash)
		}
	}
}
