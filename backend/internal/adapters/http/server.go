// Package http is the transport layer: chi middleware, generated OpenAPI glue
// (oapi_gen.go) and the strict server implementation. Handlers stay thin —
// they translate transport types into app-layer calls and map results/errors
// onto the OpenAPI contract.
package http

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	chicors "github.com/go-chi/cors"

	"github.com/lumenbi/backend/internal/app"
)

// Pinger is the subset of the metadata pool the health probe needs; it keeps
// this package testable without a live database.
type Pinger interface {
	Ping(ctx context.Context) error
}

// ServerOptions wires runtime dependencies into the transport layer.
type ServerOptions struct {
	Version      string
	DB           Pinger
	Logger       *slog.Logger
	CORS         []string
	Services     *app.Services
	CookieSecure bool
}

// Server implements the generated StrictServerInterface.
type Server struct {
	version      string
	db           Pinger
	logger       *slog.Logger
	cors         []string
	svc          *app.Services
	cookieSecure bool
}

// NewServer builds the transport server.
func NewServer(opts ServerOptions) *Server {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &Server{
		version:      opts.Version,
		db:           opts.DB,
		logger:       opts.Logger,
		cors:         opts.CORS,
		svc:          opts.Services,
		cookieSecure: opts.CookieSecure,
	}
}

// Routes assembles the middleware chain and OpenAPI-driven routes.
func (s *Server) Routes() http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	// RealIP is intentionally absent: it trusts spoofable X-Forwarded-For. In
	// production Caddy sets a clean connection; audit-log IPs are captured
	// from explicitly configured headers in later phases instead.
	r.Use(RequestLogger(s.logger))
	r.Use(Recover(s.logger))
	r.Use(SecurityHeaders)
	r.Use(LimitBody)
	r.Use(CaptureBody)
	if len(s.cors) > 0 {
		r.Use(chicors.Handler(chicors.Options{
			AllowedOrigins:   s.cors,
			AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
			AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "If-Match", "X-Requested-With"},
			ExposedHeaders:   []string{"ETag", "X-Request-Id"},
			AllowCredentials: true, // refresh-token cookie lives on this origin
			MaxAge:           300,
		}))
	}

	// The strict handler converts typed handler results into HTTP responses.
	// All application routes live under /api (single URL surface shared by
	// the SPA, Caddy and tests); /healthz stays bare for container probes.
	// - strictAuthMiddleware enforces bearer auth + role policy per operation
	//   and carries transport facts (client meta, refresh cookie) into ctx.
	// - both error paths emit the same error envelope as everything else.
	strict := NewStrictHandlerWithOptions(s, []StrictMiddlewareFunc{s.strictAuthMiddleware}, StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			writeError(w, r, http.StatusBadRequest, "validation_failed", err.Error())
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			var httpErr *httpError
			if errors.As(err, &httpErr) {
				if httpErr.cause != nil {
					s.logger.Error("request failed", "err", httpErr.cause, "path", r.URL.Path, "request_id", middleware.GetReqID(r.Context()))
				}
				writeError(w, r, httpErr.status, httpErr.code, httpErr.message, httpErr.details...)
				return
			}
			s.logger.Error("handler_error", "err", err, "path", r.URL.Path, "request_id", middleware.GetReqID(r.Context()))
			writeError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
		},
	})
	r.Route("/api", func(api chi.Router) {
		HandlerFromMux(strict, api)
	})
	r.Get("/healthz", s.healthzHTTP)
	return r
}

// healthzHTTP is the bare container-probe endpoint (same payload as
// GET /api/healthz).
func (s *Server) healthzHTTP(w http.ResponseWriter, r *http.Request) {
	pinged := true
	if s.db != nil {
		pingCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		pinged = s.db.Ping(pingCtx) == nil
	}
	status := "ok"
	if !pinged {
		status = "degraded"
		s.logger.Warn("healthz db ping failed")
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"` + status + `","version":"` + s.version + `","time":"` + time.Now().UTC().Format(time.RFC3339Nano) + `"}`))
}

// healthStatus maps a ping outcome to the spec's status enum.
func healthStatus(pinged bool) HealthStatusStatus {
	if pinged {
		return HealthStatusStatusOk
	}
	return HealthStatusStatusDegraded
}

// GetHealthz implements GET /healthz. The database ping decides ok vs
// degraded; a broken metadata DB must not crash the probe.
func (s *Server) GetHealthz(ctx context.Context, _ GetHealthzRequestObject) (GetHealthzResponseObject, error) {
	pinged := true
	if s.db != nil {
		pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		pinged = s.db.Ping(pingCtx) == nil
		if !pinged {
			s.logger.Warn("healthz db ping failed")
		}
	}
	return GetHealthz200JSONResponse{
		Status:  healthStatus(pinged),
		Version: s.version,
		Time:    time.Now().UTC(),
	}, nil
}
