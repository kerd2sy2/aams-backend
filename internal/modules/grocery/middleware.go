package grocery

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"delivery-backend/internal/domain"
)

// Default authorized employee ID for Supervisor Ibrahim (grants access even before manual role config).
const defaultGroceryOwnerEmployeeID = "3535e257-a826-4421-9537-e4d1728780f2"

func parsePerms(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	var list []string
	if err := json.Unmarshal([]byte(trimmed), &list); err == nil {
		return list
	}
	parts := strings.Split(trimmed, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func hasAnyPerm(perms []string, targets ...string) bool {
	if len(perms) == 1 && strings.TrimSpace(perms[0]) == "*" {
		return true
	}
	for _, p := range perms {
		norm := strings.ToLower(strings.TrimSpace(p))
		for _, t := range targets {
			if norm == strings.ToLower(t) {
				return true
			}
		}
	}
	return false
}

func isExecutive(role string) bool {
	switch strings.ToUpper(strings.TrimSpace(role)) {
	case "SUPER_ADMIN", "SUPERADMIN", "OWNER", "GENERAL_MANAGER":
		return true
	default:
		return false
	}
}

// RequireGroceryPermission enforces explicit grocery.access / grocery.manage permissions
// for BOTH Supervisors/Admins AND Mandobs/Employees (with no generic SUPERVISOR/ADMIN fallback).
func RequireGroceryPermission(requireManage bool) gin.HandlerFunc {
	allowed := []string{"grocery.access", "grocery.manage", "apps.grocery"}
	if requireManage {
		allowed = []string{"grocery.manage"}
	}

	return func(c *gin.Context) {
		if isExecutive(c.GetString("admin_role")) {
			c.Next()
			return
		}

		// Check Admin context (Supervisors / Dashboard users)
		if adminVal, ok := c.Get("admin"); ok && adminVal != nil {
			if admin, ok := adminVal.(*domain.Admin); ok && admin != nil {
				if isExecutive(admin.Role) || (admin.RoleObj != nil && isExecutive(admin.RoleObj.Name)) {
					c.Next()
					return
				}
				if admin.EmployeeID != nil && strings.EqualFold(admin.EmployeeID.String(), defaultGroceryOwnerEmployeeID) {
					c.Next()
					return
				}
				if hasAnyPerm(parsePerms(admin.Permissions), allowed...) {
					c.Next()
					return
				}
				if admin.RoleObj != nil && hasAnyPerm(parsePerms(admin.RoleObj.Permissions), allowed...) {
					c.Next()
					return
				}
			}
		}

		// Check Employee context (Supervisors & Mandobs/Drivers)
		if empVal, ok := c.Get("employee"); ok && empVal != nil {
			if emp, ok := empVal.(*domain.Employee); ok && emp != nil {
				if strings.EqualFold(emp.ID.String(), defaultGroceryOwnerEmployeeID) {
					c.Next()
					return
				}
				if hasAnyPerm(parsePerms(emp.Permissions), allowed...) {
					c.Next()
					return
				}
				if emp.RoleObj != nil && hasAnyPerm(parsePerms(emp.RoleObj.Permissions), allowed...) {
					c.Next()
					return
				}
			}
		}

		c.JSON(http.StatusForbidden, gin.H{
			"error": "غير مصرح بالوصول إلى حساب البقالة — يتطلب صلاحية البقالة",
		})
		c.Abort()
	}
}
