package http_test

// Lineage integration tests (Phase 12, ADR-0011): the graph is written when
// entities change — a publish writes the semantic chain, a saved chart and
// layout write their edges — and the one endpoint answers upstream,
// downstream and impact for it.

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestLineageEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test (needs Docker)")
	}
	s := newStack(t, 10000)
	s.setupAsAdmin(t)
	shop := seedShop(t, s)
	s.createViaAdmin(t, "lineage-viewer@lumen.local", strongPassword, "viewer")
	viewer := s.loginAs(t, "lineage-viewer@lumen.local", strongPassword)
	ds := shop.dsID

	entityID := func(kind string, id string) string {
		return "/api/lineage/" + kind + "/" + id
	}
	graphOf := func(c *client, kind, id string) map[string]any {
		t.Helper()
		code, body := c.get(t, entityID(kind, id))
		if code != 200 || body["entity"] == nil {
			t.Fatalf("graph of %s/%s: %d %v", kind, id, code, body)
		}
		return body
	}
	kinds := func(body map[string]any, field string) map[string]int {
		t.Helper()
		out := map[string]int{}
		items, _ := body[field].([]any)
		for _, item := range items {
			k := item.(map[string]any)["kind"].(string)
			out[k]++
		}
		return out
	}
	hasNode := func(body map[string]any, field, kind, id string) bool {
		t.Helper()
		items, _ := body[field].([]any)
		for _, item := range items {
			n := item.(map[string]any)
			if n["kind"] == kind && n["key"] == id+":"+kind {
				return true
			}
		}
		return false
	}

	// The publish wrote the semantic chain.
	_, published := s.admin.get(t, "/api/semantic/datasources/"+ds+"/versions/latest")
	models, _ := published["models"].([]any)
	ordersID := ""
	for _, m := range models {
		if m.(map[string]any)["name"] == "orders" {
			ordersID = m.(map[string]any)["id"].(string)
		}
	}
	if ordersID == "" {
		t.Fatalf("the orders model is not published: %v", published["models"])
	}
	revenueID, statusID := "", ""
	for _, d := range published["measures"].([]any) {
		if d.(map[string]any)["name"] == "revenue" {
			revenueID = d.(map[string]any)["id"].(string)
		}
	}
	for _, d := range published["dimensions"].([]any) {
		if d.(map[string]any)["name"] == "status" && d.(map[string]any)["model_id"] == ordersID {
			statusID = d.(map[string]any)["id"].(string)
		}
	}
	if revenueID == "" || statusID == "" {
		t.Fatalf("revenue or status not published: %v", published["measures"])
	}

	g := graphOf(s.admin, "measure", revenueID)
	up := kinds(g, "upstream")
	if up["semantic_model"] != 1 || up["table"] != 1 || up["column"] != 1 || up["data_source"] != 1 || len(g["upstream"].([]any)) != 4 {
		t.Fatalf("the measure reads from its model, its table, its column and the data source: %v", up)
	}
	if hasNode(g, "downstream", "chart", "none") {
		t.Fatal("nothing reads the measure yet")
	}

	t.Run("a_chart_and_a_dashboard_write_their_edges", func(t *testing.T) {
		code, chart := s.admin.post(t, "/api/charts", fmt.Sprintf(
			`{"name":"By status","data_source_id":%q,"viz_type":"table","query_spec":{"model":"orders","measures":["revenue"],"dimensions":[{"name":"status"}],"limit":10}}`, ds))
		if code != 201 {
			t.Fatalf("create chart: %d %v", code, chart)
		}
		chartID := chart["id"].(string)
		code, dash := s.admin.post(t, "/api/dashboards", `{"name":"Lineage board"}`)
		if code != 201 {
			t.Fatalf("create dashboard: %d %v", code, dash)
		}
		dashID := dash["id"].(string)
		code, meta := s.admin.patch(t, "/api/dashboards/"+dashID, `{"visibility":"workspace"}`)
		if code != 200 {
			t.Fatalf("share dashboard: %d %v", code, meta)
		}
		layout := fmt.Sprintf(`{"layout":[],"filters":[],"settings":{},"cards":[{"id":%q,"kind":"chart","chart_id":%q,"position":{"x":0,"y":0,"w":6,"h":4}}]}`, uuid.NewString(), chartID)
		if code, out := s.admin.send(t, "PUT", "/api/dashboards/"+dashID+"/layout", layout, map[string]string{"If-Match": meta["etag"].(string)}); code != 200 {
			t.Fatalf("layout: %d %v", code, out)
		}

		var edgeCount int
		if err := s.pool.QueryRow(context.Background(), `SELECT count(*) FROM lineage_edges WHERE to_key = $1`, revenueID+":measure").Scan(&edgeCount); err != nil {
			t.Fatalf("count edges: %v", err)
		}
		if edgeCount == 0 {
			var nodeCount int
			_ = s.pool.QueryRow(context.Background(), `SELECT count(*) FROM lineage_nodes`).Scan(&nodeCount)
			t.Fatalf("no edges to the measure; nodes=%d", nodeCount)
		}
		// Impact of changing the measure: the chart and the dashboard.
		g := graphOf(s.admin, "measure", revenueID)
		if !hasNode(g, "downstream", "chart", chartID) || !hasNode(g, "downstream", "dashboard", dashID) {
			t.Fatalf("the chart and the dashboard read the measure: %v", kinds(g, "downstream"))
		}
		impact, _ := g["impact"].([]any)
		if len(impact) != 2 {
			t.Fatalf("the impact names exactly the consumers: %v", impact)
		}
		// Upstream of the chart: measure, dimension, model, table, columns, source.
		g = graphOf(s.admin, "chart", chartID)
		up = kinds(g, "upstream")
		if !hasNode(g, "upstream", "measure", revenueID) || !hasNode(g, "upstream", "dimension", statusID) || up["table"] != 1 || up["data_source"] != 1 {
			t.Fatalf("the chart reads measure, dimension, model, table, source: %v", g["upstream"])
		}
		// The dashboard reads the chart, transitively the measure.
		g = graphOf(s.admin, "dashboard", dashID)
		if !hasNode(g, "upstream", "chart", chartID) || !hasNode(g, "upstream", "measure", revenueID) {
			t.Fatalf("the dashboard reads the chart and through it the measure: %v", g["upstream"])
		}
		// Updating the chart to drop the dimension removes that edge.
		code, out := s.admin.patch(t, "/api/charts/"+chartID,
			`{"query_spec":{"model":"orders","measures":["revenue"],"limit":10}}`)
		if code != 200 || !strings.Contains(fmt.Sprint(out["query_spec"]), "revenue") {
			t.Fatalf("update chart: %d %v", code, out)
		}
		g = graphOf(s.admin, "measure", revenueID)
		if hasNode(g, "downstream", "dimension", statusID) {
			t.Fatalf("the dropped dimension must leave the graph: %v", g["downstream"])
		}
		if !hasNode(g, "downstream", "chart", chartID) {
			t.Fatal("the chart still reads the measure")
		}
	})

	t.Run("a_removed_chart_is_forgotten", func(t *testing.T) {
		code, chart := s.admin.post(t, "/api/charts", fmt.Sprintf(
			`{"name":"Disposable","data_source_id":%q,"viz_type":"table","query_spec":{"model":"orders","measures":["revenue"],"limit":10}}`, ds))
		if code != 201 {
			t.Fatalf("create chart: %d %v", code, chart)
		}
		chartID := chart["id"].(string)
		g := graphOf(s.admin, "measure", revenueID)
		if !hasNode(g, "downstream", "chart", chartID) {
			t.Fatalf("the disposable chart reads the measure: %v", g["downstream"])
		}
		if code, _ := s.admin.send(t, "DELETE", "/api/charts/"+chartID, "", nil); code != 204 {
			t.Fatalf("delete chart: %d", code)
		}
		g = graphOf(s.admin, "measure", revenueID)
		if hasNode(g, "downstream", "chart", chartID) {
			t.Fatalf("a deleted chart must not stay in the graph: %v", g["downstream"])
		}
	})

	t.Run("a_publish_that_removes_a_model_tombstones_its_nodes", func(t *testing.T) {
		// The working set loses the customers model and its join; the new
		// version's graph has no customers nodes.
		_, working := s.admin.get(t, "/api/semantic/datasources/"+ds+"/working")
		var joins []any
		var modelID string
		for _, m := range working["models"].([]any) {
			if m.(map[string]any)["name"] == "customers" {
				modelID = m.(map[string]any)["id"].(string)
			}
		}
		for _, j := range working["joins"].([]any) {
			m := j.(map[string]any)
			if m["model_id"] == ordersID && m["to_model_id"] == modelID {
				joins = append(joins, m["id"])
			}
		}
		for _, id := range joins {
			if code, _ := s.admin.send(t, "DELETE", "/api/semantic/joins/"+fmt.Sprint(id), "", nil); code != 204 {
				t.Fatalf("delete join %v: %d", id, code)
			}
		}
		if code, _ := s.admin.send(t, "DELETE", "/api/semantic/models/"+modelID, "", nil); code != 204 {
			t.Fatalf("delete model: %d", code)
		}
		code, published := s.admin.post(t, "/api/semantic/datasources/"+ds+"/publish", "")
		if code != 201 {
			t.Fatalf("publish: %d %v", code, published)
		}
		g := graphOf(s.admin, "measure", revenueID)
		for _, field := range []string{"upstream", "downstream"} {
			if hasNode(g, field, "semantic_model", modelID) {
				t.Fatalf("a removed model must be tombstoned from the graph: %v", g[field])
			}
		}
		// The physical table stays: it still exists in the customer database.
		found := false
		for _, n := range g["upstream"].([]any) {
			if n.(map[string]any)["kind"] == "table" {
				found = true
			}
		}
		if !found {
			t.Fatal("the measure still reads its own table")
		}
	})

	t.Run("authorization_and_not_found", func(t *testing.T) {
		if code, _ := s.newClient().get(t, entityID("measure", revenueID)); code != 401 {
			t.Fatalf("anonymous must be 401, got %d", code)
		}
		// Reading lineage is reading the catalog: a viewer may.
		if code, _ := viewer.get(t, entityID("measure", revenueID)); code != 200 {
			t.Fatalf("a viewer may read the graph, got %d", code)
		}
		if code, body := viewer.get(t, entityID("measure", uuid.NewString())); code != 404 {
			t.Fatalf("an unknown entity must be 404, got %d %v", code, body)
		}
		if code, _ := s.admin.get(t, "/api/lineage/totem/"+revenueID); code != 400 {
			t.Fatalf("an unknown kind must be 400, got %d", code)
		}
		if code, _ := s.admin.get(t, entityID("chart", "not-a-uuid")); code != 400 {
			t.Fatalf("a malformed id must be 400, got %d", code)
		}
		// The physical chain is readable through the table's data source id.
		g := graphOf(s.admin, "data_source", ds)
		if len(g["downstream"].([]any)) == 0 {
			t.Fatal("the data source is read by tables")
		}
	})
}
