package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/lumenbi/backend/internal/domain/audit"
	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/datasource"
	"github.com/lumenbi/backend/internal/domain/user"
	"github.com/lumenbi/backend/internal/ports"
)

// DataSourceService manages customer data-source connections: encrypted
// credentials, connectivity tests, introspection snapshots and diffs.
// Every managing capability is admin-only (authz.ResourceDataSource with
// ActionManage), enforced at the transport layer and re-checked here;
// viewing the catalog is open to every role and returns a redacted
// projection (ADR-0013).
type DataSourceService struct {
	repo    ports.DataSourceRepo
	driver  ports.DataSourceDriver
	secrets ports.Secrets
	clock   ports.Clock
	logger  *slog.Logger
	audit   *AuditService
}

// NewDataSourceService wires the service.
func NewDataSourceService(repo ports.DataSourceRepo, driver ports.DataSourceDriver, secrets ports.Secrets, clock ports.Clock, logger *slog.Logger, auditSvc *AuditService) *DataSourceService {
	return &DataSourceService{repo: repo, driver: driver, secrets: secrets, clock: clock, logger: logger, audit: auditSvc}
}

func (s *DataSourceService) requireAdmin(actor user.SafeUser) error {
	return requireDecide(authz.ResourceDataSource, authz.ActionManage, actor, authz.NotApplicable, "admin role required")
}

func (s *DataSourceService) sealConfig(ctx context.Context, id string, cfg datasource.Config) (string, error) {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	// AAD binds ciphertexts to their row so they cannot be swapped.
	sealed, err := s.secrets.Seal(ctx, raw, "datasource:"+id)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(sealed), nil
}

func (s *DataSourceService) openConfig(ctx context.Context, id, sealed string) (datasource.Config, error) {
	rawBytes, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil {
		return datasource.Config{}, fmt.Errorf("credential decryption failed (wrong master key?): %w", err)
	}
	raw, err := s.secrets.Open(ctx, rawBytes, "datasource:"+id)
	if err != nil {
		return datasource.Config{}, fmt.Errorf("credential decryption failed (wrong master key?): %w", err)
	}
	var cfg datasource.Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return datasource.Config{}, err
	}
	return cfg, nil
}

// hydrate decrypts the stored config into the entity so masking has real
// values. Never returns the password to callers; Config is app-internal.
func (s *DataSourceService) hydrate(ctx context.Context, d datasource.DataSource, sealed string) datasource.DataSource {
	cfg, err := s.openConfig(ctx, d.ID, sealed)
	if err != nil {
		s.logger.Warn("cannot decrypt datasource config", "id", d.ID, "err", err)
		return d
	}
	d.Config = cfg
	return d
}

// DataSourceListPage is one page of data sources.
type DataSourceListPage struct {
	Items []datasource.DataSource
	Total int64
}

// List returns data sources. Every role may list them (they are the entry
// point of the query builder); non-admins receive the redacted projection
// and the transport layer masks credentials for everyone.
func (s *DataSourceService) List(ctx context.Context, actor user.SafeUser, page, pageSize int) (DataSourceListPage, error) {
	if err := requireDecide(authz.ResourceDataSource, authz.ActionView, actor, authz.NotApplicable, "data source access requires an authenticated role"); err != nil {
		return DataSourceListPage{}, err
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 50
	}
	rows, err := s.repo.List(ctx, pageSize, (page-1)*pageSize)
	if err != nil {
		return DataSourceListPage{}, err
	}
	total, err := s.repo.Count(ctx)
	if err != nil {
		return DataSourceListPage{}, err
	}
	for i := range rows {
		if !canManageDataSources(actor) {
			rows[i] = rows[i].Redacted()
			continue
		}
		_, sealed, _ := s.repo.GetByID(ctx, rows[i].ID)
		rows[i] = s.hydrate(ctx, rows[i], sealed)
	}
	return DataSourceListPage{Items: rows, Total: total}, nil
}

// canManageDataSources reports whether the actor may see connection details.
func canManageDataSources(actor user.SafeUser) bool {
	return authz.Decide(authz.ResourceDataSource, authz.ActionManage, authActor(actor), authz.NotApplicable)
}

// Get returns one data source. Non-admins receive the redacted projection.
func (s *DataSourceService) Get(ctx context.Context, actor user.SafeUser, id string) (datasource.DataSource, error) {
	if err := requireDecide(authz.ResourceDataSource, authz.ActionView, actor, authz.NotApplicable, "data source access requires an authenticated role"); err != nil {
		return datasource.DataSource{}, err
	}
	d, sealed, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return datasource.DataSource{}, err
	}
	if !canManageDataSources(actor) {
		return d.Redacted(), nil
	}
	return s.hydrate(ctx, d, sealed), nil
}

// Create stores a new data source. The connection is tested immediately to
// set initial status ( failures keep the row with status=error).
func (s *DataSourceService) Create(ctx context.Context, actor user.SafeUser, name string, cfg datasource.Config, meta RequestMeta) (datasource.DataSource, error) {
	if err := s.requireAdmin(actor); err != nil {
		return datasource.DataSource{}, err
	}
	draft := datasource.DataSource{Name: name, Kind: datasource.KindPostgres, CreatedBy: actor.ID}
	created, err := s.repo.Create(ctx, draft, "") // placeholder; seal after id known
	if err != nil {
		return datasource.DataSource{}, err
	}
	sealed, err := s.sealConfig(ctx, created.ID, cfg)
	if err != nil {
		return datasource.DataSource{}, err
	}
	created, err = s.repo.UpdateConfig(ctx, created.ID, sealed)
	if err != nil {
		return datasource.DataSource{}, err
	}

	// Best-effort immediate test so the UI shows a live status.
	test, _ := s.driver.Ping(ctx, cfg)
	if test.OK {
		created, _ = s.repo.UpdateStatus(ctx, created.ID, datasource.StatusOK, "")
	} else {
		created, _ = s.repo.UpdateStatus(ctx, created.ID, datasource.StatusError, test.Error)
	}
	// Hydrate after the last repo write (repo results carry an empty Config).
	created.Config = cfg

	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "datasource.create", Entity: audit.EntityDataSource, EntityID: created.ID,
		Metadata: map[string]any{"name": name, "test_ok": test.OK, "request_id": meta.RequestID},
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return created, nil
}

// Update changes name and/or config. Config replacement re-tests.
func (s *DataSourceService) Update(ctx context.Context, actor user.SafeUser, id string, name *string, cfg *datasource.Config, meta RequestMeta) (datasource.DataSource, error) {
	if err := s.requireAdmin(actor); err != nil {
		return datasource.DataSource{}, err
	}
	if name != nil {
		if _, err := s.repo.UpdateName(ctx, id, *name); err != nil {
			return datasource.DataSource{}, err
		}
	}
	if cfg != nil {
		sealed, err := s.sealConfig(ctx, id, *cfg)
		if err != nil {
			return datasource.DataSource{}, err
		}
		if _, err := s.repo.UpdateConfig(ctx, id, sealed); err != nil {
			return datasource.DataSource{}, err
		}
		test, _ := s.driver.Ping(ctx, *cfg)
		if test.OK {
			_, _ = s.repo.UpdateStatus(ctx, id, datasource.StatusOK, "")
		} else {
			_, _ = s.repo.UpdateStatus(ctx, id, datasource.StatusError, test.Error)
		}
	}
	updated, sealed, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return datasource.DataSource{}, err
	}
	updated = s.hydrate(ctx, updated, sealed)
	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "datasource.update", Entity: audit.EntityDataSource, EntityID: id,
		Metadata: map[string]any{"renamed": name != nil, "config_changed": cfg != nil, "request_id": meta.RequestID},
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return updated, nil
}

// Delete removes the data source (snapshots cascade).
func (s *DataSourceService) Delete(ctx context.Context, actor user.SafeUser, id string, meta RequestMeta) error {
	if err := s.requireAdmin(actor); err != nil {
		return err
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "datasource.delete", Entity: audit.EntityDataSource, EntityID: id,
		Metadata: map[string]any{"request_id": meta.RequestID},
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return nil
}

// Test connects with the given (unsaved) config.
func (s *DataSourceService) Test(ctx context.Context, actor user.SafeUser, cfg datasource.Config, meta RequestMeta) (ports.ConnectionTest, error) {
	if err := s.requireAdmin(actor); err != nil {
		return ports.ConnectionTest{}, err
	}
	result, err := s.driver.Ping(ctx, cfg)
	if err != nil {
		return ports.ConnectionTest{OK: false, Error: err.Error()}, nil
	}
	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "datasource.test", Entity: audit.EntityDataSource,
		Metadata: map[string]any{"host": cfg.Host, "database": cfg.Database, "ok": result.OK, "request_id": meta.RequestID},
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return result, nil
}

// IntrospectionResult bundles the new snapshot and the diff against the
// previous one (empty diff on first run).
type IntrospectionResult struct {
	Snapshot datasource.SchemaSnapshot
	Diff     datasource.Diff
}

// Introspect reads the live schema, stores a snapshot and returns the diff.
func (s *DataSourceService) Introspect(ctx context.Context, actor user.SafeUser, id string, meta RequestMeta) (IntrospectionResult, error) {
	if err := s.requireAdmin(actor); err != nil {
		return IntrospectionResult{}, err
	}
	_, sealed, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return IntrospectionResult{}, err
	}
	cfg, err := s.openConfig(ctx, id, sealed)
	if err != nil {
		return IntrospectionResult{}, err
	}

	def, err := s.driver.Introspect(ctx, cfg)
	if err != nil {
		_, _ = s.repo.UpdateStatus(ctx, id, datasource.StatusError, err.Error())
		return IntrospectionResult{}, fmt.Errorf("introspection failed: %w", err)
	}

	now := s.clock.Now()

	// Previous snapshot must be fetched BEFORE inserting the new one
	// (LatestSnapshot returns the newest row).
	prev, prevErr := s.repo.LatestSnapshot(ctx, id)

	snapshot, err := s.repo.CreateSnapshot(ctx, datasource.SchemaSnapshot{
		DataSourceID: id, Hash: def.Hash(), Schema: def, CapturedAt: now,
	})
	if err != nil {
		return IntrospectionResult{}, err
	}

	diff := datasource.Diff{}
	if prevErr == nil {
		diff = datasource.ComputeDiff(prev.Schema, def)
	}

	if _, err := s.repo.TouchIntrospected(ctx, id, now); err != nil {
		return IntrospectionResult{}, err
	}
	if _, err := s.repo.UpdateStatus(ctx, id, datasource.StatusOK, ""); err != nil {
		return IntrospectionResult{}, err
	}

	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "datasource.introspect", Entity: audit.EntityDataSource, EntityID: id,
		Metadata: map[string]any{"tables": len(def.Tables), "hash": snapshot.Hash[:12], "request_id": meta.RequestID},
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return IntrospectionResult{Snapshot: snapshot, Diff: diff}, nil
}

// LatestSnapshot returns the stored snapshot (ErrNotFound-style when absent).
func (s *DataSourceService) LatestSnapshot(ctx context.Context, actor user.SafeUser, id string) (datasource.SchemaSnapshot, error) {
	if err := s.requireAdmin(actor); err != nil {
		return datasource.SchemaSnapshot{}, err
	}
	return s.repo.LatestSnapshot(ctx, id)
}
