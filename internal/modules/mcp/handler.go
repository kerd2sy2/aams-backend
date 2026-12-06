package mcp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"delivery-backend/internal/modules/work"
	"delivery-backend/internal/repository"
	"delivery-backend/internal/service"
	"delivery-backend/pkg/config"
	"delivery-backend/pkg/jwt"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Handler struct {
	db        *gorm.DB
	cfg       *config.Config
	adminRepo repository.AdminRepository
	auditSvc  service.AuditService
	workSvc   work.WorkService
	oauth     *oauthStore
	tools     []ToolSpec
	toolIndex map[string]ToolSpec
}

func NewHandler(db *gorm.DB, cfg *config.Config, adminRepo repository.AdminRepository, auditSvc service.AuditService, workSvc work.WorkService) *Handler {
	h := &Handler{
		db:        db,
		cfg:       cfg,
		adminRepo: adminRepo,
		auditSvc:  auditSvc,
		workSvc:   workSvc,
		oauth:     newOAuthStore(),
		toolIndex: make(map[string]ToolSpec),
	}
	h.tools = append(h.buildTools(), h.buildAnalyticsTools()...)
	h.tools = append(h.tools, h.buildOperationsTools()...)
	for _, t := range h.tools {
		h.toolIndex[t.Definition.Name] = t
	}
	return h
}

func (h *Handler) sendUnauthorized(c *gin.Context, msg string) {
	metaURL := h.baseURL(c) + "/.well-known/oauth-protected-resource/mcp/v1"
	c.Header("WWW-Authenticate", fmt.Sprintf(`Bearer resource_metadata="%s"`, metaURL))
	c.JSON(http.StatusUnauthorized, gin.H{
		"error":             "unauthorized",
		"error_description": msg,
	})
}

func (h *Handler) authenticateRequest(c *gin.Context) (*AuthContext, bool) {
	authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
	if !strings.HasPrefix(authHeader, "Bearer ") {
		h.sendUnauthorized(c, "Missing Bearer token")
		return nil, false
	}
	tokenStr := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	if tokenStr == "" {
		h.sendUnauthorized(c, "Empty Bearer token")
		return nil, false
	}

	claims, err := jwt.ValidateToken(tokenStr, mcpAccessSecret(h.cfg.JWTSecret))
	if err != nil {
		claims, err = jwt.ValidateToken(tokenStr, h.cfg.JWTSecret)
	}
	if err != nil {
		h.sendUnauthorized(c, "Invalid or expired Bearer token")
		return nil, false
	}
	if claims.TokenType == "refresh" {
		h.sendUnauthorized(c, "Refresh tokens cannot be used as Bearer tokens")
		return nil, false
	}

	authCtx, err := ResolveAuthContext(c.Request.Context(), h.adminRepo, claims.AdminID, c.ClientIP())
	if err != nil || authCtx == nil {
		h.sendUnauthorized(c, "Admin/Supervisor account required for MCP access")
		return nil, false
	}

	if authCtx.Admin != nil && authCtx.Admin.PasswordChangedAt != nil && !authCtx.Admin.PasswordChangedAt.IsZero() {
		if claims.IssuedAt == nil || claims.IssuedAt.Before(authCtx.Admin.PasswordChangedAt.Add(-2*time.Second)) {
			h.sendUnauthorized(c, "Token revoked by password change")
			return nil, false
		}
	}

	return authCtx, true
}

// HandleMCPPost implements the MCP Streamable HTTP single-endpoint JSON-RPC 2.0 handler.
func (h *Handler) HandleMCPPost(c *gin.Context) {
	authCtx, ok := h.authenticateRequest(c)
	if !ok {
		return
	}

	var req JSONRPCRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, JSONRPCResponse{
			JSONRPC: "2.0",
			Error:   &JSONRPCError{Code: ErrCodeParseError, Message: "Invalid JSON-RPC payload"},
		})
		return
	}
	if req.JSONRPC == "" {
		req.JSONRPC = "2.0"
	}

	// JSON-RPC notifications (no id) return 202 Accepted
	if len(req.ID) == 0 || string(req.ID) == "null" {
		if req.Method == "notifications/initialized" || strings.HasPrefix(req.Method, "notifications/") {
			c.Status(http.StatusAccepted)
			return
		}
	}

	switch req.Method {
	case "initialize":
		c.JSON(http.StatusOK, JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]interface{}{
				"protocolVersion": MCPProtocolVersion,
				"capabilities": map[string]interface{}{
					"tools": map[string]interface{}{
						"listChanged": false,
					},
				},
				"serverInfo": map[string]interface{}{
					"name":    "AAMS أبرار",
					"title":   "أبرار AAMS — نظام إدارة التشغيل والأسطول",
					"version": MCPServerVersion,
					"icons": []map[string]interface{}{
						{
							"src":      h.baseURL(c) + "/icon.png",
							"mimeType": "image/png",
						},
					},
				},
				"instructions": "اسم هذا النظام هو «أبرار» أو «ابرار» أو «AAMS» (نظام أبرار AAMS لإدارة التشغيل والأسطول والمناديب). كلما ذكر المستخدم كلمة «أبرار» أو «ابرار» أو «AAMS» أو سأل عن المناديب أو الدبابات أو الطلبات أو الغيابات أو السلف أو العهدة أو تغيير الزيت، فإنه يقصد هذا النظام ويجب استخدام أدواته مباشرة. جميع الأدوات مقيدة بصلاحيات وفرع المستخدم المسجّل ومسجلة في سجل التدقيق. يُمنع منعاً باتاً تخمين أو اختراع أي رقم طلبات أو يوم غياب. عند السؤال عن أيام غياب مندوب أو عدد طلباته في يوم محدد أو فترة محددة، استخدم أداة get_employee_daily_activity دائماً لقراءة السجل اليومي الدقيق. وعند السؤال عن إجمالي طلبات مندوب حتى الآن، اعرض دائماً أرقام الشهر الحالي (performance_this_month) كرقم رئيسي مطابق للوحة التحكم. عند إدخال يوميات عمل يدوية (طلبات وبنزين وكيلوهات) باستخدام save_manual_work_entries، احفظ اليوم الذي يذكره المستخدم ثم اعرض تأكيداً مختصراً واسأله فوراً عن اليوم التالي (next_suggested_date، مثلاً: تمام تم حفظ يوم 20، يوم 21 كام؟) لتسهيل الإملاء السريع المتتالي. إذا تطابق أكثر من موظف أو دباب، اعرض الخيارات للمستخدم قبل التنفيذ ولا تخمّن.",
			},
		})
		return

	case "ping":
		c.JSON(http.StatusOK, JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]interface{}{},
		})
		return

	case "tools/list":
		// Dynamically filter tools to ONLY those the authenticated user has explicit RBAC permission for.
		visibleTools := make([]ToolDefinition, 0, len(h.tools))
		for _, spec := range h.tools {
			if HasAnyPermission(authCtx.Admin, spec.RequiredPermissions...) {
				visibleTools = append(visibleTools, spec.Definition)
			}
		}
		c.JSON(http.StatusOK, JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]interface{}{
				"tools": visibleTools,
			},
		})
		return

	case "tools/call":
		var params ToolCallParams
		if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.Name) == "" {
			c.JSON(http.StatusOK, JSONRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &JSONRPCError{Code: ErrCodeInvalidParams, Message: "Invalid tool call params"},
			})
			return
		}

		spec, exists := h.toolIndex[params.Name]
		if !exists {
			c.JSON(http.StatusOK, JSONRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &JSONRPCError{Code: ErrCodeMethodNotFound, Message: fmt.Sprintf("Unknown tool: %s", params.Name)},
			})
			return
		}

		// Defense-in-depth RBAC check on every single tool invocation
		if !HasAnyPermission(authCtx.Admin, spec.RequiredPermissions...) {
			if h.auditSvc != nil {
				_ = h.auditSvc.LogAction(
					c.Request.Context(),
					authCtx.Admin.Name,
					"MCP_TOOL_DENIED",
					fmt.Sprintf("رُفض استدعاء أداة MCP [%s] لعدم وجود الصلاحية المطلوبة (%s)", params.Name, strings.Join(spec.RequiredPermissions, ",")),
					authCtx.ClientIP,
					authCtx.Admin.BranchID,
				)
			}
			c.JSON(http.StatusOK, JSONRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: ToolCallResult{
					IsError: true,
					Content: []ToolContent{{
						Type: "text",
						Text: fmt.Sprintf("غير مصرح: حسابك (%s) لا يملك الصلاحية المطلوبة لتنفيذ الأداة '%s'.", authCtx.Role, params.Name),
					}},
				},
			})
			return
		}

		data, err := spec.Handler(c.Request.Context(), authCtx, params.Arguments)
		if err != nil {
			c.JSON(http.StatusOK, JSONRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: ToolCallResult{
					IsError: true,
					Content: []ToolContent{{
						Type: "text",
						Text: fmt.Sprintf("خطأ أثناء تنفيذ %s: %v", params.Name, err),
					}},
				},
			})
			return
		}

		if h.auditSvc != nil {
			_ = h.auditSvc.LogAction(
				c.Request.Context(),
				authCtx.Admin.Name,
				"MCP_TOOL_CALL",
				fmt.Sprintf("استدعاء أداة MCP [%s] (%s)", params.Name, spec.ActionType),
				authCtx.ClientIP,
				authCtx.Admin.BranchID,
			)
		}

		prettyJSON, _ := json.MarshalIndent(data, "", "  ")
		c.JSON(http.StatusOK, JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: ToolCallResult{
				Content: []ToolContent{{
					Type: "text",
					Text: string(prettyJSON),
				}},
			},
		})
		return

	default:
		c.JSON(http.StatusOK, JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &JSONRPCError{Code: ErrCodeMethodNotFound, Message: fmt.Sprintf("Method not supported: %s", req.Method)},
		})
	}
}

// HandleMCPGet returns 405 per Streamable HTTP spec when server-initiated SSE stream is not offered.
func (h *Handler) HandleMCPGet(c *gin.Context) {
	c.Header("Allow", "POST, DELETE, OPTIONS")
	c.JSON(http.StatusMethodNotAllowed, gin.H{
		"error": "Streamable HTTP MCP endpoint accepts POST JSON-RPC requests",
	})
}

// HandleMCPDelete handles optional session termination cleanly.
func (h *Handler) HandleMCPDelete(c *gin.Context) {
	if _, ok := h.authenticateRequest(c); !ok {
		return
	}
	c.Status(http.StatusOK)
}
