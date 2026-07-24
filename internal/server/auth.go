// SPDX-License-Identifier: FSL-1.1-ALv2

package server

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/pem-sh/ward/internal/credential"
	"github.com/pem-sh/ward/internal/logging"
	"github.com/pem-sh/ward/internal/store"
)

type contextKey string

const deviceContextKey contextKey = "ward.device"

// requireAuth authenticates a bearer machine credential and puts the calling
// device into the request context. Every failure mode returns an identical
// 401 so the endpoint does not reveal whether a token id exists.
func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, ok := bearerToken(r)
		if !ok {
			unauthorized(r.Context(), w)
			return
		}

		tokenID, secret, err := credential.Parse(raw)
		if err != nil {
			unauthorized(r.Context(), w)
			return
		}

		dev, err := s.store.DeviceByTokenID(r.Context(), tokenID)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				logging.From(r.Context()).Error("lookup device", "error", err)
			}
			unauthorized(r.Context(), w)
			return
		}

		valid, err := credential.Verify(secret, dev.CredentialHash)
		if err != nil {
			logging.From(r.Context()).Error("verify credential", "error", err, "device_id", dev.ID)
			unauthorized(r.Context(), w)
			return
		}
		if !valid {
			unauthorized(r.Context(), w)
			return
		}

		if err := s.store.TouchDevice(r.Context(), dev.ID); err != nil {
			// Not fatal: last_seen_at is a convenience, not a control.
			logging.From(r.Context()).Warn("touch device", "error", err, "device_id", dev.ID)
		}

		// The scope is absent when a handler test calls requireAuth directly,
		// without the middleware that allocates it.
		if scope := scopeFromContext(r.Context()); scope != nil {
			scope.deviceID = dev.ID
		}

		ctx := context.WithValue(r.Context(), deviceContextKey, dev)
		ctx = logging.Into(ctx, logging.From(ctx).With("device_id", dev.ID))
		next(w, r.WithContext(ctx))
	}
}

// deviceFromContext returns the authenticated device. It is only valid inside
// a handler wrapped by requireAuth, and panics otherwise — a handler that
// reads a device without requiring one is a wiring bug, not a runtime error.
func deviceFromContext(ctx context.Context) store.Device {
	dev, ok := ctx.Value(deviceContextKey).(store.Device)
	if !ok {
		panic("server: deviceFromContext called outside requireAuth")
	}
	return dev
}

func bearerToken(r *http.Request) (string, bool) {
	header := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", false
	}
	token := strings.TrimSpace(header[len(prefix):])
	return token, token != ""
}

func unauthorized(ctx context.Context, w http.ResponseWriter) {
	writeError(ctx, w, http.StatusUnauthorized, "UNAUTHORIZED", "a valid machine credential is required")
}
