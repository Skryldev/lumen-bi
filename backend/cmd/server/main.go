// Command server runs the Lumen BI API: it loads configuration, applies
// database migrations (goose, advisory-locked), then serves the OpenAPI-driven
// HTTP API with graceful shutdown.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	// Embeds the IANA time-zone database: the workspace time zone must load
	// in a container image that ships no /usr/share/zoneinfo.
	_ "time/tzdata"

	"github.com/jackc/pgx/v5/pgxpool"
	// Registers the "pgx" driver with database/sql for goose migrations.
	_ "github.com/jackc/pgx/v5/stdlib"
	goose "github.com/pressly/goose/v3"

	"github.com/lumenbi/backend/internal/adapters/crypto"
	httpadapter "github.com/lumenbi/backend/internal/adapters/http"
	"github.com/lumenbi/backend/internal/adapters/pgdriver"
	"github.com/lumenbi/backend/internal/adapters/postgres"
	redisadapter "github.com/lumenbi/backend/internal/adapters/redis"
	"github.com/lumenbi/backend/internal/adapters/telemetry"
	"github.com/lumenbi/backend/internal/app"
	"github.com/lumenbi/backend/internal/config"
	"github.com/lumenbi/backend/internal/domain/datasource"
	"github.com/lumenbi/backend/migrations"
	goredis "github.com/redis/go-redis/v9"
)

// version is injected at build time via -ldflags "-X main.version=...".
var version = "dev"

// migrationsShipped adapts the package-level migration index for the
// readiness probe.
type migrationsShipped struct{}

func (migrationsShipped) LatestVersion() (int64, error) { return migrations.LatestVersion() }

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	logger := newLogger(cfg.Env)
	slog.SetDefault(logger)
	logger.Info("starting lumen api", "version", version, "addr", cfg.Addr,
		"master_key_ephemeral", cfg.MasterKeyEphemeral)

	ctx := context.Background()

	pool, err := newPool(ctx, cfg)
	if err != nil {
		return fmt.Errorf("metadata db: %w", err)
	}
	defer pool.Close()

	if err := migrate(ctx, cfg.DatabaseURL, logger); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}

	services, redisClient, collector, err := buildServices(ctx, cfg, pool, logger)
	if err != nil {
		return fmt.Errorf("services: %w", err)
	}

	srv := httpadapter.NewServer(httpadapter.ServerOptions{
		Version:      version,
		DB:           pool,
		Logger:       logger,
		CORS:         cfg.CORSOrigins,
		Services:     services,
		CookieSecure: cfg.CookieSecure,
		Versioner:    postgres.NewSchemaVersion(pool),
		Telemetry:    collector,
		Migrations:   migrationsShipped{},
		Redis:        redisadapter.NewProbe(redisClient),
	})

	hs := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      120 * time.Second, // long enough for streamed CSV exports
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()
	logger.Info("listening", "addr", cfg.Addr)

	stopCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	select {
	case err := <-errCh:
		return fmt.Errorf("serve: %w", err)
	case <-stopCtx.Done():
		logger.Info("shutdown signal received")
	}

	shutdownCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := hs.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	logger.Info("stopped cleanly")
	return nil
}

// newPool creates the metadata connection pool. Sizing is deliberately small:
// the metadata DB does light, indexed work; customer-data pools live in the
// pgdriver adapter with their own configuration.
func newPool(ctx context.Context, cfg *config.Config) (*pgxpool.Pool, error) {
	parsed, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	parsed.MaxConns = 10
	parsed.MinConns = 1
	parsed.MaxConnLifetime = time.Hour
	parsed.MaxConnIdleTime = 15 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, parsed)
	if err != nil {
		return nil, err
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		return nil, fmt.Errorf("ping: %w", err)
	}
	return pool, nil
}

// migrate applies pending migrations. goose's provider takes a Postgres
// advisory lock, so concurrent API replicas cannot race.
func migrate(ctx context.Context, databaseURL string, logger *slog.Logger) error {
	fsys, err := migrations.FS()
	if err != nil {
		return err
	}
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := db.Close(); cerr != nil {
			logger.Warn("migration db close failed", "err", cerr)
		}
	}()

	provider, err := goose.NewProvider(goose.DialectPostgres, db, fsys)
	if err != nil {
		return err
	}
	results, err := provider.Up(ctx)
	if err != nil {
		return err
	}
	for _, res := range results {
		if res.Error != nil {
			if res.Source != nil {
				return fmt.Errorf("%s: %w", res.Source.Path, res.Error)
			}
			return res.Error
		}
	}
	logger.Info("migrations applied", "count", len(results))
	return nil
}

// buildServices wires adapters (crypto, redis, repositories) into the app
// service graph.
func buildServices(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, logger *slog.Logger) (*app.Services, *goredis.Client, *telemetry.Collector, error) {
	collector := telemetry.NewCollector()

	secrets, err := crypto.NewSecrets(cfg.MasterKey)
	if err != nil {
		return nil, nil, nil, err
	}

	hasher := crypto.NewPasswordHasher()
	issuer, err := crypto.NewJWTIssuer(cfg.JWTSecret)
	if err != nil {
		return nil, nil, nil, err
	}

	redisClient, err := redisadapter.NewClient(cfg.RedisAddr, cfg.RedisPassword)
	if err != nil {
		return nil, nil, nil, err
	}
	limiter := redisadapter.NewRateLimiter(redisClient)
	queryCache := redisadapter.NewCache(redisClient)

	repos := postgres.NewRepositories(pool)

	repos.History = postgres.NewQueryHistoryRepo(pool)
	repos.DataSource = postgres.NewDataSourceRepo(pool)
	repos.Semantic = postgres.NewSemanticRepo(pool)
	repos.Charts = postgres.NewChartRepo(pool)
	repos.Dashboards = postgres.NewDashboardRepo(pool)
	repos.Shares = postgres.NewShareLinkRepo(pool)
	dsPolicy := datasource.DefaultNetworkPolicy()
	dsPolicy.AllowPrivateRanges = cfg.DSAllowPrivateRanges
	dsPolicy.AllowLoopback = cfg.DSAllowLoopback
	dsPolicy.AllowedPorts = cfg.DSAllowedPorts
	dsPolicy.AllowedHosts = cfg.DSAllowedHosts
	driver := pgdriver.NewWithPolicy(dsPolicy)

	return app.New(app.Deps{
		Users:       repos.Users,
		Tokens:      repos.Token,
		Audit:       repos.Audit,
		DataSource:  repos.DataSource,
		Semantic:    repos.Semantic,
		Charts:      repos.Charts,
		Dashboards:  repos.Dashboards,
		Shares:      repos.Shares,
		Settings:    repos.Settings,
		Governance:  repos.Governance,
		Lineage:     repos.Lineage,
		Metrics:     repos.Metrics,
		History:     repos.History,
		SavedViews:  repos.SavedViews,
		EnvSettings: cfg.Workspace,
		Driver:      driver,
		Executor:    driver,
		Cache:       queryCache,
		CacheTTL:    cfg.QueryCacheTTL,
		Telemetry:   collector,
		Secrets:     secrets,
		Hasher:      hasher,
		Issuer:      issuer,
		Generator:   hasher, // opaque-token generator lives alongside the hasher
		Limiter:     limiter,
		Clock:       realClock{},
		Logger:      logger,
		AccessTTL:   15 * time.Minute,
	}), redisClient, collector, nil
}

// realClock is the production clock.
type realClock struct{}

func (realClock) Now() time.Time { return time.Now().UTC() }

func newLogger(env config.Env) *slog.Logger {
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})
	return slog.New(handler).With("env", string(env))
}
