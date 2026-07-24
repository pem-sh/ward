// SPDX-License-Identifier: FSL-1.1-ALv2

package server

import (
	"errors"
	"net/http"

	"github.com/pem-sh/ward/internal/logging"
	"github.com/pem-sh/ward/internal/store"
)

type accountResponse struct {
	AccountID       string `json:"account_id"`
	Email           string `json:"email"`
	Plan            string `json:"plan"`
	StorageCapBytes int64  `json:"storage_cap_bytes"`
}

func (s *Server) handleGetAccount(w http.ResponseWriter, r *http.Request) {
	dev := deviceFromContext(r.Context())

	acct, err := s.store.AccountByID(r.Context(), dev.AccountID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(r.Context(), w, http.StatusNotFound, "NOT_FOUND", "account not found")
			return
		}
		logging.From(r.Context()).Error("load account", "error", err)
		writeError(r.Context(), w, http.StatusInternalServerError, "INTERNAL", "could not load the account")
		return
	}

	writeJSON(r.Context(), w, http.StatusOK, accountResponse{
		AccountID:       acct.ID,
		Email:           acct.Email,
		Plan:            acct.Plan,
		StorageCapBytes: acct.StorageCapBytes,
	})
}
