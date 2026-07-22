// Package server implements the ward HTTP API.
package server

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/pem-sh/ward/internal/store"
)

// Server holds the dependencies shared by every HTTP handler.
type Server struct {
	store *store.Store
}

// New builds a Server over the given store.
func New(st *store.Store) *Server {
	return &Server{store: st}
}

// Routes returns the fully wired API handler.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", s.handleHealth)
	mux.HandleFunc("POST /v1/signup", s.handleSignup)
	mux.HandleFunc("GET /v1/account", s.requireAuth(s.handleGetAccount))
	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// writeJSON serializes body as the response. Encoding failures are logged
// rather than returned: the status line is already committed by then.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Error("write json response", "error", err)
	}
}

// writeError emits the P1 error envelope. P7 extends this shape with
// "hint" and "retryable"; the nesting under "error" exists now so that
// addition stays additive.
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
}
