package http_test

// The admin metrics endpoint's authorization gate (Phase 14), exercised
// through the real stack: anonymous 401, editor 403, admin 200 with a real
// document — the request middleware counts these very requests, so the
// rendered body must contain them.

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// getRaw is do without the JSON parsing, for text/plain documents.
func (c *client) getRaw(t *testing.T, path string) (int, string, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, c.ts.URL+path, bytes.NewReader(nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := (&http.Client{Jar: c.jar, Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer func() { _ = res.Body.Close() }() //nolint:errcheck
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw), res.Header.Get("Content-Type")
}

func TestAdminMetricsGate(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test (needs Docker)")
	}
	s := newStack(t, 10000)
	s.setupAsAdmin(t)
	s.createViaAdmin(t, "m-metrics-editor@lumen.local", strongPassword, "editor")
	editor := s.loginAs(t, "m-metrics-editor@lumen.local", strongPassword)

	t.Run("anonymous_is_401", func(t *testing.T) {
		if code, _ := s.newClient().get(t, "/api/admin/metrics"); code != 401 {
			t.Fatalf("anonymous metrics: %d", code)
		}
	})

	t.Run("editor_is_403", func(t *testing.T) {
		if code, _ := editor.get(t, "/api/admin/metrics"); code != 403 {
			t.Fatalf("editor metrics: %d", code)
		}
	})

	t.Run("admin_gets_a_real_document", func(t *testing.T) {
		code, body, header := s.admin.getRaw(t, "/api/admin/metrics")
		if code != 200 {
			t.Fatalf("admin metrics: %d", code)
		}
		if !strings.Contains(header, "text/plain") {
			t.Fatalf("content type: %q", header)
		}
		if !strings.Contains(body, "http_requests_total") {
			t.Fatalf("the request middleware must count these very requests:\n%s", body)
		}
		if !strings.Contains(body, `route="/api/admin/metrics"`) {
			t.Fatalf("the route template must be the label, never the concrete path:\n%s", body)
		}
		if strings.Contains(body, "auth_failures_total") == false || !strings.Contains(body, `reason="unauthorized"`) {
			t.Fatalf("the anonymous attempt above must be counted:\n%s", body)
		}
	})
}
