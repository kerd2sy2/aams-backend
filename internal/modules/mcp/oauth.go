package mcp

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"delivery-backend/internal/domain"
	"delivery-backend/pkg/jwt"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type oauthClient struct {
	ClientID     string
	ClientSecret string
	ClientName   string
	RedirectURIs []string
	CreatedAt    time.Time
}

type oauthAuthCode struct {
	Code                string
	ClientID            string
	RedirectURI         string
	CodeChallenge       string
	CodeChallengeMethod string
	AdminID             uuid.UUID
	Scope               string
	ExpiresAt           time.Time
}

type oauthStore struct {
	mu      sync.RWMutex
	clients map[string]*oauthClient
	codes   map[string]*oauthAuthCode
}

func newOAuthStore() *oauthStore {
	s := &oauthStore{
		clients: make(map[string]*oauthClient),
		codes:   make(map[string]*oauthAuthCode),
	}
	go s.cleanupLoop()
	return s
}

func (s *oauthStore) cleanupLoop() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		now := time.Now()
		s.mu.Lock()
		for k, v := range s.codes {
			if now.After(v.ExpiresAt) {
				delete(s.codes, k)
			}
		}
		s.mu.Unlock()
	}
}

func randomTokenHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (h *Handler) baseURL(c *gin.Context) string {
	scheme := "https"
	if proto := strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")); proto != "" {
		scheme = proto
	} else if c.Request.TLS == nil && strings.HasPrefix(c.Request.Host, "127.0.0.1") {
		scheme = "http"
	}
	host := strings.TrimSpace(c.Request.Host)
	if host == "" {
		host = "api.kerd2sy.com"
	}
	return fmt.Sprintf("%s://%s", scheme, host)
}

// isAllowedRedirectURI validates OAuth redirect URIs to prevent open redirect attacks.
func (h *Handler) isAllowedRedirectURI(clientID, rawURI string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURI))
	if err != nil || u.Host == "" {
		return false
	}

	// Check dynamically registered client redirect URIs first
	h.oauth.mu.RLock()
	cl, exists := h.oauth.clients[clientID]
	h.oauth.mu.RUnlock()
	if exists && cl != nil {
		for _, allowed := range cl.RedirectURIs {
			if allowed == rawURI {
				return true
			}
		}
	}

	// Allow trusted Google / Gemini / local dev OAuth redirect hosts
	host := strings.ToLower(u.Hostname())
	if u.Scheme == "https" {
		if host == "gemini.google.com" ||
			host == "vertexaisearch.cloud.google.com" ||
			strings.HasSuffix(host, ".google.com") ||
			strings.HasSuffix(host, ".googleusercontent.com") ||
			strings.HasSuffix(host, ".kerd2sy.com") {
			return true
		}
	}
	if u.Scheme == "http" && (host == "localhost" || host == "127.0.0.1") {
		return true
	}
	return false
}

// HandleProtectedResourceMetadata serves RFC 9728 OAuth Protected Resource Metadata.
func (h *Handler) HandleProtectedResourceMetadata(c *gin.Context) {
	base := h.baseURL(c)
	c.JSON(http.StatusOK, gin.H{
		"resource":                 base + "/mcp/v1",
		"authorization_servers":    []string{base},
		"bearer_methods_supported": []string{"header"},
		"scopes_supported":         []string{"mcp:read"},
		"resource_name":            "أبرار AAMS",
		"logo_uri":                 base + "/icon.png",
	})
}

// HandleAuthServerMetadata serves RFC 8414 OAuth 2.0 Authorization Server Metadata.
func (h *Handler) HandleAuthServerMetadata(c *gin.Context) {
	base := h.baseURL(c)
	c.JSON(http.StatusOK, gin.H{
		"issuer":                                base,
		"authorization_endpoint":                base + "/oauth/authorize",
		"token_endpoint":                        base + "/oauth/token",
		"registration_endpoint":                 base + "/oauth/register",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none", "client_secret_post", "client_secret_basic"},
		"scopes_supported":                      []string{"mcp:read"},
	})
}

// HandleDynamicClientRegistration serves RFC 7591 Dynamic Client Registration for Gemini/MCP clients.
func (h *Handler) HandleDynamicClientRegistration(c *gin.Context) {
	var req struct {
		ClientName   string   `json:"client_name"`
		RedirectURIs []string `json:"redirect_uris"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_client_metadata"})
		return
	}
	if len(req.RedirectURIs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_redirect_uri", "error_description": "redirect_uris is required"})
		return
	}
	for _, ruri := range req.RedirectURIs {
		u, err := url.Parse(ruri)
		if err != nil || (u.Scheme != "https" && u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1") {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_redirect_uri"})
			return
		}
	}

	clientID := "aams_mcp_" + randomTokenHex(12)
	clientSecret := randomTokenHex(24)
	name := strings.TrimSpace(req.ClientName)
	if name == "" {
		name = "MCP Client"
	}

	h.oauth.mu.Lock()
	h.oauth.clients[clientID] = &oauthClient{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		ClientName:   name,
		RedirectURIs: req.RedirectURIs,
		CreatedAt:    time.Now(),
	}
	h.oauth.mu.Unlock()

	c.JSON(http.StatusCreated, gin.H{
		"client_id":                  clientID,
		"client_secret":              clientSecret,
		"client_name":                name,
		"redirect_uris":              req.RedirectURIs,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
}

func setOAuthAuthorizeCSP(c *gin.Context) {
	c.Header("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: https:; connect-src 'self'; font-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self' https://oauth-redirect.googleusercontent.com https://vertexaisearch.cloud.google.com https://gemini.google.com https://*.google.com https://*.googleusercontent.com http://localhost:* http://127.0.0.1:*; frame-ancestors 'none'")
}

// HandleAuthorizeGET renders the Arabic AAMS Admin/Supervisor OAuth login & consent form.
func (h *Handler) HandleAuthorizeGET(c *gin.Context) {
	setOAuthAuthorizeCSP(c)
	clientID := strings.TrimSpace(c.Query("client_id"))
	redirectURI := strings.TrimSpace(c.Query("redirect_uri"))
	state := strings.TrimSpace(c.Query("state"))
	codeChallenge := strings.TrimSpace(c.Query("code_challenge"))
	codeChallengeMethod := strings.TrimSpace(c.Query("code_challenge_method"))
	scope := strings.TrimSpace(c.Query("scope"))
	if scope == "" {
		scope = "mcp:read"
	}

	if redirectURI == "" || !h.isAllowedRedirectURI(clientID, redirectURI) {
		c.String(http.StatusBadRequest, "Invalid or unauthorized redirect_uri")
		return
	}

	renderAuthorizeForm(c, http.StatusOK, "", clientID, redirectURI, state, codeChallenge, codeChallengeMethod, scope)
}

// HandleAuthorizePOST verifies AAMS Admin/Supervisor credentials and redirects back with an authorization code.
func (h *Handler) HandleAuthorizePOST(c *gin.Context) {
	setOAuthAuthorizeCSP(c)
	clientID := strings.TrimSpace(c.PostForm("client_id"))
	redirectURI := strings.TrimSpace(c.PostForm("redirect_uri"))
	state := strings.TrimSpace(c.PostForm("state"))
	codeChallenge := strings.TrimSpace(c.PostForm("code_challenge"))
	codeChallengeMethod := strings.TrimSpace(c.PostForm("code_challenge_method"))
	scope := strings.TrimSpace(c.PostForm("scope"))
	login := strings.TrimSpace(c.PostForm("login"))
	password := strings.TrimSpace(c.PostForm("password"))

	if redirectURI == "" || !h.isAllowedRedirectURI(clientID, redirectURI) {
		c.String(http.StatusBadRequest, "Invalid or unauthorized redirect_uri")
		return
	}

	if login == "" || password == "" {
		renderAuthorizeForm(c, http.StatusBadRequest, "يرجى إدخال اسم المستخدم أو الجوال وكلمة المرور", clientID, redirectURI, state, codeChallenge, codeChallengeMethod, scope)
		return
	}

	admin, err := h.findAdminByLogin(c.Request.Context(), login)
	if err != nil || admin == nil {
		renderAuthorizeForm(c, http.StatusUnauthorized, "بيانات الدخول غير صحيحة أو الحساب غير مصرح له بربط MCP (متاح لحسابات الإدارة والمشرفين فقط)", clientID, redirectURI, state, codeChallenge, codeChallengeMethod, scope)
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(strings.TrimSpace(admin.Password)), []byte(password)); err != nil {
		renderAuthorizeForm(c, http.StatusUnauthorized, "كلمة المرور غير صحيحة", clientID, redirectURI, state, codeChallenge, codeChallengeMethod, scope)
		return
	}

	code := randomTokenHex(24)
	h.oauth.mu.Lock()
	h.oauth.codes[code] = &oauthAuthCode{
		Code:                code,
		ClientID:            clientID,
		RedirectURI:         redirectURI,
		CodeChallenge:       codeChallenge,
		CodeChallengeMethod: codeChallengeMethod,
		AdminID:             admin.ID,
		Scope:               scope,
		ExpiresAt:           time.Now().Add(5 * time.Minute),
	}
	h.oauth.mu.Unlock()

	if h.auditSvc != nil {
		_ = h.auditSvc.LogAction(c.Request.Context(), admin.Name, "MCP_OAUTH_AUTHORIZE", fmt.Sprintf("تم تفويض ربط Gemini MCP (role=%s)", admin.Role), c.ClientIP(), admin.BranchID)
	}

	target, err := url.Parse(redirectURI)
	if err != nil {
		c.String(http.StatusBadRequest, "Invalid redirect_uri")
		return
	}
	q := target.Query()
	q.Set("code", code)
	if state != "" {
		q.Set("state", state)
	}
	target.RawQuery = q.Encode()
	c.Redirect(http.StatusFound, target.String())
}

// HandleToken exchanges an authorization code (with PKCE) or refresh token for an AAMS JWT access token.
func (h *Handler) HandleToken(c *gin.Context) {
	grantType := strings.TrimSpace(c.PostForm("grant_type"))
	if grantType == "" {
		var jsonBody map[string]string
		if err := c.ShouldBindJSON(&jsonBody); err == nil {
			grantType = strings.TrimSpace(jsonBody["grant_type"])
			if grantType == "authorization_code" {
				h.exchangeAuthCode(c, jsonBody["code"], jsonBody["redirect_uri"], jsonBody["code_verifier"])
				return
			}
			if grantType == "refresh_token" {
				h.exchangeRefreshToken(c, jsonBody["refresh_token"])
				return
			}
		}
	}

	switch grantType {
	case "authorization_code":
		h.exchangeAuthCode(c, c.PostForm("code"), c.PostForm("redirect_uri"), c.PostForm("code_verifier"))
	case "refresh_token":
		h.exchangeRefreshToken(c, c.PostForm("refresh_token"))
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported_grant_type"})
	}
}

func (h *Handler) exchangeAuthCode(c *gin.Context, code, redirectURI, codeVerifier string) {
	code = strings.TrimSpace(code)
	if code == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request", "error_description": "code is required"})
		return
	}

	h.oauth.mu.Lock()
	entry, ok := h.oauth.codes[code]
	if ok {
		delete(h.oauth.codes, code) // Single-use authorization code
	}
	h.oauth.mu.Unlock()

	if !ok || entry == nil || time.Now().After(entry.ExpiresAt) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_grant", "error_description": "authorization code expired or invalid"})
		return
	}
	if redirectURI != "" && entry.RedirectURI != strings.TrimSpace(redirectURI) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_grant", "error_description": "redirect_uri mismatch"})
		return
	}

	// Verify PKCE S256 if code_challenge was supplied
	if entry.CodeChallenge != "" {
		if strings.TrimSpace(codeVerifier) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_grant", "error_description": "code_verifier required"})
			return
		}
		sum := sha256.Sum256([]byte(codeVerifier))
		computed := base64.RawURLEncoding.EncodeToString(sum[:])
		if computed != entry.CodeChallenge {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_grant", "error_description": "invalid PKCE code_verifier"})
			return
		}
	}

	admin, err := h.adminRepo.FindByID(c.Request.Context(), entry.AdminID)
	if err != nil || admin == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid_grant", "error_description": "admin account not found"})
		return
	}

	accessToken, refreshToken, err := jwt.GenerateTokens(admin.ID, admin.Email, admin.Name, admin.Role, admin.BranchID, h.cfg.JWTSecret, h.cfg.JWTRefreshSecret)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"access_token":  accessToken,
		"refresh_token": refreshToken,
		"token_type":    "Bearer",
		"expires_in":    604800,
		"scope":         entry.Scope,
	})
}

func (h *Handler) exchangeRefreshToken(c *gin.Context, refreshToken string) {
	refreshToken = strings.TrimSpace(refreshToken)
	if refreshToken == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		return
	}

	claims, err := jwt.ValidateToken(refreshToken, h.cfg.JWTRefreshSecret)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_grant"})
		return
	}

	admin, err := h.adminRepo.FindByID(c.Request.Context(), claims.AdminID)
	if err != nil || admin == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid_grant"})
		return
	}

	newAccess, newRefresh, err := jwt.GenerateTokens(admin.ID, admin.Email, admin.Name, admin.Role, admin.BranchID, h.cfg.JWTSecret, h.cfg.JWTRefreshSecret)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"access_token":  newAccess,
		"refresh_token": newRefresh,
		"token_type":    "Bearer",
		"expires_in":    604800,
		"scope":         "mcp:read",
	})
}

func (h *Handler) findAdminByLogin(ctx interface{}, rawLogin string) (*domain.Admin, error) {
	login := strings.TrimSpace(rawLogin)
	var admin domain.Admin
	err := h.db.Where("deleted_at IS NULL AND (LOWER(email) = LOWER(?) OR LOWER(username) = LOWER(?) OR phone = ?)", login, login, login).
		First(&admin).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &admin, nil
}

func renderAuthorizeForm(c *gin.Context, status int, errMsg, clientID, redirectURI, state, codeChallenge, codeChallengeMethod, scope string) {
	errBlock := ""
	if errMsg != "" {
		errBlock = fmt.Sprintf(`<div class="err">%s</div>`, html.EscapeString(errMsg))
	}
	page := fmt.Sprintf(`<!doctype html>
<html lang="ar" dir="rtl">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>ربط AAMS مع Gemini (MCP)</title>
<link rel="icon" type="image/png" href="/icon.png" />
<style>
  body { font-family: system-ui, -apple-system, Segoe UI, Tahoma, sans-serif; background: #0f172a; color: #f8fafc; display: flex; align-items: center; justify-content: center; min-height: 100vh; margin: 0; padding: 16px; }
  .card { background: #1e293b; border: 1px solid #334155; border-radius: 16px; padding: 28px; max-width: 420px; width: 100%%; box-shadow: 0 20px 50px rgba(0,0,0,0.4); }
  h1 { margin: 0 0 8px; font-size: 20px; color: #f97316; }
  p { margin: 0 0 18px; font-size: 14px; color: #cbd5e1; line-height: 1.6; }
  .badge { background: rgba(249,115,22,0.14); color: #fdba74; border: 1px solid rgba(249,115,22,0.35); border-radius: 8px; padding: 10px 12px; font-size: 13px; margin-bottom: 18px; }
  label { display: block; font-size: 13px; margin-bottom: 6px; color: #e2e8f0; }
  input[type=text], input[type=password] { width: 100%%; box-sizing: border-box; padding: 11px 12px; border-radius: 10px; border: 1px solid #475569; background: #0f172a; color: #fff; font-size: 15px; margin-bottom: 14px; }
  button { width: 100%%; padding: 12px; border-radius: 10px; border: 0; background: #ea580c; color: #fff; font-weight: 700; font-size: 15px; cursor: pointer; }
  button:hover { background: #c2410c; }
  .err { background: rgba(239,68,68,0.18); border: 1px solid #ef4444; color: #fecaca; padding: 10px 12px; border-radius: 8px; margin-bottom: 14px; font-size: 13px; }
</style>
</head>
<body>
<div class="card">
  <h1>ربط نظام AAMS مع Gemini</h1>
  <p>سجّل دخولك بحسابك الإداري أو الإشرافي في AAMS لمنح Gemini صلاحية الاستعلام في إطار صلاحيات حسابك فقط.</p>
  <div class="badge">🔒 ملتزم تماماً بصلاحيات حسابك وفرعك في AAMS — كل استعلام أو إجراء يُسجّل في سجل التدقيق.</div>
  %s
  <form method="POST" action="/oauth/authorize">
    <input type="hidden" name="client_id" value="%s" />
    <input type="hidden" name="redirect_uri" value="%s" />
    <input type="hidden" name="state" value="%s" />
    <input type="hidden" name="code_challenge" value="%s" />
    <input type="hidden" name="code_challenge_method" value="%s" />
    <input type="hidden" name="scope" value="%s" />
    <label>اسم المستخدم أو البريد أو الجوال</label>
    <input type="text" name="login" required autocomplete="username" />
    <label>كلمة المرور</label>
    <input type="password" name="password" required autocomplete="current-password" />
    <button type="submit">تسجيل الدخول ومنح الصلاحية</button>
  </form>
</div>
</body>
</html>`,
		errBlock,
		html.EscapeString(clientID),
		html.EscapeString(redirectURI),
		html.EscapeString(state),
		html.EscapeString(codeChallenge),
		html.EscapeString(codeChallengeMethod),
		html.EscapeString(scope),
	)
	c.Data(status, "text/html; charset=utf-8", []byte(page))
}
