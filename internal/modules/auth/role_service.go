package auth

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"delivery-backend/pkg/middleware"

	"github.com/google/uuid"
)

type roleService struct {
	repo RoleRepository
}

func NewRoleService(repo RoleRepository) RoleService {
	return &roleService{repo: repo}
}

func (s *roleService) Create(ctx context.Context, actor *AdminActor, req CreateRoleRequest) (*Role, error) {
	if actor == nil {
		return nil, ErrUnauthorized
	}
	if !actor.IsExecutive {
		if isExecutiveRoleName(req.Name) || hasWildcardPermission(req.Permissions) {
			return nil, ErrInsufficientPrivilege
		}
	}
	cleanPerms := req.Permissions
	if !actor.IsExecutive || len(req.Permissions) != 1 || strings.TrimSpace(req.Permissions[0]) != "*" {
		cleanPerms = sanitizePermissions(req.Permissions)
		if !actor.IsExecutive && hasWildcardPermission(cleanPerms) {
			return nil, ErrInsufficientPrivilege
		}
	}
	permsJSON, _ := json.Marshal(cleanPerms)
	role := &Role{
		Name:        req.Name,
		DisplayName: req.DisplayName,
		Description: req.Description,
		Permissions: string(permsJSON),
	}
	if err := s.repo.Create(ctx, role); err != nil {
		return nil, err
	}
	return role, nil
}

func (s *roleService) Update(ctx context.Context, actor *AdminActor, id uuid.UUID, req UpdateRoleRequest) (*Role, error) {
	if actor == nil {
		return nil, ErrUnauthorized
	}
	role, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, errors.New("الدور غير موجود")
	}
	if role.IsSystem && !actor.IsExecutive {
		return nil, ErrProtectedSystemRole
	}
	if !actor.IsExecutive && hasWildcardPermission(req.Permissions) {
		return nil, ErrInsufficientPrivilege
	}
	if req.DisplayName != "" {
		role.DisplayName = req.DisplayName
	}
	if req.Description != "" {
		role.Description = req.Description
	}
	if req.Permissions != nil {
		cleanPerms := req.Permissions
		if !actor.IsExecutive || len(req.Permissions) != 1 || strings.TrimSpace(req.Permissions[0]) != "*" {
			cleanPerms = sanitizePermissions(req.Permissions)
			if !actor.IsExecutive && hasWildcardPermission(cleanPerms) {
				return nil, ErrInsufficientPrivilege
			}
		}
		permsJSON, _ := json.Marshal(cleanPerms)
		role.Permissions = string(permsJSON)
	}
	if err := s.repo.Update(ctx, role); err != nil {
		return nil, err
	}
	middleware.InvalidateAllAuthCache()
	return role, nil
}

func (s *roleService) Delete(ctx context.Context, actor *AdminActor, id uuid.UUID) error {
	if actor == nil {
		return ErrUnauthorized
	}
	role, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return errors.New("الدور غير موجود")
	}
	if role.IsSystem {
		return ErrProtectedSystemRole
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	middleware.InvalidateAllAuthCache()
	return nil
}

func (s *roleService) FindByID(ctx context.Context, id uuid.UUID) (*Role, error) {
	return s.repo.FindByID(ctx, id)
}

func (s *roleService) FindAll(ctx context.Context) ([]RoleResponse, error) {
	roles, err := s.repo.FindAll(ctx)
	if err != nil {
		return nil, err
	}
	res := make([]RoleResponse, len(roles))
	for i, r := range roles {
		var perms []string
		_ = json.Unmarshal([]byte(r.Permissions), &perms)
		count, _ := s.repo.CountUsersByRoleID(ctx, r.ID)
		res[i] = RoleResponse{
			ID:          r.ID,
			Name:        r.Name,
			DisplayName: r.DisplayName,
			Description: r.Description,
			Permissions: perms,
			IsSystem:    r.IsSystem,
			UsersCount:  count,
			CreatedAt:   r.CreatedAt,
			UpdatedAt:   r.UpdatedAt,
		}
	}
	return res, nil
}

// AdminService
