package app

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/ports"
)

// QueryHistoryService reads the structured execution history (V2 §10.9).
// Scoping is the security boundary and lives here, server-side: every
// authenticated caller may read their own history; only administrators may
// read everyone's or scope to another user.
type QueryHistoryService struct {
	repo   ports.QueryHistoryRepo
	logger *slog.Logger
}

// NewQueryHistoryService wires the history reader.
func NewQueryHistoryService(repo ports.QueryHistoryRepo, logger *slog.Logger) *QueryHistoryService {
	return &QueryHistoryService{repo: repo, logger: logger}
}

// HistoryPage is one page of history plus the total for the filter.
type HistoryPage struct {
	Items    []ports.QueryHistoryEntry
	Total    int
	Page     int
	PageSize int
}

// List returns one page, scoped to the actor unless an administrator asks
// for another scope. A non-admin naming another user is refused — silently
// ignoring the scope would mislead the caller about what they are seeing.
func (s *QueryHistoryService) List(ctx context.Context, actor authz.Actor, userID, status string, page, pageSize int) (HistoryPage, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 50
	}
	filter := ports.QueryHistoryFilter{Limit: pageSize, Offset: (page - 1) * pageSize}
	if actor.Role != authz.RoleAdmin {
		if userID != "" && userID != actor.ID {
			return HistoryPage{}, fmt.Errorf("%w: only administrators may read another user's history", ErrForbidden)
		}
		// Non-admins always see exactly their own rows.
		own := actor.ID
		filter.UserID = &own
	} else if userID != "" {
		filter.UserID = &userID
	}
	if status != "" {
		filter.Status = &status
	}
	result, err := s.repo.List(ctx, filter)
	if err != nil {
		return HistoryPage{}, err
	}
	return HistoryPage{Items: result.Items, Total: result.Total, Page: page, PageSize: pageSize}, nil
}
