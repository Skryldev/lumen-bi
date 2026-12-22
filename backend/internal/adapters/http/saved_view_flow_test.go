package http_test

// Saved views (V2 §10.10): visibility and ownership through the shared
// content rules, gate-validated specs, version bumps, and duplication.

import (
	"fmt"
	"testing"
)

// del sends DELETE and ignores the (empty) body.
func (c *client) del(t *testing.T, path string) (int, map[string]any) {
	code, parsed, _ := c.do(t, "DELETE", path, "", nil)
	return code, parsed
}

const viewSpec = `{"model":"users","measures":["row_count"],"limit":5}`

func TestSavedViewFlow(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test (needs Docker)")
	}
	s := newStack(t, 10000)
	s.setupAsAdmin(t)
	s.createViaAdmin(t, "m-views-editor@lumen.local", strongPassword, "editor")
	s.createViaAdmin(t, "m-views-viewer@lumen.local", strongPassword, "viewer")
	editor := s.loginAs(t, "m-views-editor@lumen.local", strongPassword)
	viewer := s.loginAs(t, "m-views-viewer@lumen.local", strongPassword)
	dsID := seedSemantic(t, s)

	t.Run("editor_creates_and_reads_own", func(t *testing.T) {
		code, body := editor.post(t, "/api/saved-views", fmt.Sprintf(
			`{"name":"My view","data_source_id":%q,"query_spec":%s,"visibility":"workspace"}`, dsID, viewSpec))
		if code != 201 {
			t.Fatalf("create: %d %v", code, body)
		}
		if body["version"].(float64) != 1 {
			t.Fatalf("a new view starts at version 1: %v", body["version"])
		}
		id := body["id"].(string)

		code, got := editor.get(t, "/api/saved-views/"+id)
		if code != 200 || got["name"] != "My view" {
			t.Fatalf("get: %d %v", code, got)
		}
		spec := got["query_spec"].(map[string]any)
		if spec["model"] != "users" {
			t.Fatalf("spec round-trip: %v", spec)
		}
	})

	t.Run("invalid_spec_is_refused_at_save_time", func(t *testing.T) {
		code, body := editor.post(t, "/api/saved-views", fmt.Sprintf(
			`{"name":"Bad","data_source_id":%q,"query_spec":{"model":"no_such_model","measures":["row_count"],"limit":5}}`, dsID))
		if code != 400 {
			t.Fatalf("an ungovernable spec must be refused with 400, got %d %v", code, body)
		}
	})

	t.Run("viewer_cannot_create_but_can_read_workspace", func(t *testing.T) {
		code, body := viewer.post(t, "/api/saved-views", fmt.Sprintf(
			`{"name":"V","data_source_id":%q,"query_spec":%s}`, dsID, viewSpec))
		if code != 403 {
			t.Fatalf("viewer create must be 403, got %d %v", code, body)
		}
		code, list := viewer.get(t, "/api/saved-views")
		if code != 200 {
			t.Fatalf("viewer list: %d", code)
		}
		if total := list["total"].(float64); total < 1 {
			t.Fatalf("viewer must see the workspace view, got %v", total)
		}
	})

	t.Run("private_view_is_invisible_to_others", func(t *testing.T) {
		code, created := editor.post(t, "/api/saved-views", fmt.Sprintf(
			`{"name":"Secret","data_source_id":%q,"query_spec":%s}`, dsID, viewSpec))
		if code != 201 {
			t.Fatalf("create private: %d", code)
		}
		id := created["id"].(string)
		if code, _ := viewer.get(t, "/api/saved-views/"+id); code != 403 {
			t.Fatalf("a private view must be 403 for others, got %d", code)
		}
		if code, _ := s.admin.get(t, "/api/saved-views/"+id); code != 200 {
			t.Fatalf("admin must read any view, got %d", code)
		}
	})

	t.Run("update_bumps_version_and_owner_edits", func(t *testing.T) {
		code, created := editor.post(t, "/api/saved-views", fmt.Sprintf(
			`{"name":"To edit","data_source_id":%q,"query_spec":%s}`, dsID, viewSpec))
		if code != 201 {
			t.Fatalf("create: %d", code)
		}
		id := created["id"].(string)
		if code, got := viewer.patch(t, "/api/saved-views/"+id, `{"name":"Hijacked"}`); code != 403 {
			t.Fatalf("viewer edit must be 403, got %d %v", code, got)
		}
		code, got := editor.patch(t, "/api/saved-views/"+id, `{"name":"Edited"}`)
		if code != 200 {
			t.Fatalf("owner edit: %d %v", code, got)
		}
		if got["version"].(float64) != 2 || got["name"] != "Edited" {
			t.Fatalf("version must bump to 2: %v %v", got["version"], got["name"])
		}
	})

	t.Run("duplicate_copies_under_the_copier", func(t *testing.T) {
		code, created := editor.post(t, "/api/saved-views", fmt.Sprintf(
			`{"name":"Original","data_source_id":%q,"query_spec":%s,"visibility":"workspace"}`, dsID, viewSpec))
		if code != 201 {
			t.Fatalf("create: %d", code)
		}
		id := created["id"].(string)
		code, dup := editor.post(t, "/api/saved-views/"+id+"/duplicate", "")
		if code != 201 {
			t.Fatalf("duplicate: %d %v", code, dup)
		}
		if dup["name"] != "Original (copy)" {
			t.Fatalf("duplicate metadata: %v", dup)
		}
		// A viewer may read the workspace original but may not copy it.
		if code, _ := viewer.post(t, "/api/saved-views/"+id+"/duplicate", ""); code != 403 {
			t.Fatalf("viewer duplicate must be 403, got %d", code)
		}
	})

	t.Run("owner_deletes_admin_deletes_any", func(t *testing.T) {
		code, created := editor.post(t, "/api/saved-views", fmt.Sprintf(
			`{"name":"Doomed","data_source_id":%q,"query_spec":%s}`, dsID, viewSpec))
		if code != 201 {
			t.Fatalf("create: %d", code)
		}
		id := created["id"].(string)
		if code, _ := editor.del(t, "/api/saved-views/"+id); code != 204 {
			t.Fatalf("owner delete: %d", code)
		}
		if code, _ := editor.get(t, "/api/saved-views/"+id); code != 404 {
			t.Fatalf("deleted view must be 404, got %d", code)
		}
		// An admin may delete someone else's view.
		code, created = editor.post(t, "/api/saved-views", fmt.Sprintf(
			`{"name":"Admin doomed","data_source_id":%q,"query_spec":%s}`, dsID, viewSpec))
		if code != 201 {
			t.Fatalf("create: %d", code)
		}
		if code, _ := s.admin.del(t, "/api/saved-views/"+created["id"].(string)); code != 204 {
			t.Fatalf("admin delete: %d", code)
		}
	})
}
