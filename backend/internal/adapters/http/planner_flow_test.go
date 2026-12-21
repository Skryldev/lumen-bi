package http_test

// Planner integration tests (Phase 7): the query engine end to end — HTTP,
// the published semantic layer, the planner, the compiler and a real
// PostgreSQL — with relationships of one, two and three hops. The two-hop
// case is the defect this phase exists to fix: before the planner, a model
// two hops away was joined straight to the base table on a column the base
// table does not have.

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lumenbi/backend/internal/domain/querying"
	"github.com/lumenbi/backend/internal/domain/user"
)

// seededShop is a data source over a small shop schema and the IDs of its
// semantic entities.
//
//	orders ── many_to_one ──→ customers          customers ──→ regions (added later)
//	  │ one_to_many
//	  ▼
//	products ── many_to_one ──→ categories ── many_to_one ──→ regions
type seededShop struct {
	dsID                                             string
	schema                                           string
	orders, customers, products, categories, regions string
}

func seedShop(t *testing.T, s *testStack) seededShop {
	t.Helper()
	ctx := context.Background()
	schema := "jt_" + hex.EncodeToString([]byte{byte(rand.Intn(256)), byte(rand.Intn(256)), byte(rand.Intn(256)), byte(rand.Intn(256))})
	q := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("seed %q: %v", sql, err)
		}
	}
	q(`CREATE SCHEMA ` + schema)
	q(`CREATE TABLE ` + schema + `.regions (id int PRIMARY KEY, name text)`)
	q(`CREATE TABLE ` + schema + `.categories (id int PRIMARY KEY, name text, region_id int NOT NULL REFERENCES ` + schema + `.regions(id))`)
	q(`CREATE TABLE ` + schema + `.products (id int PRIMARY KEY, order_id int NOT NULL, category_id int NOT NULL REFERENCES ` + schema + `.categories(id), region_id int, name text)`)
	q(`CREATE TABLE ` + schema + `.customers (id int PRIMARY KEY, country text, region_id int)`)
	q(`CREATE TABLE ` + schema + `.orders (id int PRIMARY KEY, status text, customer_id int NOT NULL REFERENCES ` + schema + `.customers(id), total_cents int NOT NULL, placed_at timestamptz NOT NULL)`)
	q(`INSERT INTO ` + schema + `.regions VALUES (1,'West'),(2,'East')`)
	q(`INSERT INTO ` + schema + `.categories VALUES (10,'Books',1),(20,'Toys',1),(30,'Food',2)`)
	q(`INSERT INTO ` + schema + `.customers VALUES (100,'IR',1),(200,'DE',2)`)
	q(`INSERT INTO ` + schema + `.orders VALUES
		(1000,'paid',100,100,'2026-06-10T08:00:00Z'),
		(1001,'paid',200,200,'2026-06-11T08:00:00Z'),
		(1002,'refunded',100,300,'2026-06-12T08:00:00Z')`)
	// Order 1000 has two products: anything but a distinct count is inflated
	// across the product path.
	q(`INSERT INTO ` + schema + `.products VALUES (7,1000,10,1,'Book A'),(8,1000,20,1,'Toy B'),(9,1001,10,2,'Book C'),(10,1002,30,2,'Food D')`)

	cfg := fmt.Sprintf(`{"host":%q,"port":%s,"database":"lumen","user":"lumen","password":"lumen","ssl_mode":"disable"}`, s.pgHost, s.pgPort)
	code, ds := s.admin.post(t, "/api/datasources", fmt.Sprintf(`{"name":"Shop %s","config":%s}`, schema, cfg))
	if code != 201 {
		t.Fatalf("create data source: %d %v", code, ds)
	}
	shop := seededShop{dsID: ds["id"].(string), schema: schema}
	if code, _ := s.admin.post(t, "/api/datasources/"+shop.dsID+"/introspect", ""); code != 200 {
		t.Fatalf("introspect: %d", code)
	}

	model := func(name string) string {
		code, body := s.admin.post(t, "/api/semantic/models", fmt.Sprintf(`{"data_source_id":%q,"name":%q,"table_schema":%q,"table_name":%q,"label_en":%q,"label_fa":%q,"primary_key":"id"}`, shop.dsID, name, schema, name, name, name))
		if code != 201 {
			t.Fatalf("model %s: %d %v", name, code, body)
		}
		return body["id"].(string)
	}
	shop.orders, shop.customers, shop.products, shop.categories, shop.regions = model("orders"), model("customers"), model("products"), model("categories"), model("regions")

	create := func(path, body string) {
		t.Helper()
		if code, out := s.admin.post(t, path, body); code != 201 {
			t.Fatalf("%s %s: %d %v", path, body, code, out)
		}
	}
	dimension := func(model, name, typ, column string) {
		create("/api/semantic/dimensions", fmt.Sprintf(`{"model_id":%q,"name":%q,"type":%q,"column":%q,"label_en":%q,"label_fa":%q}`, model, name, typ, column, name, name))
	}
	measure := func(model, name, agg, column string) {
		create("/api/semantic/measures", fmt.Sprintf(`{"model_id":%q,"name":%q,"agg":%q,"column":%q,"label_en":%q,"label_fa":%q}`, model, name, agg, column, name, name))
	}
	join := func(from, to, cardinality, fromCol, toCol string) {
		create("/api/semantic/joins", fmt.Sprintf(`{"model_id":%q,"to_model_id":%q,"type":"left","cardinality":%q,"from_column":%q,"to_column":%q}`, from, to, cardinality, fromCol, toCol))
	}
	dimension(shop.orders, "status", "string", "status")
	dimension(shop.orders, "placed_at", "time", "placed_at")
	dimension(shop.customers, "country", "string", "country")
	dimension(shop.categories, "category_name", "string", "name")
	dimension(shop.regions, "region_name", "string", "name")
	measure(shop.orders, "revenue", "sum", "total_cents")
	measure(shop.orders, "order_count", "count", "id")
	measure(shop.orders, "distinct_orders", "count_distinct", "id")
	measure(shop.customers, "distinct_customers", "count_distinct", "id")
	measure(shop.customers, "customer_count", "count", "id")
	join(shop.orders, shop.customers, "many_to_one", "customer_id", "id")
	join(shop.orders, shop.products, "one_to_many", "id", "order_id")
	join(shop.products, shop.categories, "many_to_one", "category_id", "id")
	join(shop.categories, shop.regions, "many_to_one", "region_id", "id")
	if code, body := s.admin.post(t, "/api/semantic/datasources/"+shop.dsID+"/publish", ""); code != 201 {
		t.Fatalf("publish: %d %v", code, body)
	}
	return shop
}

// rowsOf turns a two-column result into map[dimension]measure.
func rowsOf(t *testing.T, body map[string]any) map[string]float64 {
	t.Helper()
	out := map[string]float64{}
	rows, _ := body["rows"].([]any)
	for _, r := range rows {
		cells := r.([]any)
		if len(cells) == 1 {
			out[""] = cells[0].(float64) // a grand total: one measure, no dimension
			continue
		}
		if len(cells) != 2 {
			t.Fatalf("expected two columns, got %v", cells)
		}
		out[fmt.Sprint(cells[0])] = cells[1].(float64)
	}
	return out
}

func runOK(t *testing.T, c *client, dsID, spec string) map[string]float64 {
	t.Helper()
	code, body := runSpec(t, c, dsID, spec)
	if code != 200 || body["ok"] != true {
		t.Fatalf("query %s: %d %v", spec, code, body)
	}
	return rowsOf(t, body)
}

// wantError runs a spec that must be rejected and checks the typed envelope.
func wantError(t *testing.T, c *client, path, body string, status int, code string, detailChecks ...func(t *testing.T, details []any)) {
	t.Helper()
	gotStatus, got := c.post(t, path, body)
	if gotStatus != status || got["code"] != code {
		t.Fatalf("want %d %s, got %d %v", status, code, gotStatus, got)
	}
	details, _ := got["details"].([]any)
	for _, check := range detailChecks {
		if check != nil {
			check(t, details)
		}
	}
}

func detailValue(t *testing.T, details []any, key string) any {
	t.Helper()
	for _, d := range details {
		m := d.(map[string]any)
		loc, _ := m["loc"].([]any)
		if len(loc) == 1 && loc[0] == key {
			return m["value"]
		}
	}
	t.Fatalf("no detail %q in %v", key, details)
	return nil
}

func explain(t *testing.T, c *client, dsID, spec string, estimate bool) map[string]any {
	t.Helper()
	code, body := c.post(t, "/api/query/explain", fmt.Sprintf(`{"data_source_id":%q,"spec":%s,"estimate":%t}`, dsID, spec, estimate))
	if code != 200 || body["ok"] != true {
		t.Fatalf("explain %s: %d %v", spec, code, body)
	}
	return body
}

func TestPlannerEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test (needs Docker)")
	}
	ctx := context.Background()
	s := newStack(t, 10000)
	s.setupAsAdmin(t)
	shop := seedShop(t, s)
	s.createViaAdmin(t, "shop-editor@lumen.local", strongPassword, "editor")
	s.createViaAdmin(t, "shop-viewer@lumen.local", strongPassword, "viewer")
	editor := s.loginAs(t, "shop-editor@lumen.local", strongPassword)
	viewer := s.loginAs(t, "shop-viewer@lumen.local", strongPassword)
	ds := shop.dsID

	t.Run("one_hop_many_to_one", func(t *testing.T) {
		got := runOK(t, viewer, ds, `{"model":"orders","measures":["revenue"],"dimensions":[{"name":"country"}],"limit":10}`)
		if got["IR"] != 400 || got["DE"] != 200 || len(got) != 2 {
			t.Fatalf("revenue by customer country: %v", got)
		}
	})

	t.Run("two_hops_is_the_original_defect", func(t *testing.T) {
		// categories is reached through products. Before Phase 7 the compiler
		// joined categories to orders on orders.category_id — a column that
		// does not exist — and the database rejected the query.
		got := runOK(t, viewer, ds, `{"model":"orders","measures":["distinct_orders"],"dimensions":[{"name":"category_name"}],"limit":10}`)
		if got["Books"] != 2 || got["Toys"] != 1 || got["Food"] != 1 || len(got) != 3 {
			t.Fatalf("distinct orders by category: %v", got)
		}
		body := explain(t, viewer, ds, `{"model":"orders","measures":["distinct_orders"],"dimensions":[{"name":"category_name"}],"limit":10}`, true)
		joins, _ := body["joins"].([]any)
		if len(joins) != 2 {
			t.Fatalf("two hops must be planned: %v", body["joins"])
		}
		first, second := joins[0].(map[string]any), joins[1].(map[string]any)
		if first["from_model"] != "orders" || first["to_model"] != "products" || first["cardinality"] != "one_to_many" ||
			second["from_model"] != "products" || second["to_model"] != "categories" {
			t.Fatalf("hops must run orders → products → categories: %v %v", first, second)
		}
		sql := body["sql"].(string)
		for _, want := range []string{
			`."products" AS "products" ON "` + shop.schema + `"."orders"."id" = "products"."order_id"`,
			`."categories" AS "categories" ON "products"."category_id" = "categories"."id"`,
		} {
			if !strings.Contains(sql, want) {
				t.Fatalf("sql is missing %s:\n%s", want, sql)
			}
		}
		if strings.Contains(sql, `"orders"."category_id"`) {
			t.Fatalf("categories must not be joined to orders:\n%s", sql)
		}
		nodes, _ := body["estimate"].(map[string]any)["nodes"].([]any)
		if len(nodes) == 0 {
			t.Fatalf("the estimate must list plan nodes: %v", body["estimate"])
		}
		relations := map[string]bool{}
		for _, n := range nodes {
			if r, ok := n.(map[string]any)["relation"].(string); ok {
				relations[r] = true
			}
		}
		if !relations["orders"] || !relations["products"] || !relations["categories"] {
			t.Fatalf("the estimate must touch exactly the three tables: %v", relations)
		}
		for _, warn := range []string{"region"} {
			if relations[warn] {
				t.Fatalf("the estimate must not touch %s", warn)
			}
		}
	})

	t.Run("three_hops", func(t *testing.T) {
		got := runOK(t, viewer, ds, `{"model":"orders","measures":["distinct_orders"],"dimensions":[{"name":"region_name"}],"limit":10}`)
		if got["West"] != 2 || got["East"] != 1 || len(got) != 2 {
			t.Fatalf("distinct orders by region: %v", got)
		}
		body := explain(t, viewer, ds, `{"model":"orders","measures":["distinct_orders"],"dimensions":[{"name":"region_name"}],"limit":10}`, false)
		if joins, _ := body["joins"].([]any); len(joins) != 3 {
			t.Fatalf("three hops must be planned: %v", joins)
		}
	})

	t.Run("fan_out_is_refused_not_miscalculated", func(t *testing.T) {
		// Order 1000 has two products: a sum across that path would count its
		// revenue twice. The planner refuses instead of returning a wrong number.
		wantError(t, viewer, "/api/query/run", fmt.Sprintf(`{"data_source_id":%q,"spec":{"model":"orders","measures":["revenue"],"dimensions":[{"name":"category_name"}],"limit":10}}`, ds),
			400, "FAN_OUT_AGGREGATE", func(t *testing.T, details []any) {
				if got := detailValue(t, details, "to"); got != "products" {
					t.Fatalf("the one_to_many hop must be named: %v", details)
				}
			})
		// …and so does a plain COUNT(*) across it.
		wantError(t, viewer, "/api/query/run", fmt.Sprintf(`{"data_source_id":%q,"spec":{"model":"orders","measures":["order_count"],"dimensions":[{"name":"category_name"}],"limit":10}}`, ds),
			400, "FAN_OUT_AGGREGATE", nil)
		// The same query without the grouping is exact: no hop, no fan-out.
		if got := runOK(t, viewer, ds, `{"model":"orders","measures":["revenue"],"limit":10}`); got[""] != 600 {
			t.Fatalf("total revenue: %v", got)
		}
	})

	t.Run("reverse_traversal_flips_cardinality", func(t *testing.T) {
		// The relationship is declared orders → customers; a query rooted at
		// customers traverses it backwards.
		got := runOK(t, viewer, ds, `{"model":"customers","measures":["distinct_customers"],"dimensions":[{"name":"orders.status"}],"limit":10}`)
		if got["paid"] != 2 || got["refunded"] != 1 {
			t.Fatalf("distinct customers by order status: %v", got)
		}
		// Traversed backwards, the relationship fans out: an inflating
		// aggregate across it is refused exactly as in the forward direction.
		wantError(t, viewer, "/api/query/run", fmt.Sprintf(`{"data_source_id":%q,"spec":{"model":"customers","measures":["customer_count"],"dimensions":[{"name":"orders.status"}],"limit":10}}`, ds),
			400, "FAN_OUT_AGGREGATE", nil)
	})

	t.Run("values_are_bound_and_never_in_the_sql_text", func(t *testing.T) {
		body := explain(t, viewer, ds, `{"model":"orders","measures":["revenue"],"filters":[{"field":"status","op":"eq","value":"paid-SECRET"}],"limit":10}`, false)
		sql := body["sql"].(string)
		if strings.Contains(sql, "SECRET") || !strings.Contains(sql, `= $1`) || body["param_count"] != float64(1) {
			t.Fatalf("sql must carry a placeholder, never the value: %s (%v)", sql, body["param_count"])
		}
	})

	t.Run("typed_errors", func(t *testing.T) {
		spec := func(inner string) string {
			return fmt.Sprintf(`{"data_source_id":%q,"spec":%s}`, ds, inner)
		}
		wantError(t, viewer, "/api/query/run", spec(`{"model":"orders","measures":["nope"]}`), 400, "UNKNOWN_FIELD")
		wantError(t, viewer, "/api/query/run", spec(`{"model":"orders","measures":["revenue"],"filters":[{"field":"revenue","op":"gt","value":1}]}`), 400, "INCOMPATIBLE_AGGREGATION")
		wantError(t, viewer, "/api/query/run", spec(`{"model":"orders","measures":["revenue"],"dimensions":[{"name":"status","grain":"fortnight"}]}`), 400, "INVALID_SPEC")
		wantError(t, viewer, "/api/query/run", spec(`{"model":"orders","measures":["revenue"],"sort":[{"field":"status"}]}`), 400, "INVALID_SPEC")
		wantError(t, viewer, "/api/query/run", spec(`{"model":"orders","measures":["revenue"],"limit":1000000}`), 400, "BUDGET_EXCEEDED",
			func(t *testing.T, details []any) {
				if detailValue(t, details, "which") != "row_limit" || detailValue(t, details, "limit") != float64(10000) {
					t.Fatalf("the exceeded budget dimension must be named: %v", details)
				}
			})
		// A policy can only come from governance: the request shape is closed.
		wantError(t, viewer, "/api/query/run", spec(`{"model":"orders","measures":["revenue"],"security":{"rows":[]}}`), 400, "INVALID_SPEC")
		wantError(t, viewer, "/api/query/run", spec(`{"model":"orders","measures":["revenue"],"filters":[{"field":"status","op":"eq","value":"x","source":"policy"}]}`), 400, "INVALID_SPEC")
		// Nothing above reached the database as a wrong query: the layer is intact.
		if got := runOK(t, viewer, ds, `{"model":"orders","measures":["revenue"],"limit":10}`); got[""] != 600 {
			t.Fatalf("total revenue: %v", got)
		}
	})

	t.Run("new_endpoints_need_a_session_and_the_capability", func(t *testing.T) {
		body := fmt.Sprintf(`{"data_source_id":%q,"spec":{"model":"orders","measures":["revenue"]}}`, ds)
		for name, c := range map[string]*client{"anonymous": s.newClient(), "viewer": viewer} {
			code, _ := c.post(t, "/api/query/explain", body)
			if name == "anonymous" && code != 401 {
				t.Fatalf("explain without a session must be 401, got %d", code)
			}
			if name == "viewer" && code != 200 {
				t.Fatalf("a role that may run queries may explain them: %d", code)
			}
		}
		// A cost estimate plans the statement; it is the same capability.
		code, _ := viewer.post(t, "/api/query/explain", fmt.Sprintf(`{"data_source_id":%q,"spec":{"model":"orders","measures":["revenue"]},"estimate":true}`, ds))
		if code != 200 {
			t.Fatalf("explain with estimate: %d", code)
		}
		if code, _ := viewer.get(t, "/api/admin/settings"); code != 403 {
			t.Fatalf("viewer must not read settings, got %d", code)
		}
	})

	t.Run("validate_reports_the_code", func(t *testing.T) {
		code, body := viewer.post(t, "/api/query/validate", fmt.Sprintf(`{"data_source_id":%q,"spec":{"model":"orders","measures":["nope"]}}`, ds))
		if code != 200 || body["ok"] != false || body["code"] != "UNKNOWN_FIELD" {
			t.Fatalf("validate: %d %v", code, body)
		}
		code, body = viewer.post(t, "/api/query/validate", fmt.Sprintf(`{"data_source_id":%q,"spec":{"model":"orders","measures":["revenue"],"dimensions":[{"name":"country"}]}}`, ds))
		cols, _ := body["columns"].([]any)
		if code != 200 || body["ok"] != true || len(cols) != 2 {
			t.Fatalf("validate ok: %d %v", code, body)
		}
		if cols[1].(map[string]any)["name"] != "orders.revenue" || cols[1].(map[string]any)["type"] != "numeric" {
			t.Fatalf("output columns in output order: %v", cols)
		}
	})

	t.Run("a_chart_can_only_be_saved_when_its_spec_would_run", func(t *testing.T) {
		bad := fmt.Sprintf(`{"name":"Broken","data_source_id":%q,"viz_type":"table","query_spec":{"model":"orders","measures":["nope"]}}`, ds)
		wantError(t, editor, "/api/charts", bad, 400, "UNKNOWN_FIELD")
		unknown := fmt.Sprintf(`{"name":"Unknown","data_source_id":%q,"viz_type":"table","query_spec":{"model":"orders","measures":["revenue"],"security":{}}}`, ds)
		wantError(t, editor, "/api/charts", unknown, 400, "INVALID_SPEC")
	})

	t.Run("a_share_link_query_runs_as_the_owner", func(t *testing.T) {
		code, chart := editor.post(t, "/api/charts", fmt.Sprintf(
			`{"name":"By category","data_source_id":%q,"viz_type":"table","query_spec":{"model":"orders","measures":["distinct_orders"],"dimensions":[{"name":"category_name"}],"limit":10}}`, ds))
		if code != 201 {
			t.Fatalf("create chart: %d %v", code, chart)
		}
		code, dash := editor.post(t, "/api/dashboards", `{"name":"Shop"}`)
		if code != 201 {
			t.Fatalf("create dashboard: %d %v", code, dash)
		}
		dashID := dash["id"].(string)
		code, meta := editor.patch(t, "/api/dashboards/"+dashID, `{"visibility":"workspace"}`)
		if code != 200 {
			t.Fatalf("share dashboard: %d %v", code, meta)
		}
		layout := fmt.Sprintf(`{"layout":[],"filters":[],"settings":{},"cards":[{"id":%q,"kind":"chart","chart_id":%q,"position":{"x":0,"y":0,"w":6,"h":4}}]}`, uuid.NewString(), chart["id"].(string))
		if code, body := editor.send(t, "PUT", "/api/dashboards/"+dashID+"/layout", layout, map[string]string{"If-Match": meta["etag"].(string)}); code != 200 {
			t.Fatalf("layout: %d %v", code, body)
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
		cards, _ := full["cards"].([]any)
		if len(cards) != 1 {
			t.Fatalf("the dashboard must hold one card: %v", full["cards"])
		}
		cardID := cards[0].(map[string]any)["id"].(string)
		bare = s.newClient() // the query itself is a fresh, anonymous visitor
		code, body := bare.post(t, "/api/public/query", fmt.Sprintf(`{"token":%q,"card_id":%q}`, token, cardID))
		if code != 200 || body["ok"] != true {
			t.Fatalf("public card query: %d %v", code, body)
		}
		if got := rowsOf(t, body); got["Books"] != 2 || got["Toys"] != 1 || got["Food"] != 1 {
			t.Fatalf("public card rows: %v", got)
		}
		// The public caller cannot choose a card outside this dashboard or
		// smuggle a spec; an override on an unknown field is refused.
		code, _ = bare.post(t, "/api/public/query", fmt.Sprintf(`{"token":%q,"card_id":%q,"filter_overrides":{"nope":"x"}}`, token, cardID))
		if code != 400 {
			t.Fatalf("an override on an unknown field must be 400, got %d", code)
		}
		code, _ = bare.post(t, "/api/public/query", fmt.Sprintf(`{"token":%q,"card_id":%q,"filter_overrides":{"status":"x'; DROP TABLE orders; --"}}`, token, cardID))
		if code != 200 {
			t.Fatalf("an override value is a bound parameter, not SQL: %d", code)
		}
		// A dashboard filter narrows: only the refunded order is left.
		code, body = bare.post(t, "/api/public/query", fmt.Sprintf(`{"token":%q,"card_id":%q,"filter_overrides":{"status":"refunded"}}`, token, cardID))
		if code != 200 || body["ok"] != true {
			t.Fatalf("override query: %d %v", code, body)
		}
		if got := rowsOf(t, body); len(got) != 1 || got["Food"] != 1 {
			t.Fatalf("the override must narrow the result: %v", got)
		}
		// A list override filters with IN.
		code, body = bare.post(t, "/api/public/query", fmt.Sprintf(`{"token":%q,"card_id":%q,"filter_overrides":{"status":["paid","refunded"]}}`, token, cardID))
		if code != 200 || body["ok"] != true {
			t.Fatalf("list override: %d %v", code, body)
		}
		if got := rowsOf(t, body); got["Books"] != 2 || got["Toys"] != 1 || got["Food"] != 1 {
			t.Fatalf("list override must keep every order: %v", got)
		}
		// Every public execution is audited against the owner and the link.
		var actorID, linkID string
		if err := s.pool.QueryRow(ctx, `SELECT actor_id::text, metadata->>'share_link_id' FROM audit_events WHERE action = 'query.run' AND metadata->>'share_link_id' <> '' ORDER BY at DESC LIMIT 1`).Scan(&actorID, &linkID); err != nil {
			t.Fatalf("audit of the public query: %v", err)
		}
		_, owner := editor.get(t, "/api/auth/me")
		if actorID != owner["id"].(string) || linkID != link["id"].(string) {
			t.Fatalf("the audit must name the owner %v and the link %s: %s %s", owner["id"], link["id"], actorID, linkID)
		}
	})

	t.Run("settings_are_admin_only_and_take_effect", func(t *testing.T) {
		if code, _ := viewer.get(t, "/api/admin/settings"); code != 403 {
			t.Fatalf("viewer read of settings must be 403, got %d", code)
		}
		if code, _ := editor.put(t, "/api/admin/settings", `{"timezone":"UTC"}`); code != 403 {
			t.Fatalf("editor write of settings must be 403, got %d", code)
		}
		settingsOf := func() map[string]map[string]any {
			t.Helper()
			code, body := s.admin.get(t, "/api/admin/settings")
			if code != 200 {
				t.Fatalf("read settings: %d %v", code, body)
			}
			out := map[string]map[string]any{}
			for _, item := range body["settings"].([]any) {
				m := item.(map[string]any)
				out[m["name"].(string)] = m
			}
			return out
		}
		all := settingsOf()
		if len(all) != 8 || all["max_joins"]["value"] != float64(5) || all["timezone"]["value"] != "UTC" || all["timezone"]["source"] != "default" {
			t.Fatalf("defaults: %v", all)
		}
		// An invalid value changes nothing.
		if code, _ := s.admin.put(t, "/api/admin/settings", `{"timezone":"Mars/Olympus"}`); code != 400 {
			t.Fatalf("an unknown zone must be 400, got %d", code)
		}
		if code, _ := s.admin.put(t, "/api/admin/settings", `{"budget":{"max_joins":-1}}`); code != 400 {
			t.Fatalf("a negative budget must be 400, got %d", code)
		}
		if code, _ := s.admin.put(t, "/api/admin/settings", `{"budget":{"max_joinz":1}}`); code != 400 {
			t.Fatalf("an unknown budget key must be 400, got %d", code)
		}
		if code, _ := s.admin.put(t, "/api/admin/settings", `{"timezone":"Europe/Berlin","extra":1}`); code != 400 {
			t.Fatalf("an unknown field must be 400, got %d", code)
		}
		if after := settingsOf(); after["timezone"]["value"] != "UTC" {
			t.Fatalf("a rejected change must leave the settings alone: %v", after["timezone"])
		}

		// Tightening the budget is enforced on the next query.
		code, body := s.admin.put(t, "/api/admin/settings", `{"budget":{"max_joins":2}}`)
		if code != 200 {
			t.Fatalf("update: %d %v", code, body)
		}
		if all = settingsOf(); all["max_joins"]["value"] != float64(2) || all["max_joins"]["source"] != "database" || all["max_filters"]["source"] != "default" {
			t.Fatalf("stored value: %v", all["max_joins"])
		}
		wantError(t, viewer, "/api/query/run", fmt.Sprintf(`{"data_source_id":%q,"spec":{"model":"orders","measures":["distinct_orders"],"dimensions":[{"name":"region_name"}],"limit":10}}`, ds),
			400, "BUDGET_EXCEEDED", func(t *testing.T, details []any) {
				if detailValue(t, details, "which") != "joins" || detailValue(t, details, "current") != float64(3) || detailValue(t, details, "limit") != float64(2) {
					t.Fatalf("details: %v", details)
				}
			})
		runOK(t, viewer, ds, `{"model":"orders","measures":["distinct_orders"],"dimensions":[{"name":"category_name"}],"limit":10}`)
		if code, _ := s.admin.put(t, "/api/admin/settings", `{"budget":{"max_joins":5}}`); code != 200 {
			t.Fatalf("restore: %d", code)
		}
		runOK(t, viewer, ds, `{"model":"orders","measures":["distinct_orders"],"dimensions":[{"name":"region_name"}],"limit":10}`)

		// The workspace zone decides what "today" means.
		if code, _ := s.admin.put(t, "/api/admin/settings", `{"timezone":"Asia/Tehran"}`); code != 200 {
			t.Fatalf("timezone: %d", code)
		}
		got := explain(t, viewer, ds, `{"model":"orders","measures":["revenue"],"filters":[{"field":"placed_at","op":"relative","value":"today"}],"limit":10}`, false)
		values := got["filters"].([]any)[0].(map[string]any)["values"].([]any)
		if len(values) != 2 || !strings.HasSuffix(values[1].(string), "+03:30") || !strings.HasSuffix(values[0].(string), "+03:30") {
			t.Fatalf("relative bounds must carry the workspace zone: %v", values)
		}
	})

	t.Run("period_comparison_shifts_the_range_and_merges", func(t *testing.T) {
		// Main range: June 11 through the 13th = orders 1001+1002 = 500.
		// Previous period (the three days before): June 8-10 = order 1000 = 100.
		code, compared := viewer.post(t, "/api/query/run", fmt.Sprintf(
			`{"data_source_id":%q,"spec":{"model":"orders","measures":["revenue"],"limit":10,"compare":{"type":"previous_period"},"filters":[{"field":"placed_at","op":"between","value":["2026-06-11","2026-06-13"]}]}}`, ds))
		if code != 200 || compared["ok"] != true {
			t.Fatalf("compared query: %d %v", code, compared)
		}
		cols, _ := compared["columns"].([]any)
		// A grand-total query: one measure expands to current, previous, Δ%.
		if len(cols) != 3 {
			t.Fatalf("the compared columns must follow the measures: %v", compared["columns"])
		}
		names := make([]string, 0, len(cols))
		for _, col := range cols {
			names = append(names, col.(map[string]any)["name"].(string))
		}
		wantCols := "orders.revenue,orders.revenue previous,orders.revenue Δ%"
		if strings.Join(names[len(names)-3:], ",") != wantCols {
			t.Fatalf("the compared columns must follow the measures: %v", names)
		}
		rows, _ := compared["rows"].([]any)
		if len(rows) != 1 {
			t.Fatalf("one grand-total row: %v", compared["rows"])
		}
		cells := rows[0].([]any)
		if cells[0].(float64) != 500 || cells[1].(float64) != 100 || cells[2].(float64) != 400 {
			t.Fatalf("the comparison computes the previous period and the delta: %v", cells)
		}
		// Explain shows the shifted bounds.
		body := explain(t, viewer, ds, `{"model":"orders","measures":["revenue"],"limit":10,"compare":{"type":"previous_period"},"filters":[{"field":"placed_at","op":"between","value":["2026-06-11","2026-06-13"]}]}`, false)
		comparison, _ := body["comparison"].(map[string]any)
		if comparison["type"] != "previous_period" || comparison["from"] != "2026-06-08" || comparison["to"] != "2026-06-11" {
			t.Fatalf("explain must show the shifted bounds: %v", body["comparison"])
		}
		// Without a time range the comparison is refused with the typed code.
		wantError(t, viewer, "/api/query/run", fmt.Sprintf(
			`{"data_source_id":%q,"spec":{"model":"orders","measures":["revenue"],"limit":10,"compare":{"type":"previous_period"}}}`, ds),
			400, "INVALID_SPEC")
	})

	t.Run("the_unique_shortest_path_wins_then_ambiguity_is_refused", func(t *testing.T) {
		addJoin := func(from, fromCol string) {
			t.Helper()
			code, body := s.admin.post(t, "/api/semantic/joins", fmt.Sprintf(`{"model_id":%q,"to_model_id":%q,"type":"left","cardinality":"many_to_one","from_column":%q,"to_column":"id"}`, from, shop.regions, fromCol))
			if code != 201 {
				t.Fatalf("join to regions: %d %v", code, body)
			}
		}
		publish := func() {
			t.Helper()
			if code, body := s.admin.post(t, "/api/semantic/datasources/"+ds+"/publish", ""); code != 201 {
				t.Fatalf("publish: %d %v", code, body)
			}
		}
		spec := func(measure, extra string) string {
			return fmt.Sprintf(`{"data_source_id":%q,"spec":{"model":"orders","measures":[%q],"dimensions":[{"name":"region_name"}],"limit":10%s}}`, ds, measure, extra)
		}

		// A second, longer path appears: the unique shortest one is used and
		// the longer one only reported.
		addJoin(shop.customers, "region_id")
		publish()
		body := explain(t, viewer, ds, `{"model":"orders","measures":["revenue"],"dimensions":[{"name":"region_name"}],"limit":10}`, false)
		joins, _ := body["joins"].([]any)
		if len(joins) != 2 || joins[0].(map[string]any)["to_model"] != "customers" || joins[1].(map[string]any)["to_model"] != "regions" {
			t.Fatalf("the two-hop path via customers must win: %v", joins)
		}
		if got := runOK(t, viewer, ds, `{"model":"orders","measures":["revenue"],"dimensions":[{"name":"region_name"}],"limit":10}`); got["West"] != 400 || got["East"] != 200 {
			t.Fatalf("revenue by region via customers: %v", got)
		}
		found := false
		for _, d := range body["diagnostics"].([]any) {
			if d.(map[string]any)["code"] == "longer_join_paths_ignored" {
				found = true
			}
		}
		if !found {
			t.Fatalf("the ignored longer path must be reported: %v", body["diagnostics"])
		}

		// A third path, as short as the second: two equally short paths
		// remain. The planner never picks one.
		addJoin(shop.products, "region_id")
		publish()
		wantError(t, viewer, "/api/query/run", spec("revenue", ""), 400, "AMBIGUOUS_JOIN_PATH", func(t *testing.T, details []any) {
			candidates, _ := detailValue(t, details, "candidates").([]any)
			if len(candidates) != 2 {
				t.Fatalf("both candidates must be listed: %v", details)
			}
			for _, c := range candidates {
				if !strings.HasSuffix(c.(string), "-> regions") {
					t.Fatalf("a candidate must name the path to regions: %v", c)
				}
			}
		})
		code, validate := viewer.post(t, "/api/query/validate", spec("revenue", ""))
		if code != 200 || validate["code"] != "AMBIGUOUS_JOIN_PATH" {
			t.Fatalf("validate must report the same code: %d %v", code, validate)
		}
		// An explicit path settles it — either way round.
		got := runOK(t, viewer, ds, `{"model":"orders","measures":["revenue"],"dimensions":[{"name":"region_name"}],"limit":10,"join_paths":[{"to":"regions","via":["customers","regions"]}]}`)
		if got["West"] != 400 || got["East"] != 200 {
			t.Fatalf("via customers: %v", got)
		}
		got = runOK(t, viewer, ds, `{"model":"orders","measures":["distinct_orders"],"dimensions":[{"name":"region_name"}],"limit":10,"join_paths":[{"to":"regions","via":["products","regions"]}]}`)
		if got["West"] != 1 || got["East"] != 2 {
			t.Fatalf("via products: %v", got)
		}
		// …but only a path that exists.
		wantError(t, viewer, "/api/query/run", spec("revenue", `,"join_paths":[{"to":"regions","via":["nope","regions"]}]`), 400, "INVALID_JOIN_PATH")
		wantError(t, viewer, "/api/query/run", spec("revenue", `,"join_paths":[{"to":"regions","via":["customers"]}]`), 400, "INVALID_JOIN_PATH")
		wantError(t, viewer, "/api/query/run", spec("revenue", `,"join_paths":[{"to":"customers","via":["customers"]}]`), 400, "INVALID_JOIN_PATH")
	})

	t.Run("a_policy_is_enforced_on_every_path_and_isolated_in_the_cache", func(t *testing.T) {
		// Policy storage is Phase 12; the hook it will fill is real, and so is
		// everything behind it. One editor is given a policy — paid orders
		// only, the customer's country hidden — and every path to the data is
		// walked with it: run, explain, export, a saved chart and a public
		// share link, all against the one cache everyone else uses too.
		s.createViaAdmin(t, "shop-limited@lumen.local", strongPassword, "editor")
		limited := s.loginAs(t, "shop-limited@lumen.local", strongPassword)
		_, me := limited.get(t, "/api/auth/me")
		limitedID := me["id"].(string)
		_, me = s.admin.get(t, "/api/auth/me")
		adminID := me["id"].(string)
		s.services.Query.WithSecurityResolver(func(_ context.Context, actor user.SafeUser, _ string) (*querying.SecurityContext, error) {
			switch actor.ID {
			case limitedID:
				return &querying.SecurityContext{
					PolicyVersion: "test-policy-1",
					Rows:          []querying.RowRule{{Field: "status", Op: querying.OpEq, Value: "paid"}},
					Hidden:        []string{"customers.country"},
				}, nil
			case adminID:
				return nil, errors.New("policy store unavailable") // fails closed, below
			}
			return nil, nil
		})
		body := func(spec string) string {
			return fmt.Sprintf(`{"data_source_id":%q,"spec":%s}`, ds, spec)
		}

		// The same spec under two policies is two cache entries. Neither
		// principal is ever served the other's rows.
		total := body(`{"model":"orders","measures":["revenue"],"limit":10}`)
		revenue := func(c *client, want float64, cached bool) {
			t.Helper()
			code, got := c.post(t, "/api/query/run", total)
			if code != 200 || got["ok"] != true || rowsOf(t, got)[""] != want || got["cached"] != cached {
				t.Fatalf("total revenue: want %v with cached=%v, got %d %v", want, cached, code, got)
			}
		}
		revenue(viewer, 600, false)
		revenue(viewer, 600, true)   // the unrestricted result is in the cache now
		revenue(limited, 300, false) // another key: nothing of theirs is reused
		revenue(limited, 300, true)
		revenue(viewer, 600, true) // …and nothing of the restricted run replaced it
		revenue(limited, 300, true)

		// Explain shows the policy by field and operator, never by value.
		mine := explain(t, limited, ds, `{"model":"orders","measures":["revenue"],"limit":10}`, false)
		theirs := explain(t, viewer, ds, `{"model":"orders","measures":["revenue"],"limit":10}`, false)
		if mine["plan_hash"] == theirs["plan_hash"] || theirs["policy"] != nil {
			t.Fatalf("the policy must put the plan under its own hash: %v %v", mine["plan_hash"], theirs["policy"])
		}
		policy, _ := mine["policy"].(map[string]any)
		preds, _ := policy["predicates"].([]any)
		if policy["policy_version"] != "test-policy-1" || len(preds) != 1 {
			t.Fatalf("the plan must carry the policy: %v", mine["policy"])
		}
		p := preds[0].(map[string]any)
		if p["field"].(map[string]any)["name"] != "status" || p["op"] != "eq" || p["values"] != nil {
			t.Fatalf("the policy is explained without its value: %v", p)
		}
		if mine["param_count"] != theirs["param_count"].(float64)+1 || strings.Contains(mine["sql"].(string), "paid") {
			t.Fatalf("the policy adds one bound parameter: %v %s", mine["param_count"], mine["sql"])
		}

		// A hidden column is refused wherever it is named: selected, filtered
		// or exported. For everyone else the same request is open.
		byCountry := body(`{"model":"orders","measures":["revenue"],"dimensions":[{"name":"country"}],"limit":10}`)
		wantError(t, limited, "/api/query/run", byCountry, 403, "RESTRICTED_FIELD", func(t *testing.T, details []any) {
			if got := detailValue(t, details, "fields"); fmt.Sprint(got) != "[customers.country]" {
				t.Fatalf("the restricted field must be named: %v", details)
			}
		})
		wantError(t, limited, "/api/exports/csv", byCountry, 403, "RESTRICTED_FIELD")
		wantError(t, limited, "/api/query/run", body(`{"model":"orders","measures":["revenue"],"filters":[{"field":"country","op":"eq","value":"IR"}],"limit":10}`), 403, "RESTRICTED_FIELD")
		wantError(t, limited, "/api/charts", fmt.Sprintf(`{"name":"Nope","data_source_id":%q,"viz_type":"table","query_spec":{"model":"orders","measures":["revenue"],"dimensions":[{"name":"country"}]}}`, ds), 403, "RESTRICTED_FIELD")
		if code, got := limited.post(t, "/api/query/validate", byCountry); code != 200 || got["code"] != "RESTRICTED_FIELD" {
			t.Fatalf("validate must report the restriction: %d %v", code, got)
		}
		if got := runOK(t, viewer, ds, `{"model":"orders","measures":["revenue"],"dimensions":[{"name":"country"}],"limit":10}`); got["IR"] != 400 || got["DE"] != 200 {
			t.Fatalf("the same query is open to everyone else: %v", got)
		}

		// A client filter narrows a policy; it can never widen it.
		byStatus := `{"model":"orders","measures":["revenue"],"dimensions":[{"name":"status"}],"limit":10}`
		if got := runOK(t, limited, ds, byStatus); len(got) != 1 || got["paid"] != 300 {
			t.Fatalf("the policy leaves the paid orders only: %v", got)
		}
		narrowed := `{"model":"orders","measures":["revenue"],"dimensions":[{"name":"status"}],"filters":[{"field":"status","op":"eq","value":"refunded"}],"limit":10}`
		if got := runOK(t, limited, ds, narrowed); len(got) != 0 {
			t.Fatalf("a client filter cannot widen a policy: %v", got)
		}
		// Export goes through the same gate: the CSV carries the same rows.
		code, exported := limited.postRaw(t, "/api/exports/csv", body(byStatus))
		if code != 200 || !strings.Contains(exported, "paid,300") || strings.Contains(exported, "refunded") {
			t.Fatalf("restricted export: %d %q", code, exported)
		}
		if code, exported = viewer.postRaw(t, "/api/exports/csv", body(byStatus)); code != 200 || !strings.Contains(exported, "refunded,300") {
			t.Fatalf("unrestricted export: %d %q", code, exported)
		}

		// A public link exposes what its owner may see — and nothing more.
		code, chart := limited.post(t, "/api/charts", fmt.Sprintf(
			`{"name":"Limited view","data_source_id":%q,"viz_type":"table","query_spec":{"model":"orders","measures":["distinct_orders"],"dimensions":[{"name":"category_name"}],"limit":10}}`, ds))
		if code != 201 {
			t.Fatalf("create chart: %d %v", code, chart)
		}
		code, dash := limited.post(t, "/api/dashboards", `{"name":"Limited board"}`)
		if code != 201 {
			t.Fatalf("create dashboard: %d %v", code, dash)
		}
		dashID := dash["id"].(string)
		code, meta := limited.patch(t, "/api/dashboards/"+dashID, `{"visibility":"workspace"}`)
		if code != 200 {
			t.Fatalf("share dashboard: %d %v", code, meta)
		}
		layout := fmt.Sprintf(`{"layout":[],"filters":[],"settings":{},"cards":[{"id":%q,"kind":"chart","chart_id":%q,"position":{"x":0,"y":0,"w":6,"h":4}}]}`, uuid.NewString(), chart["id"].(string))
		if code, out := limited.send(t, "PUT", "/api/dashboards/"+dashID+"/layout", layout, map[string]string{"If-Match": meta["etag"].(string)}); code != 200 {
			t.Fatalf("layout: %d %v", code, out)
		}
		code, link := limited.post(t, "/api/dashboards/"+dashID+"/share", `{"expires_in_hours":1}`)
		if code != 201 {
			t.Fatalf("share: %d %v", code, link)
		}
		token := link["token"].(string)
		bare := s.newClient()
		code, full := bare.get(t, "/api/public/dashboards/"+token)
		if code != 200 {
			t.Fatalf("public dashboard: %d %v", code, full)
		}
		cards, _ := full["cards"].([]any)
		cardID := cards[0].(map[string]any)["id"].(string)
		// The same card spec was already run through the unrestricted link
		// above (Books 2, Toys 1, Food 1): this owner's entry is another one.
		code, got := bare.post(t, "/api/public/query", fmt.Sprintf(`{"token":%q,"card_id":%q}`, token, cardID))
		if code != 200 || got["ok"] != true {
			t.Fatalf("public card query: %d %v", code, got)
		}
		if rows := rowsOf(t, got); len(rows) != 2 || rows["Books"] != 2 || rows["Toys"] != 1 {
			t.Fatalf("the refunded order's category must not appear on the link: %v", rows)
		}
		code, got = bare.post(t, "/api/public/query", fmt.Sprintf(`{"token":%q,"card_id":%q,"filter_overrides":{"status":"refunded"}}`, token, cardID))
		if code != 200 || got["ok"] != true || len(rowsOf(t, got)) != 0 {
			t.Fatalf("an override cannot lift the owner's policy: %d %v", code, got)
		}

		// A policy that cannot be resolved stops the query before any data is
		// read; falling back to "no policy" would widen access.
		if code, got := s.admin.post(t, "/api/query/run", total); code != 500 {
			t.Fatalf("an unresolved policy must fail the query, got %d %v", code, got)
		}

		// The refused query is on the audit trail, with its planning code.
		var status string
		if err := s.pool.QueryRow(ctx, `SELECT metadata->>'status' FROM audit_events WHERE actor_id::text = $1 AND action = 'query.run' AND metadata->>'status' LIKE 'rejected:%' ORDER BY at DESC LIMIT 1`, limitedID).Scan(&status); err != nil || status != "rejected: RESTRICTED_FIELD" {
			t.Fatalf("the refused query must be audited: %q %v", status, err)
		}
	})
}
