// SPDX-License-Identifier: FSL-1.1-ALv2

package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/pem-sh/ward/internal/credential"
	"github.com/pem-sh/ward/internal/logging"
)

type signupRequest struct {
	Email      string `json:"email"`
	DeviceName string `json:"device_name"`
}

type signupResponse struct {
	AccountID  string `json:"account_id"`
	DeviceID   string `json:"device_id"`
	Email      string `json:"email"`
	Credential string `json:"credential"`
}

func (s *Server) handleSignup(w http.ResponseWriter, r *http.Request) {
	var req signupRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(r.Context(), w, http.StatusBadRequest, "INVALID_BODY", "request body is not valid JSON")
		return
	}

	email := strings.TrimSpace(req.Email)
	if !strings.Contains(email, "@") {
		writeError(r.Context(), w, http.StatusBadRequest, "INVALID_EMAIL", "a valid email address is required")
		return
	}

	deviceName := strings.TrimSpace(req.DeviceName)
	if deviceName == "" {
		deviceName = "unnamed-device"
	}

	cred, err := credential.Generate()
	if err != nil {
		logging.From(r.Context()).Error("generate credential", "error", err)
		writeError(r.Context(), w, http.StatusInternalServerError, "INTERNAL", "could not issue a credential")
		return
	}

	acct, dev, err := s.store.CreateAccountWithDevice(r.Context(), email, deviceName, cred.TokenID, cred.Hash, "signup")
	if err != nil {
		logging.From(r.Context()).Error("create account", "error", err)
		writeError(r.Context(), w, http.StatusInternalServerError, "INTERNAL", "could not create the account")
		return
	}

	// cred.Raw is returned here and never again — it is not stored.
	writeJSON(r.Context(), w, http.StatusCreated, signupResponse{
		AccountID:  acct.ID,
		DeviceID:   dev.ID,
		Email:      acct.Email,
		Credential: cred.Raw,
	})
}
