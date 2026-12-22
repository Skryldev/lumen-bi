// Package http is the transport layer: chi middleware, generated OpenAPI glue
// (oapi_gen.go) and the strict server implementation. Handlers stay thin —
// they translate transport types into app-layer calls and map results/errors
// onto the OpenAPI contract.
package http

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	chicors "github.com/go-chi/cors"

	"github.com/lumenbi/backend/internal/adapters/telemetry"
	"github.com/lumenbi/backend/internal/app"
	"github.com/lumenbi/backend/internal/ports"
)

// Pinger is the subset of the metadata pool the health probe needs; it keeps
// this package testable without a live database.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Versioner reports the applied schema version of the metadata database —
// goose's store. Optional: without it the readiness probe cannot judge the
// migration state and reports "pending".
type Versioner interface {
	AppliedVersion(ctx context.Context) (int64, error)
}

// ShippedMigrations reports the highest migration version in the binary.
type ShippedMigrations interface {
	LatestVersion() (int64, error)
}

// ServerOptions wires runtime dependencies into the transport layer.
type ServerOptions struct {
	Version      string
	DB           Pinger
	Logger       *slog.Logger
	CORS         []string
	Services     *app.Services
	CookieSecure bool
	// Versioner + Migrations power the /ready migration check; Redis is
	// reported there but never gates readiness.
	Versioner  Versioner
	Migrations ShippedMigrations
	Redis      Pinger
	// Telemetry is the metrics sink for the request middleware and the
	// admin metrics endpoint; nil means not instrumented.
	Telemetry ports.Telemetry
}

// Server implements the generated StrictServerInterface.
type Server struct {
	version      string
	db           Pinger
	logger       *slog.Logger
	cors         []string
	svc          *app.Services
	cookieSecure bool
	versioner    Versioner
	migrations   ShippedMigrations
	redis        Pinger
	telemetry    ports.Telemetry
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
		versioner:    opts.Versioner,
		migrations:   opts.Migrations,
		redis:        opts.Redis,
		telemetry:    opts.Telemetry,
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
	r.Use(Metrics(s.telemetry))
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
	r.Get("/readyz", s.readyzHTTP)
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

// readiness assembles the /ready report. Only the metadata database and the
// migration state gate readiness; Redis is reported separately and a cache
// outage must never flip readiness (it degrades to direct execution without
// touching correctness or authorization — the planning gate runs either way).
func (s *Server) readiness(ctx context.Context) Readiness {
	report := Readiness{
		Status:  Ready,
		Version: s.version,
		Time:    time.Now().UTC(),
	}

	// Database: must answer.
	dbOK := true
	if s.db != nil {
		pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		dbOK = s.db.Ping(pingCtx) == nil
		cancel()
	}
	if dbOK {
		report.Checks.Database = ReadinessChecksDatabaseOk
	} else {
		report.Checks.Database = ReadinessChecksDatabaseFail
		report.Status = NotReady
	}

	// Migrations: the applied schema must have reached the shipped version.
	switch {
	case s.versioner == nil || s.migrations == nil:
		// Not wired (e.g. tests): report honestly instead of guessing.
		report.Checks.Migrations = ReadinessChecksMigrationsPending
	case !dbOK:
		// Without the database the applied version is unknowable.
		report.Checks.Migrations = ReadinessChecksMigrationsFail
		report.Status = NotReady
	default:
		applied, err := s.versioner.AppliedVersion(ctx)
		shipped, shipErr := s.migrations.LatestVersion()
		if err != nil || shipErr != nil {
			report.Checks.Migrations = ReadinessChecksMigrationsFail
			report.Status = NotReady
			s.logger.Warn("readyz migration check failed", "applied_err", err, "shipped_err", shipErr)
		} else if applied < shipped {
			report.Checks.Migrations = ReadinessChecksMigrationsPending
			report.Status = NotReady
		} else {
			report.Checks.Migrations = ReadinessChecksMigrationsOk
		}
	}

	// Redis: informational. Its failure is a degraded cache, not an
	// unready API.
	redisOK := true
	if s.redis != nil {
		redisCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		redisOK = s.redis.Ping(redisCtx) == nil
		cancel()
	}
	if redisOK {
		report.Checks.Redis = ReadinessChecksRedisOk
	} else {
		report.Checks.Redis = ReadinessChecksRedisDegraded
		s.logger.Warn("readyz redis ping failed")
	}
	return report
}

// readyzHTTP is the bare container-probe form of GET /api/ready: 503 when
// not ready, the full report either way.
func (s *Server) readyzHTTP(w http.ResponseWriter, r *http.Request) {
	report := s.readiness(r.Context())
	w.Header().Set("Content-Type", "application/json")
	if report.Status == NotReady {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	_ = json.NewEncoder(w).Encode(report)
}

// GetAdminMetrics implements GET /admin/metrics: the Prometheus text
// exposition of the in-process collector (admin role enforced by the auth
// middleware).
func (s *Server) GetAdminMetrics(ctx context.Context, _ GetAdminMetricsRequestObject) (GetAdminMetricsResponseObject, error) {
	if s.telemetry == nil {
		return GetAdminMetrics200TextResponse("# metrics not instrumented\n"), nil
	}
	if collector, ok := s.telemetry.(*telemetry.Collector); ok {
		return GetAdminMetrics200TextResponse(collector.RenderPrometheus()), nil
	}
	return GetAdminMetrics200TextResponse("# custom telemetry implementation\n"), nil
}

// GetReady implements GET /ready.
func (s *Server) GetReady(ctx context.Context, _ GetReadyRequestObject) (GetReadyResponseObject, error) {
	report := s.readiness(ctx)
	if report.Status == NotReady {
		return GetReady503JSONResponse(report), nil
	}
	return GetReady200JSONResponse(report), nil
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
