package http_test

// Metric registry integration tests (Phase 6/12, ADR-0009): admin-authored
// business calculations, published and resolved at query time — a spec
// references a metric by name exactly like a semantic measure — with the
// lineage graph carrying the metric's dependencies.

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestMetricRegistryEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test (needs Docker)")
	}
	s := newStack(t, 10000)
	s.setupAsAdmin(t)
	shop := seedShop(t, s)
	s.createViaAdmin(t, "metric-viewer@lumen.local", strongPassword, "viewer")
	viewer := s.loginAs(t, "metric-viewer@lumen.local", strongPassword)
	ds := shop.dsID

	_, published := s.admin.get(t, "/api/semantic/datasources/"+ds+"/versions/latest")
	models, _ := published["models"].([]any)
	ordersID := ""
	for _, m := range models {
		if m.(map[string]any)["name"] == "orders" {
			ordersID = m.(map[string]any)["id"].(string)
		}
	}
	metricsPath := "/api/datasources/" + ds + "/metrics"

	list := func(c *client) []map[string]any {
		t.Helper()
		code, body := c.get(t, metricsPath)
		if code != 200 {
			t.Fatalf("list metrics: %d %v", code, body)
		}
		items, _ := body["items"].([]any)
		out := make([]map[string]any, 0, len(items))
		for _, item := range items {
			out = append(out, item.(map[string]any))
		}
		return out
	}
	create := func(body string) (int, map[string]any) {
		t.Helper()
		return s.admin.post(t, metricsPath, body)
	}

	t.Run("authoring_is_admin_only_and_catalog_reading_is_for_everyone", func(t *testing.T) {
		policy := fmt.Sprintf(`{"name":"x","model_id":%q,"formula":"revenue"}`, ordersID)
		if code, _ := s.newClient().get(t, metricsPath); code != 401 {
			t.Fatalf("anonymous must be 401, got %d", code)
		}
		if code, _ := viewer.get(t, metricsPath); code != 200 {
			t.Fatalf("a viewer may read the registry, got %d", code)
		}
		if code, _ := viewer.post(t, metricsPath, policy); code != 403 {
			t.Fatalf("a viewer must not create a metric, got %d", code)
		}
		if code, _ := viewer.post(t, "/api/metrics/"+uuid.NewString()+"/publish", ""); code != 403 {
			t.Fatalf("a viewer must not publish a metric, got %d", code)
		}
	})

	t.Run("a_metric_is_checked_before_it_is_stored", func(t *testing.T) {
		before := list(s.admin)
		refused := []string{
			fmt.Sprintf(`{"name":"No formula","model_id":%q,"formula":""}`, ordersID),
			fmt.Sprintf(`{"name":"Bad formula","model_id":%q,"formula":"revenue +"}`, ordersID),
			fmt.Sprintf(`{"name":"Ghost","model_id":%q,"formula":"ghost_measure"}`, ordersID),
			fmt.Sprintf(`{"name":"Ghost model","model_id":%q,"formula":"revenue"}`, uuid.NewString()),
			fmt.Sprintf(`{"name":"Dimension","model_id":%q,"formula":"status"}`, ordersID),
			fmt.Sprintf(`{"name":"Format","model_id":%q,"formula":"revenue","format":"hectares"}`, ordersID),
			fmt.Sprintf(`{"name":"Decimals","model_id":%q,"formula":"revenue","decimals":11}`, ordersID),
			`{"name":"No model","formula":"revenue"}`,
		}
		for _, body := range refused {
			code, got := create(body)
			if code != 400 {
				t.Errorf("%s: must be 400, got %d %v", body[:30], code, got)
			}
		}
		if after := list(s.admin); len(after) != len(before) {
			t.Fatalf("a refused metric must not be stored: %v", after)
		}
	})

	t.Run("a_published_metric_is_queryable_by_name_and_versioned", func(t *testing.T) {
		code, metric := create(fmt.Sprintf(`{"name":"avg_order","model_id":%q,"label_en":"Average order","label_fa":"میانگین سفارش","formula":"revenue / order_count","format":"currency","decimals":2}`, ordersID))
		if code != 201 || metric["status"] != "draft" || metric["version"] != float64(1) {
			t.Fatalf("create metric: %d %v", code, metric)
		}
		id := metric["id"].(string)

		// A draft is not queryable yet.
		code, got := viewer.post(t, "/api/query/run",
			fmt.Sprintf(`{"data_source_id":%q,"spec":{"model":"orders","measures":["avg_order"],"limit":10}}`, ds))
		if code != 400 || got["code"] != "UNKNOWN_FIELD" {
			t.Fatalf("a draft must not resolve: %d %v", code, got)
		}

		// A formula that references another metric cycles only if the other
		// one references back; a chain is fine.
		code, child := create(fmt.Sprintf(`{"name":"avg_order_plus","model_id":%q,"formula":"avg_order + 1"}`, ordersID))
		if code != 201 {
			t.Fatalf("create derived metric: %d %v", code, child)
		}
		if code, _ := s.admin.post(t, "/api/metrics/"+child["id"].(string)+"/publish", ""); code != 200 {
			t.Fatalf("publish the derived metric")
		}

		if code, _ := s.admin.post(t, "/api/metrics/"+id+"/publish", ""); code != 200 {
			t.Fatalf("publish: %v", metric)
		}

		// The query resolves the metric by name, computes its formula from
		// the semantic measures, and labels the column with the metric's
		// name on its model.
		code, got = viewer.post(t, "/api/query/run",
			fmt.Sprintf(`{"data_source_id":%q,"spec":{"model":"orders","measures":["avg_order_plus"],"limit":10}}`, ds))
		if code != 200 || got["ok"] != true {
			t.Fatalf("query by metric name: %d %v", code, got)
		}
		rows, _ := got["rows"].([]any)
		if len(rows) != 1 || rows[0].([]any)[0].(float64) != 201 {
			// The planner expands the whole tree: (600/3)+1 = 201.
			t.Fatalf("rows: %v", rows)
		}

		// A change bumps the version; a broken change is refused and leaves
		// the metric alone.
		code, updated := s.admin.patch(t, "/api/metrics/"+id,
			fmt.Sprintf(`{"name":"avg_order","model_id":%q,"formula":"revenue / order_count / 2","format":"currency","decimals":2}`, ordersID))
		if code != 200 || updated["version"] != float64(2) {
			t.Fatalf("update must bump the version: %d %v", code, updated)
		}
		code, got = viewer.post(t, "/api/query/run",
			fmt.Sprintf(`{"data_source_id":%q,"spec":{"model":"orders","measures":["avg_order_plus"],"limit":10}}`, ds))
		if code != 200 {
			t.Fatalf("the dependent metric still resolves: %d %v", code, got)
		}
		rows, _ = got["rows"].([]any)
		if rows[0].([]any)[0].(float64) != 101 { // (600/3/2)+1 = 101
			t.Fatalf("the new definition took effect: %v", rows)
		}
		if code, got := s.admin.patch(t, "/api/metrics/"+id, `{"name":"avg_order","formula":"total_nonsense"}`); code != 400 {
			t.Fatalf("a broken formula must be refused, got %d %v", code, got)
		}

		// The lineage graph carries the metric and its dependency.
		code, graph := s.admin.get(t, "/api/lineage/metric/"+child["id"].(string))
		if code != 200 {
			t.Fatalf("lineage of the metric: %d %v", code, graph)
		}
		impacts, _ := graph["upstream"].([]any)
		kinds := map[string]int{}
		for _, item := range impacts {
			k := item.(map[string]any)["kind"].(string)
			kinds[k]++
		}
		if kinds["metric"] != 1 || kinds["measure"] < 2 {
			t.Fatalf("the derived metric reads its metric and the measures: %v", kinds)
		}

		// Deletion: the query refuses with the typed code; the graph forgets.
		if code, _ := s.admin.send(t, "DELETE", "/api/metrics/"+child["id"].(string), "", nil); code != 204 {
			t.Fatalf("delete: %d", code)
		}
		code, got = viewer.post(t, "/api/query/run",
			fmt.Sprintf(`{"data_source_id":%q,"spec":{"model":"orders","measures":["avg_order_plus"],"limit":10}}`, ds))
		if code != 400 || got["code"] != "UNKNOWN_FIELD" {
			t.Fatalf("a deleted metric must not resolve: %d %v", code, got)
		}
		code, graph = s.admin.get(t, "/api/lineage/metric/"+child["id"].(string))
		if code != 404 {
			t.Fatalf("the metric's node is gone: %d %v", code, graph)
		}
		// The survivor remains listed.
		found := false
		for _, m := range list(s.admin) {
			if m["id"] == id {
				found = true
			}
		}
		if !found {
			t.Fatal("avg_order survives")
		}
		if strings.Count(fmt.Sprint(list(s.admin)), "avg_order_plus") != 0 {
			t.Fatal("avg_order_plus is gone")
		}
	})
}
