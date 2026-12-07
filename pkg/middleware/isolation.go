package middleware

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"runtime/debug"
	"sync"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/gin-gonic/gin"
)

// ModuleStatus represents the runtime bulkhead health of an isolated backend module.
type ModuleStatus struct {
	Name        string     `json:"name"`
	TitleAr     string     `json:"title_ar"`
	Status      string     `json:"status"` // "healthy" | "degraded"
	LastFaultAt *time.Time `json:"last_fault_at,omitempty"`
	LastError   string     `json:"last_error,omitempty"`
	FaultCount  int64      `json:"fault_count"`
}

var (
	isolationLogger  = slog.New(slog.NewJSONHandler(os.Stderr, nil))
	moduleRegistryMu sync.RWMutex
	moduleOrder      = []string{
		"auth",
		"employee",
		"fleet",
		"work",
		"hr_legal",
		"inventory",
		"custody",
		"target",
		"operation_video",
		"ticket",
		"system",
	}
	moduleStatuses = map[string]*ModuleStatus{
		"auth":            {Name: "auth", TitleAr: "المصادقة والصلاحيات", Status: "healthy"},
		"employee":        {Name: "employee", TitleAr: "شؤون الموظفين", Status: "healthy"},
		"fleet":           {Name: "fleet", TitleAr: "إدارة الأسطول والدبابات", Status: "healthy"},
		"work":            {Name: "work", TitleAr: "العمل والمناوبات", Status: "healthy"},
		"hr_legal":        {Name: "hr_legal", TitleAr: "الموارد البشرية والشؤون القانونية", Status: "healthy"},
		"inventory":       {Name: "inventory", TitleAr: "المستودع والمخزون", Status: "healthy"},
		"custody":         {Name: "custody", TitleAr: "العهدة والمصروفات", Status: "healthy"},
		"target":          {Name: "target", TitleAr: "التارجت والطلبات", Status: "healthy"},
		"operation_video": {Name: "operation_video", TitleAr: "فيديوهات التشغيل", Status: "healthy"},
		"ticket":          {Name: "ticket", TitleAr: "تذاكر الدعم الفني", Status: "healthy"},
		"system":          {Name: "system", TitleAr: "إعدادات النظام والتقارير", Status: "healthy"},
	}
)

func recordModuleFault(moduleName, errMsg string) {
	if len(errMsg) > 500 {
		errMsg = errMsg[:500]
	}
	now := time.Now()

	moduleRegistryMu.Lock()
	defer moduleRegistryMu.Unlock()

	st, exists := moduleStatuses[moduleName]
	if !exists {
		st = &ModuleStatus{
			Name:    moduleName,
			TitleAr: moduleName,
		}
		moduleStatuses[moduleName] = st
		moduleOrder = append(moduleOrder, moduleName)
	}
	st.Status = "degraded"
	st.LastFaultAt = &now
	st.LastError = errMsg
	st.FaultCount++
}

// GetModulesHealth returns a snapshot of every isolated module's health status.
func GetModulesHealth() []ModuleStatus {
	return getModulesHealthSnapshot(true)
}

// GetPublicModulesHealth returns a sanitized snapshot of module statuses without internal panic details.
func GetPublicModulesHealth() []ModuleStatus {
	return getModulesHealthSnapshot(false)
}

func getModulesHealthSnapshot(includeErrors bool) []ModuleStatus {
	moduleRegistryMu.RLock()
	defer moduleRegistryMu.RUnlock()

	out := make([]ModuleStatus, 0, len(moduleOrder))
	for _, name := range moduleOrder {
		if st, ok := moduleStatuses[name]; ok {
			copySt := *st
			if !includeErrors {
				copySt.LastError = ""
			}
			if st.LastFaultAt != nil {
				t := *st.LastFaultAt
				copySt.LastFaultAt = &t
			}
			out = append(out, copySt)
		}
	}
	return out
}

// ModuleIsolationMiddleware implements the Bulkhead Fault-Isolation pattern per bounded context.
// If any handler or service inside the module panics, ONLY that module's request returns a
// localized 503 MODULE_UNAVAILABLE payload while the Go process and all sibling modules continue
// serving traffic at 100% capacity.
func ModuleIsolationMiddleware(moduleName string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set("active_module", moduleName)

		defer func() {
			if rec := recover(); rec != nil {
				stack := string(debug.Stack())
				requestID := c.GetString("request_id")
				if requestID == "" {
					requestID = c.GetHeader("X-Request-ID")
				}
				method := ""
				reqPath := ""
				if c.Request != nil {
					method = c.Request.Method
					if c.Request.URL != nil {
						reqPath = c.Request.URL.Path
					}
				}
				isolationLogger.Error("module panic recovered",
					slog.String("module", moduleName),
					slog.String("request_id", requestID),
					slog.String("method", method),
					slog.String("path", reqPath),
					slog.String("panic", fmt.Sprintf("%v", rec)),
					slog.String("stack", stack),
				)
				recordModuleFault(moduleName, fmt.Sprintf("%v", rec))

				if sentry.CurrentHub().Client() != nil {
					hub := sentry.CurrentHub().Clone()
					hub.ConfigureScope(func(scope *sentry.Scope) {
						scope.SetTag("module", moduleName)
						if requestID != "" {
							scope.SetTag("request_id", requestID)
						}
						if reqPath != "" {
							scope.SetTag("path", reqPath)
						}
						if method != "" {
							scope.SetTag("method", method)
						}
						if c.Request != nil {
							scope.SetRequest(c.Request)
						}
					})
					hub.Recover(rec)
				}

				if !c.Writer.Written() {
					c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
						"error":     "MODULE_UNAVAILABLE",
						"module":    moduleName,
						"message":   fmt.Sprintf("حدث خطأ مؤقت في خدمة (%s)، باقي خدمات النظام تعمل بشكل طبيعي. يرجى المحاولة مرة أخرى.", moduleName),
						"retryable": true,
					})
				} else {
					c.Abort()
				}
			}
		}()

		c.Next()
	}
}

// ModuleTimeoutMiddleware attaches a bounded context.WithTimeout to every request entering a module
// so that a slow database query or external call in one module never exhausts server goroutines.
func ModuleTimeoutMiddleware(timeout time.Duration) gin.HandlerFunc {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), timeout)
		defer cancel()

		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}
