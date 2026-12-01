package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"delivery-backend/internal/domain"
	"delivery-backend/internal/repository"

	"github.com/google/uuid"
)

// isExecutiveRole mirrors pkg/middleware/rbac_scope.go top-level management roles.
func isExecutiveRole(role string) bool {
	trimmed := strings.TrimSpace(role)
	return strings.EqualFold(trimmed, "SUPER_ADMIN") ||
		strings.EqualFold(trimmed, "OWNER") ||
		strings.EqualFold(trimmed, "GENERAL_MANAGER")
}

func parsePermissions(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "[]" || trimmed == "null" {
		return nil
	}
	var arr []string
	if err := json.Unmarshal([]byte(trimmed), &arr); err == nil {
		return arr
	}
	var res []string
	for _, part := range strings.Split(trimmed, ",") {
		cleaned := strings.Trim(strings.TrimSpace(part), `[]"' `)
		if cleaned != "" {
			res = append(res, cleaned)
		}
	}
	return res
}

// HasAnyPermission enforces AAMS RBAC strictly:
// - Executive roles (SUPER_ADMIN, OWNER, GENERAL_MANAGER) have full access.
// - If RequiredPermissions is empty, any authenticated management user is allowed.
// - If admin.PermissionsConfigured is true, explicit permissions MUST match (no role bypass).
// - Read permissions (e.g. custody.view) NEVER grant write permissions (e.g. custody.create).
func HasAnyPermission(admin *domain.Admin, requiredPerms ...string) bool {
	if admin == nil {
		return false
	}
	if len(requiredPerms) == 0 {
		return true
	}

	role := strings.TrimSpace(admin.Role)
	if role == "" && admin.RoleObj != nil {
		role = strings.TrimSpace(admin.RoleObj.Name)
	}
	if isExecutiveRole(role) {
		return true
	}
	if admin.RoleObj != nil && isExecutiveRole(admin.RoleObj.Name) {
		return true
	}

	// Collect effective permissions from admin record (and role fallback only when unconfigured)
	perms := parsePermissions(admin.Permissions)
	if !admin.PermissionsConfigured && len(perms) == 0 && admin.RoleObj != nil {
		perms = parsePermissions(admin.RoleObj.Permissions)
	}

	// Wildcard '*' grants access only when unconfigured or sole explicit permission
	for _, p := range perms {
		if strings.TrimSpace(p) == "*" {
			if !admin.PermissionsConfigured || len(perms) == 1 {
				return true
			}
		}
	}

	// Exact permission match
	for _, req := range requiredPerms {
		reqLower := strings.ToLower(strings.TrimSpace(req))
		if reqLower == "" {
			continue
		}
		for _, p := range perms {
			if strings.ToLower(strings.TrimSpace(p)) == reqLower {
				return true
			}
		}
	}

	return false
}

// ResolveAuthContext loads the admin from DB and computes executive & branch isolation scope.
func ResolveAuthContext(ctx context.Context, adminRepo repository.AdminRepository, adminID uuid.UUID, clientIP string) (*AuthContext, error) {
	admin, err := adminRepo.FindByID(ctx, adminID)
	if err != nil || admin == nil {
		return nil, err
	}

	role := strings.TrimSpace(admin.Role)
	if role == "" && admin.RoleObj != nil {
		role = strings.TrimSpace(admin.RoleObj.Name)
	}

	exec := isExecutiveRole(role) || (admin.RoleObj != nil && isExecutiveRole(admin.RoleObj.Name))
	var branch *uuid.UUID
	if !exec {
		if admin.BranchID == nil || *admin.BranchID == uuid.Nil {
			return nil, errors.New("branch scope required for non-executive MCP access")
		}
		b := *admin.BranchID
		branch = &b
	}

	return &AuthContext{
		Admin:           admin,
		Role:            role,
		IsExecutive:     exec,
		EffectiveBranch: branch,
		ClientIP:        clientIP,
	}, nil
}

// MaskNationalID hides middle digits of national/iqama IDs before sending to external AI.
func MaskNationalID(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) <= 6 {
		return s
	}
	return s[:3] + strings.Repeat("*", len(s)-6) + s[len(s)-3:]
}
