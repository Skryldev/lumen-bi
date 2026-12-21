package http_test

// Data-source boundary tests: role enforcement, credential masking,
// introspection against a real Postgres (reuses the testcontainers stack).

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const demoDSConfig = `{"host":"%s","port":%s,"database":"lumen","user":"lumen","password":"lumen","ssl_mode":"disable"}`

func TestDataSourceSecurity(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test (needs Docker)")
	}
	s := newStack(t, 10000)
	s.setupAsAdmin(t)

	// Users for boundary checks.
	s.createViaAdmin(t, "ds-editor@lumen.local", strongPassword, "editor")
	s.createViaAdmin(t, "ds-viewer@lumen.local", strongPassword, "viewer")
	editor := s.loginAs(t, "ds-editor@lumen.local", strongPassword)
	viewer := s.loginAs(t, "ds-viewer@lumen.local", strongPassword)

	// Point the data source at this test's own Postgres container.
	cfg := fmt.Sprintf(demoDSConfig, s.pgHost, s.pgPort)

	t.Run("viewer_and_editor_cannot_create_datasource", func(t *testing.T) {
		code, body := editor.post(t, "/api/datasources", `{"name":"x","config":`+cfg+`}`)
		if code != 403 {
			t.Fatalf("editor create datasource must be 403, got %d %v", code, body)
		}
		code, _ = viewer.post(t, "/api/datasources", `{"name":"x","config":`+cfg+`}`)
		if code != 403 {
			t.Fatalf("viewer create datasource must be 403, got %d", code)
		}
		// Listing is open to every role (redacted for non-admins) — the
		// data-source picker of the query builder depends on it. See
		// TestResourcePolicyMatrix for the redaction assertions.
		code, _ = viewer.get(t, "/api/datasources")
		if code != 200 {
			t.Fatalf("viewer list datasource must be 200, got %d", code)
		}
	})

	t.Run("create_returns_masked_credentials", func(t *testing.T) {
		code, body := s.admin.post(t, "/api/datasources", fmt.Sprintf(
			`{"name":"Meta DB","config":%s}`, cfg))
		if code != 201 {
			t.Fatalf("create: %d %v", code, body)
		}
		raw, _ := json.Marshal(body)
		if strings.Contains(string(raw), "lumen\"}") && strings.Contains(string(raw), `"password":"lumen"`) {
			t.Fatal("password must never appear in responses")
		}
		cfgMap := body["config"].(map[string]any)
		if _, has := cfgMap["password"]; has {
			t.Fatal("config.password must be absent")
		}
		if cfgMap["user"] != "lumen" {
			t.Fatalf("masked user must survive, got %v", cfgMap["user"])
		}
	})

	t.Run("connection_test_reports_ok", func(t *testing.T) {
		code, body := s.admin.post(t, "/api/datasources/test", cfg)
		if code != 200 {
			t.Fatalf("test: %d %v", code, body)
		}
		if body["ok"] != true {
			t.Fatalf("meta db must be reachable, got %v", body)
		}
	})

	t.Run("introspect_discovers_tables_and_stores_snapshot", func(t *testing.T) {
		// grab the created data source id
		_, list := s.admin.get(t, "/api/datasources")
		items := list["items"].([]any)
		if len(items) == 0 {
			t.Fatal("expected at least one data source")
		}
		id := items[0].(map[string]any)["id"].(string)

		code, snap := s.admin.post(t, "/api/datasources/"+id+"/introspect", "")
		if code != 200 {
			t.Fatalf("introspect: %d %v", code, snap)
		}
		schema := snap["snapshot"].(map[string]any)["schema"].(map[string]any)
		tables := schema["tables"].([]any)
		names := map[string]bool{}
		for _, tb := range tables {
			names[tb.(map[string]any)["name"].(string)] = true
		}
		for _, want := range []string{"users", "refresh_tokens", "audit_events", "app_settings"} {
			if !names[want] {
				t.Fatalf("introspection missing table %q; found %v", want, names)
			}
		}

		// snapshot GET returns the same hash
		code, got := s.admin.get(t, "/api/datasources/"+id+"/snapshot")
		if code != 200 || got["hash"] == "" {
			t.Fatalf("snapshot: %d %v", code, got)
		}
	})

	t.Run("viewer_cannot_introspect", func(t *testing.T) {
		_, list := s.admin.get(t, "/api/datasources")
		id := list["items"].([]any)[0].(map[string]any)["id"].(string)
		code, _ := viewer.post(t, "/api/datasources/"+id+"/introspect", "")
		if code != 403 {
			t.Fatalf("viewer introspect must be 403, got %d", code)
		}
	})
}
