package mcp

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"delivery-backend/internal/domain"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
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

func mcpAccessSecret(baseSecret string) string {
	sum := sha256.Sum256([]byte("aams-mcp-access-v1:" + baseSecret))
	return hex.EncodeToString(sum[:])
}

func mcpRefreshSecret(baseSecret string) string {
	sum := sha256.Sum256([]byte("aams-mcp-refresh-v1:" + baseSecret))
	return hex.EncodeToString(sum[:])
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
		for k, cl := range s.clients {
			if now.Sub(cl.CreatedAt) > 24*time.Hour {
				delete(s.clients, k)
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
	if proto := strings.ToLower(strings.TrimSpace(c.GetHeader("X-Forwarded-Proto"))); proto == "http" || proto == "https" {
		scheme = proto
	} else if c.Request.TLS == nil && (strings.HasPrefix(c.Request.Host, "127.0.0.1") || strings.HasPrefix(c.Request.Host, "localhost")) {
		scheme = "http"
	}
	host := strings.TrimSpace(c.Request.Host)
	if host == "" || strings.ContainsAny(host, " \t\r\n/\\@") {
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

	// If client_id is dynamically registered, strictly match one of its registered redirect_uris
	if strings.TrimSpace(clientID) != "" {
		h.oauth.mu.RLock()
		cl, exists := h.oauth.clients[clientID]
		h.oauth.mu.RUnlock()
		if exists && cl != nil {
			for _, allowed := range cl.RedirectURIs {
				if allowed == rawURI {
					return true
				}
			}
			return false
		}
	}

	// Allow only exact trusted Google/Gemini OAuth callback hosts or local dev loopback
	host := strings.ToLower(u.Hostname())
	if u.Scheme == "https" {
		if host == "gemini.google.com" ||
			host == "vertexaisearch.cloud.google.com" ||
			host == "oauth-redirect.googleusercontent.com" ||
			host == "api.kerd2sy.com" ||
			host == "admin.kerd2sy.com" {
			return true
		}
	}
	if u.Scheme == "http" && (host == "localhost" || host == "127.0.0.1") {
		return true
	}
	return false
}

// HandleProtectedResourceMetadata serves RFC 9728 OAuth Protected Resource Metadata.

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

