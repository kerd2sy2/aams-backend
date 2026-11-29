package mcp

import (
	_ "embed"
	"net/http"
	"time"

	"delivery-backend/internal/modules/work"
	"delivery-backend/internal/repository"
	"delivery-backend/internal/service"
	"delivery-backend/pkg/config"
	"delivery-backend/pkg/middleware"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

//go:embed assets/icon.png
var aamsIconPNG []byte

type Module struct {
	Handler *Handler
}

func NewModule(db *gorm.DB, cfg *config.Config, adminRepo repository.AdminRepository, auditSvc service.AuditService, workSvc work.WorkService) *Module {
	return &Module{
		Handler: NewHandler(db, cfg, adminRepo, auditSvc, workSvc),
	}
}

func serveAAMSIcon(c *gin.Context) {
	c.Header("Cache-Control", "public, max-age=86400")
	c.Data(http.StatusOK, "image/png", aamsIconPNG)
}

// RegisterRoutes mounts the OAuth 2.0 discovery/auth routes and the Streamable HTTP MCP endpoint
// inside an isolated Bulkhead + Timeout group without touching any existing /api/v1 routes.
func (m *Module) RegisterRoutes(r *gin.Engine) {
	// Brand icon & favicon for Gemini / browser OAuth & MCP app card
	r.GET("/favicon.ico", serveAAMSIcon)
	r.GET("/icon.png", serveAAMSIcon)
	r.GET("/apple-touch-icon.png", serveAAMSIcon)

	// OAuth 2.0 Discovery Metadata (RFC 9728 & RFC 8414)
	r.GET("/.well-known/oauth-protected-resource", m.Handler.HandleProtectedResourceMetadata)
	r.GET("/.well-known/oauth-protected-resource/mcp/v1", m.Handler.HandleProtectedResourceMetadata)
	r.GET("/.well-known/oauth-authorization-server", m.Handler.HandleAuthServerMetadata)

	// OAuth 2.0 Authorization, Token, and Dynamic Client Registration (RFC 7591)
	oauthGroup := r.Group("/oauth")
	oauthGroup.Use(
		middleware.ModuleIsolationMiddleware("mcp_oauth"),
		middleware.ModuleTimeoutMiddleware(15*time.Second),
	)
	{
		oauthGroup.POST("/register", middleware.StrictLoginLimiter(), m.Handler.HandleDynamicClientRegistration)
		oauthGroup.GET("/authorize", m.Handler.HandleAuthorizeGET)
		oauthGroup.POST("/authorize", middleware.StrictLoginLimiter(), m.Handler.HandleAuthorizePOST)
		oauthGroup.POST("/token", middleware.RefreshTokenLimiter(), m.Handler.HandleToken)
	}

	// MCP Streamable HTTP Endpoint (/mcp/v1)
	mcpGroup := r.Group("/mcp")
	mcpGroup.Use(
		middleware.ModuleIsolationMiddleware("mcp"),
		middleware.ModuleTimeoutMiddleware(15*time.Second),
	)
	{
		mcpGroup.POST("/v1", m.Handler.HandleMCPPost)
		mcpGroup.GET("/v1", m.Handler.HandleMCPGet)
		mcpGroup.DELETE("/v1", m.Handler.HandleMCPDelete)
	}
}
