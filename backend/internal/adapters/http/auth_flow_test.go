package http_test

// Integration tests for the auth security surface, run against real
// Postgres + Redis via testcontainers (DoD Phase 2). Requires Docker.

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // register "pgx" driver for database/sql
	"github.com/moby/moby/api/types/network"
	"github.com/pressly/goose/v3"
	goredis "github.com/redis/go-redis/v9"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/lumenbi/backend/internal/adapters/crypto"
	httpadapter "github.com/lumenbi/backend/internal/adapters/http"
	"github.com/lumenbi/backend/internal/adapters/pgdriver"
	"github.com/lumenbi/backend/internal/adapters/postgres"
	redisadapter "github.com/lumenbi/backend/internal/adapters/redis"
	"github.com/lumenbi/backend/internal/adapters/telemetry"
	"github.com/lumenbi/backend/internal/app"
	"github.com/lumenbi/backend/internal/domain/datasource"
	"github.com/lumenbi/backend/internal/domain/settings"
	"github.com/lumenbi/backend/migrations"
)

const (
	testJWTSecret    = "test-secret-test-secret-test-secret-32b"
	testMasterKey    = "0123456789abcdef0123456789abcdef"
	strongPassword   = "Sup3r-Secret-PW!"
	refreshCookieHdr = "lumen_refresh="
)

type testStack struct {
	ts       *httptest.Server
	redis    *goredis.Client
	pool     *pgxpool.Pool
	admin    *client
	services *app.Services // for hooks a test installs, such as the policy resolver
	pgHost   string        // meta postgres host (for datasource tests)
	pgPort   string
	pgLog    func() string
	metrics  *telemetry.Collector // the stack's own collector (for metrics assertions)
}

type client struct {
	ts    *httptest.Server
	jar   *cookiejar.Jar
	token string // bearer access token, captured from responses
}

func (c *client) do(t *testing.T, method, path, body string, extraHeaders map[string]string) (int, map[string]any, http.Header) {
	t.Helper()
	req, err := http.NewRequest(method, c.ts.URL+path, bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := (&http.Client{Jar: c.jar, Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = res.Body.Close() }() //nolint:errcheck
	raw, _ := io.ReadAll(res.Body)
	var parsed map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &parsed)
	}
	// Mirror the SPA bootstrap: capture access tokens wherever the API hands
	// them out (login/setup/refresh) and attach them to later requests.
	if tok, ok := parsed["access_token"].(string); ok && tok != "" {
		c.token = tok
	}
	return res.StatusCode, parsed, res.Header
}

func (c *client) get(t *testing.T, path string) (int, map[string]any) {
	code, body, _ := c.do(t, "GET", path, "", nil)
	return code, body
}

func (c *client) post(t *testing.T, path, body string) (int, map[string]any) {
	code, parsed, _ := c.do(t, "POST", path, body, nil)
	return code, parsed
}

func (c *client) patch(t *testing.T, path, body string) (int, map[string]any) {
	code, parsed, _ := c.do(t, "PATCH", path, body, nil)
	return code, parsed
}

func (c *client) put(t *testing.T, path, body string) (int, map[string]any) {
	code, parsed, _ := c.do(t, "PUT", path, body, nil)
	return code, parsed
}

// postRaw is post for a response that is not JSON (CSV): the body is
// returned as text.
func (c *client) postRaw(t *testing.T, path, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest("POST", c.ts.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := (&http.Client{Jar: c.jar, Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

// setCookie extracts the lumen_refresh value from response headers.
func setCookie(hdr http.Header) string {
	for _, sc := range hdr.Values("Set-Cookie") {
		if strings.HasPrefix(sc, refreshCookieHdr) {
			return strings.Split(strings.TrimPrefix(sc, refreshCookieHdr), ";")[0]
		}
	}
	return ""
}

// postgresHostPort extracts host:port from a postgres DSN (no credentials).
func mustAtoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("atoi %q: %v", s, err)
	}
	return n
}

func postgresHostPort(dsn string) (string, string) {
	// postgres://user:pass@host:port/db?...
	rest := dsn[strings.Index(dsn, "@")+1:]
	rest = rest[:strings.Index(rest, "/")]
	parts := strings.Split(rest, ":")
	return parts[0], parts[1]
}

// startPostgresWithLogs returns the DSN plus a log-dump closure.
func startPostgresWithLogs(t *testing.T, ctx context.Context) (string, func() string) { //nolint:revive // test helper
	dsn := func(host, port string) string {
		return fmt.Sprintf("postgres://lumen:lumen@%s:%s/lumen?sslmode=disable", host, port)
	}
	req := testcontainers.ContainerRequest{
		Image:        "postgres:18.7-alpine",
		Env:          map[string]string{"POSTGRES_USER": "lumen", "POSTGRES_PASSWORD": "lumen", "POSTGRES_DB": "lumen"},
		ExposedPorts: []string{"5432/tcp"},
		// The server binds 5432 while still initializing (SQLSTATE 57P03), so
		// waiting for the open port loses the race; wait until it answers SQL.
		WaitingFor: wait.ForSQL("5432/tcp", "pgx", func(host string, port network.Port) string {
			return dsn(host, port.Port())
		}).WithStartupTimeout(120 * time.Second),
	}
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{ContainerRequest: req, Started: true})
	if err != nil {
		t.Fatalf("postgres container: %v", err)
	}
	t.Cleanup(func() { _ = c.Terminate(ctx) })
	host, _ := c.Host(ctx)
	port, _ := c.MappedPort(ctx, "5432/tcp")
	logs := func() string {
		raw, lerr := c.Logs(ctx)
		if lerr != nil {
			return "log error: " + lerr.Error()
		}
		out, _ := io.ReadAll(raw)
		return string(out)
	}
	return dsn(host, port.Port()), logs
}

func startRedis(t *testing.T, ctx context.Context) *goredis.Client { //nolint:revive
	t.Helper()
	req := testcontainers.ContainerRequest{
		Image:        "redis:8-alpine",
		ExposedPorts: []string{"6379/tcp"},
		WaitingFor:   wait.ForListeningPort("6379/tcp").WithStartupTimeout(90 * time.Second),
	}
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{ContainerRequest: req, Started: true})
	if err != nil {
		t.Fatalf("redis container: %v", err)
	}
	t.Cleanup(func() { _ = c.Terminate(ctx) })
	host, _ := c.Host(ctx)
	port, _ := c.MappedPort(ctx, "6379/tcp")
	client, err := redisadapter.NewClient(fmt.Sprintf("%s:%s", host, port.Port()), "")
	if err != nil {
		t.Fatalf("redis client: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func applyMigrations(t *testing.T, dsn string) {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }() //nolint:errcheck
	fsys, err := migrations.FS()
	if err != nil {
		t.Fatal(err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, fsys)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Up(context.Background()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
}

// testLogger discards service logs unless LUMEN_TEST_VERBOSE is set, which
// routes them to stderr for debugging a failing stack.
func testLogger() *slog.Logger {
	if os.Getenv("LUMEN_TEST_VERBOSE") != "" {
		return slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newStack(t *testing.T, ipLimit int) *testStack {
	t.Helper()
	return newStackWith(t, ipLimit, settings.Workspace{})
}

// newStackWith is newStack with a workspace-settings baseline from the
// "environment", for tests of settings precedence.
func newStackWith(t *testing.T, ipLimit int, env settings.Workspace) *testStack {
	t.Helper()
	ctx := context.Background()
	dsn, pgLogs := startPostgresWithLogs(t, ctx)
	pgHost, pgPort := postgresHostPort(dsn)
	redisClient := startRedis(t, ctx)
	applyMigrations(t, dsn)

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)

	repos := postgres.NewRepositories(pool)
	if ipLimit > 0 {
		app.SetLoginLimits(ipLimit, 5)
		defer app.SetLoginLimits(0, 0)
	}
	secrets, err := crypto.NewSecrets([]byte(testMasterKey))
	if err != nil {
		t.Fatalf("secrets: %v", err)
	}
	queryCache := redisadapter.NewCache(redisClient)
	collector := telemetry.NewCollector()
	services := app.New(app.Deps{
		Users:      repos.Users,
		Tokens:     repos.Token,
		Audit:      repos.Audit,
		DataSource: repos.DataSource,
		Semantic:   repos.Semantic,
		// Content repositories. Without them every chart, dashboard and
		// share endpoint fails with a recovered nil-pointer 500 and the suite
		// silently loses that whole surface.
		Charts:      repos.Charts,
		Dashboards:  repos.Dashboards,
		Shares:      repos.Shares,
		Settings:    repos.Settings,
		Governance:  repos.Governance,
		Lineage:     repos.Lineage,
		Metrics:     repos.Metrics,
		History:     repos.History,
		SavedViews:  repos.SavedViews,
		EnvSettings: env,
		Driver:      pgdriver.NewWithPolicy(datasource.NetworkPolicy{AllowPrivateRanges: true, AllowLoopback: true, AllowedPorts: []int{5432, mustAtoi(t, pgPort)}}),
		Executor:    pgdriver.NewWithPolicy(datasource.NetworkPolicy{AllowPrivateRanges: true, AllowLoopback: true, AllowedPorts: []int{5432, mustAtoi(t, pgPort)}}),
		Cache:       queryCache,
		CacheTTL:    5 * time.Minute,
		Secrets:     secrets,
		Hasher:      crypto.NewPasswordHasher(),
		Issuer:      mustIssuer(t),
		Generator:   crypto.NewPasswordHasher(),
		Limiter:     redisadapter.NewRateLimiter(redisClient),
		Clock:       testClock{},
		Logger:      testLogger(),
		AccessTTL:   15 * time.Minute,
		Telemetry:   collector,
	})

	srv := httpadapter.NewServer(httpadapter.ServerOptions{
		Version:      "test",
		DB:           pool,
		Services:     services,
		CookieSecure: false,
		Telemetry:    collector,
	})
	ts := httptest.NewServer(srv.Routes())
	t.Cleanup(ts.Close)

	stack := &testStack{ts: ts, redis: redisClient, pool: pool, services: services, pgHost: pgHost, pgPort: pgPort, pgLog: pgLogs, metrics: collector}
	// Dump postgres errors on failure: registered AFTER the terminate cleanup
	// (LIFO) so the container is still alive when this runs.
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("POSTGRES LOGS:\n%s", pgLogs())
		}
	})
	stack.admin = stack.newClient()
	return stack
}

func (s *testStack) newClient() *client {
	jar, err := cookiejar.New(nil)
	if err != nil {
		panic(err)
	}
	return &client{ts: s.ts, jar: jar}
}

func mustIssuer(t *testing.T) *crypto.JWTIssuer {
	t.Helper()
	issuer, err := crypto.NewJWTIssuer([]byte(testJWTSecret))
	if err != nil {
		t.Fatal(err)
	}
	return issuer
}

type testClock struct{}

func (testClock) Now() time.Time { return time.Now().UTC() }

func (s *testStack) setupAsAdmin(t *testing.T) {
	t.Helper()
	code, body := s.admin.post(t, "/api/auth/setup", fmt.Sprintf(
		`{"name":"Owner","email":"owner@lumen.local","password":%q}`, strongPassword))
	if code != 201 {
		t.Fatalf("setup: status %d body %v", code, body)
	}
}

func (s *testStack) loginAs(t *testing.T, email, password string) *client {
	t.Helper()
	c := s.newClient()
	code, body := c.post(t, "/api/auth/login", fmt.Sprintf(`{"email":%q,"password":%q}`, email, password))
	if code != 200 {
		t.Fatalf("login %s: status %d body %v", email, code, body)
	}
	return c
}

func (s *testStack) createViaAdmin(t *testing.T, email, password, role string) map[string]any {
	t.Helper()
	code, body := s.admin.post(t, "/api/users", fmt.Sprintf(
		`{"name":"%s","email":%q,"password":%q,"role":%q}`, strings.Split(email, "@")[0], email, password, role))
	if code != 201 {
		t.Fatalf("create user %s: status %d body %v", email, code, body)
	}
	return body
}

// ---- the security suite --------------------------------------------------------

func TestAuthFlowSecurity(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test (needs Docker)")
	}
	// Generous IP limit for the flow tests; the dedicated rate-limit test uses
	// default limits on its own stack.
	s := newStack(t, 10000)

	t.Run("setup_status_then_setup_then_locked", func(t *testing.T) {
		code, body := s.admin.get(t, "/api/auth/setup-status")
		if code != 200 || body["setup_required"] != true {
			t.Fatalf("setup-status: %d %v", code, body)
		}
		s.setupAsAdmin(t)

		code, body = s.admin.get(t, "/api/auth/setup-status")
		if code != 200 || body["setup_required"] != false {
			t.Fatalf("setup-status after setup: %d %v", code, body)
		}
		code, _ = s.admin.post(t, "/api/auth/setup", `{"name":"X","email":"x@x.local","password":"Another-Pass-1"}`)
		if code != 409 {
			t.Fatalf("second setup must be 409, got %d", code)
		}
	})

	t.Run("me_requires_auth", func(t *testing.T) {
		bare := s.newClient()
		code, _ := bare.get(t, "/api/auth/me")
		if code != 401 {
			t.Fatalf("unauthenticated /me must be 401, got %d", code)
		}
	})

	t.Run("admin_me_and_wrong_password", func(t *testing.T) {
		code, me := s.admin.get(t, "/api/auth/me")
		if code != 200 || me["role"] != "admin" {
			t.Fatalf("admin me: %d %v", code, me)
		}
		wrong := s.newClient()
		code, _ = wrong.post(t, "/api/auth/login", `{"email":"owner@lumen.local","password":"Nope-1234"}`)
		if code != 401 {
			t.Fatalf("wrong password must be 401, got %d", code)
		}
	})

	t.Run("viewer_cannot_reach_admin_or_editor_endpoints", func(t *testing.T) {
		s.createViaAdmin(t, "viewer@lumen.local", strongPassword, "viewer")
		viewer := s.loginAs(t, "viewer@lumen.local", strongPassword)

		code, _ := viewer.get(t, "/api/auth/me")
		if code != 200 {
			t.Fatalf("viewer /me must work, got %d", code)
		}
		for _, path := range []string{"/api/users", "/api/audit", "/api/audit/export"} {
			code, body := viewer.get(t, path)
			if code != 403 {
				t.Fatalf("viewer GET %s must be 403, got %d %v", path, code, body)
			}
		}
		code, _ = viewer.post(t, "/api/users", `{"name":"x","email":"x@x.local","password":"Another-Pass-1","role":"admin"}`)
		if code != 403 {
			t.Fatalf("viewer POST /users must be 403, got %d", code)
		}
	})

	t.Run("editor_cannot_reach_admin_endpoints", func(t *testing.T) {
		s.createViaAdmin(t, "editor@lumen.local", strongPassword, "editor")
		editor := s.loginAs(t, "editor@lumen.local", strongPassword)

		code, _ := editor.post(t, "/api/users", `{"name":"x","email":"y@y.local","password":"Another-Pass-1","role":"editor"}`)
		if code != 403 {
			t.Fatalf("editor POST /users must be 403, got %d", code)
		}
		code, _ = editor.get(t, "/api/audit")
		if code != 403 {
			t.Fatalf("editor GET /audit must be 403, got %d", code)
		}
	})

	t.Run("refresh_rotation_reuse_revokes_family", func(t *testing.T) {
		s.createViaAdmin(t, "rotator@lumen.local", strongPassword, "viewer")

		// Manual cookie flow: login captures token A.
		c := s.newClient()
		code, _, hdr := c.do(t, "POST", "/api/auth/login", fmt.Sprintf(`{"email":"rotator@lumen.local","password":%q}`, strongPassword), nil)
		if code != 200 {
			t.Fatalf("login: %d", code)
		}
		tokenA := setCookie(hdr)
		if tokenA == "" {
			t.Fatal("login must set refresh cookie")
		}

		// Rotate A -> B.
		code, _, hdr = c.do(t, "POST", "/api/auth/refresh", "", map[string]string{"Cookie": refreshCookieHdr + tokenA})
		if code != 200 {
			t.Fatalf("rotate A: %d", code)
		}
		tokenB := setCookie(hdr)
		if tokenB == "" || tokenB == tokenA {
			t.Fatal("rotation must issue a new cookie")
		}

		// Replay A (stolen token): must be rejected...
		code, _ = c.post(t, "/api/auth/refresh", "")
		_ = code
		code, _, _ = c.do(t, "POST", "/api/auth/refresh", "", map[string]string{"Cookie": refreshCookieHdr + tokenA})
		if code != 401 {
			t.Fatalf("replay of rotated token must be 401, got %d", code)
		}

		// ...and the family dies: the legitimate token B is now rejected too.
		code, _, _ = c.do(t, "POST", "/api/auth/refresh", "", map[string]string{"Cookie": refreshCookieHdr + tokenB})
		if code != 401 {
			t.Fatalf("family must be revoked after reuse, got %d", code)
		}
	})

	t.Run("last_admin_guards", func(t *testing.T) {
		_, me := s.admin.get(t, "/api/auth/me")
		adminID := me["id"].(string)
		code, _ := s.admin.patch(t, "/api/users/"+adminID, `{"role":"editor"}`)
		if code != 403 {
			t.Fatalf("self role change must be 403, got %d", code)
		}
		s.createViaAdmin(t, "admin2@lumen.local", strongPassword, "admin")
		second := s.loginAs(t, "admin2@lumen.local", strongPassword)
		_, secondMe := second.get(t, "/api/auth/me")
		secondID := secondMe["id"].(string)
		code, _ = s.admin.patch(t, "/api/users/"+secondID, `{"role":"editor"}`)
		if code != 200 {
			t.Fatalf("demote second admin must work, got %d", code)
		}
	})

	t.Run("deactivated_user_sessions_die_and_login_fails", func(t *testing.T) {
		s.createViaAdmin(t, "temp@lumen.local", strongPassword, "editor")
		temp := s.loginAs(t, "temp@lumen.local", strongPassword)
		code, me := temp.get(t, "/api/auth/me")
		if code != 200 {
			t.Fatalf("temp /me: %d", code)
		}
		tempID := me["id"].(string)

		code, _ = s.admin.patch(t, "/api/users/"+tempID, `{"is_active":false}`)
		if code != 200 {
			t.Fatalf("deactivate: %d", code)
		}
		code, _ = temp.post(t, "/api/auth/refresh", "")
		if code == 200 {
			t.Fatal("deactivated user must not refresh")
		}
	})

	t.Run("audit_records_auth_and_user_events", func(t *testing.T) {
		code, body := s.admin.get(t, "/api/audit?page_size=200")
		if code != 200 {
			t.Fatalf("audit list: %d %v", code, body)
		}
		items := body["items"].([]any)
		actions := map[string]bool{}
		for _, item := range items {
			ev := item.(map[string]any)
			actions[ev["action"].(string)] = true
		}
		for _, want := range []string{"auth.setup", "auth.login", "auth.login_failed", "user.create", "user.update", "auth.refresh", "auth.refresh_reuse"} {
			if !actions[want] {
				t.Fatalf("audit missing %q; saw %v", want, actions)
			}
		}
	})

	t.Run("audit_csv_export", func(t *testing.T) {
		req, _ := http.NewRequest("GET", s.ts.URL+"/api/audit/export", nil)
		req.Header.Set("Authorization", "Bearer "+s.admin.token)
		res, err := (&http.Client{Jar: s.admin.jar}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }() //nolint:errcheck
		raw, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 || !strings.HasPrefix(string(raw), "id,at,actor_email") {
			t.Fatalf("csv export: %d %q", res.StatusCode, string(raw[:minInt(80, len(raw))]))
		}
		if !strings.Contains(string(raw), "auth.setup") {
			t.Fatal("csv must contain setup event")
		}
	})
}

func TestLoginRateLimiting(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test (needs Docker)")
	}
	// Fresh stack with DEFAULT limits (ip 10/min, email 5/15min).
	s := newStack(t, 0)
	s.setupAsAdmin(t)

	const target = "stuff@lumen.local"
	var lastCode int
	for i := 0; i < 8; i++ {
		c := s.newClient()
		code, _ := c.post(t, "/api/auth/login", fmt.Sprintf(`{"email":%q,"password":"Wr0ng-Attempt!"}`, target))
		lastCode = code
		if code == 429 {
			break
		}
	}
	if lastCode != 429 {
		t.Fatalf("expected 429 after repeated failures, got %d", lastCode)
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
