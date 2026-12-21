package http_test

// Resource-level policy tests (ADR-0013, V2 §5.2): every role boundary the
// authz matrix declares is exercised through the real HTTP stack, so the
// enforced policy and the declared policy cannot drift apart silently.

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// send is do without the response headers.
func (c *client) send(t *testing.T, method, path, body string, headers map[string]string) (int, map[string]any) {
	t.Helper()
	code, parsed, _ := c.do(t, method, path, body, headers)
	return code, parsed
}

func TestResourcePolicyMatrix(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test (needs Docker)")
	}
	s := newStack(t, 10000)
	s.setupAsAdmin(t)
	dsID := seedSemantic(t, s)

	s.createViaAdmin(t, "m-editor@lumen.local", strongPassword, "editor")
	s.createViaAdmin(t, "m-editor2@lumen.local", strongPassword, "editor")
	s.createViaAdmin(t, "m-viewer@lumen.local", strongPassword, "viewer")
	editor := s.loginAs(t, "m-editor@lumen.local", strongPassword)
	editor2 := s.loginAs(t, "m-editor2@lumen.local", strongPassword)
	viewer := s.loginAs(t, "m-viewer@lumen.local", strongPassword)

	t.Run("datasource_catalog_read_is_open_and_redacted", func(t *testing.T) {
		bare := s.newClient()
		if code, _ := bare.get(t, "/api/datasources"); code != 401 {
			t.Fatalf("unauthenticated list must be 401, got %d", code)
		}
		for name, c := range map[string]*client{"editor": editor, "viewer": viewer} {
			code, body := c.get(t, "/api/datasources")
			if code != 200 {
				t.Fatalf("%s list datasources: %d %v", name, code, body)
			}
			item := body["items"].([]any)[0].(map[string]any)
			if item["id"] != dsID || item["name"] == "" {
				t.Fatalf("%s must see identity fields, got %v", name, item)
			}
			cfg, ok := item["config"].(map[string]any)
			if !ok {
				t.Fatalf("%s: config must be an object, got %T", name, item["config"])
			}
			if cfg["host"] != "" || cfg["user"] != "" || cfg["database"] != "" || cfg["port"] != float64(0) {
				t.Fatalf("%s must receive a redacted config, got %v", name, cfg)
			}
			if item["last_error"] != nil {
				t.Fatalf("%s must not see the last error, got %v", name, item["last_error"])
			}
			raw := fmt.Sprintf("%v", body)
			if strings.Contains(raw, s.pgHost) {
				t.Fatalf("%s response leaks the database host %q", name, s.pgHost)
			}
		}
		// Admins still see connection details (never the password).
		code, body := s.admin.get(t, "/api/datasources")
		if code != 200 {
			t.Fatalf("admin list: %d", code)
		}
		cfg := body["items"].([]any)[0].(map[string]any)["config"].(map[string]any)
		if cfg["host"] != s.pgHost {
			t.Fatalf("admin must see the host, got %v", cfg)
		}
		// Management stays admin-only even though the resource is visible.
		for _, path := range []string{"/api/datasources/" + dsID + "/snapshot"} {
			if code, _ := viewer.get(t, path); code != 403 {
				t.Fatalf("viewer GET %s must be 403, got %d", path, code)
			}
		}
		if code, _ := editor.send(t, http.MethodDelete, "/api/datasources/"+dsID, "", nil); code != 403 {
			t.Fatalf("editor delete datasource must be 403, got %d", code)
		}
	})

	t.Run("published_semantic_is_readable_working_set_is_admin_only", func(t *testing.T) {
		for name, c := range map[string]*client{"viewer": viewer, "editor": editor} {
			code, body := c.get(t, "/api/semantic/datasources/"+dsID+"/versions/latest")
			if code != 200 {
				t.Fatalf("%s latest version: %d %v", name, code, body)
			}
			if body["number"] != float64(1) {
				t.Fatalf("%s must see the published version number, got %v", name, body["number"])
			}
			if code, _ := c.get(t, fmt.Sprintf("/api/semantic/datasources/%s/versions/%v", dsID, body["number"])); code != 200 {
				t.Fatalf("%s specific version: %d", name, code)
			}
			if code, _ := c.get(t, "/api/semantic/datasources/"+dsID+"/working"); code != 403 {
				t.Fatalf("%s working set must be 403, got %d", name, code)
			}
			if code, _ := c.post(t, "/api/semantic/datasources/"+dsID+"/publish", ""); code != 403 {
				t.Fatalf("%s publish must be 403, got %d", name, code)
			}
		}
	})

	t.Run("editor_builds_a_chart_from_the_readable_catalog", func(t *testing.T) {
		// The regression this guards: non-admins used to get 403 on the
		// data-source list and could not use the builder at all.
		code, body := editor.post(t, "/api/query/run", fmt.Sprintf(
			`{"data_source_id":%q,"spec":{"model":"users","measures":["row_count"],"limit":10}}`, dsID))
		if code != 200 || body["ok"] != true {
			t.Fatalf("editor query: %d %v", code, body)
		}
		code, chart := editor.post(t, "/api/charts", fmt.Sprintf(
			`{"name":"Editor chart","data_source_id":%q,"viz_type":"table","query_spec":{"model":"users","measures":["row_count"],"limit":10}}`, dsID))
		if code != 201 {
			t.Fatalf("editor create chart: %d %v", code, chart)
		}
		chartID := chart["id"].(string)
		if code, _ := viewer.get(t, "/api/charts/"+chartID); code != 403 {
			t.Fatalf("viewer must not read another user's private chart, got %d", code)
		}
		if code, _ := viewer.post(t, "/api/charts", `{"name":"x"}`); code != 403 {
			t.Fatalf("viewer create chart must be 403, got %d", code)
		}
	})

	t.Run("workspace_visibility_is_read_sharing_only", func(t *testing.T) {
		code, dash := editor.post(t, "/api/dashboards", `{"name":"Matrix dashboard"}`)
		if code != 201 {
			t.Fatalf("editor create dashboard: %d %v", code, dash)
		}
		dashID := dash["id"].(string)

		// Private: other editor and viewer cannot even read it.
		for name, c := range map[string]*client{"editor2": editor2, "viewer": viewer} {
			if code, _ := c.get(t, "/api/dashboards/"+dashID); code != 403 {
				t.Fatalf("%s read of private dashboard must be 403, got %d", name, code)
			}
		}
		// Owner shares it with the workspace. The metadata update rotates the
		// ETag, so later layout writes must present the new one.
		code, patched := editor.send(t, http.MethodPatch, "/api/dashboards/"+dashID, `{"visibility":"workspace"}`, nil)
		if code != 200 {
			t.Fatalf("owner set visibility: %d %v", code, patched)
		}
		etag, ok := patched["etag"].(string)
		if !ok || etag == "" {
			t.Fatalf("metadata update must return the new etag, got %v", patched)
		}
		layout := `{"layout":[],"filters":[],"settings":{},"cards":[]}`
		for name, c := range map[string]*client{"editor2": editor2, "viewer": viewer} {
			if code, _ := c.get(t, "/api/dashboards/"+dashID); code != 200 {
				t.Fatalf("%s read of shared dashboard must be 200, got %d", name, code)
			}
			if code, _ := c.send(t, http.MethodPut, "/api/dashboards/"+dashID+"/layout", layout, map[string]string{"If-Match": etag}); code != 403 {
				t.Fatalf("%s layout update on another user's dashboard must be 403, got %d", name, code)
			}
			if code, _ := c.send(t, http.MethodDelete, "/api/dashboards/"+dashID, "", nil); code != 403 {
				t.Fatalf("%s delete of another user's dashboard must be 403, got %d", name, code)
			}
		}
		if code, _ := viewer.post(t, "/api/dashboards", `{"name":"nope"}`); code != 403 {
			t.Fatalf("viewer create dashboard must be 403, got %d", code)
		}
		// The owner can still edit their own dashboard.
		if code, _ := editor.send(t, http.MethodPut, "/api/dashboards/"+dashID+"/layout", layout, map[string]string{"If-Match": etag}); code != 200 {
			t.Fatalf("owner layout update: %d", code)
		}
	})

	t.Run("share_links_are_managed_by_the_dashboard_owner_or_admin", func(t *testing.T) {
		code, dash := editor.post(t, "/api/dashboards", `{"name":"Share matrix"}`)
		if code != 201 {
			t.Fatalf("create dashboard: %d %v", code, dash)
		}
		dashID := dash["id"].(string)

		if code, _ := editor2.post(t, "/api/dashboards/"+dashID+"/share", "{}"); code != 403 {
			t.Fatalf("editor2 share of another user's dashboard must be 403, got %d", code)
		}
		if code, _ := editor2.get(t, "/api/dashboards/"+dashID+"/share"); code != 403 {
			t.Fatalf("editor2 list of another user's links must be 403, got %d", code)
		}
		code, link := editor.post(t, "/api/dashboards/"+dashID+"/share", `{"expires_in_hours":1}`)
		if code != 201 {
			t.Fatalf("owner share: %d %v", code, link)
		}
		linkID := link["id"].(string)
		token := link["token"].(string)

		// Before this fix only admins could revoke anything, so an editor
		// could mint a public link and never take it back.
		if code, _ := editor2.send(t, http.MethodDelete, "/api/share/"+linkID, "", nil); code != 403 {
			t.Fatalf("editor2 revoke of another user's link must be 403, got %d", code)
		}
		if code, _ := viewer.send(t, http.MethodDelete, "/api/share/"+linkID, "", nil); code != 403 {
			t.Fatalf("viewer revoke must be 403, got %d", code)
		}
		bare := s.newClient()
		if code, _ := bare.get(t, "/api/public/dashboards/"+token); code != 200 {
			t.Fatalf("link must still be live, got %d", code)
		}
		if code, _ := editor.send(t, http.MethodDelete, "/api/share/"+linkID, "", nil); code != 204 {
			t.Fatalf("owner revoke: %d", code)
		}
		if code, _ := bare.get(t, "/api/public/dashboards/"+token); code != 404 {
			t.Fatalf("revoked link must be 404, got %d", code)
		}

		// Admin can revoke anyone's link.
		code, link2 := editor.post(t, "/api/dashboards/"+dashID+"/share", "{}")
		if code != 201 {
			t.Fatalf("owner share 2: %d %v", code, link2)
		}
		if code, _ := s.admin.send(t, http.MethodDelete, "/api/share/"+link2["id"].(string), "", nil); code != 204 {
			t.Fatalf("admin revoke: %d", code)
		}
		if code, _ := s.admin.send(t, http.MethodDelete, "/api/share/00000000-0000-0000-0000-000000000000", "", nil); code != 404 {
			t.Fatalf("revoke of unknown link must be 404, got %d", code)
		}
	})

	t.Run("export_is_open_to_all_roles_and_requires_auth", func(t *testing.T) {
		spec := fmt.Sprintf(`{"data_source_id":%q,"spec":{"model":"users","measures":["row_count"],"limit":10}}`, dsID)
		for name, c := range map[string]*client{"viewer": viewer, "editor": editor} {
			code, body := c.post(t, "/api/exports/csv", spec)
			if code != 200 {
				t.Fatalf("%s export: %d %v", name, code, body)
			}
		}
		bare := s.newClient()
		if code, _ := bare.post(t, "/api/exports/csv", spec); code != 401 {
			t.Fatalf("unauthenticated export must be 401, got %d", code)
		}
	})
}
