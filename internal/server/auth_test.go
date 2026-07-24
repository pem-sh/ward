// SPDX-License-Identifier: FSL-1.1-ALv2

package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// These cases are all rejected before the store is consulted, so a nil
// store is safe. Accepting a valid credential is proven end to end in Task 13.
func TestRequireAuthRejectsBadCredentials(t *testing.T) {
	tests := []struct {
		name   string
		header string
	}{
		{"missing header", ""},
		{"wrong scheme", "Basic abc"},
		{"empty bearer", "Bearer "},
		{"malformed token", "Bearer not-a-ward-token"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			srv, _ := newTestServer(nil, nil)
			h := srv.requireAuth(func(http.ResponseWriter, *http.Request) { called = true })

			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/v1/account", nil)
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			h(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
			}
			if called {
				t.Fatal("the protected handler ran despite a rejected credential")
			}
		})
	}
}
