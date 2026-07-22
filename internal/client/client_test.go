// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSignupSendsEmailAndReturnsCredential(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/signup" {
			t.Errorf("path = %q, want /v1/signup", r.URL.Path)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if body["email"] != "a@example.com" {
			t.Errorf("email = %q, want a@example.com", body["email"])
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"account_id": "acct", "device_id": "dev",
			"email": "a@example.com", "credential": "ward_0123456789abcdef_s",
		})
	}))
	defer srv.Close()

	got, err := New(srv.URL, "").Signup(context.Background(), "a@example.com", "laptop")
	if err != nil {
		t.Fatalf("Signup: %v", err)
	}
	if got.Credential != "ward_0123456789abcdef_s" {
		t.Fatalf("Credential = %q, want the server's value", got.Credential)
	}
}

func TestAuthenticatedRequestsSendBearerToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer tok" {
			t.Errorf("Authorization = %q, want %q", got, "Bearer tok")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"snapshots": []any{}})
	}))
	defer srv.Close()

	if _, err := New(srv.URL, "tok").ListSnapshots(context.Background()); err != nil {
		t.Fatalf("ListSnapshots: %v", err)
	}
}

func TestAPIErrorsAreStructured(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]string{"code": "UNAUTHORIZED", "message": "nope"},
		})
	}))
	defer srv.Close()

	_, err := New(srv.URL, "tok").ListSnapshots(context.Background())
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want an *APIError", err)
	}
	if apiErr.Code != "UNAUTHORIZED" || apiErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("APIError = %+v, want code UNAUTHORIZED and status 401", apiErr)
	}
}
