package http

import (
	"encoding/json"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lumenbi/backend/internal/app"
	"github.com/lumenbi/backend/internal/domain/audit"
	"github.com/lumenbi/backend/internal/domain/user"
)

// ---- openapi mapping helpers ---------------------------------------------------

// toAPIChartFull builds the flat ChartFull payload from the app wrapper.
// A generic JSON round-trip cannot be used here: app.ChartWithSpec nests the
// chart under a "Chart" key while the contract is flat.
func toAPIChartFull(c app.ChartWithSpec) (ChartFull, error) {
	var spec map[string]any
	if len(c.QuerySpec) > 0 {
		if err := json.Unmarshal(c.QuerySpec, &spec); err != nil {
			return ChartFull{}, err
		}
	}
	var config map[string]any
	if len(c.VizConfig) > 0 {
		if err := json.Unmarshal(c.VizConfig, &config); err != nil {
			return ChartFull{}, err
		}
	}
	return ChartFull{
		Id:           openapiUUID(c.Chart.ID),
		OwnerId:      openapiUUID(c.Chart.OwnerID),
		Name:         c.Chart.Name,
		DataSourceId: openapiUUID(c.Chart.DataSourceID),
		VizType:      ChartFullVizType(c.Chart.VizType),
		Visibility:   ChartFullVisibility(c.Chart.Visibility),
		QuerySpec:    spec,
		VizConfig:    config,
		CreatedAt:    c.Chart.CreatedAt,
		UpdatedAt:    c.Chart.UpdatedAt,
	}, nil
}

// openapiUUID parses id; openapi_types.UUID is an alias of uuid.UUID.
func openapiUUID(id string) openapi_types.UUID {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return openapi_types.UUID{}
	}
	return parsed
}

func nullableUUID(id string) *openapi_types.UUID {
	if id == "" {
		return nil
	}
	u := openapiUUID(id)
	return &u
}

func ptrFrom(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func userToAPI(u user.SafeUser) User {
	return User{
		Id:        openapiUUID(u.ID),
		Email:     openapi_types.Email(u.Email),
		Name:      u.Name,
		Role:      Role(u.Role),
		IsActive:  u.IsActive,
		CreatedAt: u.CreatedAt,
	}
}

func sessionToAPI(s app.Session) AuthSession {
	return AuthSession{
		AccessToken: s.AccessToken,
		ExpiresAt:   s.ExpiresAt,
		User:        userToAPI(s.User),
	}
}

func toAuditEventAPI(e audit.Event) AuditEvent {
	var metadata map[string]any
	if e.Metadata != nil {
		metadata = e.Metadata
	}
	return AuditEvent{
		Id:         openapiUUID(e.ID),
		ActorId:    nullableUUID(e.ActorID),
		ActorEmail: ptrFrom(e.ActorEmail),
		Action:     e.Action,
		Entity:     e.Entity,
		EntityId:   ptrFrom(e.EntityID),
		Metadata:   &metadata,
		Ip:         ptrFrom(e.IP),
		UserAgent:  ptrFrom(e.UserAgent),
		At:         e.At,
	}
}

func deref[T any](p *T, fallback T) T {
	if p == nil {
		return fallback
	}
	return *p
}

func stringOr(p *string, fallback string) string {
	if p == nil {
		return fallback
	}
	return *p
}

func boolOr(p *bool, fallback bool) bool {
	if p == nil {
		return fallback
	}
	return *p
}

func derefInt(p *int, fallback int) int {
	if p == nil {
		return fallback
	}
	return *p
}

func pageParams(page, pageSize *int) (int, int) {
	p, ps := 1, 50
	if page != nil && *page > 0 {
		p = *page
	}
	if pageSize != nil && *pageSize > 0 && *pageSize <= 200 {
		ps = *pageSize
	}
	return p, ps
}
