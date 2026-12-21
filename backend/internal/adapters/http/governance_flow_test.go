package http_test

// Governance integration tests (Phase 12): row and column policies stored
// through the admin API, resolved for every query, on every path — run,
// explain, CSV export, a saved chart, a public share link — against the
// same cache everyone uses; and what happens when a later publish leaves a
// policy inapplicable.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const totalSpec = `{"model":"orders","measures":["revenue"],"limit":10}`

func TestGovernanceEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test (needs Docker)")
	}
	ctx := context.Background()
	s := newStack(t, 10000)
	s.setupAsAdmin(t)
	shop := seedShop(t, s)
	s.createViaAdmin(t, "gov-editor@lumen.local", strongPassword, "editor")
	s.createViaAdmin(t, "gov-viewer@lumen.local", strongPassword, "viewer")
	s.createViaAdmin(t, "gov-other@lumen.local", strongPassword, "viewer")
	editor, viewer, other := s.loginAs(t, "gov-editor@lumen.local", strongPassword), s.loginAs(t, "gov-viewer@lumen.local", strongPassword), s.loginAs(t, "gov-other@lumen.local", strongPassword)
	ds := shop.dsID
	userID := func(c *client) string {
		t.Helper()
		_, me := c.get(t, "/api/auth/me")
		return me["id"].(string)
	}
	editorID, viewerID := userID(editor), userID(viewer)
	var editorRow string // the editor's own row policy, created below
	policies := "/api/datasources/" + ds + "/policies"

	body := func(spec string) string {
		return fmt.Sprintf(`{"data_source_id":%q,"spec":%s}`, ds, spec)
	}
	// list returns the data source's policies and the version they were
	// checked against.
	list := func() (int, []map[string]any) {
		t.Helper()
		code, got := s.admin.get(t, policies)
		if code != 200 || got["data_source_id"] != ds {
			t.Fatalf("list policies: %d %v", code, got)
		}
		items, _ := got["policies"].([]any)
		out := make([]map[string]any, 0, len(items))
		for _, item := range items {
			out = append(out, item.(map[string]any))
		}
		return int(got["semantic_version"].(float64)), out
	}
	create := func(policy string) (int, map[string]any) {
		t.Helper()
		return s.admin.post(t, policies, policy)
	}
	// createOK stores a policy that must be accepted and returns its id.
	createOK := func(policy string) string {
		t.Helper()
		code, got := create(policy)
		if code != 201 || got["status"] != "ok" {
			t.Fatalf("create policy %s: %d %v", policy, code, got)
		}
		return got["id"].(string)
	}
	// total runs the one-measure query and returns the total and the cached flag.
	total := func(c *client) (float64, bool) {
		t.Helper()
		code, got := c.post(t, "/api/query/run", body(totalSpec))
		if code != 200 || got["ok"] != true {
			t.Fatalf("total revenue: %d %v", code, got)
		}
		return rowsOf(t, got)[""], got["cached"] == true
	}
	effective := func(user string) map[string]any {
		t.Helper()
		code, got := s.admin.get(t, policies+"/effective?user_id="+user)
		if code != 200 {
			t.Fatalf("effective policies for %s: %d %v", user, code, got)
		}
		return got
	}
	strs := func(v any) string {
		t.Helper()
		raw, _ := json.Marshal(v)
		return string(raw)
	}

	t.Run("policies_are_admin_only", func(t *testing.T) {
		policy := `{"name":"x","kind":"row","field":"orders.status","op":"eq","value":"paid"}`
		for name, c := range map[string]*client{"anonymous": s.newClient(), "viewer": viewer, "editor": editor} {
			want := 401
			if name != "anonymous" {
				want = 403
			}
			if code, _ := c.get(t, policies); code != want {
				t.Errorf("%s: list must be %d, got %d", name, want, code)
			}
			if code, _ := c.post(t, policies, policy); code != want {
				t.Errorf("%s: create must be %d, got %d", name, want, code)
			}
			if code, _ := c.get(t, policies+"/effective?user_id="+viewerID); code != want {
				t.Errorf("%s: effective must be %d, got %d", name, want, code)
			}
		}
		if code, _ := viewer.send(t, "DELETE", "/api/policies/"+uuid.NewString(), "", nil); code != 403 {
			t.Fatalf("a viewer must not delete a policy: %d", code)
		}
	})

	t.Run("a_policy_is_checked_against_the_published_layer_before_it_is_stored", func(t *testing.T) {
		version, before := list()
		if version < 1 {
			t.Fatalf("the statuses are checked against a published version: %d", version)
		}
		refused := []struct {
			policy  string
			message string
			details []string // loc → expected value
		}{
			{`{"name":"Ghost","kind":"row","field":"orders.region","op":"eq","value":"west"}`, "not a dimension", nil},
			{`{"name":"Measure","kind":"row","field":"orders.revenue","op":"gt","value":1}`, "not a dimension", nil},
			{`{"name":"Type","kind":"row","field":"orders.status","op":"eq","value":1}`, "cannot be applied", nil},
			{`{"name":"Range","kind":"row","field":"orders.status","op":"between","value":["a","b"]}`, "between requires ISO date", []string{"value"}},
			{`{"name":"Relative","kind":"row","field":"orders.placed_at","op":"relative","value":"today"}`, "not available", []string{"op"}},
			{`{"name":"Admin","kind":"row","role":"admin","field":"orders.status","op":"eq","value":"paid"}`, "administrators are not subject", []string{"role"}},
			{`{"name":"Secret","kind":"column","hidden":["orders.secret"]}`, "not a field", []string{"hidden"}},
			{`{"name":"Empty","kind":"column","hidden":[]}`, "at least one field", []string{"hidden"}},
			{`{"name":"Bare","kind":"row","field":"status","op":"eq","value":"paid"}`, "model.name", []string{"field"}},
			{`{"name":"List","kind":"row","field":"orders.status","op":"eq","value":["paid"]}`, "exactly one value", []string{"value"}},
		}
		for _, tc := range refused {
			gotStatus, got := create(tc.policy)
			if gotStatus != 400 || got["code"] != "INVALID_SPEC" || !strings.Contains(fmt.Sprint(got["message"]), tc.message) {
				t.Errorf("%s: want 400 INVALID_SPEC mentioning %q, got %d %v", tc.policy[:18], tc.message, gotStatus, got)
				continue
			}
			details, _ := got["details"].([]any)
			for _, key := range tc.details {
				detailValue(t, details, key)
			}
		}
		// The request shape is closed, and a policy needs a published layer.
		if code, _ := create(`{"name":"X","kind":"row","field":"orders.status","op":"eq","value":"paid","priority":1}`); code != 400 {
			t.Fatalf("an unknown field must be rejected, got %d", code)
		}
		if code, _ := s.admin.post(t, "/api/datasources/"+uuid.NewString()+"/policies", `{"name":"X","kind":"row"}`); code != 404 {
			t.Fatalf("an unknown data source must be 404, got %d", code)
		}
		if _, after := list(); len(after) != len(before) {
			t.Fatalf("a refused policy must not be stored: %v", after)
		}
	})

	t.Run("a_row_policy_narrows_every_path_for_its_role_and_nobody_else", func(t *testing.T) {
		paid := createOK(`{"name":"Paid only","kind":"row","role":"viewer","field":"orders.status","op":"eq","value":"paid"}`)
		_ = paid

		// The same query, three principals, one cache: each gets their own
		// rows and never the other's entry.
		if got, cached := total(s.admin); got != 600 || cached {
			t.Fatalf("before anyone else runs: admin %v cached=%v", got, cached)
		}
		if got, cached := total(s.admin); got != 600 || !cached {
			t.Fatalf("admin: %v cached=%v", got, cached)
		}
		if got, cached := total(viewer); got != 300 || cached {
			t.Fatalf("viewer must see the paid orders only, from its own entry: %v cached=%v", got, cached)
		}
		if got, cached := total(viewer); got != 300 || !cached {
			t.Fatalf("viewer again: %v cached=%v", got, cached)
		}
		if got, _ := total(other); got != 300 {
			t.Fatalf("a role policy reaches every viewer: %v", got)
		}
		// An editor without a policy returns the same rows as the admin, so
		// they share one entry — isolation is by policy, not by identity.
		if got, cached := total(editor); got != 600 || !cached {
			t.Fatalf("an editor without a policy shares the unrestricted entry: %v cached=%v", got, cached)
		}
		if got, _ := total(s.admin); got != 600 {
			t.Fatalf("admin after the restricted runs: %v", got)
		}
		if got, _ := total(viewer); got != 300 {
			t.Fatalf("viewer after the unrestricted runs: %v", got)
		}

		// A client filter narrows; it cannot widen.
		byStatus := `{"model":"orders","measures":["revenue"],"dimensions":[{"name":"status"}],"limit":10}`
		if got := runOK(t, viewer, ds, byStatus); len(got) != 1 || got["paid"] != 300 {
			t.Fatalf("by status: %v", got)
		}
		if got := runOK(t, viewer, ds, `{"model":"orders","measures":["revenue"],"dimensions":[{"name":"status"}],"filters":[{"field":"status","op":"eq","value":"refunded"}],"limit":10}`); len(got) != 0 {
			t.Fatalf("a filter cannot lift a policy: %v", got)
		}
		if got := runOK(t, editor, ds, byStatus); len(got) != 2 || got["refunded"] != 300 {
			t.Fatalf("the same query is open to the editor: %v", got)
		}

		// Explain names the policy without its value; validate and export
		// carry it.
		mine := explain(t, viewer, ds, totalSpec, false)
		theirs := explain(t, editor, ds, totalSpec, false)
		if mine["policy"] == nil || theirs["policy"] != nil || mine["plan_hash"] == theirs["plan_hash"] {
			t.Fatalf("explain must show whose plan carries a policy: %v %v", mine["policy"], theirs["policy"])
		}
		policy := mine["policy"].(map[string]any)
		pred := policy["predicates"].([]any)[0].(map[string]any)
		if pred["values"] != nil || pred["field"].(map[string]any)["name"] != "status" || policy["policy_version"] == "" || policy["policy_version"] != effective(viewerID)["policy_version"] {
			t.Fatalf("the policy is explained by field and version, never by value: %v", policy)
		}
		code, csv := viewer.postRaw(t, "/api/exports/csv", body(byStatus))
		if code != 200 || !strings.Contains(csv, "paid,300") || strings.Contains(csv, "refunded") {
			t.Fatalf("the export carries the policy: %d %q", code, csv)
		}
		code, got := viewer.post(t, "/api/query/validate", body(`{"model":"orders","measures":["revenue"],"dimensions":[{"name":"country"}]}`))
		if code != 200 || got["ok"] != true {
			t.Fatalf("validate under a row policy: %d %v", code, got)
		}

		// The audit trail has the change, and every restricted query names
		// the policy version it ran under.
		var created int
		if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action = 'policy.create' AND metadata->>'name' = 'Paid only' AND actor_id::text = $1`, userID(s.admin)).Scan(&created); err != nil || created != 1 {
			t.Fatalf("policy.create audit: %d %v", created, err)
		}
		var version *string
		if err := s.pool.QueryRow(ctx, `SELECT metadata->>'policy_version' FROM audit_events WHERE action = 'query.run' AND actor_id::text = $1 AND metadata->>'status' = 'ok' ORDER BY at DESC LIMIT 1`, viewerID).Scan(&version); err != nil || version == nil || *version == "" {
			t.Fatalf("a restricted query must be audited with its policy version: %v %v", version, err)
		}
		if err := s.pool.QueryRow(ctx, `SELECT metadata->>'policy_version' FROM audit_events WHERE action = 'query.run' AND actor_id::text = $1 AND metadata->>'status' = 'ok' ORDER BY at DESC LIMIT 1`, userID(s.admin)).Scan(&version); err != nil || version != nil {
			t.Fatalf("an unrestricted query carries no policy version: %v %v", version, err)
		}
	})

	t.Run("effective_answers_what_a_user_sees", func(t *testing.T) {
		got := effective(viewerID)
		if rows, _ := got["rows"].([]any); len(rows) != 1 || strs(rows[0]) != `{"field":"orders.status","op":"eq","value":"paid"}` {
			t.Fatalf("viewer: %v", got["rows"])
		}
		if names, _ := got["policies"].([]any); strs(names) != `["Paid only"]` || got["role"] != "viewer" || strs(got["hidden"]) != `[]` {
			t.Fatalf("viewer: %v", got)
		}
		if got := effective(editorID); len(got["rows"].([]any)) != 0 || len(got["hidden"].([]any)) != 0 || got["policy_version"] != nil {
			t.Fatalf("an editor without policies has nothing to carry: %v", got)
		}
		if got := effective(userID(s.admin)); len(got["rows"].([]any)) != 0 || got["policy_version"] != nil {
			t.Fatalf("an administrator is never restricted: %v", got)
		}
		if code, _ := s.admin.get(t, policies+"/effective?user_id="+uuid.NewString()); code != 404 {
			t.Fatalf("an unknown user must be 404, got %d", code)
		}
		if code, _ := s.admin.get(t, policies+"/effective"); code != 400 {
			t.Fatalf("user_id is required, got %d", code)
		}
	})

	t.Run("a_user_policy_hides_a_field_on_every_path_and_travels_with_a_share_link", func(t *testing.T) {
		createOK(fmt.Sprintf(`{"name":"Editor's country","kind":"column","user_id":%q,"hidden":["customers.country"]}`, editorID))
		editorRow = createOK(fmt.Sprintf(`{"name":"Editor's orders","kind":"row","user_id":%q,"field":"orders.status","op":"in","value":["paid"]}`, editorID))

		byCountry := `{"model":"orders","measures":["revenue"],"dimensions":[{"name":"country"}],"limit":10}`
		for _, path := range []string{"/api/query/run", "/api/exports/csv"} {
			wantError(t, editor, path, body(byCountry), 403, "RESTRICTED_FIELD")
		}
		wantError(t, editor, "/api/charts", fmt.Sprintf(`{"name":"Nope","data_source_id":%q,"viz_type":"table","query_spec":%s}`, ds, byCountry), 403, "RESTRICTED_FIELD")
		// The field is open to a viewer; the viewer's own row policy still
		// narrows the rows.
		if got := runOK(t, viewer, ds, byCountry); got["IR"] != 100 || got["DE"] != 200 {
			t.Fatalf("the same query is open to a viewer: %v", got)
		}
		if got := runOK(t, editor, ds, totalSpec); got[""] != 300 {
			t.Fatalf("the user's row policy: %v", got)
		}
		got := effective(editorID)
		if strs(got["hidden"]) != `["customers.country"]` || len(got["rows"].([]any)) != 1 {
			t.Fatalf("editor: %v", got)
		}

		// The link exposes what its owner may see.
		code, chart := editor.post(t, "/api/charts", fmt.Sprintf(
			`{"name":"Editor's view","data_source_id":%q,"viz_type":"table","query_spec":{"model":"orders","measures":["distinct_orders"],"dimensions":[{"name":"category_name"}],"limit":10}}`, ds))
		if code != 201 {
			t.Fatalf("create chart: %d %v", code, chart)
		}
		code, dash := editor.post(t, "/api/dashboards", `{"name":"Editor's board"}`)
		if code != 201 {
			t.Fatalf("create dashboard: %d %v", code, dash)
		}
		dashID := dash["id"].(string)
		code, meta := editor.patch(t, "/api/dashboards/"+dashID, `{"visibility":"workspace"}`)
		if code != 200 {
			t.Fatalf("share dashboard: %d %v", code, meta)
		}
		layout := fmt.Sprintf(`{"layout":[],"filters":[],"settings":{},"cards":[{"id":%q,"kind":"chart","chart_id":%q,"position":{"x":0,"y":0,"w":6,"h":4}}]}`, uuid.NewString(), chart["id"].(string))
		if code, out := editor.send(t, "PUT", "/api/dashboards/"+dashID+"/layout", layout, map[string]string{"If-Match": meta["etag"].(string)}); code != 200 {
			t.Fatalf("layout: %d %v", code, out)
		}
		code, link := editor.post(t, "/api/dashboards/"+dashID+"/share", `{"expires_in_hours":1}`)
		if code != 201 {
			t.Fatalf("share: %d %v", code, link)
		}
		token := link["token"].(string)
		bare := s.newClient()
		code, full := bare.get(t, "/api/public/dashboards/"+token)
		if code != 200 {
			t.Fatalf("public dashboard: %d %v", code, full)
		}
		cardID := full["cards"].([]any)[0].(map[string]any)["id"].(string)
		code, out := bare.post(t, "/api/public/query", fmt.Sprintf(`{"token":%q,"card_id":%q}`, token, cardID))
		if code != 200 || out["ok"] != true {
			t.Fatalf("public card query: %d %v", code, out)
		}
		if rows := rowsOf(t, out); len(rows) != 2 || rows["Books"] != 2 || rows["Toys"] != 1 {
			t.Fatalf("the refunded order's category must not appear on the link: %v", rows)
		}
	})

	t.Run("a_policy_can_be_changed_disabled_and_removed_and_the_change_is_immediate", func(t *testing.T) {
		_, all := list()
		var paid string
		for _, p := range all {
			if p["name"] == "Paid only" {
				paid = p["id"].(string)
			}
		}
		if paid == "" {
			t.Fatalf("Paid only not listed: %v", all)
		}
		path := "/api/policies/" + paid

		// A change that would not apply is refused and leaves the policy alone.
		code, _ := s.admin.patch(t, path, `{"value":7}`)
		if code != 400 {
			t.Fatalf("a number for a text field must be 400, got %d", code)
		}
		if got := runOK(t, viewer, ds, `{"model":"orders","measures":["revenue"],"dimensions":[{"name":"status"}],"limit":10}`); len(got) != 1 || got["paid"] != 300 {
			t.Fatalf("a refused change must leave the policy alone: %v", got)
		}

		// A changed value is a new policy version: the viewer's next query is
		// not served the entry produced under the old rule.
		before := effective(viewerID)["policy_version"]
		if code, got := s.admin.patch(t, path, `{"value":"refunded"}`); code != 200 || got["status"] != "ok" {
			t.Fatalf("patch: %d %v", code, got)
		}
		after := effective(viewerID)["policy_version"]
		code, got := viewer.post(t, "/api/query/run", body(`{"model":"orders","measures":["revenue"],"dimensions":[{"name":"status"}],"limit":10}`))
		if code != 200 || got["cached"] == true || len(rowsOf(t, got)) != 1 || rowsOf(t, got)["refunded"] != 300 {
			t.Fatalf("after the change: %d %v", code, got)
		}
		if before == after {
			t.Fatal("a changed rule must change the policy version")
		}

		// Disabling lifts the restriction at once — and the viewers rejoin
		// everyone else's cache entry, because they now return the same rows.
		if code, got := s.admin.patch(t, path, `{"enabled":false}`); code != 200 || got["enabled"] != false {
			t.Fatalf("disable: %d %v", code, got)
		}
		if rows, _ := total(viewer); rows != 600 {
			t.Fatalf("a disabled policy applies to nobody: %v", rows)
		}
		if rows, _ := total(other); rows != 600 {
			t.Fatalf("…to no viewer at all: %v", rows)
		}
		if code, _ := s.admin.send(t, "DELETE", path, "", nil); code != 204 {
			t.Fatalf("delete: %d", code)
		}
		if code, _ := s.admin.get(t, policies+"/effective?user_id="+viewerID); code != 200 {
			t.Fatalf("effective after delete: %d", code)
		} else if got := effective(viewerID); got["policy_version"] != nil {
			t.Fatalf("a deleted policy leaves nothing: %v", got)
		}
		if code, _ := s.admin.send(t, "DELETE", path, "", nil); code != 404 {
			t.Fatalf("deleting twice must be 404, got %d", code)
		}
		for action, want := range map[string]int{"policy.update": 2, "policy.delete": 1} {
			var n int
			if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action = $1 AND entity_id::text = $2`, action, paid).Scan(&n); err != nil || n != want {
				t.Fatalf("%s audit: %d, want %d (%v)", action, n, want, err)
			}
		}
	})

	t.Run("a_publish_that_breaks_a_policy_is_reported_and_never_widens_access", func(t *testing.T) {
		paid := createOK(`{"name":"Paid only, again","kind":"row","role":"viewer","field":"orders.status","op":"eq","value":"paid"}`)
		if rows, _ := total(viewer); rows != 300 {
			t.Fatalf("before the publish: %v", rows)
		}

		// The working set loses the dimension both row policies filter on.
		code, working := s.admin.get(t, "/api/semantic/datasources/"+ds+"/working")
		if code != 200 {
			t.Fatalf("working set: %d %v", code, working)
		}
		var dimension string
		for _, d := range working["dimensions"].([]any) {
			m := d.(map[string]any)
			if m["name"] == "status" && m["model_id"] == shop.orders {
				dimension = m["id"].(string)
			}
		}
		if dimension == "" {
			t.Fatalf("orders.status not in the working set: %v", working["dimensions"])
		}
		if code, _ := s.admin.send(t, "DELETE", "/api/semantic/dimensions/"+dimension, "", nil); code != 204 {
			t.Fatalf("delete dimension: %d", code)
		}
		code, published := s.admin.post(t, "/api/semantic/datasources/"+ds+"/publish", "")
		if code != 201 {
			t.Fatalf("the publish itself succeeds: %d %v", code, published)
		}
		// Both policies that name the field are reported, each with why.
		problems, _ := published["policy_problems"].([]any)
		reported := map[string]bool{}
		for _, p := range problems {
			m := p.(map[string]any)
			problem, _ := m["problem"].(map[string]any)
			if m["status"] != "broken" || problem["code"] != "INVALID_SPEC" || !strings.Contains(problem["message"].(string), "not a dimension") {
				t.Fatalf("a reported policy: %v", m)
			}
			reported[m["id"].(string)] = true
		}
		if len(problems) != 2 || !reported[paid] || !reported[editorRow] {
			t.Fatalf("the publish must report exactly the two policies it broke: %v", reported)
		}
		_, all := list()
		for _, id := range []string{paid, editorRow} {
			var found map[string]any
			for _, p := range all {
				if p["id"] == id {
					found = p
				}
			}
			if found == nil || found["status"] != "broken" {
				t.Fatalf("the list must show %s as broken: %v", id, found)
			}
		}
		var n int
		if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action = 'policy.broken'`).Scan(&n); err != nil || n != 1 {
			t.Fatalf("policy.broken audit: %d %v", n, err)
		}

		// Both principals are refused — not shown everything, not served a
		// stale entry — with one message that tells them what to do; the
		// details name the rule for whoever reports the request id.
		for name, c := range map[string]*client{"viewer": viewer, "editor": editor} {
			code, got := c.post(t, "/api/query/run", body(totalSpec))
			if code != 500 || got["code"] != "POLICY_BROKEN" {
				t.Fatalf("%s: a broken policy must refuse the query: %d %v", name, code, got)
			}
			if message := fmt.Sprint(got["message"]); strings.Contains(message, "status") || strings.Contains(message, "paid") {
				t.Fatalf("%s: the message tells the user what to do, not what the policy is: %v", name, got)
			}
			details, _ := got["details"].([]any)
			if detailValue(t, details, "field") != "orders.status" || detailValue(t, details, "reason") == "<nil>" {
				t.Fatalf("%s: the details name the rule for the administrator: %v", name, details)
			}
			if code, _ := c.post(t, "/api/exports/csv", body(totalSpec)); code != 500 {
				t.Fatalf("%s: export refuses the same way: %d", name, code)
			}
		}
		// A principal no broken policy reaches is unaffected.
		if rows, _ := total(s.admin); rows != 600 {
			t.Fatalf("an administrator is never restricted: %v", rows)
		}
		if got := effective(viewerID); len(got["rows"].([]any)) != 1 {
			t.Fatalf("the policy still applies to the viewer: %v", got)
		}

		// Disabling is the remedy, and it is allowed for a broken policy;
		// editing it into another rule on the missing field, or switching it
		// back on, is not.
		if code, got := s.admin.patch(t, "/api/policies/"+paid, `{"value":"shipped"}`); code != 400 {
			t.Fatalf("editing a broken policy into another broken rule must be 400, got %d %v", code, got)
		}
		if code, got := s.admin.patch(t, "/api/policies/"+paid, `{"enabled":false}`); code != 200 || got["status"] != "broken" || got["enabled"] != false {
			t.Fatalf("a broken policy can be switched off: %d %v", code, got)
		}
		if rows, _ := total(viewer); rows != 600 {
			t.Fatalf("with the policy off the viewer is unrestricted again: %v", rows)
		}
		if code, _ := editor.post(t, "/api/query/run", body(totalSpec)); code != 500 {
			t.Fatalf("the editor's own broken policy still refuses: %d", code)
		}
		if code, _ := s.admin.patch(t, "/api/policies/"+editorRow, `{"enabled":false}`); code != 200 {
			t.Fatalf("the editor's policy can be switched off too: %d", code)
		}
		if rows, _ := total(editor); rows != 600 {
			t.Fatalf("and the editor is unrestricted again: %v", rows)
		}
		if code, _ := s.admin.patch(t, "/api/policies/"+paid, `{"enabled":true}`); code != 400 {
			t.Fatalf("a policy that cannot apply must not be switched back on, got %d", code)
		}
	})
}
