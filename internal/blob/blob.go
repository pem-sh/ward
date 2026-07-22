// SPDX-License-Identifier: FSL-1.1-ALv2

// Package blob wraps the S3-compatible object store that holds snapshots.
package blob

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Checksum modes for Config.Checksums.
const (
	// ChecksumsWhenRequired sends and validates integrity checksums only
	// when explicitly asked. This is ward's default — see New.
	ChecksumsWhenRequired = "when_required"
	// ChecksumsWhenSupported is the AWS SDK default: a CRC32 on every
	// upload, validated on every download.
	ChecksumsWhenSupported = "when_supported"
)

// Config describes how to reach the object store.
type Config struct {
	// Endpoint is what ward-server itself connects to.
	Endpoint string
	// PresignEndpoint is the host baked into presigned URLs handed to
	// clients. Defaults to Endpoint; they differ only in local Docker,
	// where the server says "seaweedfs:8333" and the CLI says "localhost:8333".
	PresignEndpoint string
	Region          string
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
	// Checksums selects the SDK's integrity-checksum behavior. Empty means
	// ChecksumsWhenRequired.
	Checksums string
}

// resolveChecksums maps a Config.Checksums value onto the SDK's two settings.
func resolveChecksums(mode string) (aws.RequestChecksumCalculation, aws.ResponseChecksumValidation, error) {
	switch mode {
	case "", ChecksumsWhenRequired:
		return aws.RequestChecksumCalculationWhenRequired,
			aws.ResponseChecksumValidationWhenRequired, nil
	case ChecksumsWhenSupported:
		return aws.RequestChecksumCalculationWhenSupported,
			aws.ResponseChecksumValidationWhenSupported, nil
	default:
		return 0, 0, fmt.Errorf("blob: unknown checksum mode %q (want %q or %q)",
			mode, ChecksumsWhenRequired, ChecksumsWhenSupported)
	}
}

// Store issues presigned URLs and verifies stored objects.
type Store struct {
	ops     *s3.Client
	presign *s3.PresignClient
	bucket  string
}

// New builds a Store from cfg.
//
// Checksums default to "when required" rather than the SDK's own default.
// Since v1.74.1 the S3 module attaches a CRC32 to every upload and validates
// one on every download, which several S3-compatible stores reject or mishandle.
// ward's whole premise is "any S3-compatible store", including whatever a
// self-hoster points it at, so the compatible setting is the default and the
// stricter one is opt-in. This costs nothing in integrity terms: ward verifies
// every object with its own SHA-256 at finalize and again at restore.
func New(ctx context.Context, cfg Config) (*Store, error) {
	if cfg.Bucket == "" {
		return nil, errors.New("blob: bucket is required")
	}
	if cfg.PresignEndpoint == "" {
		cfg.PresignEndpoint = cfg.Endpoint
	}
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}

	requestChecksums, responseChecksums, err := resolveChecksums(cfg.Checksums)
	if err != nil {
		return nil, err
	}

	awsCfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion(cfg.Region),
		awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("blob: load aws config: %w", err)
	}

	client := func(endpoint string) *s3.Client {
		return s3.NewFromConfig(awsCfg, func(o *s3.Options) {
			if endpoint != "" {
				o.BaseEndpoint = aws.String(endpoint)
			}
			// Most S3-compatible stores serve path-style addressing;
			// virtual-host style needs wildcard DNS per bucket name.
			o.UsePathStyle = true
			o.RequestChecksumCalculation = requestChecksums
			o.ResponseChecksumValidation = responseChecksums
		})
	}

	return &Store{
		ops:     client(cfg.Endpoint),
		presign: s3.NewPresignClient(client(cfg.PresignEndpoint)),
		bucket:  cfg.Bucket,
	}, nil
}

// PresignPut returns a URL the client can PUT an object to directly.
func (s *Store) PresignPut(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error) {
	req, err := s.presign.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", time.Time{}, fmt.Errorf("blob: presign put %s: %w", key, err)
	}
	return req.URL, time.Now().Add(ttl), nil
}

// PresignGet returns a URL the client can GET an object from directly.
// An empty versionID resolves by key (unversioned bucket).
func (s *Store) PresignGet(ctx context.Context, key, versionID string, ttl time.Duration) (string, time.Time, error) {
	in := &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	}
	// An empty version id means the bucket is unversioned; asking for a
	// version there is an error, so only bind it when we actually have one.
	if versionID != "" {
		in.VersionId = aws.String(versionID)
	}
	req, err := s.presign.PresignGetObject(ctx, in, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", time.Time{}, fmt.Errorf("blob: presign get %s: %w", key, err)
	}
	return req.URL, time.Now().Add(ttl), nil
}

// Verify re-reads a stored object and reports its true size, SHA-256, and
// version id.
//
// The upload bypassed ward-server entirely, so this is the only moment at
// which the server observes the bytes it is about to take responsibility for.
// It streams the whole object, which is acceptable while P1 targets are small
// single files; P7 replaces it with S3 native checksums so the bytes never
// transit the server at all.
func (s *Store) Verify(ctx context.Context, key string) (int64, string, string, error) {
	out, err := s.ops.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return 0, "", "", fmt.Errorf("blob: get %s: %w", key, err)
	}
	defer func() { _ = out.Body.Close() }()

	hasher := sha256.New()
	size, err := io.Copy(hasher, out.Body)
	if err != nil {
		return 0, "", "", fmt.Errorf("blob: read %s: %w", key, err)
	}

	// Empty on an unversioned bucket, which is the P1 case. Recorded anyway:
	// P5 turns versioning and Object Lock on, and restores must already be
	// resolving by version id when that happens.
	var versionID string
	if out.VersionId != nil {
		versionID = *out.VersionId
	}
	return size, hex.EncodeToString(hasher.Sum(nil)), versionID, nil
}
