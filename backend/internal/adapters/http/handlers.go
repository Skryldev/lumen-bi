package http

import (
	"context"
	"encoding/csv"
	"fmt"
	"net/http"
	"strings"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lumenbi/backend/internal/app"
	"github.com/lumenbi/backend/internal/domain/audit"
	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/user"
)

// ---- auth handlers -----------------------------------------------------------

// GetAuthSetupStatus implements the generated strict interface.
func (s *Server) GetAuthSetupStatus(ctx context.Context, _ GetAuthSetupStatusRequestObject) (GetAuthSetupStatusResponseObject, error) {
	required, err := s.svc.Auth.SetupRequired(ctx)
	if err != nil {
		return nil, fail(err)
	}
	return GetAuthSetupStatus200JSONResponse{SetupRequired: required}, nil
}

// PostAuthSetup implements the generated strict interface.
func (s *Server) PostAuthSetup(ctx context.Context, request PostAuthSetupRequestObject) (PostAuthSetupResponseObject, error) {
	op := opFromCtx(ctx)
	sess, err := s.svc.Auth.Setup(ctx, request.Body.Name, string(request.Body.Email), request.Body.Password, op.meta)
	if err != nil {
		return nil, fail(err)
	}
	op.setRefreshCookie = &sess.RefreshToken
	return PostAuthSetup201JSONResponse(sessionToAPI(sess)), nil
}

// PostAuthLogin implements the generated strict interface.
func (s *Server) PostAuthLogin(ctx context.Context, request PostAuthLoginRequestObject) (PostAuthLoginResponseObject, error) {
	op := opFromCtx(ctx)
	sess, err := s.svc.Auth.Login(ctx, string(request.Body.Email), request.Body.Password, op.meta)
	if err != nil {
		return nil, fail(err)
	}
	op.setRefreshCookie = &sess.RefreshToken
	return PostAuthLogin200JSONResponse(sessionToAPI(sess)), nil
}

// PostAuthRefresh implements the generated strict interface.
func (s *Server) PostAuthRefresh(ctx context.Context, _ PostAuthRefreshRequestObject) (PostAuthRefreshResponseObject, error) {
	op := opFromCtx(ctx)
	sess, err := s.svc.Auth.Refresh(ctx, op.refreshCookie, op.meta)
	if err != nil {
		return nil, fail(err)
	}
	op.setRefreshCookie = &sess.RefreshToken
	return PostAuthRefresh200JSONResponse(AccessToken{
		AccessToken: sess.AccessToken,
		ExpiresAt:   sess.ExpiresAt,
	}), nil
}

// PostAuthLogout implements the generated strict interface.
func (s *Server) PostAuthLogout(ctx context.Context, _ PostAuthLogoutRequestObject) (PostAuthLogoutResponseObject, error) {
	op := opFromCtx(ctx)
	if err := s.svc.Auth.Logout(ctx, op.refreshCookie, op.meta); err != nil {
		return nil, fail(err)
	}
	cleared := ""
	op.setRefreshCookie = &cleared
	return PostAuthLogout204Response{}, nil
}

// PostAuthLogoutAll implements the generated strict interface.
func (s *Server) PostAuthLogoutAll(ctx context.Context, _ PostAuthLogoutAllRequestObject) (PostAuthLogoutAllResponseObject, error) {
	actor, err := actorFrom(ctx)
	if err != nil {
		return nil, fail(err)
	}
	if err := s.svc.Auth.LogoutAll(ctx, actor.ID, opFromCtx(ctx).meta); err != nil {
		return nil, fail(err)
	}
	return PostAuthLogoutAll204Response{}, nil
}

// GetAuthMe implements the generated strict interface.
func (s *Server) GetAuthMe(ctx context.Context, _ GetAuthMeRequestObject) (GetAuthMeResponseObject, error) {
	actor, err := actorFrom(ctx)
	if err != nil {
		return nil, fail(err)
	}
	me, err := s.svc.Auth.Me(ctx, actor.ID)
	if err != nil {
		return nil, fail(err)
	}
	return GetAuthMe200JSONResponse(userToAPI(me)), nil
}

// PostAuthChangePassword implements the generated strict interface.
func (s *Server) PostAuthChangePassword(ctx context.Context, request PostAuthChangePasswordRequestObject) (PostAuthChangePasswordResponseObject, error) {
	actor, err := actorFrom(ctx)
	if err != nil {
		return nil, fail(err)
	}
	if err := s.svc.Auth.ChangePassword(ctx, actor.ID, request.Body.CurrentPassword, request.Body.NewPassword, opFromCtx(ctx).meta); err != nil {
		return nil, fail(err)
	}
	return PostAuthChangePassword204Response{}, nil
}

// ---- user handlers ------------------------------------------------------------

// ListUsers implements the generated strict interface.
func (s *Server) ListUsers(ctx context.Context, request ListUsersRequestObject) (ListUsersResponseObject, error) {
	page, pageSize := pageParams(request.Params.Page, request.Params.PageSize)
	list, err := s.svc.Users.ListUsers(ctx, deref(request.Params.Q, ""), page, pageSize)
	if err != nil {
		return nil, fail(err)
	}
	items := make([]User, 0, len(list.Items))
	for _, u := range list.Items {
		items = append(items, userToAPI(u))
	}
	return ListUsers200JSONResponse(UserList{
		Items:    items,
		Page:     page,
		PageSize: pageSize,
		Total:    int(list.Total),
	}), nil
}

// CreateUser implements the generated strict interface.
func (s *Server) CreateUser(ctx context.Context, request CreateUserRequestObject) (CreateUserResponseObject, error) {
	actor, err := actorFrom(ctx)
	if err != nil {
		return nil, fail(err)
	}
	if !authz.Can(authz.UserManage, authz.Actor{ID: actor.ID, Role: actor.Role}) {
		return nil, &httpError{status: http.StatusForbidden, code: "forbidden", message: "admin role required"}
	}
	created, err := s.svc.Users.CreateUser(ctx,
		user.SafeUser{ID: actor.ID, Email: actorEmailFromCtx(ctx), Role: actor.Role},
		request.Body.Name, string(request.Body.Email), request.Body.Password, authz.Role(request.Body.Role),
		opFromCtx(ctx).meta)
	if err != nil {
		return nil, fail(err)
	}
	return CreateUser201JSONResponse(userToAPI(created)), nil
}

// GetUser implements the generated strict interface.
func (s *Server) GetUser(ctx context.Context, request GetUserRequestObject) (GetUserResponseObject, error) {
	u, err := s.svc.Users.GetUser(ctx, request.Id.String())
	if err != nil {
		return nil, fail(err)
	}
	return GetUser200JSONResponse(userToAPI(u)), nil
}

// UpdateUser implements the generated strict interface.
func (s *Server) UpdateUser(ctx context.Context, request UpdateUserRequestObject) (UpdateUserResponseObject, error) {
	actor, err := actorFrom(ctx)
	if err != nil {
		return nil, fail(err)
	}
	patch := app.UserPatch{}
	if request.Body.Name != nil {
		patch.Name = request.Body.Name
	}
	if request.Body.Role != nil {
		role := authz.Role(*request.Body.Role)
		patch.Role = &role
	}
	if request.Body.IsActive != nil {
		patch.IsActive = request.Body.IsActive
	}
	if request.Body.Password != nil {
		patch.Password = request.Body.Password
	}
	updated, err := s.svc.Users.UpdateUser(ctx,
		user.SafeUser{ID: actor.ID, Email: actorEmailFromCtx(ctx), Role: actor.Role},
		request.Id.String(), patch, opFromCtx(ctx).meta)
	if err != nil {
		return nil, fail(err)
	}
	return UpdateUser200JSONResponse(userToAPI(updated)), nil
}

// ---- audit handlers -----------------------------------------------------------

func auditFilterFrom(params ListAuditEventsParams) audit.Filter {
	f := audit.Filter{
		ActorID: "",
		Action:  deref(params.Action, ""),
		Entity:  deref(params.Entity, ""),
	}
	if params.ActorId != nil {
		f.ActorID = params.ActorId.String()
	}
	if params.From != nil {
		f.From = params.From.UTC().Format(time.RFC3339Nano)
	}
	if params.To != nil {
		f.To = params.To.UTC().Format(time.RFC3339Nano)
	}
	return f
}

// ListAuditEvents implements the generated strict interface.
func (s *Server) ListAuditEvents(ctx context.Context, request ListAuditEventsRequestObject) (ListAuditEventsResponseObject, error) {
	page, pageSize := pageParams(request.Params.Page, request.Params.PageSize)
	list, err := s.svc.Audit.List(ctx, auditFilterFrom(request.Params), page, pageSize)
	if err != nil {
		return nil, fail(err)
	}
	items := make([]AuditEvent, 0, len(list.Items))
	for _, e := range list.Items {
		items = append(items, toAuditEventAPI(e))
	}
	return ListAuditEvents200JSONResponse(AuditEventList{
		Items:    items,
		Page:     page,
		PageSize: pageSize,
		Total:    int(list.Total),
	}), nil
}

// ExportAuditEvents implements the generated strict interface.
func (s *Server) ExportAuditEvents(ctx context.Context, request ExportAuditEventsRequestObject) (ExportAuditEventsResponseObject, error) {
	events, err := s.svc.Audit.ListExport(ctx, audit.Filter{
		ActorID: actorIDString(request.Params.ActorId),
		Action:  deref(request.Params.Action, ""),
		Entity:  deref(request.Params.Entity, ""),
		From:    timeString(request.Params.From),
		To:      timeString(request.Params.To),
	})
	if err != nil {
		return nil, fail(err)
	}
	var sb strings.Builder
	w := csv.NewWriter(&sb)
	_ = w.Write([]string{"id", "at", "actor_email", "action", "entity", "entity_id", "ip", "user_agent", "metadata_json"})
	for _, e := range events {
		metadataJSON := ""
		if e.Metadata != nil {
			metadataJSON = fmt.Sprint(e.Metadata)
		}
		_ = w.Write([]string{e.ID, e.At.UTC().Format(time.RFC3339Nano), e.ActorEmail, e.Action, e.Entity, e.EntityID, e.IP, e.UserAgent, metadataJSON})
	}
	w.Flush()
	return ExportAuditEvents200TextcsvResponse{Body: strings.NewReader(sb.String()), ContentLength: int64(sb.Len())}, nil
}

func actorIDString(u *openapi_types.UUID) string {
	if u == nil {
		return ""
	}
	return u.String()
}

func timeString(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}
