// SPDX-License-Identifier: FSL-1.1-ALv2

// Package server implements the ward HTTP API.
package server

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/pem-sh/ward/internal/logging"
)

// Server holds the dependencies shared by every HTTP handler.
type Server struct {
	store Store
	blobs BlobStore
}

// New builds a Server over the given store and object store.
func New(st Store, blobs BlobStore) *Server {
	return &Server{store: st, blobs: blobs}
}

// Routes returns the fully wired API handler.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", s.handleHealth)
	mux.HandleFunc("POST /v1/signup", s.handleSignup)
	mux.HandleFunc("GET /v1/account", s.requireAuth(s.handleGetAccount))
	mux.HandleFunc("POST /v1/snapshots", s.requireAuth(s.handleBeginSnapshot))
	mux.HandleFunc("POST /v1/snapshots/{id}/finalize", s.requireAuth(s.handleFinalizeSnapshot))
	mux.HandleFunc("GET /v1/snapshots", s.requireAuth(s.handleListSnapshots))
	mux.HandleFunc("GET /v1/snapshots/{id}/download", s.requireAuth(s.handleDownloadSnapshot))
	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(r.Context(), w, http.StatusOK, map[string]string{"status": "ok"})
}

// writeJSON serializes body as the response. Encoding failures are logged
// rather than returned: the status line is already committed by then.
func writeJSON(ctx context.Context, w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		logging.From(ctx).Error("write json response", "error", err)
	}
}

// writeError emits the P1 error envelope. P7 extends this shape with
// "hint" and "retryable"; the nesting under "error" exists now so that
// addition stays additive.
func writeError(ctx context.Context, w http.ResponseWriter, status int, code, message string) {
	writeJSON(ctx, w, status, map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
}
