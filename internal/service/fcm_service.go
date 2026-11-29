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
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// ──────────────────────────────────────────────────────────────────────────────
// FCM V1 Push Notification Service (Firebase Cloud Messaging)
// Sends push notifications directly to Android devices via FCM V1 API,
// meaning they arrive even when the app is closed or the screen is locked.
// ──────────────────────────────────────────────────────────────────────────────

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

// Shared pooled HTTP/2 client for Expo Push API
var sharedExpoHTTPClient = &http.Client{
	Timeout: 10 * time.Second,
	Transport: &http.Transport{
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 32,
		IdleConnTimeout:     90 * time.Second,
		ForceAttemptHTTP2:   true,
	},
}

// Global FCM client instance
var globalFCMClient *fcmSenderClient

// InitFCM loads the Firebase service account and initializes the FCM client.
// Searches for the JSON file in common locations if path is empty.
func InitFCM(serviceAccountPath string) {
	candidates := []string{serviceAccountPath}
	if serviceAccountPath == "" {
		candidates = []string{}
	}
	candidates = append(candidates,
		"aams-8a73f-firebase-adminsdk-fbsvc-aa4581dbbd.json",
		"../aams-8a73f-firebase-adminsdk-fbsvc-aa4581dbbd.json",
		"fcm-service-account.json",
		"../fcm-service-account.json",
	)

	for _, path := range candidates {
		if path == "" {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var sa fcmServiceAccount
		if err := json.Unmarshal(data, &sa); err != nil {
			continue
		}
		if sa.ProjectID == "" || sa.PrivateKey == "" {
			continue
		}
		rsaKey, keyErr := parseRSAKey(sa.PrivateKey)
		if keyErr != nil {
			fmt.Printf("[FCM] Failed to parse RSA key: %v\n", keyErr)
			continue
		}
		globalFCMClient = &fcmSenderClient{
			sa:     sa,
			rsaKey: rsaKey,
			httpClient: &http.Client{
				Timeout: 10 * time.Second,
				Transport: &http.Transport{
					MaxIdleConns:        100,
					MaxIdleConnsPerHost: 32,
					IdleConnTimeout:     90 * time.Second,
					ForceAttemptHTTP2:   true,
				},
			},
		}
		fmt.Printf("[FCM] Initialized with project: %s (HTTP/2 pooled + worker pool)\n", sa.ProjectID)
		return
	}
	fmt.Println("[FCM] Service account not found — falling back to Expo Push API")
}

func ensureAbsoluteURL(rawURL string) string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return ""
	}
	if strings.HasPrefix(rawURL, "http://") || strings.HasPrefix(rawURL, "https://") {
		return rawURL
	}
	if !strings.HasPrefix(rawURL, "/") {
		rawURL = "/" + rawURL
	}
	return "https://api.kerd2sy.com" + rawURL
}

// SendFCMBroadcast sends FCM push notifications to a list of FCM/Expo tokens in background.
// For Expo tokens (ExponentPushToken[...]), it falls back to Expo Push API.
// For native FCM tokens, it sends directly via FCM V1 API.
func SendFCMBroadcast(tokens []string, title, body string, extraData map[string]string) {
	if len(tokens) == 0 {
		return
	}

	if extraData != nil && extraData["image_url"] != "" {
		extraData["image_url"] = ensureAbsoluteURL(extraData["image_url"])
	}

	var fcmTokens []string
	var expoTokens []string
	seenFCM := make(map[string]bool)
	seenExpo := make(map[string]bool)

	for _, rawTok := range tokens {
		var deviceFCM string
		var deviceExpo string
		for _, tok := range strings.Split(rawTok, ",") {
			tok = strings.TrimSpace(tok)
			if tok == "" {
				continue
			}
			if strings.HasPrefix(tok, "ExponentPushToken[") || strings.HasPrefix(tok, "ExpoPushToken[") {
				if deviceExpo == "" {
					deviceExpo = tok
				}
			} else if len(tok) > 20 {
				if deviceFCM == "" {
					deviceFCM = tok
				}
			}
		}

		// Prefer native FCM when available; only fall back to Expo Push if no native FCM token (or FCM client unavailable)
		// This prevents sending two identical notifications (FCM + Expo) to the same phone.
		if deviceFCM != "" && globalFCMClient != nil {
			if !seenFCM[deviceFCM] {
				seenFCM[deviceFCM] = true
				fcmTokens = append(fcmTokens, deviceFCM)
			}
		} else if deviceExpo != "" {
			if !seenExpo[deviceExpo] {
				seenExpo[deviceExpo] = true
				expoTokens = append(expoTokens, deviceExpo)
			}
		}
	}

	// Send to FCM native tokens via FCM V1 API
	if len(fcmTokens) > 0 && globalFCMClient != nil {
		go globalFCMClient.sendBatch(fcmTokens, title, body, extraData)
	}

	// Send to Expo tokens via Expo Push API (which internally uses FCM)
	if len(expoTokens) > 0 {
		imgURL := ""
		if extraData != nil {
			imgURL = extraData["image_url"]
		}
		sendExpoPushNotifications(expoTokens, title, body, imgURL, extraData)
	}
}

// sendExpoPushNotifications sends notifications to Expo push tokens
func sendExpoPushNotifications(tokens []string, title, body, imgURL string, extraData map[string]string) {
	if len(tokens) == 0 {
		return
	}
	type expoMsg struct {
		To        string            `json:"to"`
		Title     string            `json:"title"`
		Body      string            `json:"body"`
		Data      map[string]string `json:"data,omitempty"`
		Sound     string            `json:"sound,omitempty"`
		ChannelID string            `json:"channelId,omitempty"`
		Priority  string            `json:"priority,omitempty"`
	}

	messages := make([]expoMsg, len(tokens))
	dataPayload := map[string]string{}
	for k, v := range extraData {
		dataPayload[k] = v
	}
	if imgURL != "" {
		dataPayload["image_url"] = imgURL
	}

	for i, t := range tokens {
		messages[i] = expoMsg{
			To:        t,
			Title:     title,
			Body:      body,
			Data:      dataPayload,
			Sound:     "aams_notify.wav",
			ChannelID: "aams_notify_v3",
			Priority:  "high",
		}
	}

	const expoBatchSize = 100
	go func() {
		var wg sync.WaitGroup
		sem := make(chan struct{}, 8) // Bounded concurrency for Expo batches
		for start := 0; start < len(messages); start += expoBatchSize {
			end := start + expoBatchSize
			if end > len(messages) {
				end = len(messages)
			}
			chunk := messages[start:end]
			payloadBytes, err := json.Marshal(chunk)
			if err != nil {
				continue
			}
			wg.Add(1)
			sem <- struct{}{}
			go func(bodyBytes []byte, count int) {
				defer wg.Done()
				defer func() { <-sem }()
				req, err := http.NewRequest("POST", "https://exp.host/--/api/v2/push/send", bytes.NewBuffer(bodyBytes))
				if err != nil {
					log.Printf("[ExpoPush] Error creating request: %v", err)
					return
				}
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Accept", "application/json")
				resp, err := sharedExpoHTTPClient.Do(req)
				if err != nil {
					log.Printf("[ExpoPush] Error sending push to Expo: %v", err)
					return
				}
				defer resp.Body.Close()
				respBody, _ := io.ReadAll(resp.Body)
				log.Printf("[ExpoPush] Sent %d notifications | Status: %d | Response: %s", count, resp.StatusCode, string(respBody))
			}(payloadBytes, len(chunk))
		}
		wg.Wait()
	}()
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
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		var errBody map[string]interface{}
		json.NewDecoder(resp.Body).Decode(&errBody)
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
	defer resp.Body.Close()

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

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
