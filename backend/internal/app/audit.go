package app

import (
	"context"
	"log/slog"

	"github.com/lumenbi/backend/internal/domain/audit"
	"github.com/lumenbi/backend/internal/ports"
)

// AuditService writes events (failures are logged, never propagated — audit
// must not break the operation it observes) and serves queries for the admin
// UI.
type AuditService struct {
	audit  ports.AuditRepo
	clock  ports.Clock
	logger *slog.Logger
}

// Write records one event. Best effort by design.
func (s *AuditService) Write(ctx context.Context, e audit.Event) {
	if e.At.IsZero() {
		e.At = s.clock.Now()
	}
	if err := s.audit.Create(ctx, e); err != nil {
		s.logger.Error("audit write failed", "err", err, "action", e.Action, "entity", e.Entity)
	}
}

// EventList is one page of events plus the total.
type EventList struct {
	Items []audit.Event
	Total int64
}

// List returns one page of events, newest first.
func (s *AuditService) List(ctx context.Context, f audit.Filter, page, pageSize int) (EventList, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 50
	}
	offset := (page - 1) * pageSize
	items, err := s.audit.List(ctx, f, pageSize, offset)
	if err != nil {
		return EventList{}, err
	}
	total, err := s.audit.Count(ctx, f)
	if err != nil {
		return EventList{}, err
	}
	return EventList{Items: items, Total: total}, nil
}

// ListExport returns up to maxExportRows events for CSV streaming.
func (s *AuditService) ListExport(ctx context.Context, f audit.Filter) ([]audit.Event, error) {
	return s.audit.ListExport(ctx, f, maxExportRows)
}

const maxExportRows = 100000
