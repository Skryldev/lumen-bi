// Package config loads and validates application configuration from the
// environment. It is the single place where env vars are named, defaulted and
// checked; everything downstream reads typed values from here.
package config

import (
	"crypto/aes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/lumenbi/backend/internal/domain/datasource"
	"github.com/lumenbi/backend/internal/domain/settings"
)

// Env names the deployment environment. Only two values exist on purpose:
// development loosens boot-time secret requirements (ephemeral keys) and
// production enforces them.
type Env string

const (
	// EnvDev is the native development environment (ephemeral keys allowed).
	EnvDev Env = "development"
	// EnvProd is the deployed environment; all secrets are mandatory.
	EnvProd Env = "production"
)

const masterKeyLen = 32 // AES-256

// Config is the fully-typed application configuration.
type Config struct {
	Env           Env
	Addr          string
	DatabaseURL   string
	RedisAddr     string
	RedisPassword string
	CORSOrigins   []string

	// MasterKey encrypts data-source credentials (AES-256-GCM). Never logged,
	// never returned by the API.
	MasterKey []byte
	// MasterKeyEphemeral is true when running in development with an
	// auto-generated key; encrypted secrets do not survive restarts.
	MasterKeyEphemeral bool

	// JWTSecret signs access tokens (HS256). Same lifecycle rules as the
	// master key.
	JWTSecret          []byte
	JWTSecretEphemeral bool

	// CookieSecure marks the refresh cookie Secure (HTTPS-only). Production
	// defaults to true; native dev over plain HTTP needs false.
	CookieSecure bool

	// QueryCacheTTL is the Redis query-result cache TTL (spec §9 default 5m).
	QueryCacheTTL time.Duration

	// Datasource network policy (spec V2 §6.3).
	DSAllowPrivateRanges bool
	DSAllowLoopback      bool
	DSAllowedPorts       []int
	DSAllowedHosts       []string

	RequestMaxBytes int64

	// Workspace is the settings baseline from the environment: the query
	// complexity budget and the time zone relative ranges resolve in. An
	// administrator's stored settings take precedence over it.
	Workspace settings.Workspace
}

// Load reads the environment and validates it. It returns an error in
// production when required secrets are missing or malformed, and never falls
// back to insecure defaults silently.
func Load() (*Config, error) {
	env := Env(getenv("APP_ENV", string(EnvDev)))
	if env != EnvDev && env != EnvProd {
		return nil, fmt.Errorf("APP_ENV must be %q or %q, got %q", EnvDev, EnvProd, env)
	}

	cfg := &Config{
		Env:             env,
		Addr:            getenv("ADDR", ":8080"),
		DatabaseURL:     getenv("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/lumen?sslmode=disable"),
		RedisAddr:       getenv("REDIS_ADDR", "localhost:6379"),
		RedisPassword:   os.Getenv("REDIS_PASSWORD"),
		CORSOrigins:     splitList(getenv("CORS_ORIGINS", "http://localhost:5173")),
		RequestMaxBytes: int64(getInt("REQUEST_MAX_BYTES", 2<<20)), // 2 MiB
	}

	mk, ephemeral, err := loadMasterKey(env)
	if err != nil {
		return nil, err
	}
	cfg.MasterKey = mk
	cfg.MasterKeyEphemeral = ephemeral

	jwt, jwtEphemeral, err := loadJWTSecret(env)
	if err != nil {
		return nil, err
	}
	cfg.JWTSecret = jwt
	cfg.JWTSecretEphemeral = jwtEphemeral

	cfg.CookieSecure = env == EnvProd
	if v := os.Getenv("COOKIE_SECURE"); v != "" {
		cfg.CookieSecure = v == "true" || v == "1"
	}

	cfg.QueryCacheTTL = time.Duration(getInt("QUERY_CACHE_TTL_SECONDS", 300)) * time.Second

	// Data-source network policy. Self-hosted deployments commonly run
	// PostgreSQL on private networks, so private ranges default to allowed;
	// internet-facing deployments should disable this and use allowlists.
	// Link-local (cloud metadata) is always denied.
	cfg.DSAllowPrivateRanges = env == EnvDev || getenv("DATASOURCE_ALLOW_PRIVATE_RANGES", "true") == "true"
	cfg.DSAllowLoopback = env == EnvDev
	if v := os.Getenv("DATASOURCE_ALLOW_LOOPBACK"); v != "" {
		cfg.DSAllowLoopback = v == "true" || v == "1"
	}
	cfg.DSAllowedPorts = datasource.ParsePorts(getenv("DATASOURCE_ALLOWED_PORTS", "5432"))
	cfg.DSAllowedHosts = splitList(getenv("DATASOURCE_ALLOWED_HOSTS", ""))

	workspace, err := loadWorkspaceSettings()
	if err != nil {
		return nil, err
	}
	cfg.Workspace = workspace

	return cfg, nil
}

// loadWorkspaceSettings reads WORKSPACE_TIMEZONE and the QUERY_MAX_*
// variables. An unset variable leaves its setting to the next layer; a set
// one must be valid, or the process refuses to start.
func loadWorkspaceSettings() (settings.Workspace, error) {
	ws := settings.Workspace{Timezone: strings.TrimSpace(os.Getenv("WORKSPACE_TIMEZONE"))}
	for _, v := range []struct {
		name   string
		target **int
	}{
		{"QUERY_MAX_JOINS", ws.Budget.Field("max_joins")},
		{"QUERY_MAX_FILTERS", ws.Budget.Field("max_filters")},
		{"QUERY_MAX_GROUP_BYS", ws.Budget.Field("max_group_bys")},
		{"QUERY_MAX_MEASURES", ws.Budget.Field("max_measures")},
		{"QUERY_MAX_SORTS", ws.Budget.Field("max_sorts")},
		{"QUERY_MAX_ROW_LIMIT", ws.Budget.Field("max_row_limit")},
		{"QUERY_MAX_POINTS", ws.Budget.Field("max_points")},
	} {
		raw := strings.TrimSpace(os.Getenv(v.name))
		if raw == "" {
			continue
		}
		n, err := strconv.Atoi(raw)
		if err != nil {
			return settings.Workspace{}, fmt.Errorf("%s must be an integer, got %q", v.name, raw)
		}
		*v.target = &n
	}
	if err := ws.Validate(); err != nil {
		return settings.Workspace{}, fmt.Errorf("workspace settings: %w", err)
	}
	return ws, nil
}

// loadJWTSecret decodes APP_JWT_SECRET (base64, >= 32 bytes). Same policy as
// the master key: mandatory in production, ephemeral in development.
func loadJWTSecret(env Env) (key []byte, ephemeral bool, err error) {
	raw := strings.TrimSpace(os.Getenv("APP_JWT_SECRET"))
	if raw == "" {
		if env == EnvProd {
			return nil, false, errors.New("APP_JWT_SECRET is required in production: generate one with `openssl rand -base64 32`")
		}
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, false, fmt.Errorf("generate ephemeral jwt secret: %w", err)
		}
		slog.Warn("APP_JWT_SECRET not set; using an EPHEMERAL dev secret — sessions will not survive a restart",
			"env", string(EnvDev))
		return key, true, nil
	}
	key, err = base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, false, fmt.Errorf("APP_JWT_SECRET must be base64: %w", err)
	}
	if len(key) < 32 {
		return nil, false, fmt.Errorf("APP_JWT_SECRET must decode to at least 32 bytes, got %d", len(key))
	}
	return key, false, nil
}

// loadMasterKey decodes APP_MASTER_KEY (base64, exactly 32 bytes). In
// development a missing key yields an ephemeral one with a loud warning; in
// production it refuses to boot (ADR-0005).
func loadMasterKey(env Env) (key []byte, ephemeral bool, err error) {
	raw := strings.TrimSpace(os.Getenv("APP_MASTER_KEY"))
	if raw == "" {
		if env == EnvProd {
			return nil, false, errors.New("APP_MASTER_KEY is required in production: generate one with `openssl rand -base64 32`")
		}
		key = make([]byte, masterKeyLen)
		if _, err := rand.Read(key); err != nil {
			return nil, false, fmt.Errorf("generate ephemeral master key: %w", err)
		}
		slog.Warn("APP_MASTER_KEY not set; using an EPHEMERAL dev key — data-source secrets will not survive a restart",
			"env", string(EnvDev))
		return key, true, nil
	}

	key, err = base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, false, fmt.Errorf("APP_MASTER_KEY must be base64: %w", err)
	}
	if len(key) != masterKeyLen {
		return nil, false, fmt.Errorf("APP_MASTER_KEY must decode to %d bytes, got %d", masterKeyLen, len(key))
	}
	// Fail fast on keys that can never be used for AES-GCM.
	if _, err := aes.NewCipher(key); err != nil {
		return nil, false, fmt.Errorf("APP_MASTER_KEY unusable for AES: %w", err)
	}
	return key, false, nil
}

func getenv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func splitList(v string) []string {
	var out []string
	for _, part := range strings.Split(v, ",") {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func getInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	var n int
	if _, err := fmt.Sscanf(v, "%d", &n); err != nil {
		return fallback
	}
	return n
}
