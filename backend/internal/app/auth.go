package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/lumenbi/backend/internal/domain/audit"
	"github.com/lumenbi/backend/internal/domain/auth"
	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/user"
	"github.com/lumenbi/backend/internal/ports"
)

// AuthService implements the session lifecycle: setup, login, refresh
// rotation with reuse detection, logout paths and password change.
type AuthService struct {
	users     ports.UserRepo
	tokens    ports.TokenRepo
	hasher    ports.PasswordHasher
	generator ports.TokenGenerator
	issuer    ports.TokenIssuer
	limiter   ports.RateLimiter
	clock     ports.Clock
	logger    *slog.Logger
	audit     *AuditService
	accessTTL time.Duration
	dummyHash string
}

const (
	refreshTTL       = 7 * 24 * time.Hour
	loginIPLimit     = 10
	loginIPWindow    = time.Minute
	loginEmailLimit  = 5
	loginEmailWindow = 15 * time.Minute
)

// loginLimits lets deployments (and tests) tune the login limits; zero keeps
// the defaults above.
var loginLimits struct {
	ipLimit    int
	emailLimit int
}

// SetLoginLimits tunes the login rate limits; 0 restores the default.
func SetLoginLimits(ipLimit, emailLimit int) {
	loginLimits.ipLimit = ipLimit
	loginLimits.emailLimit = emailLimit
}

// Session is the result of a successful setup/login/refresh.
type Session struct {
	AccessToken  string
	ExpiresAt    time.Time
	RefreshToken string // raw; transport sets the cookie, storage keeps the hash
	User         user.SafeUser
}

// Sentinel service errors mapped onto HTTP statuses by the transport layer.
var (
	ErrUnauthorized = errors.New("unauthorized")
	ErrForbidden    = errors.New("forbidden")
	ErrConflict     = errors.New("conflict")
	ErrRateLimited  = errors.New("rate limited")
	ErrValidation   = errors.New("validation failed")
)

// SetupRequired reports whether any user exists.
func (s *AuthService) SetupRequired(ctx context.Context) (bool, error) {
	n, err := s.users.CountAll(ctx)
	if err != nil {
		return false, err
	}
	return n == 0, nil
}

// Setup creates the first admin account. It refuses once any user exists.
func (s *AuthService) Setup(ctx context.Context, name, email, password string, meta RequestMeta) (Session, error) {
	required, err := s.SetupRequired(ctx)
	if err != nil {
		return Session{}, err
	}
	if !required {
		return Session{}, fmt.Errorf("%w: setup already completed", ErrConflict)
	}
	if err := validateNewPassword(s.hasher, password); err != nil {
		return Session{}, err
	}
	sess, err := s.createUserWithSession(ctx, name, email, password, authz.RoleAdmin, meta)
	if err != nil {
		return Session{}, err
	}
	s.audit.Write(ctx, audit.Event{
		ActorID: sess.User.ID, ActorEmail: email,
		Action: audit.ActionSetup, Entity: audit.EntityUser, EntityID: sess.User.ID,
		Metadata: map[string]any{"request_id": meta.RequestID},
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return sess, nil
}

// Login authenticates by email+password with per-IP and per-email limits.
func (s *AuthService) Login(ctx context.Context, email, password string, meta RequestMeta) (Session, error) {
	ipLimit := loginIPLimit
	if loginLimits.ipLimit > 0 {
		ipLimit = loginLimits.ipLimit
	}
	emailLimit := loginEmailLimit
	if loginLimits.emailLimit > 0 {
		emailLimit = loginLimits.emailLimit
	}
	if allowed, retryAfter, err := s.limiter.Allow(ctx, "login:ip:"+meta.IP, ipLimit, loginIPWindow); err != nil {
		s.logger.Warn("rate limiter unavailable; allowing login attempt", "err", err)
	} else if !allowed {
		return Session{}, fmt.Errorf("%w: try again in %s", ErrRateLimited, retryAfter.Round(time.Second))
	}
	if allowed, _, err := s.limiter.Allow(ctx, "login:email:"+email, emailLimit, loginEmailWindow); err != nil {
		s.logger.Warn("rate limiter unavailable; allowing login attempt", "err", err)
	} else if !allowed {
		return Session{}, fmt.Errorf("%w: try again later", ErrRateLimited)
	}

	now := s.clock.Now()
	u, err := s.users.GetByEmail(ctx, email)
	loginFailed := func() (Session, error) {
		s.audit.Write(ctx, audit.Event{
			ActorEmail: email,
			Action:     audit.ActionLoginFailed, Entity: audit.EntityAuth,
			Metadata: map[string]any{"request_id": meta.RequestID},
			IP:       meta.IP, UserAgent: meta.UserAgent, At: now,
		})
		return Session{}, ErrUnauthorized
	}
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			// Equalize timing with the found-user path.
			if s.dummyHash != "" {
				_, _ = s.hasher.Verify(password, s.dummyHash)
			}
			return loginFailed()
		}
		return Session{}, err
	}
	if !u.IsActive {
		return loginFailed()
	}
	match, err := s.hasher.Verify(password, u.PasswordHash)
	if err != nil {
		return Session{}, err
	}
	if !match {
		return loginFailed()
	}

	refreshRaw, err := s.issueRefresh(ctx, u, meta)
	if err != nil {
		return Session{}, err
	}
	access, expiresAt, err := s.issuer.Issue(u.ID, string(u.Role), s.accessTTL)
	if err != nil {
		return Session{}, err
	}

	s.audit.Write(ctx, audit.Event{
		ActorID: u.ID, ActorEmail: u.Email,
		Action: audit.ActionLogin, Entity: audit.EntityAuth, EntityID: u.ID,
		Metadata: map[string]any{"request_id": meta.RequestID},
		IP:       meta.IP, UserAgent: meta.UserAgent, At: now,
	})
	return Session{AccessToken: access, ExpiresAt: expiresAt, RefreshToken: refreshRaw, User: u.Safe()}, nil
}

// Refresh rotates the refresh token. Presenting an already-rotated (revoked)
// token is treated as theft: the entire family is revoked and the event is
// audited.
func (s *AuthService) Refresh(ctx context.Context, rawToken string, meta RequestMeta) (Session, error) {
	now := s.clock.Now()
	hash := hashToken(rawToken)
	record, err := s.tokens.GetByHash(ctx, hash)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return Session{}, ErrUnauthorized
		}
		return Session{}, err
	}
	if record.RevokedAt != nil {
		// Reuse of a rotated token — revoke the family and audit loudly.
		_ = s.tokens.RevokeFamily(ctx, record.FamilyID)
		s.audit.Write(ctx, audit.Event{
			ActorID: record.UserID,
			Action:  audit.ActionRefreshReuse, Entity: audit.EntityAuth, EntityID: record.ID,
			Metadata: map[string]any{"family_id": record.FamilyID, "request_id": meta.RequestID},
			IP:       meta.IP, UserAgent: meta.UserAgent, At: now,
		})
		return Session{}, ErrUnauthorized
	}
	if !record.Valid(now) {
		return Session{}, ErrUnauthorized
	}

	u, err := s.users.GetByID(ctx, record.UserID)
	if err != nil || !u.IsActive {
		return Session{}, ErrUnauthorized
	}

	if err := s.tokens.Revoke(ctx, record.ID); err != nil {
		return Session{}, err
	}
	refreshRaw, err := s.issueRefreshInFamily(ctx, u, record.FamilyID, meta)
	if err != nil {
		return Session{}, err
	}
	access, expiresAt, err := s.issuer.Issue(u.ID, string(u.Role), s.accessTTL)
	if err != nil {
		return Session{}, err
	}
	s.audit.Write(ctx, audit.Event{
		ActorID: u.ID, ActorEmail: u.Email,
		Action: audit.ActionRefresh, Entity: audit.EntityAuth, EntityID: record.ID,
		Metadata: map[string]any{"request_id": meta.RequestID},
		IP:       meta.IP, UserAgent: meta.UserAgent, At: now,
	})
	return Session{AccessToken: access, ExpiresAt: expiresAt, RefreshToken: refreshRaw, User: u.Safe()}, nil
}

// Logout revokes one refresh token (the one in the cookie).
func (s *AuthService) Logout(ctx context.Context, rawToken string, meta RequestMeta) error {
	if rawToken == "" {
		return nil
	}
	record, err := s.tokens.GetByHash(ctx, hashToken(rawToken))
	if err != nil {
		return nil // already invalid; logout is idempotent
	}
	if err := s.tokens.Revoke(ctx, record.ID); err != nil {
		return err
	}
	s.audit.Write(ctx, audit.Event{
		ActorID: record.UserID,
		Action:  audit.ActionLogout, Entity: audit.EntityAuth, EntityID: record.ID,
		Metadata: map[string]any{"request_id": meta.RequestID},
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return nil
}

// LogoutAll revokes every refresh token of the user.
func (s *AuthService) LogoutAll(ctx context.Context, userID string, meta RequestMeta) error {
	if err := s.tokens.RevokeAllForUser(ctx, userID); err != nil {
		return err
	}
	s.audit.Write(ctx, audit.Event{
		ActorID: userID,
		Action:  audit.ActionLogoutAll, Entity: audit.EntityAuth, EntityID: userID,
		Metadata: map[string]any{"request_id": meta.RequestID},
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return nil
}

// Me returns the authenticated user's projection.
func (s *AuthService) Me(ctx context.Context, userID string) (user.SafeUser, error) {
	u, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return user.SafeUser{}, ErrUnauthorized
	}
	return u.Safe(), nil
}

// ChangePassword verifies the current password, applies the policy, updates
// the hash and revokes every other refresh token of the user.
func (s *AuthService) ChangePassword(ctx context.Context, userID, currentPassword, newPassword string, meta RequestMeta) error {
	u, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return ErrUnauthorized
	}
	match, err := s.hasher.Verify(currentPassword, u.PasswordHash)
	if err != nil {
		return err
	}
	if !match {
		return ErrUnauthorized
	}
	if err := validateNewPassword(s.hasher, newPassword); err != nil {
		return err
	}
	hash, err := s.hasher.Hash(newPassword)
	if err != nil {
		return err
	}
	if _, err := s.users.UpdatePassword(ctx, userID, hash); err != nil {
		return err
	}
	if err := s.tokens.RevokeAllForUser(ctx, userID); err != nil {
		return err
	}
	s.audit.Write(ctx, audit.Event{
		ActorID: userID, ActorEmail: u.Email,
		Action: audit.ActionPasswordChanged, Entity: audit.EntityUser, EntityID: userID,
		Metadata: map[string]any{"request_id": meta.RequestID},
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return nil
}

// VerifyAccess validates a JWT and returns the claims.
func (s *AuthService) VerifyAccess(token string) (userID, role string, err error) {
	return s.issuer.Verify(token)
}

// ---- internals ---------------------------------------------------------------

func (s *AuthService) createUserWithSession(ctx context.Context, name, email, password string, role authz.Role, meta RequestMeta) (Session, error) {
	hash, err := s.hasher.Hash(password)
	if err != nil {
		return Session{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Session{}, err
	}
	created, err := s.users.Create(ctx, user.User{
		ID: id.String(), Email: email, Name: name, PasswordHash: hash, Role: role, IsActive: true,
	})
	if err != nil {
		return Session{}, err
	}
	refreshRaw, err := s.issueRefresh(ctx, created, meta)
	if err != nil {
		return Session{}, err
	}
	access, expiresAt, err := s.issuer.Issue(created.ID, string(created.Role), s.accessTTL)
	if err != nil {
		return Session{}, err
	}
	return Session{AccessToken: access, ExpiresAt: expiresAt, RefreshToken: refreshRaw, User: created.Safe()}, nil
}

func (s *AuthService) issueRefresh(ctx context.Context, u user.User, meta RequestMeta) (string, error) {
	family := uuid.NewString()
	return s.issueRefreshInFamily(ctx, u, family, meta)
}

func (s *AuthService) issueRefreshInFamily(ctx context.Context, u user.User, familyID string, meta RequestMeta) (string, error) {
	raw, err := s.generator.NewOpaqueToken()
	if err != nil {
		return "", err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return "", err
	}
	err = s.tokens.Create(ctx, auth.RefreshToken{
		ID: id.String(), UserID: u.ID, TokenHash: hashToken(raw), FamilyID: familyID,
		ExpiresAt: s.clock.Now().Add(refreshTTL), UserAgent: meta.UserAgent, IP: meta.IP,
	})
	if err != nil {
		return "", err
	}
	return raw, nil
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func validateNewPassword(hasher ports.PasswordHasher, password string) error {
	if err := hasher.Policy(password); err != nil {
		return fmt.Errorf("%w: %w", ErrValidation, err)
	}
	return nil
}
