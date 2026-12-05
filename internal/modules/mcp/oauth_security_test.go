package mcp

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"delivery-backend/internal/domain"
	"delivery-backend/pkg/config"
	"delivery-backend/pkg/jwt"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func TestOAuth_RedirectPKCEAndTokenScopeIsolation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &Handler{
		cfg: &config.Config{
			JWTSecret:        "test-api-jwt-secret-32-chars-minimum",
			JWTRefreshSecret: "test-api-refresh-secret-32-chars-min",
		},
		oauth: newOAuthStore(),
	}

	if h.isAllowedRedirectURI("", "https://evil.googleusercontent.com/cb") {
		t.Fatal("wildcard googleusercontent.com subdomain must be rejected")
	}
	if !h.isAllowedRedirectURI("", "https://oauth-redirect.googleusercontent.com/cb") {
		t.Fatal("exact oauth-redirect.googleusercontent.com must be allowed")
	}

	// PKCE mandatory on /oauth/authorize
	r := gin.New()
	r.GET("/oauth/authorize", h.HandleAuthorizeGET)
	r.POST("/oauth/token", h.HandleToken)

	req := httptest.NewRequest(http.MethodGet, "/oauth/authorize?redirect_uri=https://gemini.google.com/cb", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when PKCE omitted, got %d", rec.Code)
	}

	// Client mismatch & PKCE verifier checks on /oauth/token
	verifier := "super-secret-pkce-verifier-string-123456"
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	h.oauth.mu.Lock()
	h.oauth.codes["testcode"] = &oauthAuthCode{
		Code:                "testcode",
		ClientID:            "client-a",
		RedirectURI:         "https://gemini.google.com/cb",
		CodeChallenge:       challenge,
		CodeChallengeMethod: "S256",
		AdminID:             uuid.New(),
		Scope:               "mcp:read",
		ExpiresAt:           time.Now().Add(5 * time.Minute),
	}
	h.oauth.mu.Unlock()

	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {"testcode"},
		"redirect_uri":  {"https://gemini.google.com/cb"},
		"code_verifier": {verifier},
		"client_id":     {"client-b"},
	}
	tokReq := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(form.Encode()))
	tokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokRec := httptest.NewRecorder()
	r.ServeHTTP(tokRec, tokReq)
	if tokRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on client_id mismatch, got %d: %s", tokRec.Code, tokRec.Body.String())
	}

	// Verify MCP-derived token is rejected by /api/v1 JWTSecret
	mcpTok, _, err := jwt.GenerateTokens(
		uuid.New(), "a@b.com", "Sup", "SUPERVISOR", nil,
		mcpAccessSecret(h.cfg.JWTSecret), mcpRefreshSecret(h.cfg.JWTRefreshSecret),
	)
	if err != nil {
		t.Fatalf("generate mcp token: %v", err)
	}
	if _, err := jwt.ValidateToken(mcpTok, h.cfg.JWTSecret); err == nil {
		t.Fatal("MCP OAuth access token MUST NOT validate against /api/v1 JWTSecret")
	}
	if _, err := jwt.ValidateToken(mcpTok, mcpAccessSecret(h.cfg.JWTSecret)); err != nil {
		t.Fatalf("MCP OAuth access token must validate against mcpAccessSecret: %v", err)
	}
}

func TestToolCreateAdvances_RequiresApprovalPermForAlreadyDisbursed(t *testing.T) {
	h := &Handler{}
	auth := &AuthContext{
		Admin: &domain.Admin{
			ID:                    uuid.New(),
			Name:                  "Creator Only",
			Role:                  "SUPERVISOR",
			PermissionsConfigured: true,
			Permissions:           `["investigations.create"]`,
		},
		Role: "SUPERVISOR",
	}
	args, _ := json.Marshal(map[string]interface{}{
		"type":              "advance",
		"already_disbursed": true,
		"items":             []map[string]interface{}{{"employee_query": "101", "amount": 500}},
	})
	_, err := h.toolCreateAdvances(t.Context(), auth, args)
	if err == nil {
		t.Fatal("expected error when investigations.create tries already_disbursed=true without approval permission")
	}
}
