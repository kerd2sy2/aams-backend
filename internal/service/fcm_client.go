package service

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"
)

type fcmServiceAccount struct {
	ProjectID   string `json:"project_id"`
	PrivateKey  string `json:"private_key"`
	ClientEmail string `json:"client_email"`
	TokenURI    string `json:"token_uri"`
}

type fcmSenderClient struct {
	sa           fcmServiceAccount
	rsaKey       *rsa.PrivateKey
	httpClient   *http.Client
	tokenMu      sync.RWMutex
	cachedToken  string
	tokenExpires time.Time
}

// sendBatch fans out FCM notifications across a bounded parallel worker pool (Queue + Workers)
// using a pooled HTTP/2 client and cached OAuth2 access token.
func (f *fcmSenderClient) sendBatch(tokens []string, title, body string, extraData map[string]string) {
	accessToken, err := f.getOAuthToken()
	if err != nil {
		fmt.Printf("[FCM] Failed to get access token: %v\n", err)
		return
	}

	const maxWorkers = 16
	workerCount := len(tokens)
	if workerCount > maxWorkers {
		workerCount = maxWorkers
	}

	jobs := make(chan string, len(tokens))
	for _, t := range tokens {
		jobs <- t
	}
	close(jobs)

	var wg sync.WaitGroup
	for i := 0; i < workerCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for token := range jobs {
				if err := f.sendOne(accessToken, token, title, body, extraData); err != nil {
					fmt.Printf("[FCM] Send error for token %s...: %v\n", token[:min(10, len(token))], err)
				}
			}
		}()
	}
	wg.Wait()
}

func (f *fcmSenderClient) sendOne(accessToken, token, title, body string, extraData map[string]string) error {
	data := map[string]string{"type": "BROADCAST"}
	for k, v := range extraData {
		data[k] = v
	}

	img := ensureAbsoluteURL(extraData["image_url"])
	if img != "" {
		data["image_url"] = img
	}

	hasPoll := extraData != nil && extraData["has_poll"] == "true"
	if hasPoll {
		data["_category"] = "POLL_CATEGORY"
		data["categoryId"] = "POLL_CATEGORY"
	}

	notificationMap := map[string]interface{}{
		"title": title,
		"body":  body,
	}
	if img != "" {
		notificationMap["image"] = img
	}

	androidNotification := map[string]interface{}{
		"channel_id":            "aams_notify_v3",
		"sound":                 "aams_notify",
		"visibility":            "PUBLIC",
		"notification_priority": "PRIORITY_MAX",
	}
	if img != "" {
		androidNotification["image"] = img
	}
	if hasPoll {
		androidNotification["click_action"] = "POLL_CATEGORY"
	}

	payload := map[string]interface{}{
		"message": map[string]interface{}{
			"token":        token,
			"notification": notificationMap,
			"android": map[string]interface{}{
				"priority":     "high",
				"notification": androidNotification,
			},
			"data": data,
		},
	}

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	apiURL := fmt.Sprintf("https://fcm.googleapis.com/v1/projects/%s/messages:send", f.sa.ProjectID)
	req, err := http.NewRequest("POST", apiURL, bytes.NewBuffer(payloadBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := f.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 400 {
		var errBody map[string]interface{}
		_ = json.NewDecoder(resp.Body).Decode(&errBody)
		return fmt.Errorf("HTTP %d: %v", resp.StatusCode, errBody)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

// getOAuthToken returns a cached Google OAuth2 access token (refreshed every 50 min)
// using a service account JWT signed with the pre-parsed RSA key.
func (f *fcmSenderClient) getOAuthToken() (string, error) {
	f.tokenMu.RLock()
	if f.cachedToken != "" && time.Now().Before(f.tokenExpires) {
		tok := f.cachedToken
		f.tokenMu.RUnlock()
		return tok, nil
	}
	f.tokenMu.RUnlock()

	f.tokenMu.Lock()
	defer f.tokenMu.Unlock()
	if f.cachedToken != "" && time.Now().Before(f.tokenExpires) {
		return f.cachedToken, nil
	}

	now := time.Now()
	tokenURI := f.sa.TokenURI
	if tokenURI == "" {
		tokenURI = "https://oauth2.googleapis.com/token"
	}

	// Build JWT
	headerJSON, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	claimsJSON, _ := json.Marshal(map[string]interface{}{
		"iss":   f.sa.ClientEmail,
		"scope": "https://www.googleapis.com/auth/firebase.messaging",
		"aud":   tokenURI,
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	})

	header := base64.RawURLEncoding.EncodeToString(headerJSON)
	claims := base64.RawURLEncoding.EncodeToString(claimsJSON)
	signingInput := header + "." + claims

	rsaKey := f.rsaKey
	if rsaKey == nil {
		var err error
		rsaKey, err = parseRSAKey(f.sa.PrivateKey)
		if err != nil {
			return "", fmt.Errorf("parse RSA key: %w", err)
		}
		f.rsaKey = rsaKey
	}

	// Sign with RS256
	hash := sha256.Sum256([]byte(signingInput))
	sigBytes, err := rsa.SignPKCS1v15(rand.Reader, rsaKey, crypto.SHA256, hash[:])
	if err != nil {
		return "", fmt.Errorf("sign JWT: %w", err)
	}
	sig := base64.RawURLEncoding.EncodeToString(sigBytes)
	jwtToken := signingInput + "." + sig

	// Exchange JWT for access token using pooled HTTP client
	resp, err := f.httpClient.PostForm(tokenURI, url.Values{
		"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"},
		"assertion":  {jwtToken},
	})
	if err != nil {
		return "", fmt.Errorf("token request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	var result struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
		ErrorDesc   string `json:"error_description"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("decode token: %w", err)
	}
	if result.Error != "" {
		return "", fmt.Errorf("%s: %s", result.Error, result.ErrorDesc)
	}
	f.cachedToken = result.AccessToken
	f.tokenExpires = now.Add(50 * time.Minute)
	return result.AccessToken, nil
}

func parseRSAKey(pemStr string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(pemStr))
	if block == nil {
		return nil, fmt.Errorf("invalid PEM block")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	rsaKey, ok := key.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("not an RSA private key")
	}
	return rsaKey, nil
}
