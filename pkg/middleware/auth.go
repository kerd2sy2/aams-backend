package middleware

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"delivery-backend/internal/domain"
	"delivery-backend/internal/repository"
	"delivery-backend/pkg/jwt"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type cachedAuthSession struct {
	adminID               uuid.UUID
	employeeID            *uuid.UUID
	email                 string
	name                  string
	role                  string
	roleID                *uuid.UUID
	branchID              *uuid.UUID
	mustChangePassword    bool
	passwordChangedAt     *time.Time
	permissionsConfigured bool
	admin                 *domain.Admin
	employee              *domain.Employee
	isEmployee            bool
	epoch                 uint64
	cachedAt              time.Time
}

var (
	authSessionCache sync.Map
	authLookupLocks  [64]sync.Mutex
	authCacheTTL     = 5 * time.Minute
	authCacheEpoch   atomic.Uint64
)

func init() {
	// Background janitor to sweep stale auth cache entries every 5 minutes
	go func() {
		for {
			time.Sleep(5 * time.Minute)
			now := time.Now()
			authSessionCache.Range(func(key, value interface{}) bool {
				if session, ok := value.(*cachedAuthSession); ok {
					if now.Sub(session.cachedAt) > 5*time.Minute {
						authSessionCache.Delete(key)
					}
				}
				return true
			})
		}
	}()
}

// InvalidateAuthCache clears a user's cached auth session immediately (including any linked admin/employee session)
func InvalidateAuthCache(id uuid.UUID) {
	authSessionCache.Delete(id)
	authSessionCache.Range(func(key, value interface{}) bool {
		if sess, ok := value.(*cachedAuthSession); ok {
			if sess.employeeID != nil && *sess.employeeID == id {
				authSessionCache.Delete(key)
			}
		}
		return true
	})
}

// InvalidateAllAuthCache clears all cached auth sessions (e.g. after role permission updates).
func InvalidateAllAuthCache() {
	authCacheEpoch.Add(1)
	authSessionCache.Range(func(key, _ interface{}) bool {
		authSessionCache.Delete(key)
		return true
	})
}

func isTokenRevokedByPasswordChange(claims *jwt.Claims, passwordChangedAt *time.Time) bool {
	if passwordChangedAt == nil || passwordChangedAt.IsZero() {
		return false
	}
	if claims == nil || claims.IssuedAt == nil {
		return true
	}
	return claims.IssuedAt.Before(passwordChangedAt.Add(-2 * time.Second))
}

func AuthMiddleware(secret string, adminRepo repository.AdminRepository, empRepo repository.EmployeeRepository) gin.HandlerFunc {
	return func(c *gin.Context) {
		var tokenStr string
		authHeader := c.GetHeader("Authorization")
		if authHeader != "" {
			parts := strings.Split(authHeader, " ")
			if len(parts) == 2 && parts[0] == "Bearer" {
				tokenStr = parts[1]
			}
		}
		// Security: Restrict query parameter tokens exclusively to GET/HEAD media streaming endpoints
		// where browser/native video players cannot supply custom Authorization headers.
		if tokenStr == "" {
			reqPath := c.Request.URL.Path
			isReadMethod := c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead
			isMediaStreamPath := isReadMethod && strings.HasSuffix(reqPath, "/stream")

			if isMediaStreamPath {
				tokenStr = c.Query("token")
				// Redact token from URL query string so downstream loggers do not leak sensitive JWTs
				if tokenStr != "" && c.Request.URL != nil && c.Request.URL.RawQuery != "" {
					q := c.Request.URL.Query()
					if q.Has("token") {
						q.Set("token", "[REDACTED]")
						c.Request.URL.RawQuery = q.Encode()
					}
				}
			}
		}

		if tokenStr == "" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error": "لم يتم التوفير رمز المصادقة (Missing Authorization Token)",
			})
			c.Abort()
			return
		}

		claims, err := jwt.ValidateToken(tokenStr, secret)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error": "جلسة الدخول منتهية أو غير صالحة (Invalid or Expired Token)",
			})
			c.Abort()
			return
		}
		if claims.TokenType == "refresh" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error": "لا يمكن استخدام رمز التحديث للمصادقة المباشرة",
			})
			c.Abort()
			return
		}

		currentEpoch := authCacheEpoch.Load()
		// Fast path: Check in-memory session cache to avoid hammering PostgreSQL on every request
		if val, ok := authSessionCache.Load(claims.AdminID); ok {
			if sess, ok := val.(*cachedAuthSession); ok && sess.epoch == currentEpoch && time.Since(sess.cachedAt) < authCacheTTL {
				if isTokenRevokedByPasswordChange(claims, sess.passwordChangedAt) {
					c.JSON(http.StatusUnauthorized, gin.H{
						"error": "تم تغيير كلمة المرور، يرجى تسجيل الدخول مرة أخرى",
					})
					c.Abort()
					return
				}
				applyAuthSessionToContext(c, sess)
				c.Next()
				return
			}
		}

		// Slow path: per-user lock avoids cache stampede when parallel requests arrive right after login or expiry
		lockIdx := claims.AdminID[0] & 63
		authLookupLocks[lockIdx].Lock()

		// Double-check cache after acquiring lock
		if val, ok := authSessionCache.Load(claims.AdminID); ok {
			if sess, ok := val.(*cachedAuthSession); ok && sess.epoch == currentEpoch && time.Since(sess.cachedAt) < authCacheTTL {
				authLookupLocks[lockIdx].Unlock()
				if isTokenRevokedByPasswordChange(claims, sess.passwordChangedAt) {
					c.JSON(http.StatusUnauthorized, gin.H{
						"error": "تم تغيير كلمة المرور، يرجى تسجيل الدخول مرة أخرى",
					})
					c.Abort()
					return
				}
				applyAuthSessionToContext(c, sess)
				c.Next()
				return
			}
		}

		// Resolve user from database using request context with resilient 10-second timeout
		dbCtx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)

		// 1. Try finding Admin from DB
		admin, err := adminRepo.FindByID(dbCtx, claims.AdminID)
		if err == nil && admin != nil {
			roleName := admin.Role
			if roleName == "" && admin.RoleObj != nil {
				roleName = admin.RoleObj.Name
			}
			effectiveBranchID := admin.BranchID
			effectivePasswordChangedAt := admin.PasswordChangedAt
			var linkedEmpForSession *domain.Employee
			if admin.EmployeeID != nil && empRepo != nil {
				if linkedEmp, empErr := empRepo.FindByID(dbCtx, *admin.EmployeeID); empErr == nil && linkedEmp != nil {
					linkedEmp.Barcode = ""
					linkedEmp.QRCode = ""
					linkedEmpForSession = linkedEmp
					if effectiveBranchID == nil && linkedEmp.BranchID != nil {
						effectiveBranchID = linkedEmp.BranchID
						admin.BranchID = linkedEmp.BranchID
						if admin.Branch == nil {
							admin.Branch = linkedEmp.Branch
						}
					}
					if linkedEmp.PasswordChangedAt != nil && !linkedEmp.PasswordChangedAt.IsZero() {
						if effectivePasswordChangedAt == nil || linkedEmp.PasswordChangedAt.After(*effectivePasswordChangedAt) {
							effectivePasswordChangedAt = linkedEmp.PasswordChangedAt
						}
					}
				}
			}
			if effectiveBranchID == nil && claims.BranchID != nil && *claims.BranchID != uuid.Nil {
				effectiveBranchID = claims.BranchID
			}
			cancel()

			sess := &cachedAuthSession{
				adminID:               claims.AdminID,
				employeeID:            admin.EmployeeID,
				email:                 claims.Email,
				name:                  admin.Name,
				role:                  roleName,
				roleID:                admin.RoleID,
				branchID:              effectiveBranchID,
				mustChangePassword:    admin.MustChangePassword,
				passwordChangedAt:     effectivePasswordChangedAt,
				permissionsConfigured: admin.PermissionsConfigured,
				admin:                 admin,
				employee:              linkedEmpForSession,
				isEmployee:            false,
				epoch:                 currentEpoch,
				cachedAt:              time.Now(),
			}
			authSessionCache.Store(claims.AdminID, sess)
			authLookupLocks[lockIdx].Unlock()

			if isTokenRevokedByPasswordChange(claims, sess.passwordChangedAt) {
				c.JSON(http.StatusUnauthorized, gin.H{
					"error": "تم تغيير كلمة المرور، يرجى تسجيل الدخول مرة أخرى",
				})
				c.Abort()
				return
			}

			applyAuthSessionToContext(c, sess)
			c.Next()
			return
		}

		// 2. Try finding Employee (Delegate) from DB
		if empRepo != nil {
			emp, empErr := empRepo.FindByID(dbCtx, claims.AdminID)
			if empErr == nil && emp != nil {
				// Trim bulky blobs from cached struct so 5,000 sessions occupy minimal RAM
				emp.Barcode = ""
				emp.QRCode = ""

				empRole := strings.TrimSpace(emp.JobRole)
				if empRole == "" {
					if emp.RoleName != "" {
						empRole = strings.TrimSpace(emp.RoleName)
					} else {
						empRole = "DRIVER"
					}
				}

				// Check if there is an Admin explicitly linked to this Employee (strictly by EmployeeID — never by mutable Phone!)
				var linkedAdmin *domain.Admin
				if adminRepo != nil {
					linkedAdmin, _ = adminRepo.FindByEmployeeID(dbCtx, emp.ID)
				}

				effectiveBranchID := emp.BranchID
				effectiveBranch := emp.Branch
				if effectiveBranchID == nil && linkedAdmin != nil && linkedAdmin.BranchID != nil {
					effectiveBranchID = linkedAdmin.BranchID
					effectiveBranch = linkedAdmin.Branch
					emp.BranchID = effectiveBranchID
					if emp.Branch == nil {
						emp.Branch = effectiveBranch
					}
				}
				if effectiveBranchID == nil && claims.BranchID != nil && *claims.BranchID != uuid.Nil {
					effectiveBranchID = claims.BranchID
				}

				effectivePermissions := emp.Permissions
				permissionsConfigured := emp.Permissions != ""
				if linkedAdmin != nil {
					effectivePermissions = linkedAdmin.Permissions
					permissionsConfigured = linkedAdmin.PermissionsConfigured
					if linkedAdmin.Role != "" {
						empRole = linkedAdmin.Role
					}
				}
				if !permissionsConfigured && effectivePermissions == "" && emp.RoleObj != nil && emp.RoleObj.Permissions != "" {
					effectivePermissions = emp.RoleObj.Permissions
				}

				syntheticAdmin := &domain.Admin{
					ID:                    emp.ID,
					Name:                  emp.Name,
					Phone:                 emp.Phone,
					Role:                  empRole,
					RoleID:                emp.RoleID,
					RoleObj:               emp.RoleObj,
					BranchID:              effectiveBranchID,
					Branch:                effectiveBranch,
					Permissions:           effectivePermissions,
					PermissionsConfigured: permissionsConfigured,
					MustChangePassword:    emp.MustChangePassword,
				}
				if linkedAdmin != nil && linkedAdmin.RoleObj != nil && syntheticAdmin.RoleObj == nil {
					syntheticAdmin.RoleObj = linkedAdmin.RoleObj
				}
				cancel()

				sess := &cachedAuthSession{
					adminID:               claims.AdminID,
					employeeID:            &claims.AdminID,
					email:                 claims.Email,
					name:                  emp.Name,
					role:                  empRole,
					roleID:                emp.RoleID,
					branchID:              effectiveBranchID,
					mustChangePassword:    emp.MustChangePassword,
					passwordChangedAt:     emp.PasswordChangedAt,
					permissionsConfigured: permissionsConfigured,
					admin:                 syntheticAdmin,
					employee:              emp,
					isEmployee:            true,
					epoch:                 currentEpoch,
					cachedAt:              time.Now(),
				}
				authSessionCache.Store(claims.AdminID, sess)
				authLookupLocks[lockIdx].Unlock()

				if isTokenRevokedByPasswordChange(claims, sess.passwordChangedAt) {
					c.JSON(http.StatusUnauthorized, gin.H{
						"error": "تم تغيير كلمة المرور، يرجى تسجيل الدخول مرة أخرى",
					})
					c.Abort()
					return
				}

				applyAuthSessionToContext(c, sess)
				c.Next()
				return
			}
		}
		cancel()
		authLookupLocks[lockIdx].Unlock()

		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "المستخدم غير موجود",
		})
		c.Abort()
	}
}

func applyAuthSessionToContext(c *gin.Context, sess *cachedAuthSession) {
	c.Set("admin_id", sess.adminID)
	if sess.employeeID != nil {
		c.Set("employee_id", *sess.employeeID)
	}
	c.Set("admin_email", sess.email)
	c.Set("admin_name", sess.name)
	c.Set("admin_role", sess.role)
	c.Set("admin_role_id", sess.roleID)
	c.Set("branch_id", sess.branchID)
	c.Set("must_change_password", sess.mustChangePassword)
	c.Set("permissions_configured", sess.permissionsConfigured)
	c.Set("admin", sess.admin)
	c.Set("is_employee", sess.isEmployee)
	if sess.employee != nil {
		c.Set("employee", sess.employee)
	}
}

