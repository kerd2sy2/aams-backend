package work

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"
)

type PlateFeedbackRequest struct {
	Image          string  `json:"image"`
	ConfirmedPlate string  `json:"confirmed_plate" binding:"required"`
	RawOCRText     string  `json:"raw_ocr_text"`
	EngineUsed     string  `json:"engine_used"`
	Confidence     float64 `json:"confidence"`
	WasCorrected   bool    `json:"was_corrected"`
	EmployeeID     string  `json:"employee_id"`
}

type localOCRResponse struct {
	Success       bool    `json:"success"`
	RawText       string  `json:"raw_text"`
	Digits        string  `json:"digits"`
	EnLetters     string  `json:"en_letters"`
	ArLetters     string  `json:"ar_letters"`
	Confidence    float64 `json:"confidence"`
	Engine        string  `json:"engine"`
	LightingScore float64 `json:"lighting_score"`
	ElapsedMs     int     `json:"elapsed_ms"`
}

var saudiEnToArMap = map[rune]string{
	'A': "أ", 'B': "ب", 'J': "ح", 'D': "د", 'R': "ر", 'S': "س",
	'X': "ص", 'T': "ط", 'E': "ع", 'G': "ق", 'K': "ك", 'L': "ل",
	'Z': "م", 'N': "ن", 'H': "هـ", 'U': "و", 'V': "ى",
}

var saudiArToEnMap = map[string]string{
	"ا": "A", "أ": "A", "إ": "A", "آ": "A", "ب": "B", "ح": "J",
	"د": "D", "ر": "R", "س": "S", "ص": "X", "ط": "T", "ع": "E",
	"ق": "G", "ك": "K", "ل": "L", "م": "Z", "ن": "N", "ه": "H",
	"هـ": "H", "و": "U", "ى": "V", "ي": "V",
}

var digitRegex = regexp.MustCompile(`\d{3,4}`)
var nonAlnumRegex = regexp.MustCompile(`[^A-Z0-9]+`)

func toArabicPlateDigits(digits string) string {
	ar := []string{"٠", "١", "٢", "٣", "٤", "٥", "٦", "٧", "٨", "٩"}
	var b strings.Builder
	for _, r := range digits {
		if r >= '0' && r <= '9' {
			b.WriteString(ar[r-'0'])
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func formatEnToArLetters(en string) string {
	en = strings.ToUpper(strings.TrimSpace(en))
	var parts []string
	for _, r := range en {
		if v, ok := saudiEnToArMap[r]; ok {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, " ")
}

func normalizePlateParts(raw string) (digits, enLetters, arLetters string) {
	cleaned := strings.TrimSpace(raw)
	// Convert Arabic-Indic digits
	arReplacer := strings.NewReplacer(
		"٠", "0", "١", "1", "٢", "2", "٣", "3", "٤", "4",
		"٥", "5", "٦", "6", "٧", "7", "٨", "8", "٩", "9",
		"۰", "0", "۱", "1", "۲", "2", "۳", "3", "۴", "4",
		"۵", "5", "۶", "6", "۷", "7", "۸", "8", "۹", "9",
	)
	cleaned = arReplacer.Replace(cleaned)
	if m := digitRegex.FindString(cleaned); m != "" {
		digits = m
	}

	// Check English letters first
	var enBuf strings.Builder
	for _, r := range strings.ToUpper(cleaned) {
		if _, ok := saudiEnToArMap[r]; ok {
			enBuf.WriteRune(r)
		}
	}
	if enBuf.Len() >= 2 {
		enLetters = enBuf.String()
		if len(enLetters) > 3 {
			enLetters = enLetters[:2]
		}
	} else {
		// Check Arabic letters
		var arEn strings.Builder
		cleaned = strings.ReplaceAll(cleaned, "هـ", "ه")
		for _, r := range cleaned {
			if mapped, ok := saudiArToEnMap[string(r)]; ok {
				arEn.WriteString(mapped)
			}
		}
		if arEn.Len() >= 2 {
			enLetters = arEn.String()
			if len(enLetters) > 3 {
				enLetters = enLetters[:2]
			}
		}
	}

	if enLetters != "" {
		arLetters = formatEnToArLetters(enLetters)
	}
	return digits, enLetters, arLetters
}

func makeCorrectionRawKey(raw string) string {
	upper := strings.ToUpper(strings.TrimSpace(raw))
	key := nonAlnumRegex.ReplaceAllString(upper, "")
	if len(key) > 64 {
		key = key[:64]
	}
	return key
}

func (s *workService) getWorkDB() *gorm.DB {
	if r, ok := s.repo.(*gormWorkRepository); ok && r != nil {
		return r.db
	}
	return nil
}

func (s *workService) callLocalPlateOCR(ctx context.Context, imageBase64 string) (*localOCRResponse, error) {
	url := strings.TrimSpace(os.Getenv("PLATE_OCR_LOCAL_URL"))
	if url == "" {
		url = "http://127.0.0.1:8091/ocr"
	}
	payload, _ := json.Marshal(map[string]string{"image": imageBase64})
	reqCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("local ocr status %d", resp.StatusCode)
	}
	var out localOCRResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *workService) callGeminiPlateVision(ctx context.Context, imageBase64 string) (digits, enLetters, arLetters string, err error) {
	apiKey := strings.TrimSpace(os.Getenv("GEMINI_API_KEY"))
	if apiKey == "" {
		return "", "", "", fmt.Errorf("gemini key not configured")
	}

	cleanB64 := imageBase64
	if idx := strings.Index(cleanB64, ","); idx != -1 {
		cleanB64 = cleanB64[idx+1:]
	}
	cleanB64 = strings.TrimSpace(cleanB64)

	prompt := `Read the Saudi motorcycle or car license plate in this image.
Return ONLY valid JSON with no markdown: {"digits":"7569","en_letters":"BE"}
Rules:
- digits: 3 to 4 English numbers (0-9).
- en_letters: 2 English uppercase letters for motorcycles (or 3 for cars) from Saudi plate alphabet (A,B,J,D,R,S,X,T,E,G,K,L,Z,N,H,U,V). Ignore "KSA".
- If no plate is visible, return {"digits":"","en_letters":""}.`

	bodyMap := map[string]interface{}{
		"contents": []map[string]interface{}{
			{
				"parts": []map[string]interface{}{
					{"text": prompt},
					{"inline_data": map[string]string{
						"mime_type": "image/jpeg",
						"data":      cleanB64,
					}},
				},
			},
		},
		"generationConfig": map[string]interface{}{
			"temperature":     0,
			"maxOutputTokens": 60,
		},
	}

	payload, _ := json.Marshal(bodyMap)
	reqCtx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()

	endpoint := "https://generativelanguage.googleapis.com/v1beta/models/gemini-3.1-flash-lite:generateContent"
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", apiKey)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", "", err
	}
	defer func() { _ = resp.Body.Close() }()

	respBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", "", "", fmt.Errorf("gemini status %d", resp.StatusCode)
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil || len(parsed.Candidates) == 0 || len(parsed.Candidates[0].Content.Parts) == 0 {
		return "", "", "", fmt.Errorf("gemini empty response")
	}

	raw := strings.TrimSpace(parsed.Candidates[0].Content.Parts[0].Text)
	raw = strings.TrimPrefix(raw, "```json")
	raw = strings.TrimPrefix(raw, "```")
	raw = strings.TrimSuffix(raw, "```")
	raw = strings.TrimSpace(raw)

	var plateJSON struct {
		Digits    string `json:"digits"`
		EnLetters string `json:"en_letters"`
	}
	if err := json.Unmarshal([]byte(raw), &plateJSON); err == nil {
		d, e, a := normalizePlateParts(plateJSON.Digits + " " + plateJSON.EnLetters)
		if d != "" && e != "" {
			return d, e, a, nil
		}
	}

	d, e, a := normalizePlateParts(raw)
	if d != "" && e != "" {
		return d, e, a, nil
	}
	return "", "", "", fmt.Errorf("plate not found by gemini")
}

