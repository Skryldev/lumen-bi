package authz

import (
	"reflect"
	"testing"
)

// matrixCase pins the expected verdict of Can for one capability across the
// three defined roles.
type matrixCase struct {
	capability Capability
	admin      bool
	editor     bool
	viewer     bool
}

// wantFullMatrix is the authoritative full capability-to-role policy the
// package must implement. It must contain exactly one entry per capability
// defined by the package, so a forgotten row or capability fails loudly.
var wantFullMatrix = []matrixCase{
	{capability: UserManage, admin: true},
	{capability: DataSourceManage, admin: true},
	{capability: SemanticManage, admin: true},
	{capability: ExploreData, admin: true, editor: true, viewer: true},
	{capability: ChartCreate, admin: true, editor: true},
	{capability: ChartEditOwn, admin: true, editor: true},
	{capability: ChartEditAny, admin: true},
	{capability: ChartDeleteOwn, admin: true, editor: true},
	{capability: ChartDeleteAny, admin: true},
	{capability: DashboardCreate, admin: true, editor: true},
	{capability: DashboardEditOwn, admin: true, editor: true},
	{capability: DashboardEditAny, admin: true},
	{capability: DashboardDeleteOwn, admin: true, editor: true},
	{capability: DashboardDeleteAny, admin: true},
	{capability: ShareCreateOwn, admin: true, editor: true},
	{capability: ShareManageAny, admin: true},
	{capability: AuditView, admin: true},
	{capability: SettingsManage, admin: true},
	{capability: ExportData, admin: true, editor: true, viewer: true},
}

// expectedRoles renders a matrix row as the canonical role list (admin,
// editor, viewer order).
func expectedRoles(tc matrixCase) []Role {
	var roles []Role
	if tc.admin {
		roles = append(roles, RoleAdmin)
	}
	if tc.editor {
		roles = append(roles, RoleEditor)
	}
	if tc.viewer {
		roles = append(roles, RoleViewer)
	}
	return roles
}

// TestCanFullMatrix walks every capability against every defined role and
// compares each verdict with the policy pinned in wantFullMatrix.
func TestCanFullMatrix(t *testing.T) {
	if got := len(Permissions()); got != len(wantFullMatrix) {
		t.Fatalf("package defines %d capabilities, matrix pins %d", got, len(wantFullMatrix))
	}

	for _, tc := range wantFullMatrix {
		verdicts := []struct {
			role Role
			want bool
		}{
			{RoleAdmin, tc.admin},
			{RoleEditor, tc.editor},
			{RoleViewer, tc.viewer},
		}
		for _, v := range verdicts {
			actor := Actor{ID: "actor-1", Role: v.role}
			if got := Can(tc.capability, actor); got != v.want {
				t.Errorf("Can(%s, %s) = %v, want %v", tc.capability, v.role, got, v.want)
			}
		}
	}
}

// TestCanDenyDefaults verifies deny-by-default behavior: unknown
// capabilities, unknown roles and zero-value actors are refused everywhere.
func TestCanDenyDefaults(t *testing.T) {
	ghost := Actor{ID: "ghost-1", Role: "ghost"}
	empty := Actor{}

	t.Run("unknown capability denied for every role", func(t *testing.T) {
		actors := []Actor{
			{ID: "a-1", Role: RoleAdmin},
			{ID: "e-1", Role: RoleEditor},
			{ID: "v-1", Role: RoleViewer},
			ghost,
			empty,
		}
		for _, actor := range actors {
			if Can("NotACapability", actor) {
				t.Errorf("unknown capability granted to role %q", actor.Role)
			}
		}
	})

	t.Run("unknown role denied for every capability", func(t *testing.T) {
		for _, tc := range wantFullMatrix {
			if Can(tc.capability, ghost) {
				t.Errorf("unknown role granted %s", tc.capability)
			}
		}
	})

	t.Run("zero actor denied for every capability", func(t *testing.T) {
		for _, tc := range wantFullMatrix {
			if Can(tc.capability, empty) {
				t.Errorf("zero actor granted %s", tc.capability)
			}
		}
	})
}

// TestViewerDeniedAdminOnlyCapabilities asserts that a viewer cannot reach
// any admin-only endpoint's capability.
func TestViewerDeniedAdminOnlyCapabilities(t *testing.T) {
	viewer := Actor{ID: "viewer-1", Role: RoleViewer}
	adminOnly := []Capability{
		UserManage,
		DataSourceManage,
		SemanticManage,
		AuditView,
		SettingsManage,
		ChartEditAny,
		DashboardEditAny,
		ChartDeleteAny,
		DashboardDeleteAny,
		ShareManageAny,
	}
	for _, capability := range adminOnly {
		if Can(capability, viewer) {
			t.Errorf("viewer granted admin-only capability %s", capability)
		}
	}
}

// TestEditorCannotManageUsers asserts the editor/user-management boundary.
func TestEditorCannotManageUsers(t *testing.T) {
	editor := Actor{ID: "editor-1", Role: RoleEditor}
	if Can(UserManage, editor) {
		t.Error("editor granted UserManage")
	}
}

// contentCases drives both content rule tests; edit and delete follow the
// exact same policy.
var contentCases = []struct {
	name   string
	entity ContentEntity
	actor  Actor
	want   bool
}{
	{
		name:   "admin edits anyone's private content",
		entity: ContentEntity{OwnerID: "owner-1", Visibility: VisibilityPrivate},
		actor:  Actor{ID: "admin-1", Role: RoleAdmin},
		want:   true,
	},
	{
		name:   "admin edits anyone's workspace content",
		entity: ContentEntity{OwnerID: "owner-1", Visibility: VisibilityWorkspace},
		actor:  Actor{ID: "admin-1", Role: RoleAdmin},
		want:   true,
	},
	{
		name:   "editor edits own private content",
		entity: ContentEntity{OwnerID: "editor-1", Visibility: VisibilityPrivate},
		actor:  Actor{ID: "editor-1", Role: RoleEditor},
		want:   true,
	},
	{
		name:   "editor edits own workspace content",
		entity: ContentEntity{OwnerID: "editor-1", Visibility: VisibilityWorkspace},
		actor:  Actor{ID: "editor-1", Role: RoleEditor},
		want:   true,
	},
	{
		name:   "editor cannot edit others' workspace content (visibility is read-sharing)",
		entity: ContentEntity{OwnerID: "owner-1", Visibility: VisibilityWorkspace},
		actor:  Actor{ID: "editor-1", Role: RoleEditor},
		want:   false,
	},
	{
		name:   "editor denied others' private content",
		entity: ContentEntity{OwnerID: "owner-1", Visibility: VisibilityPrivate},
		actor:  Actor{ID: "editor-1", Role: RoleEditor},
		want:   false,
	},
	{
		name:   "editor denied others' unknown visibility",
		entity: ContentEntity{OwnerID: "owner-1", Visibility: "public"},
		actor:  Actor{ID: "editor-1", Role: RoleEditor},
		want:   false,
	},
	{
		name:   "editor denied others' empty visibility",
		entity: ContentEntity{OwnerID: "owner-1"},
		actor:  Actor{ID: "editor-1", Role: RoleEditor},
		want:   false,
	},
	{
		name:   "editor edits own unknown visibility",
		entity: ContentEntity{OwnerID: "editor-1", Visibility: "public"},
		actor:  Actor{ID: "editor-1", Role: RoleEditor},
		want:   true,
	},
	{
		name:   "viewer denied own private content",
		entity: ContentEntity{OwnerID: "viewer-1", Visibility: VisibilityPrivate},
		actor:  Actor{ID: "viewer-1", Role: RoleViewer},
		want:   false,
	},
	{
		name:   "viewer denied workspace content",
		entity: ContentEntity{OwnerID: "owner-1", Visibility: VisibilityWorkspace},
		actor:  Actor{ID: "viewer-1", Role: RoleViewer},
		want:   false,
	},
	{
		name:   "unknown role denied even on own content",
		entity: ContentEntity{OwnerID: "ghost-1", Visibility: VisibilityWorkspace},
		actor:  Actor{ID: "ghost-1", Role: "ghost"},
		want:   false,
	},
	{
		name:   "zero actor denied",
		entity: ContentEntity{OwnerID: "owner-1", Visibility: VisibilityWorkspace},
		actor:  Actor{},
		want:   false,
	},
}

// TestCanEditContent checks the content edit policy table.
func TestCanEditContent(t *testing.T) {
	for _, tc := range contentCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CanEditContent(tc.entity, tc.actor); got != tc.want {
				t.Errorf("CanEditContent(%+v, %+v) = %v, want %v", tc.entity, tc.actor, got, tc.want)
			}
		})
	}
}

// TestCanDeleteContent checks the content delete policy table; the rules
// mirror the edit rules exactly.
func TestCanDeleteContent(t *testing.T) {
	for _, tc := range contentCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CanDeleteContent(tc.entity, tc.actor); got != tc.want {
				t.Errorf("CanDeleteContent(%+v, %+v) = %v, want %v", tc.entity, tc.actor, got, tc.want)
			}
		})
	}
}

// TestCanDemote checks the admin-only demotion rule and last-admin
// protection, which covers demotion and deactivation alike.
func TestCanDemote(t *testing.T) {
	cases := []struct {
		name   string
		actor  Role
		target UserState
		isLast bool
		want   bool
	}{
		{
			name:   "admin demotes another active admin when more exist",
			actor:  RoleAdmin,
			target: UserState{Role: RoleAdmin, IsActive: true},
			isLast: false,
			want:   true,
		},
		{
			name:   "last active admin cannot demote or deactivate self",
			actor:  RoleAdmin,
			target: UserState{Role: RoleAdmin, IsActive: true},
			isLast: true,
			want:   false,
		},
		{
			name:   "admin demotes inactive admin while last active admin exists",
			actor:  RoleAdmin,
			target: UserState{Role: RoleAdmin, IsActive: false},
			isLast: true,
			want:   true,
		},
		{
			name:   "admin demotes editor while last active admin exists",
			actor:  RoleAdmin,
			target: UserState{Role: RoleEditor, IsActive: true},
			isLast: true,
			want:   true,
		},
		{
			name:   "admin demotes viewer while last active admin exists",
			actor:  RoleAdmin,
			target: UserState{Role: RoleViewer, IsActive: true},
			isLast: true,
			want:   true,
		},
		{
			name:   "editor can never demote",
			actor:  RoleEditor,
			target: UserState{Role: RoleAdmin, IsActive: true},
			isLast: false,
			want:   false,
		},
		{
			name:   "viewer can never demote",
			actor:  RoleViewer,
			target: UserState{Role: RoleEditor, IsActive: true},
			isLast: false,
			want:   false,
		},
		{
			name:   "unknown role can never demote",
			actor:  "ghost",
			target: UserState{Role: RoleAdmin, IsActive: true},
			isLast: false,
			want:   false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CanDemote(tc.actor, tc.target, tc.isLast); got != tc.want {
				t.Errorf("CanDemote(%q, %+v, %v) = %v, want %v", tc.actor, tc.target, tc.isLast, got, tc.want)
			}
		})
	}
}

// TestCanChangeRole checks the self-role-change guard.
func TestCanChangeRole(t *testing.T) {
	cases := []struct {
		name     string
		actorID  string
		targetID string
		want     bool
	}{
		{name: "admin changes another user's role", actorID: "admin-1", targetID: "editor-1", want: true},
		{name: "admin cannot change own role", actorID: "admin-1", targetID: "admin-1", want: false},
		{name: "empty ids mean self and are denied", actorID: "", targetID: "", want: false},
		{name: "empty actor changes another user's role", actorID: "", targetID: "editor-1", want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CanChangeRole(tc.actorID, tc.targetID); got != tc.want {
				t.Errorf("CanChangeRole(%q, %q) = %v, want %v", tc.actorID, tc.targetID, got, tc.want)
			}
		})
	}
}

// TestParseRole checks exact, case-sensitive parsing of the three roles.
func TestParseRole(t *testing.T) {
	cases := []struct {
		in   string
		want Role
		ok   bool
	}{
		{in: "admin", want: RoleAdmin, ok: true},
		{in: "editor", want: RoleEditor, ok: true},
		{in: "viewer", want: RoleViewer, ok: true},
		{in: "Admin", want: "", ok: false},
		{in: "ADMIN", want: "", ok: false},
		{in: "", want: "", ok: false},
		{in: "owner", want: "", ok: false},
		{in: "viewer ", want: "", ok: false},
		{in: " viewer", want: "", ok: false},
	}
	for _, tc := range cases {
		t.Run("parse "+tc.in, func(t *testing.T) {
			got, ok := ParseRole(tc.in)
			if got != tc.want || ok != tc.ok {
				t.Errorf("ParseRole(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
			}
		})
	}
}

// TestPermissionsSnapshot checks that Permissions covers the whole matrix,
// agrees with Can, is deterministic, and is isolated from package state.
func TestPermissionsSnapshot(t *testing.T) {
	snapshot := Permissions()

	if got := len(snapshot); got != len(wantFullMatrix) {
		t.Fatalf("Permissions() has %d capabilities, want %d", got, len(wantFullMatrix))
	}

	for _, tc := range wantFullMatrix {
		roles, ok := snapshot[tc.capability]
		if !ok {
			t.Errorf("Permissions() missing capability %s", tc.capability)
			continue
		}
		if !reflect.DeepEqual(roles, expectedRoles(tc)) {
			t.Errorf("Permissions()[%s] = %v, want %v", tc.capability, roles, expectedRoles(tc))
		}
		for _, role := range roles {
			if !Can(tc.capability, Actor{ID: "x-1", Role: role}) {
				t.Errorf("Permissions()[%s] grants %s but Can denies it", tc.capability, role)
			}
		}
	}

	if !reflect.DeepEqual(Permissions(), Permissions()) {
		t.Error("two successive snapshots differ; Permissions() is not deterministic")
	}

	// Mutating the snapshot must not leak into package state.
	snapshot[ExportData] = []Role{RoleViewer}
	snapshot["NotACapability"] = []Role{RoleAdmin}

	fresh := Permissions()
	if got := len(fresh); got != len(wantFullMatrix) {
		t.Fatalf("mutation leaked into Permissions(): %d capabilities", got)
	}
	wantExport := expectedRoles(matrixCase{capability: ExportData, admin: true, editor: true, viewer: true})
	if !reflect.DeepEqual(fresh[ExportData], wantExport) {
		t.Errorf("mutation leaked into Permissions()[%s]: got %v, want %v", ExportData, fresh[ExportData], wantExport)
	}
	if _, ok := fresh["NotACapability"]; ok {
		t.Error("mutation leaked: unknown capability appeared in a fresh snapshot")
	}
	if !Can(ExportData, Actor{ID: "e-1", Role: RoleEditor}) {
		t.Error("mutation leaked into Can()")
	}
}
