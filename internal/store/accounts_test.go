// SPDX-License-Identifier: FSL-1.1-ALv2

package store

import (
	"context"
	"errors"
	"testing"
)

func TestCreateAccountWithDevice(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	acct, dev, err := s.CreateAccountWithDevice(ctx, "a@example.com", "laptop", "0123456789abcdef", "$argon2id$fake", "signup")
	if err != nil {
		t.Fatalf("CreateAccountWithDevice: %v", err)
	}

	if acct.ID == "" || dev.ID == "" {
		t.Fatalf("empty ids: account=%q device=%q", acct.ID, dev.ID)
	}
	if acct.Email != "a@example.com" {
		t.Fatalf("Email = %q, want %q", acct.Email, "a@example.com")
	}
	if acct.Plan != "unbilled" {
		t.Fatalf("Plan = %q, want %q", acct.Plan, "unbilled")
	}
	if dev.AccountID != acct.ID {
		t.Fatalf("device.AccountID = %q, want %q", dev.AccountID, acct.ID)
	}

	got, err := s.AccountByID(ctx, acct.ID)
	if err != nil {
		t.Fatalf("AccountByID: %v", err)
	}
	if got.ID != acct.ID {
		t.Fatalf("round-tripped id = %q, want %q", got.ID, acct.ID)
	}
}

func TestAccountByIDMissingReturnsErrNotFound(t *testing.T) {
	s := testStore(t)

	_, err := s.AccountByID(context.Background(), "00000000-0000-0000-0000-000000000000")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestCreateAccountWithDeviceRejectsDuplicateTokenID(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	if _, _, err := s.CreateAccountWithDevice(ctx, "a@example.com", "laptop", "dupe", "$h", "signup"); err != nil {
		t.Fatalf("first insert: %v", err)
	}
	if _, _, err := s.CreateAccountWithDevice(ctx, "b@example.com", "server", "dupe", "$h", "signup"); err == nil {
		t.Fatal("second insert with a duplicate token_id succeeded, want an error")
	}
}

func TestDeviceByTokenID(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	_, dev, err := s.CreateAccountWithDevice(ctx, "a@example.com", "laptop", "0123456789abcdef", "$argon2id$fake", "signup")
	if err != nil {
		t.Fatalf("CreateAccountWithDevice: %v", err)
	}

	got, err := s.DeviceByTokenID(ctx, "0123456789abcdef")
	if err != nil {
		t.Fatalf("DeviceByTokenID: %v", err)
	}
	if got.ID != dev.ID {
		t.Fatalf("id = %q, want %q", got.ID, dev.ID)
	}
	if got.CredentialHash != "$argon2id$fake" {
		t.Fatalf("CredentialHash = %q, want %q", got.CredentialHash, "$argon2id$fake")
	}
}

func TestDeviceByTokenIDMissingReturnsErrNotFound(t *testing.T) {
	s := testStore(t)

	_, err := s.DeviceByTokenID(context.Background(), "nosuchtoken")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}
