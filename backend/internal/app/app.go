// Package app contains the use-case services. They orchestrate ports and
// domain policy; transport concerns (HTTP, cookies) live in adapters.
package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/charts"
	"github.com/lumenbi/backend/internal/domain/lineage"
	"github.com/lumenbi/backend/internal/domain/metrics"
	"github.com/lumenbi/backend/internal/domain/settings"
	"github.com/lumenbi/backend/internal/ports"
)

// Services bundles every use-case service behind one constructor.
type Services struct {
	Auth        *AuthService
	Users       *UserService
	Audit       *AuditService
	DataSources *DataSourceService
	Semantic    *SemanticService
	Query       *QueryService
	Settings    *SettingsService
	Charts      *ChartService
	Dashboards  *DashboardService
	Shares      *ShareService
	Governance  *GovernanceService
	Lineage     *LineageService
	Metrics     *MetricService
	History     *QueryHistoryService
	SavedViews  *SavedViewService
}

// Deps is the full set of ports the services need.
type Deps struct {
	Users      ports.UserRepo
	Tokens     ports.TokenRepo
	Audit      ports.AuditRepo
	DataSource ports.DataSourceRepo
	Driver     ports.DataSourceDriver
	Secrets    ports.Secrets
	Semantic   ports.SemanticRepo
	Charts     ports.ChartRepo
	Dashboards ports.DashboardRepo
	Shares     ports.ShareLinkRepo
	Settings   ports.SettingsRepo
	Governance ports.GovernanceRepo
	Lineage    ports.LineageRepo
	Metrics    ports.MetricRepo
	Executor   ports.Executor
	Cache      ports.Cache
	CacheTTL   time.Duration
	// Telemetry instruments queries; nil means not instrumented.
	Telemetry  ports.Telemetry
	History    ports.QueryHistoryRepo
	SavedViews ports.SavedViewRepo
	Hasher     ports.PasswordHasher
	Issuer     ports.TokenIssuer
	Generator  ports.TokenGenerator
	Limiter    ports.RateLimiter
	Clock      ports.Clock
	Logger     *slog.Logger
	AccessTTL  time.Duration
	// EnvSettings is the workspace settings baseline from the environment;
	// values stored by an administrator take precedence over it.
	EnvSettings settings.Workspace
}

// New wires the service graph.
func New(d Deps) *Services {
	logger := d.Logger
	if logger == nil {
		logger = slog.Default()
	}
	auditSvc := &AuditService{audit: d.Audit, clock: d.Clock, logger: logger}

	// A one-time hash of an unguessable value, used to equalize the timing of
	// unknown-email logins (constant work regardless of user existence).
	junk, err := d.Generator.NewOpaqueToken()
	if err != nil {
		logger.Error("cannot generate timing dummy; login timing equalization disabled", "err", err)
		junk = ""
	}
	dummyHash, _ := d.Hasher.Hash(junk)

	authSvc := &AuthService{
		users:     d.Users,
		tokens:    d.Tokens,
		hasher:    d.Hasher,
		generator: d.Generator,
		issuer:    d.Issuer,
		limiter:   d.Limiter,
		clock:     d.Clock,
		logger:    logger,
		audit:     auditSvc,
		accessTTL: d.AccessTTL,
		dummyHash: dummyHash,
	}
	usersSvc := &UserService{
		users:     d.Users,
		tokens:    d.Tokens,
		hasher:    d.Hasher,
		generator: d.Generator,
		clock:     d.Clock,
		logger:    logger,
		audit:     auditSvc,
	}
	dsSvc := NewDataSourceService(d.DataSource, d.Driver, d.Secrets, d.Clock, logger, auditSvc)
	semSvc := NewSemanticService(d.Semantic, d.DataSource, d.Clock, logger, auditSvc)
	settingsSvc := NewSettingsService(d.Settings, d.EnvSettings, d.Clock, logger, auditSvc)
	querySvc := NewQueryService(semSvc, settingsSvc, d.DataSource, d.Secrets, d.Executor, d.Cache, d.Clock, logger, auditSvc, d.CacheTTL)
	querySvc.WithTelemetry(d.Telemetry)
	querySvc.WithHistory(d.History)
	// History rows carry the caller's email; the access token does not.
	querySvc.WithUserEmailResolver(func(ctx context.Context, userID string) (string, error) {
		u, err := usersSvc.GetUser(ctx, userID)
		if err != nil {
			return "", err
		}
		return u.Email, nil
	})
	// A public share link runs its queries as the dashboard's owner.
	querySvc.WithRoleResolver(func(ctx context.Context, userID string) (authz.Role, error) {
		u, err := usersSvc.GetUser(ctx, userID)
		return u.Role, err
	})
	// Every query's row and column policies come from the governance service
	// and from nowhere else (ADR-0010).
	govSvc := NewGovernanceService(d.Governance, d.DataSource, semSvc, settingsSvc, d.Users, auditSvc, d.Clock, logger)
	querySvc.WithSecurityResolver(govSvc.Resolve)
	// A publish reports the policies the new version leaves inapplicable.
	semSvc.WithPolicyCheck(govSvc.CheckLayer)
	historySvc := NewQueryHistoryService(d.History, logger)
	savedViewSvc := NewSavedViewService(d.SavedViews, d.DataSource, querySvc.Plan, d.Clock, logger, auditSvc)
	chartSvc := NewChartService(d.Charts, querySvc.Plan, logger, auditSvc, d.Clock)
	dashSvc := NewDashboardService(d.Dashboards, logger, auditSvc, d.Clock)
	shareSvc := NewShareService(d.Shares, d.Dashboards, d.Hasher.(ports.TokenGenerator), logger, auditSvc, d.Clock, d.Limiter)
	// The lineage graph is written when entities change (ADR-0011). Hooks
	// are installed only when a repository is wired.
	metricSvc := NewMetricService(d.Metrics, semSvc, auditSvc, d.Clock, logger)
	querySvc.WithMetricsLoader(metricSvc.Loader)
	var lineageSvc *LineageService
	if d.Lineage != nil {
		lineageSvc = NewLineageService(d.Lineage, d.DataSource, semSvc, logger)
		published := func(ctx context.Context, dataSourceID string) *PublishedSet {
			p, err := semSvc.LoadPublished(ctx, dataSourceID, 0)
			if err != nil {
				return nil
			}
			return p
		}
		chartSvc.WithLineageSync(
			func(ctx context.Context, chart charts.Chart, specJSON []byte) {
				lineageSvc.SyncChart(ctx, chart, specJSON, published(ctx, chart.DataSourceID))
			},
			lineageSvc.RemoveChart,
		)
		dashSvc.WithLineageSync(lineageSvc.SyncDashboard, lineageSvc.RemoveDashboard)
		semSvc.WithLineageSync(func(ctx context.Context, dataSourceID string, pub *PublishedSet, sourceName string) {
			lineageSvc.SyncSemantic(ctx, dataSourceID, pub, sourceName)
		})
		metricSvc.WithLineageSync(
			func(ctx context.Context, m metrics.Metric, refMetricIDs, refMeasureIDs []string) {
				g := lineage.FromMetric(m, refMetricIDs, refMeasureIDs)
				if err := d.Lineage.ReplaceMetric(ctx, g); err != nil {
					logger.Error("lineage sync failed", "err", err, "metric_id", m.ID)
				}
			},
			func(ctx context.Context, id string) {
				if err := d.Lineage.RemoveEntity(ctx, lineage.KindMetric, id); err != nil {
					logger.Error("lineage removal failed", "err", err, "metric_id", id)
				}
			},
		)
	}
	return &Services{Auth: authSvc, Users: usersSvc, Audit: auditSvc, DataSources: dsSvc, Semantic: semSvc, Query: querySvc, Settings: settingsSvc, Charts: chartSvc, Dashboards: dashSvc, Shares: shareSvc, Governance: govSvc, Lineage: lineageSvc, Metrics: metricSvc, History: historySvc, SavedViews: savedViewSvc}
}

// RequestMeta carries transport-derived request context for auditing.
type RequestMeta struct {
	IP        string
	UserAgent string
	RequestID string
	// ShareLinkID is set when a public share link, not a session, is the
	// reason for the request.
	ShareLinkID string
}
