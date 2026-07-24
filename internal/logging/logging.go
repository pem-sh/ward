// SPDX-License-Identifier: FSL-1.1-ALv2

// Package logging builds the server's logger and carries request-scoped
// sub-loggers on a context.
//
// The handler is deliberately key=value rather than JSON: these logs are read
// by a person in a terminal, not shipped to an aggregator. Swapping handlers
// is a one-line change in New and touches no call site.
package logging

import (
	"context"
	"io"
	"log/slog"
	"os"

	"github.com/lmittmann/tint"
)

type contextKey string

const loggerContextKey contextKey = "ward.logger"

// New returns a logger writing key=value lines to w at the given level.
//
// Color is enabled only when w is a terminal, so piped output and test buffers
// stay plain and byte-for-byte deterministic.
func New(w io.Writer, level slog.Level) *slog.Logger {
	noColor := true
	if f, ok := w.(*os.File); ok {
		if fi, err := f.Stat(); err == nil {
			noColor = fi.Mode()&os.ModeCharDevice == 0
		}
	}

	return slog.New(tint.NewTextHandler(w, &tint.Options{
		Level:      level,
		TimeFormat: "15:04:05.000",
		NoColor:    noColor,
	}))
}

// Into returns a copy of ctx carrying l.
func Into(ctx context.Context, l *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerContextKey, l)
}

// From returns the logger stored in ctx, or slog.Default() when ctx carries
// none. It never returns nil: a caller that loses the context still logs, it
// just loses correlation.
func From(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(loggerContextKey).(*slog.Logger); ok {
		return l
	}
	return slog.Default()
}
