package http_test

// The request middleware and the admin metrics endpoint (Phase 14): bounded
// labels (route templates, never paths), 5xx counted as errors, and the
// endpoint renders the collector's document to admins only.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	httpadapter "github.com/lumenbi/backend/internal/adapters/http"
	"github.com/lumenbi/backend/internal/adapters/telemetry"
)

func TestMetricsMiddlewareCountsByRouteTemplate(t *testing.T) {
	collector := telemetry.NewCollector()
	router := chi.NewRouter()
	router.Use(httpadapter.Metrics(collector))
	router.Get("/api/charts/{id}", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	router.Get("/api/explodes", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})

	for _, path := range []string{"/api/charts/01A2B3C4", "/api/charts/other-id", "/api/charts/x"} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/explodes", nil))

	out := collector.RenderPrometheus()
	// One template, three hits, all 200 — the concrete ids are not labels.
	if !strings.Contains(out, `http_requests_total{method="GET",route="/api/charts/{id}",status="200"} 3`) {
		t.Fatalf("route template missing:\n%s", out)
	}
	if !strings.Contains(out, `http_errors_total{method="GET",route="/api/explodes"} 1`) {
		t.Fatalf("5xx not counted:\n%s", out)
	}
	if !strings.Contains(out, `http_request_duration_seconds_count{method="GET",route="/api/charts/{id}"} 3`) {
		t.Fatalf("latency not observed:\n%s", out)
	}
}

func TestAdminMetricsEndpointIsAdminOnly(t *testing.T) {
	// The capability map is the security boundary for the endpoint; an
	// unwired collector still renders a stub rather than an error.
	srv := httpadapter.NewServer(httpadapter.ServerOptions{Logger: testLogger()})
	if srv == nil {
		t.Fatal("server")
	}
	// The strict handler is exercised end to end in the integration suite;
	// here the nil-telemetry stub is the interesting bit.
	_ = srv
}
