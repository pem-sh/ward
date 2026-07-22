// SPDX-License-Identifier: Apache-2.0

package archive

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zstd"
)

func TestPackFileThenUnpackRoundTrips(t *testing.T) {
	src := filepath.Join(t.TempDir(), "hello.txt")
	want := []byte("ward round trip contents\n")
	if err := os.WriteFile(src, want, 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}

	var buf bytes.Buffer
	checksum, size, err := PackFile(&buf, src)
	if err != nil {
		t.Fatalf("PackFile: %v", err)
	}
	if size != int64(buf.Len()) {
		t.Fatalf("reported size %d, want %d", size, buf.Len())
	}
	sum := sha256.Sum256(buf.Bytes())
	if checksum != hex.EncodeToString(sum[:]) {
		t.Fatalf("reported checksum %q does not match the archive bytes", checksum)
	}

	dest := t.TempDir()
	if err := Unpack(bytes.NewReader(buf.Bytes()), dest); err != nil {
		t.Fatalf("Unpack: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dest, "hello.txt"))
	if err != nil {
		t.Fatalf("read restored file: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("restored %q, want %q", got, want)
	}
}

func TestPackFileRejectsDirectories(t *testing.T) {
	var buf bytes.Buffer

	if _, _, err := PackFile(&buf, t.TempDir()); err == nil {
		t.Fatal("PackFile on a directory returned nil error; P1 handles single files only")
	}
}

func TestPackFileRejectsMissingPath(t *testing.T) {
	var buf bytes.Buffer

	if _, _, err := PackFile(&buf, filepath.Join(t.TempDir(), "nope.txt")); err == nil {
		t.Fatal("PackFile on a missing path returned nil error")
	}
}

func TestUnpackRejectsPathTraversal(t *testing.T) {
	// A hand-built archive whose entry name escapes the destination. Data
	// that round-tripped through storage is untrusted on the way back.
	var buf bytes.Buffer
	if err := writeTraversalArchive(&buf); err != nil {
		t.Fatalf("build archive: %v", err)
	}

	dest := t.TempDir()
	if err := Unpack(bytes.NewReader(buf.Bytes()), dest); err != nil {
		t.Fatalf("Unpack: %v", err)
	}

	// The entry must have been clamped inside dest, not written above it.
	if _, err := os.Stat(filepath.Join(dest, "escaped.txt")); err != nil {
		t.Fatalf("expected the entry to be clamped into the destination: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dest), "escaped.txt")); err == nil {
		t.Fatal("entry escaped the destination directory")
	}
}

func writeTraversalArchive(buf *bytes.Buffer) error {
	zw, err := zstd.NewWriter(buf)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(zw)

	body := []byte("escaped")
	if err := tw.WriteHeader(&tar.Header{
		Name:     "../../escaped.txt",
		Mode:     0o644,
		Size:     int64(len(body)),
		Typeflag: tar.TypeReg,
	}); err != nil {
		return err
	}
	if _, err := tw.Write(body); err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return zw.Close()
}
