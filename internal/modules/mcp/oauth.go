package mcp

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"delivery-backend/pkg/jwt"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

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
		if !h.isAllowedRedirectURI("", ruri) {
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
	if len(h.oauth.clients) >= 500 {
		now := time.Now()
		for k, cl := range h.oauth.clients {
			if now.Sub(cl.CreatedAt) > time.Hour {
				delete(h.oauth.clients, k)
			}
		}
		if len(h.oauth.clients) >= 500 {
			h.oauth.mu.Unlock()
			c.JSON(http.StatusTooManyRequests, gin.H{"error": "too_many_clients"})
			return
		}
	}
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
	if codeChallenge == "" || !strings.EqualFold(codeChallengeMethod, "S256") {
		c.String(http.StatusBadRequest, "PKCE S256 (code_challenge and code_challenge_method=S256) is required")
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
	if codeChallenge == "" || !strings.EqualFold(codeChallengeMethod, "S256") {
		c.String(http.StatusBadRequest, "PKCE S256 (code_challenge and code_challenge_method=S256) is required")
		return
	}

	if login == "" || password == "" {
		renderAuthorizeForm(c, http.StatusBadRequest, "يرجى إدخال اسم المستخدم أو الجوال وكلمة المرور", clientID, redirectURI, state, codeChallenge, codeChallengeMethod, scope)
		return
	}

	admin, err := h.findAdminByLogin(c.Request.Context(), login)
	if err != nil || admin == nil || bcrypt.CompareHashAndPassword([]byte(strings.TrimSpace(admin.Password)), []byte(password)) != nil {
		renderAuthorizeForm(c, http.StatusUnauthorized, "بيانات الدخول غير صحيحة", clientID, redirectURI, state, codeChallenge, codeChallengeMethod, scope)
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

// HandleToken exchanges an authorization code (with PKCE) or refresh token for an MCP-scoped JWT access token.
func (h *Handler) HandleToken(c *gin.Context) {
	reqClientID, reqClientSecret, hasBasic := c.Request.BasicAuth()
	grantType := strings.TrimSpace(c.PostForm("grant_type"))
	if grantType == "" {
		var jsonBody map[string]string
		if err := c.ShouldBindJSON(&jsonBody); err == nil {
			grantType = strings.TrimSpace(jsonBody["grant_type"])
			if !hasBasic {
				reqClientID = strings.TrimSpace(jsonBody["client_id"])
				reqClientSecret = strings.TrimSpace(jsonBody["client_secret"])
			}
			if grantType == "authorization_code" {
				h.exchangeAuthCode(c, jsonBody["code"], jsonBody["redirect_uri"], jsonBody["code_verifier"], reqClientID, reqClientSecret)
				return
			}
			if grantType == "refresh_token" {
				h.exchangeRefreshToken(c, jsonBody["refresh_token"])
				return
			}
		}
	}

	if !hasBasic {
		reqClientID = strings.TrimSpace(c.PostForm("client_id"))
		reqClientSecret = strings.TrimSpace(c.PostForm("client_secret"))
	}

	switch grantType {
	case "authorization_code":
		h.exchangeAuthCode(c, c.PostForm("code"), c.PostForm("redirect_uri"), c.PostForm("code_verifier"), reqClientID, reqClientSecret)
	case "refresh_token":
		h.exchangeRefreshToken(c, c.PostForm("refresh_token"))
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported_grant_type"})
	}
}

func (h *Handler) exchangeAuthCode(c *gin.Context, code, redirectURI, codeVerifier, clientID, clientSecret string) {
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
	var regClient *oauthClient
	if entry != nil && entry.ClientID != "" {
		regClient = h.oauth.clients[entry.ClientID]
	}
	h.oauth.mu.Unlock()

	if !ok || entry == nil || time.Now().After(entry.ExpiresAt) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_grant", "error_description": "authorization code expired or invalid"})
		return
	}
	if entry.ClientID != "" && strings.TrimSpace(clientID) != entry.ClientID {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_client", "error_description": "client_id mismatch"})
		return
	}
	if regClient != nil && strings.TrimSpace(clientSecret) != "" {
		if subtle.ConstantTimeCompare([]byte(clientSecret), []byte(regClient.ClientSecret)) != 1 {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid_client", "error_description": "invalid client_secret"})
			return
		}
	}
	if strings.TrimSpace(redirectURI) == "" || entry.RedirectURI != strings.TrimSpace(redirectURI) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_grant", "error_description": "redirect_uri mismatch"})
		return
	}

	// Enforce mandatory S256 PKCE
	if entry.CodeChallenge == "" || !strings.EqualFold(entry.CodeChallengeMethod, "S256") || strings.TrimSpace(codeVerifier) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_grant", "error_description": "PKCE S256 code_verifier required"})
		return
	}
	sum := sha256.Sum256([]byte(codeVerifier))
	computed := base64.RawURLEncoding.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(computed), []byte(entry.CodeChallenge)) != 1 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_grant", "error_description": "invalid PKCE code_verifier"})
		return
	}

	admin, err := h.adminRepo.FindByID(c.Request.Context(), entry.AdminID)
	if err != nil || admin == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid_grant", "error_description": "admin account not found"})
		return
	}

	// Mint MCP-isolated JWTs using derived MCP secrets so they cannot be replayed against /api/v1/*
	accessToken, refreshToken, err := jwt.GenerateTokens(
		admin.ID, admin.Email, admin.Name, admin.Role, admin.BranchID,
		mcpAccessSecret(h.cfg.JWTSecret), mcpRefreshSecret(h.cfg.JWTRefreshSecret),
	)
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

	claims, err := jwt.ValidateToken(refreshToken, mcpRefreshSecret(h.cfg.JWTRefreshSecret))
	if err != nil || claims.TokenType != "refresh" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_grant"})
		return
	}

	admin, err := h.adminRepo.FindByID(c.Request.Context(), claims.AdminID)
	if err != nil || admin == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid_grant"})
		return
	}
	if admin.PasswordChangedAt != nil && !admin.PasswordChangedAt.IsZero() {
		if claims.IssuedAt == nil || claims.IssuedAt.Before(admin.PasswordChangedAt.Add(-2*time.Second)) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid_grant"})
			return
		}
	}

	newAccess, newRefresh, err := jwt.GenerateTokens(
		admin.ID, admin.Email, admin.Name, admin.Role, admin.BranchID,
		mcpAccessSecret(h.cfg.JWTSecret), mcpRefreshSecret(h.cfg.JWTRefreshSecret),
	)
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

