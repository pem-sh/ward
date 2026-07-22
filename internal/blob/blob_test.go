// SPDX-License-Identifier: FSL-1.1-ALv2

package blob

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
)

func testBlobStore(t *testing.T) *Store {
	t.Helper()

	endpoint := os.Getenv("WARD_TEST_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("WARD_TEST_S3_ENDPOINT not set; run `make up` first")
	}

	s, err := New(context.Background(), Config{
		Endpoint:        endpoint,
		Region:          "us-east-1",
		Bucket:          "ward-snapshots",
		AccessKeyID:     "wardlocal",
		SecretAccessKey: "wardlocalsecret",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return s
}

func TestPresignRoundTrip(t *testing.T) {
	s := testBlobStore(t)
	ctx := context.Background()

	key := "test/" + t.Name() + ".bin"
	payload := []byte("ward round trip payload")
	want := sha256.Sum256(payload)

	putURL, expiresAt, err := s.PresignPut(ctx, key, 5*time.Minute)
	if err != nil {
		t.Fatalf("PresignPut: %v", err)
	}
	if !expiresAt.After(time.Now()) {
		t.Fatalf("expiresAt = %v, want a future time", expiresAt)
	}

	putReq, err := http.NewRequest(http.MethodPut, putURL, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("build PUT: %v", err)
	}
	putResp, err := http.DefaultClient.Do(putReq)
	if err != nil {
		t.Fatalf("PUT: %v", err)
	}
	defer func() { _ = putResp.Body.Close() }()
	if putResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT status = %d, want 200", putResp.StatusCode)
	}

	size, sum, _, err := s.Verify(ctx, key)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if size != int64(len(payload)) {
		t.Fatalf("size = %d, want %d", size, len(payload))
	}
	if sum != hex.EncodeToString(want[:]) {
		t.Fatalf("checksum = %q, want %q", sum, hex.EncodeToString(want[:]))
	}

	getURL, _, err := s.PresignGet(ctx, key, "", 5*time.Minute)
	if err != nil {
		t.Fatalf("PresignGet: %v", err)
	}
	getResp, err := http.Get(getURL)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer func() { _ = getResp.Body.Close() }()
	got, err := io.ReadAll(getResp.Body)
	if err != nil {
		t.Fatalf("read GET body: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("downloaded %q, want %q", got, payload)
	}
}

func TestVerifyMissingObjectFails(t *testing.T) {
	s := testBlobStore(t)

	if _, _, _, err := s.Verify(context.Background(), "test/definitely-not-here.bin"); err == nil {
		t.Fatal("Verify on a missing key returned nil error, want a failure")
	}
}

// These three are pure and need no object store. The default matters: the SDK's
// own default breaks several S3-compatible stores, so a regression here would
// silently narrow which backends ward works against.
func TestResolveChecksumsDefaultsToWhenRequired(t *testing.T) {
	req, resp, err := resolveChecksums("")
	if err != nil {
		t.Fatalf("resolveChecksums: %v", err)
	}
	if req != aws.RequestChecksumCalculationWhenRequired {
		t.Fatalf("request calculation = %v, want when-required", req)
	}
	if resp != aws.ResponseChecksumValidationWhenRequired {
		t.Fatalf("response validation = %v, want when-required", resp)
	}
}

func TestResolveChecksumsWhenSupported(t *testing.T) {
	req, resp, err := resolveChecksums(ChecksumsWhenSupported)
	if err != nil {
		t.Fatalf("resolveChecksums: %v", err)
	}
	if req != aws.RequestChecksumCalculationWhenSupported {
		t.Fatalf("request calculation = %v, want when-supported", req)
	}
	if resp != aws.ResponseChecksumValidationWhenSupported {
		t.Fatalf("response validation = %v, want when-supported", resp)
	}
}

func TestResolveChecksumsRejectsUnknownMode(t *testing.T) {
	if _, _, err := resolveChecksums("sometimes"); err == nil {
		t.Fatal("resolveChecksums accepted an unknown mode")
	}
}
