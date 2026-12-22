// Package audit defines the append-only audit event model and the canonical
// action vocabulary. Every state-changing operation and every executed query
// writes one event (query events come with the query engine, Phase 5).
package audit

import "time"

// Action codes (dotted, stable, machine-filterable).
const (
	ActionSetup           = "auth.setup"
	ActionLogin           = "auth.login"
	ActionLoginFailed     = "auth.login_failed"
	ActionLogout          = "auth.logout"
	ActionLogoutAll       = "auth.logout_all"
	ActionRefresh         = "auth.refresh"
	ActionRefreshReuse    = "auth.refresh_reuse"
	ActionPasswordChanged = "auth.password_changed"
	ActionUserCreated     = "user.create"
	ActionUserUpdated     = "user.update"
	ActionUserDeactivated = "user.deactivate"
	ActionUserReactivated = "user.reactivate"
	ActionRoleChanged     = "user.role_changed"
)

// Entity is the audited object kind.
const (
	EntityUser       = "user"
	EntityAuth       = "auth"
	EntityDataSource = "data_source"
	EntitySemantic   = "semantic_model"
	EntityChart      = "chart"
	EntityDashboard  = "dashboard"
	EntityShareLink  = "share_link"
	EntityQuery      = "query"
	EntitySettings   = "settings"
	EntityPolicy     = "data_policy"
	EntitySavedView  = "saved_view"
)

// Event is one immutable audit record.
type Event struct {
	ID         string
	ActorID    string // empty for anonymous events (failed login by unknown user)
	ActorEmail string
	Action     string
	Entity     string
	EntityID   string
	Metadata   map[string]any
	IP         string
	UserAgent  string
	At         time.Time
}

// Filter selects events for listing/export. Empty strings mean "no filter".
type Filter struct {
	ActorID string
	Action  string
	Entity  string
	From    string // RFC3339 or empty
	To      string // RFC3339 or empty
}
