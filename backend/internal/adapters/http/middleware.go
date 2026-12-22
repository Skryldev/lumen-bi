package http

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/lumenbi/backend/internal/ports"
)

// RequestLogger writes one structured log line per request. Basic only —
// sampling/metrics come later if ever needed.
func RequestLogger(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)
			logger.Info("http_request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", ww.Status(),
				"bytes", ww.BytesWritten(),
				"duration_ms", time.Since(start).Milliseconds(),
				"request_id", middleware.GetReqID(r.Context()),
			)
		})
	}
}

// Recover converts panics into the standard error envelope; the stack goes to
// the log, never to the client.
func Recover(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					logger.Error("panic_recovered",
						"panic", rec,
						"stack", string(debug.Stack()),
						"method", r.Method,
						"path", r.URL.Path,
						"request_id", middleware.GetReqID(r.Context()),
					)
					writeError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// SecurityHeaders applies the baseline headers to every API response.
// SPA-serving headers live in the Caddyfile; embed frame policy is decided
// per share-link in Phase 8.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// CaptureBody keeps the JSON body of a request in its context. The strict
// server's decoder drops unknown fields before a handler runs; a handler
// that must reject them (a QuerySpec, the workspace settings) parses the
// captured bytes instead. The body is read after LimitBody has bounded it.
func CaptureBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body == nil || r.ContentLength == 0 || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			next.ServeHTTP(w, r)
			return
		}
		raw, err := io.ReadAll(r.Body)
		_ = r.Body.Close()
		if err != nil {
			next.ServeHTTP(w, r) // the decoder reports the read failure
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		next.ServeHTTP(w, r.WithContext(withRawBody(r.Context(), raw)))
	})
}

// LimitBody caps request body size for every endpoint; generous per-route
// limits can relax this locally where a contract needs it.
func LimitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, 2<<20) // 2 MiB; matches config default
		}
		next.ServeHTTP(w, r)
	})
}

// Metrics records request rate, errors and latency per route template. The
// template (chi's route pattern) keeps cardinality bounded — actual paths,
// queries and identifiers never become labels.
func Metrics(t ports.Telemetry) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)
			if t == nil {
				return
			}
			route := chi.RouteContext(r.Context()).RoutePattern()
			if route == "" {
				route = "unmatched"
			}
			t.Inc("http_requests_total", "method", r.Method, "route", route, "status", strconv.Itoa(ww.Status()))
			if ww.Status() >= 500 {
				t.Inc("http_errors_total", "method", r.Method, "route", route)
			}
			t.Observe("http_request_duration_seconds", time.Since(start).Seconds(), "method", r.Method, "route", route)
		})
	}
}
