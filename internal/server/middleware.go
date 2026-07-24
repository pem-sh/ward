// SPDX-License-Identifier: FSL-1.1-ALv2

package server

import (
	"context"
	"log/slog"
	"math"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/pem-sh/ward/internal/logging"
)

const scopeContextKey contextKey = "ward.scope"

// requestScope carries the per-request state the completion line needs but
// cannot read back from the handler: the status the handler wrote, and the
// device requireAuth resolved.
//
// Embedding http.ResponseWriter drops the optional interfaces (Flusher,
// Hijacker, io.ReaderFrom). That is deliberate: every route returns a buffered
// JSON body and downloads are presigned URLs the client fetches straight from
// S3, so nothing here streams or hijacks. Add pass-through methods if that
// changes.
type requestScope struct {
	http.ResponseWriter
	status   int
	deviceID string
}

func (rs *requestScope) WriteHeader(code int) {
	rs.status = code
	rs.ResponseWriter.WriteHeader(code)
}

func withScope(ctx context.Context, rs *requestScope) context.Context {
	return context.WithValue(ctx, scopeContextKey, rs)
}

// scopeFromContext returns the request's scope, or nil when there is none.
// Handler unit tests call handlers directly, without the middleware, so
// callers must nil-check rather than assume.
func scopeFromContext(ctx context.Context) *requestScope {
	rs, _ := ctx.Value(scopeContextKey).(*requestScope)
	return rs
}

// withRequestLogging derives a sub-logger for each request, makes it available
// to handlers through the context, and logs one completion line.
func (s *Server) withRequestLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqID := resolveRequestID(r)
		w.Header().Set("X-Request-Id", reqID)

		log := s.logger.With(
			"request_id", reqID,
			"method", r.Method,
			"path", r.URL.Path,
		)

		// StatusOK by default: a handler that writes a body without calling
		// WriteHeader has still sent a 200.
		scope := &requestScope{ResponseWriter: w, status: http.StatusOK}
		ctx := logging.Into(withScope(r.Context(), scope), log)

		start := time.Now()
		next.ServeHTTP(scope, r.WithContext(ctx))
		elapsed := time.Since(start)

		// The compose healthcheck probes health every 2s. Logging that at Info
		// would bury everything else, so it only appears at debug.
		level := slog.LevelInfo
		if r.URL.Path == healthPath {
			level = slog.LevelDebug
		}

		args := []any{
			"status", scope.status,
			"duration_ms", roundMillis(elapsed),
		}
		if scope.deviceID != "" {
			args = append(args, "device_id", scope.deviceID)
		}
		log.Log(ctx, level, "request", args...)
	})
}

// resolveRequestID honors the caller's X-Request-Id only when it is a UUID, so
// the field stays a known shape no matter what a client sends. uuid.Parse
// accepts several textual forms, so re-emitting String() normalizes them.
func resolveRequestID(r *http.Request) string {
	if hdr := r.Header.Get("X-Request-Id"); hdr != "" {
		if id, err := uuid.Parse(hdr); err == nil {
			return id.String()
		}
	}
	return uuid.NewString()
}

// roundMillis converts d to milliseconds with three decimals, so a
// sub-millisecond request reads as 0.412 rather than collapsing to 0.
func roundMillis(d time.Duration) float64 {
	return math.Round(float64(d.Nanoseconds())/1e3) / 1e3
}
