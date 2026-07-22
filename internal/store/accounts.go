// SPDX-License-Identifier: FSL-1.1-ALv2

package store

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

//go:embed queries/insert_account.sql
var insertAccountSQL string

//go:embed queries/insert_device.sql
var insertDeviceSQL string

//go:embed queries/select_account_by_id.sql
var selectAccountByIDSQL string

//go:embed queries/select_device_by_token_id.sql
var selectDeviceByTokenIDSQL string

//go:embed queries/touch_device.sql
var touchDeviceSQL string

// Account is a ward billing and ownership boundary.
type Account struct {
	ID              string    `db:"id"`
	Email           string    `db:"email"`
	Plan            string    `db:"plan"`
	StorageCapBytes int64     `db:"storage_cap_bytes"`
	CreatedAt       time.Time `db:"created_at"`
}

// Device is one machine authorized against an account. Devices own snapshots.
type Device struct {
	ID             string    `db:"id"`
	AccountID      string    `db:"account_id"`
	Name           string    `db:"name"`
	TokenID        string    `db:"token_id"`
	CredentialHash string    `db:"credential_hash"`
	ProvisionedVia string    `db:"provisioned_via"`
	CreatedAt      time.Time `db:"created_at"`
}

// CreateAccountWithDevice atomically creates an account and its first device.
// Either both rows land or neither does — a signup that produced an account
// with no credential would leave the caller unable to do anything at all.
func (s *Store) CreateAccountWithDevice(ctx context.Context, email, deviceName, tokenID, credentialHash, provisionedVia string) (Account, Device, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Account{}, Device{}, fmt.Errorf("store: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	acct, err := queryOne[Account](ctx, tx, insertAccountSQL, pgx.NamedArgs{
		"id":    uuid.NewString(),
		"email": email,
	})
	if err != nil {
		return Account{}, Device{}, fmt.Errorf("store: insert account: %w", err)
	}

	dev, err := queryOne[Device](ctx, tx, insertDeviceSQL, pgx.NamedArgs{
		"id":              uuid.NewString(),
		"account_id":      acct.ID,
		"name":            deviceName,
		"token_id":        tokenID,
		"credential_hash": credentialHash,
		"provisioned_via": provisionedVia,
	})
	if err != nil {
		return Account{}, Device{}, fmt.Errorf("store: insert device: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return Account{}, Device{}, fmt.Errorf("store: commit signup: %w", err)
	}
	return acct, dev, nil
}

// AccountByID looks up a single account.
func (s *Store) AccountByID(ctx context.Context, id string) (Account, error) {
	acct, err := queryOne[Account](ctx, s.pool, selectAccountByIDSQL, pgx.NamedArgs{"id": id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("store: select account: %w", err)
	}
	return acct, nil
}

// DeviceByTokenID resolves the plaintext lookup half of a credential.
func (s *Store) DeviceByTokenID(ctx context.Context, tokenID string) (Device, error) {
	dev, err := queryOne[Device](ctx, s.pool, selectDeviceByTokenIDSQL, pgx.NamedArgs{"token_id": tokenID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Device{}, ErrNotFound
	}
	if err != nil {
		return Device{}, fmt.Errorf("store: select device: %w", err)
	}
	return dev, nil
}

// TouchDevice records that a device just authenticated.
func (s *Store) TouchDevice(ctx context.Context, deviceID string) error {
	if _, err := s.pool.Exec(ctx, touchDeviceSQL, pgx.NamedArgs{"id": deviceID}); err != nil {
		return fmt.Errorf("store: touch device: %w", err)
	}
	return nil
}
