package employee

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func callLocalDocumentOCR(imgB64, docType string) ScanDocumentResult {
	out := ScanDocumentResult{DocType: docType}
	payload, _ := json.Marshal(map[string]string{
		"image_base64": imgB64,
		"doc_type":     docType,
	})
	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Post("http://127.0.0.1:8091/ocr-document", "application/json", bytes.NewReader(payload))
	if err != nil {
		return out
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return out
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return out
}

func callGeminiDocumentOCR(imgB64, docType string) (*ScanDocumentResult, error) {
	apiKey := strings.TrimSpace(os.Getenv("GEMINI_API_KEY"))
	if apiKey == "" {
		return nil, fmt.Errorf("no gemini key")
	}

	prompt := fmt.Sprintf(`Extract data from this Saudi %s card image (Iqama / Resident ID or Driving License).
Return ONLY valid JSON with these exact keys (all dates in Gregorian YYYY-MM-DD with ASCII digits 0-9; convert Arabic-Indic digits ٠١٢٣٤٥٦٧٨٩ to 0-9):
{
  "doc_type": "iqama" or "license",
  "name_ar": "Arabic full name",
  "name_en": "English full name in UPPERCASE",
  "national_id": "10-digit ID starting with 1 or 2 (NOT employer ID starting with 7)",
  "date_of_birth": "YYYY-MM-DD",
  "iqama_expiration_date": "YYYY-MM-DD if Iqama, else empty string",
  "license_expiration_date": "YYYY-MM-DD if Driving License, else empty string",
  "nationality": "Arabic country/nationality name (e.g. بنجلاديش, باكستان, مصري, سعودي)"
}`, docType)

	reqBody := map[string]interface{}{
		"contents": []map[string]interface{}{
			{
				"parts": []map[string]interface{}{
					{"text": prompt},
					{"inline_data": map[string]string{"mime_type": "image/jpeg", "data": imgB64}},
				},
			},
		},
		"generationConfig": map[string]interface{}{
			"temperature":      0,
			"responseMimeType": "application/json",
		},
	}

	b, _ := json.Marshal(reqBody)
	geminiURL := "https://generativelanguage.googleapis.com/v1beta/models/gemini-3.1-flash-lite:generateContent"
	client := &http.Client{Timeout: 15 * time.Second}

	var resp *http.Response
	var err error
	for attempt := 0; attempt < 2; attempt++ {
		httpReq, reqErr := http.NewRequest(http.MethodPost, geminiURL, bytes.NewReader(b))
		if reqErr != nil {
			err = reqErr
			break
		}
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("x-goog-api-key", apiKey)
		resp, err = client.Do(httpReq)
		if err == nil && resp.StatusCode == http.StatusOK {
			break
		}
		if resp != nil {
			bodySnippet, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
			log.Printf("[DocumentOCR] Gemini attempt %d failed status=%d body=%s", attempt+1, resp.StatusCode, string(bodySnippet))
			_ = resp.Body.Close()
		} else {
			log.Printf("[DocumentOCR] Gemini attempt %d error: %v", attempt+1, err)
		}
		if attempt == 0 {
			time.Sleep(600 * time.Millisecond)
		}
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("gemini status %d", resp.StatusCode)
	}

	var raw struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}
	if len(raw.Candidates) == 0 || len(raw.Candidates[0].Content.Parts) == 0 {
		return nil, fmt.Errorf("empty gemini response")
	}

	txt := strings.TrimSpace(raw.Candidates[0].Content.Parts[0].Text)
	txt = strings.TrimPrefix(txt, "```json")
	txt = strings.TrimPrefix(txt, "```")
	txt = strings.TrimSuffix(txt, "```")
	txt = strings.TrimSpace(txt)

	var parsed ScanDocumentResult
	if err := json.Unmarshal([]byte(txt), &parsed); err != nil {
		return nil, err
	}
	return &parsed, nil
}

func normalizeDocNationality(raw string) string {
	low := strings.ToLower(strings.TrimSpace(raw))
	if low == "" {
		return ""
	}
	switch {
	case strings.Contains(low, "بنجلاديش") || strings.Contains(low, "بنغلاديش") || strings.Contains(low, "bangladesh"):
		return "بنجلاديش"
	case strings.Contains(low, "باكستان") || strings.Contains(low, "پاکستان") || strings.Contains(low, "pakistan"):
		return "باكستان"
	case strings.Contains(low, "مصر") || strings.Contains(low, "egypt"):
		return "مصري"
	case strings.Contains(low, "سعود") || strings.Contains(low, "saudi"):
		return "سعودي"
	default:
		return strings.TrimSpace(raw)
	}
}

// tryAutoCropDocumentFile calls the local OpenCV /crop-document service to isolate and
// upright-rotate ID/License/Passport/Registration cards from phone screenshots or photos.
func tryAutoCropDocumentFile(savePath string) (string, bool) {
	raw, err := os.ReadFile(savePath)
	if err != nil || len(raw) == 0 {
		return savePath, false
	}
	payload, _ := json.Marshal(map[string]string{
		"image_base64": base64.StdEncoding.EncodeToString(raw),
	})
	client := &http.Client{Timeout: 6 * time.Second}
	resp, err := client.Post("http://127.0.0.1:8091/crop-document", "application/json", bytes.NewReader(payload))
	if err != nil {
		return savePath, false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return savePath, false
	}
	var out struct {
		Success     bool   `json:"success"`
		Cropped     bool   `json:"cropped"`
		ImageBase64 string `json:"image_base64"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || !out.Success || !out.Cropped || out.ImageBase64 == "" {
		return savePath, false
	}
	decoded, err := base64.StdEncoding.DecodeString(out.ImageBase64)
	if err != nil || len(decoded) < 2000 {
		return savePath, false
	}
	ext := strings.ToLower(filepath.Ext(savePath))
	targetPath := savePath
	if ext != ".jpg" && ext != ".jpeg" {
		targetPath = strings.TrimSuffix(savePath, filepath.Ext(savePath)) + ".jpg"
	}
	if err := os.WriteFile(targetPath, decoded, 0644); err != nil {
		return savePath, false
	}
	if targetPath != savePath {
		_ = os.Remove(savePath)
	}
	return targetPath, true
}
