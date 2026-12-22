package http_test

// Readiness (Phase 14 / NFR-R3): /ready reports per-check state; only the
// metadata database and the migration state gate readiness. A Redis outage
// is reported as degraded and must never flip the report to not_ready —
// the cache degrades to direct execution without touching correctness or
// authorization.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	httpadapter "github.com/lumenbi/backend/internal/adapters/http"
)

type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

type fakeVersioner struct {
	version int64
	err     error
}

func (f fakeVersioner) AppliedVersion(context.Context) (int64, error) { return f.version, f.err }

type fakeShipped struct {
	version int64
	err     error
}

func (f fakeShipped) LatestVersion() (int64, error) { return f.version, f.err }

func newReadyServer(db, redis error, applied, shipped int64, versionErr error) *httpadapter.Server {
	return httpadapter.NewServer(httpadapter.ServerOptions{
		Version:    "test",
		DB:         fakePinger{err: db},
		Logger:     testLogger(),
		Versioner:  fakeVersioner{version: applied, err: versionErr},
		Migrations: fakeShipped{version: shipped},
		Redis:      fakePinger{err: redis},
	})
}

func readyStatus(t *testing.T, srv *httpadapter.Server, path string) (int, httpadapter.Readiness) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	srv.Routes().ServeHTTP(rec, req)
	var report httpadapter.Readiness
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("readiness body: %v (%s)", err, rec.Body.String())
	}
	return rec.Code, report
}

func TestReadyAllGreen(t *testing.T) {
	srv := newReadyServer(nil, nil, 10, 10, nil)
	code, report := readyStatus(t, srv, "/readyz")
	if code != http.StatusOK || report.Status != httpadapter.Ready {
		t.Fatalf("status %d %s", code, report.Status)
	}
	if report.Checks.Database != "ok" || report.Checks.Migrations != "ok" || report.Checks.Redis != "ok" {
		t.Fatalf("checks: %+v", report.Checks)
	}
}

func TestReadyRedisOutageNeverGates(t *testing.T) {
	srv := newReadyServer(nil, errors.New("down"), 10, 10, nil)
	code, report := readyStatus(t, srv, "/readyz")
	if code != http.StatusOK || report.Status != httpadapter.Ready {
		t.Fatalf("a cache outage must not gate readiness: %d %s", code, report.Status)
	}
	if report.Checks.Redis != "degraded" {
		t.Fatalf("redis check: %q", report.Checks.Redis)
	}
	// The database check is independent and still green.
	if report.Checks.Database != "ok" {
		t.Fatalf("database check: %q", report.Checks.Database)
	}
}

func TestReadyDatabaseOutageFails(t *testing.T) {
	srv := newReadyServer(errors.New("down"), nil, 10, 10, nil)
	code, report := readyStatus(t, srv, "/readyz")
	if code != http.StatusServiceUnavailable || report.Status != httpadapter.NotReady {
		t.Fatalf("a database outage must fail readiness: %d %s", code, report.Status)
	}
	if report.Checks.Database != "fail" || report.Checks.Migrations != "fail" {
		t.Fatalf("checks: %+v", report.Checks)
	}
}

func TestReadyMigrationsPending(t *testing.T) {
	srv := newReadyServer(nil, nil, 9, 10, nil)
	code, report := readyStatus(t, srv, "/readyz")
	if code != http.StatusServiceUnavailable || report.Status != httpadapter.NotReady {
		t.Fatalf("an outrun binary must not be ready: %d %s", code, report.Status)
	}
	if report.Checks.Migrations != "pending" {
		t.Fatalf("migrations check: %q", report.Checks.Migrations)
	}
}

func TestReadyMigrationCheckFailureFailsClosed(t *testing.T) {
	srv := newReadyServer(nil, nil, 0, 10, errors.New("store unreadable"))
	code, report := readyStatus(t, srv, "/readyz")
	if code != http.StatusServiceUnavailable || report.Status != httpadapter.NotReady {
		t.Fatalf("an unreadable store must fail closed: %d %s", code, report.Status)
	}
}

func TestReadyBothRouteShapes(t *testing.T) {
	srv := newReadyServer(nil, nil, 10, 10, nil)
	// The bare probe route and the contract route report the same state.
	for _, path := range []string{"/readyz", "/api/ready"} {
		code, report := readyStatus(t, srv, path)
		if code != http.StatusOK || report.Status != httpadapter.Ready {
			t.Fatalf("%s: status %d %s", path, code, report.Status)
		}
	}
}
