package authz

// Resource is a class of protected product object (V2 §5.2). Every
// authorization question in the product is about one of these.
type Resource string

// Protected resources.
const (
	// ResourceWorkspace covers users, settings and the audit log.
	ResourceWorkspace Resource = "workspace"
	// ResourceDataSource covers customer database connections.
	ResourceDataSource Resource = "datasource"
	// ResourceSemantic covers the semantic layer (models, dimensions,
	// measures, joins) of a data source.
	ResourceSemantic Resource = "semantic"
	// ResourceMetric covers the metric registry.
	ResourceMetric Resource = "metric"
	// ResourceChart covers saved charts.
	ResourceChart Resource = "chart"
	// ResourceDashboard covers dashboards.
	ResourceDashboard Resource = "dashboard"
	// ResourceSavedView covers saved views.
	ResourceSavedView Resource = "saved_view"
	// ResourceShareLink covers public share links; ownership is that of the
	// parent dashboard.
	ResourceShareLink Resource = "share_link"
	// ResourceExport covers result exports (CSV and later formats).
	ResourceExport Resource = "export"
	// ResourceQuery covers ad-hoc query execution through the query engine.
	ResourceQuery Resource = "query"
)

// Action is what the actor wants to do to a resource.
type Action string

// Protected actions.
const (
	// ActionView reads one instance or a list.
	ActionView Action = "view"
	// ActionCreate creates an instance (ownership does not apply).
	ActionCreate Action = "create"
	// ActionEdit changes an existing instance.
	ActionEdit Action = "edit"
	// ActionDelete removes an existing instance.
	ActionDelete Action = "delete"
	// ActionManage changes administrative structure or settings.
	ActionManage Action = "manage"
	// ActionRun executes something (a query, an export).
	ActionRun Action = "run"
)

// Ownership relates the actor to one specific resource instance.
type Ownership uint8

// Ownership values.
const (
	// NotApplicable is for instance-free questions (create, run, manage).
	NotApplicable Ownership = iota
	// Own means the actor owns the instance.
	Own
	// OtherVisible means someone else owns the instance and shared it with
	// the workspace.
	OtherVisible
	// OtherPrivate means someone else owns the instance and did not share
	// it. Unknown and empty visibility values map here (restrictive).
	OtherPrivate
)

// Decide is the single resource-level policy function (V2 §5.2): may actor
// perform action on a resource instance whose ownership relation to the
// actor is ownership. It is deny-by-default: unknown resources, unknown
// actions, unknown roles and zero-value actors are all refused.
//
// Policy, by role:
//
//	admin            everything, on every resource.
//	editor           view data sources, the published semantic layer and
//	                 metrics; create charts, dashboards and saved views; edit
//	                 and delete their own; manage share links of their own
//	                 dashboards; run queries and exports.
//	viewer           view data sources, the published semantic layer and
//	                 metrics; view their own and workspace-shared content;
//	                 run queries and exports.
//
// Workspace visibility is read-sharing only: it never widens edit or
// delete rights (ADR-0013).
func Decide(resource Resource, action Action, actor Actor, ownership Ownership) bool {
	// Validate before the admin bypass: an unknown resource or action is a
	// programming error and must be refused for everyone, admins included.
	if !knownResources[resource] || !knownActions[action] {
		return false
	}
	if actor.Role == RoleAdmin {
		return true
	}
	role := actor.Role
	switch resource {
	case ResourceWorkspace:
		return false
	case ResourceDataSource, ResourceSemantic, ResourceMetric:
		return action == ActionView && canReadCatalog(role)
	case ResourceExport, ResourceQuery:
		return action == ActionRun && canReadCatalog(role)
	case ResourceChart, ResourceDashboard, ResourceSavedView:
		return decideContent(action, role, ownership)
	case ResourceShareLink:
		return role == RoleEditor && ownership == Own &&
			(action == ActionView || action == ActionCreate || action == ActionDelete)
	default:
		return false
	}
}

// canReadCatalog reports whether the role may read the published data
// catalog (data-source metadata, semantic layer, metrics).
func canReadCatalog(role Role) bool {
	return role == RoleEditor || role == RoleViewer
}

// decideContent is the shared rule for user-authored content (charts,
// dashboards, saved views).
func decideContent(action Action, role Role, ownership Ownership) bool {
	if role == RoleViewer {
		return action == ActionView && (ownership == Own || ownership == OtherVisible)
	}
	if role == RoleEditor {
		switch action {
		case ActionView:
			return ownership == Own || ownership == OtherVisible
		case ActionCreate:
			return ownership == NotApplicable
		case ActionEdit, ActionDelete:
			return ownership == Own
		}
	}
	return false
}

// OwnershipOf derives the ownership relation between actor and a content
// entity. An empty owner or an empty actor ID is treated as someone else's
// private content, so a malformed record is never mistaken for ownership.
func OwnershipOf(entity ContentEntity, actor Actor) Ownership {
	if entity.OwnerID == "" || actor.ID == "" {
		return OtherPrivate
	}
	if entity.OwnerID == actor.ID {
		return Own
	}
	if entity.Visibility == VisibilityWorkspace {
		return OtherVisible
	}
	return OtherPrivate
}

// Resources lists every protected resource, in a stable order.
func Resources() []Resource {
	return []Resource{
		ResourceWorkspace, ResourceDataSource, ResourceSemantic, ResourceMetric,
		ResourceChart, ResourceDashboard, ResourceSavedView, ResourceShareLink,
		ResourceExport, ResourceQuery,
	}
}

// knownResources and knownActions are the closed sets Decide accepts.
var (
	knownResources = setOf(ResourceWorkspace, ResourceDataSource, ResourceSemantic, ResourceMetric,
		ResourceChart, ResourceDashboard, ResourceSavedView, ResourceShareLink,
		ResourceExport, ResourceQuery)
	knownActions = setOf(ActionView, ActionCreate, ActionEdit, ActionDelete, ActionManage, ActionRun)
)

func setOf[T comparable](values ...T) map[T]bool {
	out := make(map[T]bool, len(values))
	for _, v := range values {
		out[v] = true
	}
	return out
}

// Actions lists every protected action, in a stable order.
func Actions() []Action {
	return []Action{ActionView, ActionCreate, ActionEdit, ActionDelete, ActionManage, ActionRun}
}
