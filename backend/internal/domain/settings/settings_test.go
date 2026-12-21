package settings

import (
	"reflect"
	"testing"
	"time"

	"github.com/lumenbi/backend/internal/domain/querying"
)

func intp(n int) *int { return &n }

func TestResolveLayers(t *testing.T) {
	env := Workspace{Budget: querying.BudgetOverrides{MaxJoins: intp(2), MaxPoints: intp(50)}}
	stored := Workspace{Timezone: "Asia/Tehran", Budget: querying.BudgetOverrides{MaxJoins: intp(0), MaxFilters: intp(3)}}
	got, err := Resolve(env, stored)
	if err != nil {
		t.Fatal(err)
	}
	d := querying.DefaultBudget()
	want := querying.Budget{MaxJoins: 0, MaxFilters: 3, MaxGroupBys: d.MaxGroupBys, MaxMeasures: d.MaxMeasures, MaxSorts: d.MaxSorts, MaxRowLimit: d.MaxRowLimit, MaxPoints: 50}
	if got.Budget != want {
		t.Fatalf("\n got %+v\nwant %+v", got.Budget, want)
	}
	if got.Timezone != "Asia/Tehran" || got.Location.String() != "Asia/Tehran" {
		t.Fatalf("%s %v", got.Timezone, got.Location)
	}
	sources := map[string]Source{
		"timezone": SourceDatabase, "max_joins": SourceDatabase, "max_filters": SourceDatabase,
		"max_points": SourceEnv, "max_group_bys": SourceDefault, "max_measures": SourceDefault,
		"max_sorts": SourceDefault, "max_row_limit": SourceDefault,
	}
	if !reflect.DeepEqual(got.Sources, sources) {
		t.Fatalf("%v", got.Sources)
	}
	// A stored zone offsets relative ranges by the zone, not by UTC.
	// Iran has had no daylight-saving time since 2022: +03:30 all year.
	if _, offset := time.Date(2026, 6, 15, 12, 0, 0, 0, got.Location).Zone(); offset != 3*60*60+30*60 {
		t.Fatalf("Tehran offset, got %d seconds", offset)
	}
}

func TestResolveDefaults(t *testing.T) {
	got, err := Resolve(Workspace{}, Workspace{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Timezone != DefaultTimezone || got.Location != time.UTC || got.Budget != querying.DefaultBudget() {
		t.Fatalf("%+v", got)
	}
	list := got.List()
	if len(list.Settings) != 8 || list.Settings[0].Name != "timezone" || list.Settings[0].Value != "UTC" || list.Settings[0].Source != SourceDefault {
		t.Fatalf("%+v", list)
	}
	if list.Settings[1].Name != "max_joins" || list.Settings[1].Value != 5 || list.Settings[7].Name != "max_points" || list.Settings[7].Value != 100 {
		t.Fatalf("%+v", list)
	}
}

func TestResolveRejectsBadValues(t *testing.T) {
	for name, c := range map[string]struct{ env, stored Workspace }{
		"bad env zone":      {Workspace{Timezone: "Mars/Olympus"}, Workspace{}},
		"bad stored zone":   {Workspace{}, Workspace{Timezone: "Mars/Olympus"}},
		"Local":             {Workspace{}, Workspace{Timezone: "Local"}},
		"bad env budget":    {Workspace{Budget: querying.BudgetOverrides{MaxJoins: intp(-1)}}, Workspace{}},
		"bad stored budget": {Workspace{}, Workspace{Budget: querying.BudgetOverrides{MaxRowLimit: intp(0)}}},
	} {
		if _, err := Resolve(c.env, c.stored); err == nil {
			t.Errorf("%s: want an error", name)
		}
		if err := c.env.Merge(c.stored).Validate(); err == nil {
			t.Errorf("%s: Validate must reject it too", name)
		}
	}
	// Validate accepts a correct configuration and an empty one.
	if err := (Workspace{}).Validate(); err != nil {
		t.Fatal(err)
	}
	if err := (Workspace{Timezone: "Europe/Berlin", Budget: querying.BudgetOverrides{MaxSorts: intp(0)}}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestPatchHelpers(t *testing.T) {
	stored := Workspace{Timezone: "UTC", Budget: querying.BudgetOverrides{MaxJoins: intp(3)}}
	patch := Workspace{Timezone: "Asia/Tokyo", Budget: querying.BudgetOverrides{MaxJoins: intp(3), MaxFilters: intp(7)}}
	changed := patch.Changed(stored)
	if !reflect.DeepEqual(changed, []string{"timezone", "max_filters"}) {
		t.Fatalf("%v", changed)
	}
	merged := patch.Merge(stored)
	if merged.Timezone != "Asia/Tokyo" || *merged.Budget.MaxJoins != 3 || *merged.Budget.MaxFilters != 7 {
		t.Fatalf("%+v", merged)
	}
	if (Workspace{}).IsConfigured() || !stored.IsConfigured() {
		t.Fatal("IsConfigured")
	}
	if !reflect.DeepEqual(Names(), []string{"timezone", "max_joins", "max_filters", "max_group_bys", "max_measures", "max_sorts", "max_row_limit", "max_points"}) {
		t.Fatalf("%v", Names())
	}
}
