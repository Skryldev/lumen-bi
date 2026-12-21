package authz

import "testing"

// ownerships is every ownership relation, in declaration order.
var ownerships = []Ownership{NotApplicable, Own, OtherVisible, OtherPrivate}

// verdict pins Decide for one (resource, action) across the three roles and
// every ownership relation. It is written out by hand so the test is an
// independent statement of the policy rather than a call into the code
// under test.
type verdict struct {
	admin, editor, viewer [4]bool
}

func alwaysRoles(admin, editor, viewer bool) verdict {
	var v verdict
	for i := range ownerships {
		v.admin[i], v.editor[i], v.viewer[i] = admin, editor, viewer
	}
	return v
}

func contentPolicy() map[Action]verdict {
	return map[Action]verdict{
		ActionView: {
			admin:  [4]bool{true, true, true, true},
			editor: [4]bool{false, true, true, false},
			viewer: [4]bool{false, true, true, false},
		},
		ActionCreate: {
			admin:  [4]bool{true, true, true, true},
			editor: [4]bool{true, false, false, false},
		},
		ActionEdit: {
			admin:  [4]bool{true, true, true, true},
			editor: [4]bool{false, true, false, false},
		},
		ActionDelete: {
			admin:  [4]bool{true, true, true, true},
			editor: [4]bool{false, true, false, false},
		},
		ActionManage: alwaysRoles(true, false, false),
		ActionRun:    alwaysRoles(true, false, false),
	}
}

func catalogPolicy() map[Action]verdict {
	return map[Action]verdict{
		ActionView:   alwaysRoles(true, true, true),
		ActionCreate: alwaysRoles(true, false, false),
		ActionEdit:   alwaysRoles(true, false, false),
		ActionDelete: alwaysRoles(true, false, false),
		ActionManage: alwaysRoles(true, false, false),
		ActionRun:    alwaysRoles(true, false, false),
	}
}

// wantDecide is the authoritative resource-level matrix (V2 §5.2).
var wantDecide = map[Resource]map[Action]verdict{
	ResourceWorkspace: {
		ActionView:   alwaysRoles(true, false, false),
		ActionCreate: alwaysRoles(true, false, false),
		ActionEdit:   alwaysRoles(true, false, false),
		ActionDelete: alwaysRoles(true, false, false),
		ActionManage: alwaysRoles(true, false, false),
		ActionRun:    alwaysRoles(true, false, false),
	},
	ResourceDataSource: catalogPolicy(),
	ResourceSemantic:   catalogPolicy(),
	ResourceMetric:     catalogPolicy(),
	ResourceChart:      contentPolicy(),
	ResourceDashboard:  contentPolicy(),
	ResourceSavedView:  contentPolicy(),
	ResourceShareLink: {
		ActionView: {
			admin:  [4]bool{true, true, true, true},
			editor: [4]bool{false, true, false, false},
		},
		ActionCreate: {
			admin:  [4]bool{true, true, true, true},
			editor: [4]bool{false, true, false, false},
		},
		ActionDelete: {
			admin:  [4]bool{true, true, true, true},
			editor: [4]bool{false, true, false, false},
		},
		ActionEdit:   alwaysRoles(true, false, false),
		ActionManage: alwaysRoles(true, false, false),
		ActionRun:    alwaysRoles(true, false, false),
	},
	ResourceExport: {
		ActionView:   alwaysRoles(true, false, false),
		ActionCreate: alwaysRoles(true, false, false),
		ActionEdit:   alwaysRoles(true, false, false),
		ActionDelete: alwaysRoles(true, false, false),
		ActionManage: alwaysRoles(true, false, false),
		ActionRun:    alwaysRoles(true, true, true),
	},
	ResourceQuery: {
		ActionView:   alwaysRoles(true, false, false),
		ActionCreate: alwaysRoles(true, false, false),
		ActionEdit:   alwaysRoles(true, false, false),
		ActionDelete: alwaysRoles(true, false, false),
		ActionManage: alwaysRoles(true, false, false),
		ActionRun:    alwaysRoles(true, true, true),
	},
}

// TestDecideFullMatrix walks every resource × action × role × ownership and
// compares each verdict with the hand-written matrix. A resource, action or
// role added to the package without a matrix row fails the test.
func TestDecideFullMatrix(t *testing.T) {
	if len(wantDecide) != len(Resources()) {
		t.Fatalf("matrix pins %d resources, package defines %d", len(wantDecide), len(Resources()))
	}
	for _, resource := range Resources() {
		actions, ok := wantDecide[resource]
		if !ok {
			t.Fatalf("matrix has no row for resource %s", resource)
		}
		if len(actions) != len(Actions()) {
			t.Fatalf("matrix for %s pins %d actions, package defines %d", resource, len(actions), len(Actions()))
		}
		for _, action := range Actions() {
			v, ok := actions[action]
			if !ok {
				t.Fatalf("matrix has no verdict for %s/%s", resource, action)
			}
			for i, ownership := range ownerships {
				roles := []struct {
					role Role
					want bool
				}{
					{RoleAdmin, v.admin[i]},
					{RoleEditor, v.editor[i]},
					{RoleViewer, v.viewer[i]},
					{"ghost", false},
					{"", false},
				}
				for _, r := range roles {
					actor := Actor{ID: "actor-1", Role: r.role}
					if got := Decide(resource, action, actor, ownership); got != r.want {
						t.Errorf("Decide(%s, %s, %s, %d) = %v, want %v", resource, action, r.role, ownership, got, r.want)
					}
				}
			}
		}
	}
}

// TestDecideDenyDefaults covers inputs the matrix walk cannot reach:
// unknown resources, unknown actions and a zero-value actor.
func TestDecideDenyDefaults(t *testing.T) {
	admin := Actor{ID: "admin-1", Role: RoleAdmin}
	if Decide("workspace; drop", ActionView, admin, Own) {
		t.Error("unknown resource must be denied even for admins")
	}
	for _, action := range Actions() {
		if Decide(ResourceChart, action, Actor{}, Own) {
			t.Errorf("zero actor granted %s", action)
		}
	}
	if Decide(ResourceChart, "own", admin, Own) {
		t.Error("unknown action must be denied even for admins")
	}
}

// TestDecideConsistentWithCapabilityMatrix checks that the two views of the
// policy never contradict each other for the questions both can answer.
func TestDecideConsistentWithCapabilityMatrix(t *testing.T) {
	editor := Actor{ID: "editor-1", Role: RoleEditor}
	viewer := Actor{ID: "viewer-1", Role: RoleViewer}
	own := ContentEntity{OwnerID: "editor-1", Visibility: VisibilityPrivate}
	otherShared := ContentEntity{OwnerID: "owner-1", Visibility: VisibilityWorkspace}
	otherPrivate := ContentEntity{OwnerID: "owner-1", Visibility: VisibilityPrivate}

	pairs := []struct {
		name       string
		capability Capability
		actor      Actor
		got        bool
	}{
		{"editor creates a chart", ChartCreate, editor, Decide(ResourceChart, ActionCreate, editor, NotApplicable)},
		{"editor edits own chart", ChartEditOwn, editor, Decide(ResourceChart, ActionEdit, editor, OwnershipOf(own, editor))},
		{"editor cannot edit others' shared chart", ChartEditAny, editor, Decide(ResourceChart, ActionEdit, editor, OwnershipOf(otherShared, editor))},
		{"editor cannot delete others' private chart", ChartDeleteAny, editor, Decide(ResourceChart, ActionDelete, editor, OwnershipOf(otherPrivate, editor))},
		{"editor creates a dashboard", DashboardCreate, editor, Decide(ResourceDashboard, ActionCreate, editor, NotApplicable)},
		{"editor edits own dashboard", DashboardEditOwn, editor, Decide(ResourceDashboard, ActionEdit, editor, OwnershipOf(own, editor))},
		{"editor shares own dashboard", ShareCreateOwn, editor, Decide(ResourceShareLink, ActionCreate, editor, OwnershipOf(own, editor))},
		{"editor cannot share others' dashboard", ShareManageAny, editor, Decide(ResourceShareLink, ActionCreate, editor, OwnershipOf(otherShared, editor))},
		{"editor runs a query", ExploreData, editor, Decide(ResourceQuery, ActionRun, editor, NotApplicable)},
		{"viewer runs a query", ExploreData, viewer, Decide(ResourceQuery, ActionRun, viewer, NotApplicable)},
		{"editor exports", ExportData, editor, Decide(ResourceExport, ActionRun, editor, NotApplicable)},
		{"viewer exports", ExportData, viewer, Decide(ResourceExport, ActionRun, viewer, NotApplicable)},
	}
	for _, p := range pairs {
		if want := Can(p.capability, p.actor); want != p.got {
			t.Errorf("%s: capability matrix says %v, Decide says %v", p.name, want, p.got)
		}
	}
}

// TestOwnershipOf checks the derivation of ownership from entity fields,
// including the deny-safe treatment of empty identifiers.
func TestOwnershipOf(t *testing.T) {
	actor := Actor{ID: "actor-1", Role: RoleEditor}
	cases := []struct {
		name   string
		entity ContentEntity
		actor  Actor
		want   Ownership
	}{
		{"own private", ContentEntity{OwnerID: "actor-1", Visibility: VisibilityPrivate}, actor, Own},
		{"own shared", ContentEntity{OwnerID: "actor-1", Visibility: VisibilityWorkspace}, actor, Own},
		{"other shared", ContentEntity{OwnerID: "owner-1", Visibility: VisibilityWorkspace}, actor, OtherVisible},
		{"other private", ContentEntity{OwnerID: "owner-1", Visibility: VisibilityPrivate}, actor, OtherPrivate},
		{"other unknown visibility", ContentEntity{OwnerID: "owner-1", Visibility: "public"}, actor, OtherPrivate},
		{"other empty visibility", ContentEntity{OwnerID: "owner-1"}, actor, OtherPrivate},
		{"empty owner is never owned", ContentEntity{OwnerID: "", Visibility: VisibilityWorkspace}, Actor{ID: ""}, OtherPrivate},
		{"empty actor id", ContentEntity{OwnerID: "actor-1"}, Actor{ID: "", Role: RoleEditor}, OtherPrivate},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := OwnershipOf(tc.entity, tc.actor); got != tc.want {
				t.Errorf("OwnershipOf(%+v, %+v) = %d, want %d", tc.entity, tc.actor, got, tc.want)
			}
		})
	}
}
