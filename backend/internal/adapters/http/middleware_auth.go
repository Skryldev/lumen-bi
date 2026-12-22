package http

import (
	"context"
	"net/http"
	"time"

	"github.com/lumenbi/backend/internal/domain/authz"
)

// publicOperations skip bearer authentication.
var publicOperations = map[string]bool{
	"GetHealthz":         true,
	"GetReady":           true,
	"GetAuthSetupStatus": true,
	"PostAuthSetup":      true,
	"PostAuthLogin":      true,
	"PostAuthRefresh":    true,
	"PostAuthLogout":     true,
	"GetPublicDashboard": true,
	"RunPublicCardQuery": true,
}

// adminOnlyOperations additionally require the admin role (via authz policy).
var adminOnlyCapabilities = map[string]authz.Capability{
	"ListUsers":         authz.UserManage,
	"CreateUser":        authz.UserManage,
	"GetUser":           authz.UserManage,
	"UpdateUser":        authz.UserManage,
	"ListAuditEvents":   authz.AuditView,
	"ExportAuditEvents": authz.AuditView,
	// Data-source management. Listing and reading are open to every role
	// (redacted for non-admins by the service).
	"CreateDataSource":         authz.DataSourceManage,
	"UpdateDataSource":         authz.DataSourceManage,
	"DeleteDataSource":         authz.DataSourceManage,
	"TestDataSourceConnection": authz.DataSourceManage,
	"IntrospectDataSource":     authz.DataSourceManage,
	"GetDataSourceSnapshot":    authz.DataSourceManage,
	// Row and column policies of a data source.
	"ListDataPolicies":     authz.DataSourceManage,
	"CreateDataPolicy":     authz.DataSourceManage,
	"GetEffectivePolicies": authz.DataSourceManage,
	"UpdateDataPolicy":     authz.DataSourceManage,
	"DeleteDataPolicy":     authz.DataSourceManage,
	// The metric registry (ADR-0009): authoring is admin-only; reading is
	// open to every catalog role.
	"CreateMetric":  authz.DataSourceManage,
	"UpdateMetric":  authz.DataSourceManage,
	"DeleteMetric":  authz.DataSourceManage,
	"PublishMetric": authz.DataSourceManage,
	// Workspace settings (the query budget and the time zone).
	"GetAdminSettings":    authz.UserManage,
	"GetAdminMetrics":     authz.UserManage,
	"UpdateAdminSettings": authz.UserManage,
	// Semantic authoring is admin-only. Reading a PUBLISHED version is open
	// to every role: it is the field catalog of the query builder.
	"GetSemanticWorkingSet":   authz.SemanticManage,
	"GenerateSemanticDraft":   authz.SemanticManage,
	"PublishSemanticSet":      authz.SemanticManage,
	"CreateSemanticModel":     authz.SemanticManage,
	"UpdateSemanticModel":     authz.SemanticManage,
	"DeleteSemanticModel":     authz.SemanticManage,
	"CreateSemanticDimension": authz.SemanticManage,
	"UpdateSemanticDimension": authz.SemanticManage,
	"DeleteSemanticDimension": authz.SemanticManage,
	"CreateSemanticMeasure":   authz.SemanticManage,
	"UpdateSemanticMeasure":   authz.SemanticManage,
	"DeleteSemanticMeasure":   authz.SemanticManage,
	"CreateSemanticJoin":      authz.SemanticManage,
	"UpdateSemanticJoin":      authz.SemanticManage,
	"DeleteSemanticJoin":      authz.SemanticManage,
}

// strictAuthMiddleware wraps every operation: it injects request metadata and
// the refresh cookie into the handler context, enforces bearer auth + role
// policy, and applies cookie writes requested by handlers.
func (s *Server) strictAuthMiddleware(f StrictHandlerFunc, operationID string) StrictHandlerFunc {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request interface{}) (interface{}, error) {
		op := &opContext{
			meta:          requestMeta(r),
			refreshCookie: s.refreshCookieToken(r),
		}
		ctx = withOpCtx(ctx, op)

		if !publicOperations[operationID] {
			userID, role, err := s.svc.Auth.VerifyAccess(bearerToken(r))
			if err != nil {
				s.countAuthFailure("unauthorized")
				return nil, &httpError{status: http.StatusUnauthorized, code: "unauthorized", message: "authentication required"}
			}
			if capability, adminOnly := adminOnlyCapabilities[operationID]; adminOnly &&
				!authz.Can(capability, authz.Actor{ID: userID, Role: authz.Role(role)}) {
				s.countAuthFailure("forbidden")
				return nil, &httpError{status: http.StatusForbidden, code: "forbidden", message: "admin role required"}
			}
			ctx = WithActor(ctx, Actor{ID: userID, Role: authz.Role(role)})
		}

		resp, err := f(ctx, w, r, request)

		if op.setRefreshCookie != nil {
			if *op.setRefreshCookie == "" {
				s.clearRefreshCookie(w)
			} else {
				s.setRefreshCookie(w, *op.setRefreshCookie)
			}
		}
		return resp, err
	}
}

func bearerToken(r *http.Request) string {
	header := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(header) > len(prefix) && header[:len(prefix)] == prefix {
		return header[len(prefix):]
	}
	return ""
}

// refreshCookie name and attributes. Path is scoped to auth endpoints so the
// cookie does not ride along with regular API traffic.
const refreshCookieName = "lumen_refresh"

func (s *Server) setRefreshCookie(w http.ResponseWriter, rawToken string) {
	http.SetCookie(w, &http.Cookie{
		Name:     refreshCookieName,
		Value:    rawToken,
		Path:     "/api/auth",
		MaxAge:   int((7 * 24 * time.Hour).Seconds()),
		HttpOnly: true,
		Secure:   s.cookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

func (s *Server) clearRefreshCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     refreshCookieName,
		Value:    "",
		Path:     "/api/auth",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.cookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

func (s *Server) refreshCookieToken(r *http.Request) string {
	c, err := r.Cookie(refreshCookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

// countAuthFailure increments the auth-failure counter when telemetry is
// wired; a nil sink means not instrumented.
func (s *Server) countAuthFailure(reason string) {
	if s.telemetry != nil {
		s.telemetry.Inc("auth_failures_total", "reason", reason)
	}
}
