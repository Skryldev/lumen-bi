package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/lumenbi/backend/internal/domain/audit"
	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/user"
	"github.com/lumenbi/backend/internal/ports"
)

// UserService implements admin user management with last-admin and
// self-role-change guards.
type UserService struct {
	users     ports.UserRepo
	tokens    ports.TokenRepo
	hasher    ports.PasswordHasher
	generator ports.TokenGenerator
	clock     ports.Clock
	logger    *slog.Logger
	audit     *AuditService
}

var (
	errCannotChangeOwnRole = errors.New("admins cannot change their own role")
	errLastAdmin           = errors.New("cannot demote or deactivate the last active admin")
	errEmailTaken          = errors.New("email already in use")
)

// GetUser returns one user's projection.
func (s *UserService) GetUser(ctx context.Context, id string) (user.SafeUser, error) {
	u, err := s.users.GetByID(ctx, id)
	if err != nil {
		return user.SafeUser{}, err
	}
	return u.Safe(), nil
}

// UserList is one page of users plus the total count.
type UserList struct {
	Items []user.SafeUser
	Total int64
}

// ListUsers returns a page of users (q searches name/email).
func (s *UserService) ListUsers(ctx context.Context, q string, page, pageSize int) (UserList, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 50
	}
	offset := (page - 1) * pageSize
	rows, err := s.users.List(ctx, q, pageSize, offset)
	if err != nil {
		return UserList{}, err
	}
	total, err := s.users.CountFiltered(ctx, q)
	if err != nil {
		return UserList{}, err
	}
	items := make([]user.SafeUser, 0, len(rows))
	for _, u := range rows {
		items = append(items, u.Safe())
	}
	return UserList{Items: items, Total: total}, nil
}

// CreateUser creates a user with a role. Returns conflict on duplicate email.
func (s *UserService) CreateUser(ctx context.Context, actor user.SafeUser, name, email, password string, role authz.Role, meta RequestMeta) (user.SafeUser, error) {
	if err := validateNewPassword(s.hasher, password); err != nil {
		return user.SafeUser{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return user.SafeUser{}, err
	}
	hash, err := s.hasher.Hash(password)
	if err != nil {
		return user.SafeUser{}, err
	}
	created, err := s.users.Create(ctx, user.User{
		ID: id.String(), Email: email, Name: name, PasswordHash: hash, Role: role, IsActive: true,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return user.SafeUser{}, fmt.Errorf("%w: %w", ErrConflict, errEmailTaken)
		}
		return user.SafeUser{}, err
	}
	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: audit.ActionUserCreated, Entity: audit.EntityUser, EntityID: created.ID,
		Metadata: map[string]any{"email": created.Email, "role": string(created.Role), "request_id": meta.RequestID},
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return created.Safe(), nil
}

// UpdateUser applies partial updates with policy guards:
//   - nobody changes their own role (including the last admin locking themselves out)
//   - demoting/deactivating the last active admin is refused
//   - deactivating a user revokes all their sessions
func (s *UserService) UpdateUser(ctx context.Context, actor user.SafeUser, targetID string, patch UserPatch, meta RequestMeta) (user.SafeUser, error) {
	target, err := s.users.GetByID(ctx, targetID)
	if err != nil {
		return user.SafeUser{}, ports.ErrNotFound
	}

	result := target

	if patch.Name != nil {
		result, err = s.users.UpdateName(ctx, targetID, *patch.Name)
		if err != nil {
			return user.SafeUser{}, err
		}
	}

	if patch.Role != nil && string(*patch.Role) != string(target.Role) {
		if !authz.CanChangeRole(actor.ID, targetID) {
			return user.SafeUser{}, fmt.Errorf("%w: %w", ErrForbidden, errCannotChangeOwnRole)
		}
		if target.Role == authz.RoleAdmin && target.IsActive && *patch.Role != authz.RoleAdmin {
			if err := s.guardLastAdmin(ctx); err != nil {
				return user.SafeUser{}, err
			}
		}
		result, err = s.users.UpdateRole(ctx, targetID, string(*patch.Role))
		if err != nil {
			return user.SafeUser{}, err
		}
		s.audit.Write(ctx, audit.Event{
			ActorID: actor.ID, ActorEmail: actor.Email,
			Action: audit.ActionRoleChanged, Entity: audit.EntityUser, EntityID: targetID,
			Metadata: map[string]any{"from": string(target.Role), "to": string(*patch.Role), "request_id": meta.RequestID},
			IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
		})
	}

	if patch.IsActive != nil && *patch.IsActive != target.IsActive {
		if !*patch.IsActive && target.Role == authz.RoleAdmin && target.IsActive {
			if err := s.guardLastAdmin(ctx); err != nil {
				return user.SafeUser{}, err
			}
		}
		result, err = s.users.UpdateActive(ctx, targetID, *patch.IsActive)
		if err != nil {
			return user.SafeUser{}, err
		}
		action := audit.ActionUserReactivated
		if !*patch.IsActive {
			action = audit.ActionUserDeactivated
			// Kill every session of the deactivated account.
			if err := s.tokens.RevokeAllForUser(ctx, targetID); err != nil {
				return user.SafeUser{}, err
			}
		}
		s.audit.Write(ctx, audit.Event{
			ActorID: actor.ID, ActorEmail: actor.Email,
			Action: action, Entity: audit.EntityUser, EntityID: targetID,
			Metadata: map[string]any{"is_active": *patch.IsActive, "request_id": meta.RequestID},
			IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
		})
	}

	if patch.Password != nil && *patch.Password != "" {
		if err := validateNewPassword(s.hasher, *patch.Password); err != nil {
			return user.SafeUser{}, err
		}
		hash, err := s.hasher.Hash(*patch.Password)
		if err != nil {
			return user.SafeUser{}, err
		}
		result, err = s.users.UpdatePassword(ctx, targetID, hash)
		if err != nil {
			return user.SafeUser{}, err
		}
		// Admin-initiated resets invalidate existing sessions.
		if err := s.tokens.RevokeAllForUser(ctx, targetID); err != nil {
			return user.SafeUser{}, err
		}
		s.audit.Write(ctx, audit.Event{
			ActorID: actor.ID, ActorEmail: actor.Email,
			Action: audit.ActionPasswordChanged, Entity: audit.EntityUser, EntityID: targetID,
			Metadata: map[string]any{"reset_by_admin": true, "request_id": meta.RequestID},
			IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
		})
	}

	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: audit.ActionUserUpdated, Entity: audit.EntityUser, EntityID: targetID,
		Metadata: map[string]any{"request_id": meta.RequestID},
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return result.Safe(), nil
}

// UserPatch is the partial update payload; nil means "leave unchanged".
type UserPatch struct {
	Name     *string
	Role     *authz.Role
	IsActive *bool
	Password *string
}

func (s *UserService) guardLastAdmin(ctx context.Context) error {
	admins, err := s.users.CountActiveAdmins(ctx)
	if err != nil {
		return err
	}
	if admins <= 1 {
		return fmt.Errorf("%w: %w", ErrConflict, errLastAdmin)
	}
	return nil
}

// isUniqueViolation reports Postgres unique-violation errors (SQLSTATE 23505).
func isUniqueViolation(err error) bool {
	var pgErr interface{ SQLState() string }
	if errors.As(err, &pgErr) {
		return pgErr.SQLState() == "23505"
	}
	return false
}
