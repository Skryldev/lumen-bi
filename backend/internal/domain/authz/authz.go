// Package authz is the central permission policy layer for the product. It
// answers, purely and without I/O, which capabilities a role holds and which
// charts or dashboards a given actor may edit or delete. HTTP handlers,
// services and UI builds should all consult this package instead of
// re-implementing role checks, so the policy lives in exactly one place.
//
// The model is deliberately small: three roles (admin, editor, viewer), a
// fixed set of capabilities, and ownership rules for content entities. Every
// function is deterministic and side-effect free, and unknown roles, unknown
// capabilities and unknown visibility values never panic: they are denied
// (or, for visibility, treated as the restrictive private default).
package authz

// Role is the coarse authorization role assigned to a user account.
type Role string

const (
	// RoleAdmin is the workspace administrator. Admins hold every
	// capability, including user, data-source, semantic-model, audit and
	// settings management.
	RoleAdmin Role = "admin"
	// RoleEditor authors content: charts, dashboards and public share
	// links for content they may edit. Editors do not manage users, data
	// sources, semantic models, audit logs or settings.
	RoleEditor Role = "editor"
	// RoleViewer consumes content. Viewers may run mapped queries through
	// the query engine (dashboard filters) and export results, but cannot
	// create, edit, delete or manage anything.
	RoleViewer Role = "viewer"
)

// ParseRole parses s as a Role. Matching is exact and case-sensitive; ok is
// false for anything other than the three defined roles.
func ParseRole(s string) (Role, bool) {
	switch r := Role(s); r {
	case RoleAdmin, RoleEditor, RoleViewer:
		return r, true
	default:
		return "", false
	}
}

// Capability is a discrete permission to perform a class of action. The
// string value of each capability equals its Go constant name (for example
// "ChartEditOwn"), so the table round-trips cleanly through APIs and logs.
type Capability string

const (
	// UserManage allows creating, updating and deactivating users and
	// assigning their roles.
	UserManage Capability = "UserManage"
	// DataSourceManage allows creating, updating, deleting, testing and
	// introspecting data sources.
	DataSourceManage Capability = "DataSourceManage"
	// SemanticManage allows editing and publishing semantic models.
	SemanticManage Capability = "SemanticManage"
	// ExploreData allows running queries through the query engine,
	// including the mapped queries behind dashboard filters.
	ExploreData Capability = "ExploreData"
	// ChartCreate allows creating charts.
	ChartCreate Capability = "ChartCreate"
	// ChartEditOwn allows editing charts the actor owns.
	ChartEditOwn Capability = "ChartEditOwn"
	// ChartEditAny allows editing charts regardless of owner.
	ChartEditAny Capability = "ChartEditAny"
	// ChartDeleteOwn allows deleting charts the actor owns.
	ChartDeleteOwn Capability = "ChartDeleteOwn"
	// ChartDeleteAny allows deleting charts regardless of owner.
	ChartDeleteAny Capability = "ChartDeleteAny"
	// DashboardCreate allows creating dashboards.
	DashboardCreate Capability = "DashboardCreate"
	// DashboardEditOwn allows editing dashboards the actor owns.
	DashboardEditOwn Capability = "DashboardEditOwn"
	// DashboardEditAny allows editing dashboards regardless of owner.
	DashboardEditAny Capability = "DashboardEditAny"
	// DashboardDeleteOwn allows deleting dashboards the actor owns.
	DashboardDeleteOwn Capability = "DashboardDeleteOwn"
	// DashboardDeleteAny allows deleting dashboards regardless of owner.
	DashboardDeleteAny Capability = "DashboardDeleteAny"
	// ShareCreateOwn allows creating public share links for dashboards
	// the actor owns.
	ShareCreateOwn Capability = "ShareCreateOwn"
	// ShareManageAny allows revoking any share link regardless of owner.
	ShareManageAny Capability = "ShareManageAny"
	// AuditView allows reading the audit log.
	AuditView Capability = "AuditView"
	// SettingsManage allows changing workspace settings.
	SettingsManage Capability = "SettingsManage"
	// ExportData allows exporting query or dashboard results as CSV, PNG
	// or PDF.
	ExportData Capability = "ExportData"
)

// Actor is the authenticated principal an authorization question is asked
// about.
type Actor struct {
	// ID is the actor's user ID (UUID string).
	ID string
	// Role is the actor's authorization role. An unknown or empty role is
	// denied everything.
	Role Role
}

// Content visibility values for charts and dashboards. Any visibility other
// than VisibilityWorkspace, including the empty string, is treated as
// VisibilityPrivate, the restrictive default.
const (
	// VisibilityPrivate restricts content to its owner (admins excepted).
	VisibilityPrivate = "private"
	// VisibilityWorkspace makes content readable across the workspace. It is
	// read-sharing only: editing and deleting stay with the owner and admins
	// (ADR-0013).
	VisibilityWorkspace = "workspace"
)

// ContentEntity is the slice of a chart or dashboard that authorization
// decisions depend on.
type ContentEntity struct {
	// OwnerID is the user ID (UUID string) of the entity's owner.
	OwnerID string
	// Visibility is VisibilityPrivate or VisibilityWorkspace; unknown
	// values are treated as VisibilityPrivate.
	Visibility string
}

// UserState is the role and activation status of the user account that a
// guard question (see CanDemote) is asked about.
type UserState struct {
	// Role is the account's current role.
	Role Role
	// IsActive reports whether the account is currently active.
	IsActive bool
}

// rolePermissions is the single source of truth for the capability matrix.
// Every defined capability lists the roles holding it, in canonical role
// order (admin, editor, viewer), and admin appears in every list because
// admins hold everything. Unknown capabilities are absent keys and unknown
// roles are absent from every list, so both are denied by construction.
var rolePermissions = map[Capability][]Role{
	UserManage:         {RoleAdmin},
	DataSourceManage:   {RoleAdmin},
	SemanticManage:     {RoleAdmin},
	ExploreData:        {RoleAdmin, RoleEditor, RoleViewer},
	ChartCreate:        {RoleAdmin, RoleEditor},
	ChartEditOwn:       {RoleAdmin, RoleEditor},
	ChartEditAny:       {RoleAdmin},
	ChartDeleteOwn:     {RoleAdmin, RoleEditor},
	ChartDeleteAny:     {RoleAdmin},
	DashboardCreate:    {RoleAdmin, RoleEditor},
	DashboardEditOwn:   {RoleAdmin, RoleEditor},
	DashboardEditAny:   {RoleAdmin},
	DashboardDeleteOwn: {RoleAdmin, RoleEditor},
	DashboardDeleteAny: {RoleAdmin},
	ShareCreateOwn:     {RoleAdmin, RoleEditor},
	ShareManageAny:     {RoleAdmin},
	AuditView:          {RoleAdmin},
	SettingsManage:     {RoleAdmin},
	ExportData:         {RoleAdmin, RoleEditor, RoleViewer},
}

// Can reports whether actor holds capability. It is deny-by-default:
// unknown capabilities, unknown roles and zero-value actors all return
// false, and it never panics.
func Can(capability Capability, actor Actor) bool {
	for _, role := range rolePermissions[capability] {
		if role == actor.Role {
			return true
		}
	}
	return false
}

// canMutateContent implements the shared edit/delete ownership rule:
// editors may mutate only content they own; workspace visibility widens
// read access, never write access (ADR-0013). Every other non-admin role
// is denied. Unknown visibility counts as private.
func canMutateContent(entity ContentEntity, actor Actor, action Action) bool {
	return decideContent(action, actor.Role, OwnershipOf(entity, actor))
}

// CanEditContent reports whether actor may edit entity. Admins may edit
// anything. Editors may edit their own content only — workspace-visible
// content of others is readable but not editable. Viewers and unknown
// roles may never edit, and unknown visibility values are treated as
// private. Prefer Decide(ResourceChart|ResourceDashboard, ActionEdit, …)
// in new code; this helper is the same policy without naming the resource.
func CanEditContent(entity ContentEntity, actor Actor) bool {
	if actor.Role == RoleAdmin {
		return true
	}
	return canMutateContent(entity, actor, ActionEdit)
}

// CanDeleteContent reports whether actor may delete entity. The rules mirror
// CanEditContent exactly: admins always, editors for their own content,
// everyone else never.
func CanDeleteContent(entity ContentEntity, actor Actor) bool {
	if actor.Role == RoleAdmin {
		return true
	}
	return canMutateContent(entity, actor, ActionDelete)
}

// CanDemote reports whether an actor with the given role may demote or
// deactivate target. Only admins may demote at all, and demoting or
// deactivating the last active admin is forbidden for everyone, including
// that admin demoting or deactivating themselves. Callers must compute
// isLastActiveAdmin from the user store before asking.
func CanDemote(actor Role, target UserState, isLastActiveAdmin bool) bool {
	if isLastActiveAdmin && target.Role == RoleAdmin && target.IsActive {
		return false
	}
	return actor == RoleAdmin
}

// CanChangeRole reports whether the actor identified by actorID may change
// the role of the user identified by targetID: admins cannot change their
// own role. This is only the self-change guard; callers must combine it
// with Can(UserManage, actor) for the full decision.
func CanChangeRole(actorID, targetID string) bool {
	return actorID != targetID
}

// Permissions returns an immutable snapshot of the capability matrix: a
// freshly allocated map from every defined capability to the roles holding
// it, in canonical role order. Mutating the returned map or its slices has
// no effect on the package. The snapshot is meant for tests and for building
// UI permission menus.
func Permissions() map[Capability][]Role {
	snapshot := make(map[Capability][]Role, len(rolePermissions))
	for capability, roles := range rolePermissions {
		clone := make([]Role, len(roles))
		copy(clone, roles)
		snapshot[capability] = clone
	}
	return snapshot
}
