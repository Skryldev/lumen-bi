package http_test

// TestMigrationsRoundTrip (VER-B6): every migration applies on a real
// PostgreSQL, every one rolls back, and the whole set applies again on the
// same database — the path an operator takes who must downgrade and then
// re-upgrade. A migration whose Down section is missing or wrong is a
// one-way door and fails here, not in an incident.

import (
	"context"
	"database/sql"
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/lumenbi/backend/migrations"
)

func TestMigrationsRoundTrip(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test (needs Docker)")
	}
	ctx := context.Background()
	dsn, _ := startPostgresWithLogs(t, ctx)
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	fsys, err := migrations.FS()
	if err != nil {
		t.Fatal(err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, fsys)
	if err != nil {
		t.Fatal(err)
	}

	// Every table the product depends on, by the migration that creates it.
	known := []string{
		"app_settings",
		"users", "refresh_tokens", "audit_events",
		"data_sources", "schema_snapshots",
		"semantic_models", "semantic_dimensions", "semantic_measures", "semantic_joins", "semantic_versions",
		"charts",
		"dashboards", "dashboard_cards",
		"share_links",
		"metrics", "metric_dependencies",
		"data_policies",
		"lineage_nodes", "lineage_edges",
		"query_history",
		"saved_views",
	}
	tables := func() map[string]bool {
		t.Helper()
		rows, err := db.QueryContext(ctx, `SELECT table_name FROM information_schema.tables WHERE table_schema = 'public'`)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		out := map[string]bool{}
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				t.Fatal(err)
			}
			out[name] = true
		}
		return out
	}
	assertTables := func(step string, want bool) {
		t.Helper()
		have := tables()
		for _, table := range known {
			if have[table] != want {
				t.Fatalf("%s: table %s present = %v, want %v (tables: %v)", step, table, have[table], want, have)
			}
		}
	}

	// A tripwire: a new migration must be added to known above, so that its
	// Down section is proven too.
	const migrationsShipped = 12
	sources := len(provider.ListSources())
	if sources != migrationsShipped {
		t.Fatalf("the repository ships %d migrations, this test knows %d: extend known and this constant", sources, migrationsShipped)
	}

	up, err := provider.Up(ctx)
	if err != nil || len(up) != sources {
		t.Fatalf("up: %d of %d applied (%v)", len(up), sources, err)
	}
	assertTables("after up", true)
	version, err := provider.GetDBVersion(ctx)
	if err != nil || version <= 0 {
		t.Fatalf("version after up: %d %v", version, err)
	}

	down, err := provider.DownTo(ctx, 0)
	if err != nil || len(down) != sources {
		t.Fatalf("down to zero: %d of %d rolled back (%v)", len(down), sources, err)
	}
	assertTables("after down to zero", false)
	if version, err = provider.GetDBVersion(ctx); err != nil || version != 0 {
		t.Fatalf("version after down: %d %v", version, err)
	}

	again, err := provider.Up(ctx)
	if err != nil || len(again) != sources {
		t.Fatalf("second up: %d of %d applied (%v)", len(again), sources, err)
	}
	assertTables("after the second up", true)
}
