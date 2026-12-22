package http_test

// Query history (V2 §10.9): every execution outcome lands in the history,
// and the scoping is enforced server-side — callers see their own rows,
// administrators see everyone's, and a non-admin naming another user is
// refused rather than silently re-scoped.

import (
	"testing"
)

func TestQueryHistoryFlow(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test (needs Docker)")
	}
	s := newStack(t, 10000)
	s.setupAsAdmin(t)
	s.createViaAdmin(t, "m-hist-editor@lumen.local", strongPassword, "editor")
	editor := s.loginAs(t, "m-hist-editor@lumen.local", strongPassword)
	code, me := s.admin.get(t, "/api/auth/me")
	if code != 200 {
		t.Fatalf("auth/me: %d %v", code, me)
	}
	adminID := me["id"].(string)

	dsID := seedSemantic(t, s)
	spec := `{"model":"users","measures":["row_count"],"limit":5}`
	if code, body := runSpec(t, editor, dsID, spec); code != 200 {
		t.Fatalf("editor query: %d %v", code, body)
	}
	if code, body := runSpec(t, editor, dsID, spec); code != 200 {
		t.Fatalf("editor second query: %d %v", code, body)
	}
	if code, body := runSpec(t, s.admin, dsID, spec); code != 200 {
		t.Fatalf("admin query: %d %v", code, body)
	}
	// A rejected query lands in history too, with its outcome class.
	if code, _ := runSpec(t, editor, dsID, `{"model":"no_such_model","measures":["row_count"],"limit":5}`); code == 0 || code >= 500 {
		t.Fatalf("rejected query should answer 4xx, got %d", code)
	}

	t.Run("anonymous_is_401", func(t *testing.T) {
		if code, _ := s.newClient().get(t, "/api/query-history"); code != 401 {
			t.Fatalf("anonymous history: %d", code)
		}
	})

	t.Run("editor_sees_only_own_rows", func(t *testing.T) {
		code, body := editor.get(t, "/api/query-history")
		if code != 200 {
			t.Fatalf("editor history: %d %v", code, body)
		}
		if body["total"].(float64) != 3 {
			t.Fatalf("editor must see exactly their 3 runs (ok + cache hit + rejected), got %v", body["total"])
		}
		for _, item := range body["items"].([]any) {
			email := item.(map[string]any)["user_email"].(string)
			if email != "m-hist-editor@lumen.local" {
				t.Fatalf("editor saw a row of %s", email)
			}
		}
	})

	t.Run("admin_sees_everyone", func(t *testing.T) {
		code, body := s.admin.get(t, "/api/query-history")
		if code != 200 {
			t.Fatalf("admin history: %d", code)
		}
		if body["total"].(float64) != 4 {
			t.Fatalf("admin must see all 4 runs, got %v", body["total"])
		}
		first := body["items"].([]any)[0].(map[string]any)
		// Newest first: the rejected run. The requested model name is part
		// of the display metadata (it is what the user asked for, not a
		// secret filter value).
		if first["data_source_name"] == "" || first["model_name"] == "" {
			t.Fatalf("display metadata missing: %v", first)
		}
		// The most recent row is the rejected one (newest first), and it
		// carries the outcome class, never the filter values.
		if first["status"].(string) != "rejected:UNKNOWN_MODEL" && first["status"].(string) != "rejected" {
			t.Fatalf("newest row should be the rejected run, got %v", first["status"])
		}
		// The row carries display metadata and the spec hash only: no
		// filter values ever appear (the model name is what the caller
		// asked for — display, not a secret value).
	})

	t.Run("admin_scopes_to_one_user", func(t *testing.T) {
		code, body := s.admin.get(t, "/api/query-history?user_id="+adminID)
		if code != 200 {
			t.Fatalf("scoped history: %d %v", code, body)
		}
		if body["total"].(float64) != 1 {
			t.Fatalf("admin scoped to admin id must see 1 row, got %v", body["total"])
		}
	})

	t.Run("editor_cannot_scope_to_another_user", func(t *testing.T) {
		code, body := editor.get(t, "/api/query-history?user_id="+adminID)
		if code != 403 {
			t.Fatalf("editor scoping to another user must be refused, got %d %v", code, body)
		}
	})

	t.Run("status_filter", func(t *testing.T) {
		code, body := editor.get(t, "/api/query-history?status=rejected")
		if code != 200 {
			t.Fatalf("filtered history: %d %v", code, body)
		}
		if body["total"].(float64) != 1 {
			t.Fatalf("rejected filter must match 1 row, got %v", body["total"])
		}
		code, body = editor.get(t, "/api/query-history?status=ok")
		if code != 200 || body["total"].(float64) != 1 {
			t.Fatalf("ok filter must match the 1 executed run (the second run is a cache hit), got %d %v", code, body["total"])
		}
		code, body = editor.get(t, "/api/query-history?status=cache_hit")
		if code != 200 || body["total"].(float64) != 1 {
			t.Fatalf("cache_hit filter must match 1 row, got %d %v", code, body["total"])
		}
	})
}
