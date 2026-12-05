package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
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
				defer func() { _ = resp.Body.Close() }()
				respBody, _ := io.ReadAll(resp.Body)
				log.Printf("[ExpoPush] Sent %d notifications | Status: %d | Response: %s", count, resp.StatusCode, string(respBody))
			}(payloadBytes, len(chunk))
		}
		wg.Wait()
	}()
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
