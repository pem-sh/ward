// SPDX-License-Identifier: FSL-1.1-ALv2

package logging

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
)

func TestNewRespectsLevel(t *testing.T) {
	var buf bytes.Buffer
	l := New(&buf, slog.LevelWarn)

	l.Info("dropped")
	l.Warn("kept", "k", "v")

	out := buf.String()
	if strings.Contains(out, "dropped") {
		t.Errorf("info record leaked at warn level: %q", out)
	}
	if !strings.Contains(out, "kept") {
		t.Errorf("warn record missing: %q", out)
	}
	if !strings.Contains(out, "k=v") {
		t.Errorf("attrs are not key=value: %q", out)
	}
}

// A non-terminal writer must never get ANSI escapes, which is what keeps both
// piped production output and these tests readable.
func TestNewWithoutTerminalHasNoColor(t *testing.T) {
	var buf bytes.Buffer
	New(&buf, slog.LevelInfo).Info("plain")

	if strings.Contains(buf.String(), "\x1b[") {
		t.Errorf("ANSI escape in non-terminal output: %q", buf.String())
	}
}

func TestFromFallsBackToDefault(t *testing.T) {
	if From(context.Background()) != slog.Default() {
		t.Error("From on a bare context did not return slog.Default()")
	}
}

func TestIntoFromRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	l := New(&buf, slog.LevelInfo).With("request_id", "abc")
	ctx := Into(context.Background(), l)

	if From(ctx) != l {
		t.Fatal("From did not return the logger Into stored")
	}

	From(ctx).Info("hello")
	if !strings.Contains(buf.String(), "request_id=abc") {
		t.Errorf("sub-logger attrs missing from output: %q", buf.String())
	}
}
