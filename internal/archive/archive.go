// SPDX-License-Identifier: Apache-2.0

// Package archive packs backup targets into tar.zst streams and unpacks them.
package archive

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// countingWriter tallies the bytes written through it. It lets PackFile report
// the exact compressed length without buffering the whole archive.
type countingWriter struct {
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	c.n += int64(len(p))
	return len(p), nil
}

// PackFile writes path into dst as a tar.zst archive holding a single entry
// named after the file's base name.
//
// The returned checksum and size describe the compressed stream, not the
// source file. They are what the client reports at finalize and what the
// server independently recomputes from the stored object.
//
// P1 handles single regular files. P2 generalizes this to directories.
func PackFile(dst io.Writer, path string) (string, int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", 0, fmt.Errorf("archive: stat %s: %w", path, err)
	}
	if info.IsDir() {
		return "", 0, fmt.Errorf("archive: %s is a directory; P1 backs up single files only", path)
	}
	if !info.Mode().IsRegular() {
		return "", 0, fmt.Errorf("archive: %s is not a regular file", path)
	}

	src, err := os.Open(path)
	if err != nil {
		return "", 0, fmt.Errorf("archive: open %s: %w", path, err)
	}
	defer func() { _ = src.Close() }()

	hasher := sha256.New()
	counter := &countingWriter{}

	zw, err := zstd.NewWriter(io.MultiWriter(dst, hasher, counter))
	if err != nil {
		return "", 0, fmt.Errorf("archive: create zstd writer: %w", err)
	}
	tw := tar.NewWriter(zw)

	header, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return "", 0, fmt.Errorf("archive: build tar header for %s: %w", path, err)
	}
	header.Name = filepath.Base(path)

	if err := tw.WriteHeader(header); err != nil {
		return "", 0, fmt.Errorf("archive: write tar header: %w", err)
	}
	if _, err := io.Copy(tw, src); err != nil {
		return "", 0, fmt.Errorf("archive: copy %s: %w", path, err)
	}
	if err := tw.Close(); err != nil {
		return "", 0, fmt.Errorf("archive: close tar writer: %w", err)
	}
	if err := zw.Close(); err != nil {
		return "", 0, fmt.Errorf("archive: close zstd writer: %w", err)
	}

	return hex.EncodeToString(hasher.Sum(nil)), counter.n, nil
}

// Unpack extracts a tar.zst stream into destDir.
func Unpack(src io.Reader, destDir string) error {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return fmt.Errorf("archive: create %s: %w", destDir, err)
	}

	zr, err := zstd.NewReader(src)
	if err != nil {
		return fmt.Errorf("archive: create zstd reader: %w", err)
	}
	defer zr.Close()

	tr := tar.NewReader(zr)
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("archive: read tar entry: %w", err)
		}

		target := safeJoin(destDir, header.Name)

		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, header.FileInfo().Mode()); err != nil {
				return fmt.Errorf("archive: create directory %s: %w", target, err)
			}
		case tar.TypeReg:
			if err := writeEntry(tr, target, header.FileInfo().Mode()); err != nil {
				return err
			}
		default:
			return fmt.Errorf("archive: unsupported tar entry type %q for %s", header.Typeflag, header.Name)
		}
	}
}

func writeEntry(src io.Reader, target string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return fmt.Errorf("archive: create parent of %s: %w", target, err)
	}
	f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return fmt.Errorf("archive: create %s: %w", target, err)
	}
	if _, err := io.Copy(f, src); err != nil {
		_ = f.Close()
		return fmt.Errorf("archive: write %s: %w", target, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("archive: close %s: %w", target, err)
	}
	return nil
}

// safeJoin clamps an archive entry name inside destDir. Rooting the name at
// "/" before cleaning collapses any leading "../" segments, so a hostile
// entry lands inside the destination rather than above it.
func safeJoin(destDir, name string) string {
	cleaned := filepath.Clean("/" + strings.ReplaceAll(name, `\`, "/"))
	return filepath.Join(destDir, cleaned)
}
