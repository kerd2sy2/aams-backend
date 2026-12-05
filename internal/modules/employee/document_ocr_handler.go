package employee

import (
	"encoding/base64"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// verifiedDocCache stores server-verified OCR results keyed by image_url (expires after 15 min)
// so POST /employees/me/profile immediately uses the trusted result from /employees/scan-document
// without a redundant second Gemini Vision call.
type cachedDocScan struct {
	Result    ScanDocumentResult
	ExpiresAt time.Time
}

var (
	verifiedDocCache      sync.Map
	verifiedDocCacheCount int
	verifiedDocCacheMu    sync.Mutex
)

func buildDocCacheKey(empID uuid.UUID, imageURL string) string {
	return empID.String() + "|" + strings.TrimSpace(imageURL)
}

func cacheVerifiedDocScan(empID uuid.UUID, imageURL string, res ScanDocumentResult) {
	u := strings.TrimSpace(imageURL)
	if u == "" {
		return
	}
	now := time.Now()
	verifiedDocCacheMu.Lock()
	if verifiedDocCacheCount >= 2000 {
		verifiedDocCache.Range(func(k, v interface{}) bool {
			if entry, ok := v.(cachedDocScan); !ok || now.After(entry.ExpiresAt) {
				verifiedDocCache.Delete(k)
				if verifiedDocCacheCount > 0 {
					verifiedDocCacheCount--
				}
			}
			return true
		})
		if verifiedDocCacheCount >= 2000 {
			verifiedDocCache.Range(func(k, _ interface{}) bool {
				verifiedDocCache.Delete(k)
				verifiedDocCacheCount--
				return verifiedDocCacheCount > 1500
			})
		}
	}
	verifiedDocCacheCount++
	verifiedDocCacheMu.Unlock()

	verifiedDocCache.Store(buildDocCacheKey(empID, u), cachedDocScan{
		Result:    res,
		ExpiresAt: now.Add(15 * time.Minute),
	})
}

func getCachedDocScan(empID uuid.UUID, imageURL string) (ScanDocumentResult, bool) {
	u := strings.TrimSpace(imageURL)
	if u == "" {
		return ScanDocumentResult{}, false
	}
	key := buildDocCacheKey(empID, u)
	if val, ok := verifiedDocCache.Load(key); ok {
		if entry, okType := val.(cachedDocScan); okType && time.Now().Before(entry.ExpiresAt) {
			return entry.Result, true
		}
		verifiedDocCache.Delete(key)
	}
	return ScanDocumentResult{}, false
}

type ScanDocumentRequest struct {
	ImageURL    string `json:"image_url"`
	ImageBase64 string `json:"image_base64"`
	DocType     string `json:"doc_type"` // "iqama" | "license" | "auto"
}

type ScanDocumentResult struct {
	Success               bool   `json:"success"`
	DocType               string `json:"doc_type"`
	NameAr                string `json:"name_ar"`
	NameEn                string `json:"name_en"`
	NationalID            string `json:"national_id"`
	DateOfBirth           string `json:"date_of_birth"`
	IqamaExpirationDate   string `json:"iqama_expiration_date"`
	LicenseExpirationDate string `json:"license_expiration_date"`
	Nationality           string `json:"nationality"`
	Engine                string `json:"engine"`
	ElapsedMs             int64  `json:"elapsed_ms"`
}

func (h *EmployeeHandler) ScanDocument(c *gin.Context) {
	t0 := time.Now()
	var req ScanDocumentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "بيانات غير صالحة"})
		return
	}

	docType := strings.ToLower(strings.TrimSpace(req.DocType))
	if docType == "" {
		docType = "auto"
	}

	imgB64, err := resolveDocumentImageBase64(req.ImageBase64, req.ImageURL)
	if err != nil || imgB64 == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "تعذر قراءة صورة المستند"})
		return
	}

	// Tier 1: Local Zero-Cost Python OCR (/ocr-document on 127.0.0.1:8091)
	res := callLocalDocumentOCR(imgB64, docType)
	res.NationalID = normalizeSaudiID(res.NationalID)
	res.Engine = "local_ocr"

	// Tier 2: Optional Gemini Vision fallback whenever critical fields (e.g. Arabic-Indic Iqama dates/IDs) are missing
	needsFallback := res.DateOfBirth == "" || res.NationalID == "" || res.Nationality == "" ||
		(docType == "iqama" && res.IqamaExpirationDate == "") ||
		(docType == "license" && res.LicenseExpirationDate == "")

	if needsFallback {
		if gemRes, errGem := callGeminiDocumentOCR(imgB64, docType); errGem == nil && gemRes != nil {
			if res.DocType == "" {
				res.DocType = gemRes.DocType
			}
			if res.NameAr == "" {
				res.NameAr = gemRes.NameAr
			}
			if res.NameEn == "" {
				res.NameEn = gemRes.NameEn
			}
			// Always prefer Gemini Vision's valid Saudi ID over local OCR (far higher Arabic-Indic digit accuracy)
			if gemID := normalizeSaudiID(gemRes.NationalID); gemID != "" {
				res.NationalID = gemID
			}
			if res.DateOfBirth == "" {
				res.DateOfBirth = gemRes.DateOfBirth
			}
			if res.IqamaExpirationDate == "" && (docType == "iqama" || (docType == "auto" && gemRes.DocType == "iqama")) {
				res.IqamaExpirationDate = gemRes.IqamaExpirationDate
			}
			if res.LicenseExpirationDate == "" && (docType == "license" || (docType == "auto" && gemRes.DocType == "license")) {
				res.LicenseExpirationDate = gemRes.LicenseExpirationDate
			}
			if res.Nationality == "" {
				res.Nationality = gemRes.Nationality
			}
			res.Engine = "hybrid_local_gemini"
		}
	}

	res.Nationality = normalizeDocNationality(res.Nationality)
	res.Success = res.NationalID != "" || res.DateOfBirth != "" || res.IqamaExpirationDate != "" ||
		res.LicenseExpirationDate != "" || res.Nationality != "" || res.NameEn != "" || res.NameAr != ""
	res.ElapsedMs = time.Since(t0).Milliseconds()

	// Strict ownership check for self-service drivers: reject another person's ID/License card
	var callerEmpID uuid.UUID
	if empIDVal, exists := c.Get("employee_id"); exists {
		if eid, ok := empIDVal.(uuid.UUID); ok {
			callerEmpID = eid
		}
	}
	if callerEmpID != uuid.Nil && res.NationalID != "" {
		roleVal, _ := c.Get("admin_role")
		roleStr := strings.ToUpper(strings.TrimSpace(fmt.Sprint(roleVal)))
		if roleStr == "" || roleStr == "<NIL>" || roleStr == "DRIVER" || roleStr == "EMPLOYEE" {
			if emp, errEmp := h.svc.FindByID(c.Request.Context(), callerEmpID); errEmp == nil && emp != nil {
				ownID := extractASCIIOnlyDigits(emp.NationalID)
				cardID := normalizeSaudiID(res.NationalID)
				if len(ownID) >= 8 && len(cardID) >= 8 && !isSaudiIDMatch(ownID, cardID) {
					if res.Engine == "local_ocr" {
						if gemRes, errGem := callGeminiDocumentOCR(imgB64, docType); errGem == nil && gemRes != nil {
							if gemID := normalizeSaudiID(gemRes.NationalID); gemID != "" {
								res.NationalID = gemID
								cardID = gemID
								res.Engine = "hybrid_local_gemini"
							}
						}
					}
					if !isSaudiIDMatch(ownID, cardID) {
						log.Printf("[ScanDocOwnershipMismatch] emp=%s ownID=%s cardID=%s engine=%s", emp.ID, ownID, cardID, res.Engine)
						c.JSON(http.StatusForbidden, gin.H{
							"error": "هذه الوثيقة لا تخصك — رقم الهوية في الصورة لا يطابق رقم هويتك المسجل",
						})
						return
					}
				}
			}
		}
	}

	if req.ImageURL != "" && res.Success {
		cacheVerifiedDocScan(callerEmpID, req.ImageURL, res)
	}

	c.JSON(http.StatusOK, res)
}

func resolveDocumentImageBase64(rawB64, imageURL string) (string, error) {
	if strings.TrimSpace(rawB64) != "" {
		parts := strings.Split(rawB64, ",")
		return strings.TrimSpace(parts[len(parts)-1]), nil
	}
	u := strings.TrimSpace(imageURL)
	if u == "" {
		return "", fmt.Errorf("missing image")
	}

	// Fast local disk read for /uploads/... files on this server, with local backend Drive-proxy fallback
	if idx := strings.Index(u, "/uploads/"); idx >= 0 {
		rel := strings.TrimPrefix(u[idx:], "/")
		rel = filepath.Clean(rel)
		if strings.HasPrefix(rel, "uploads") && !strings.Contains(rel, "..") {
			for _, base := range []string{".", "/opt/aams-backend"} {
				full := filepath.Join(base, rel)
				if data, err := os.ReadFile(full); err == nil && len(data) > 0 {
					return base64.StdEncoding.EncodeToString(data), nil
				}
			}
		}
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			port := strings.TrimSpace(os.Getenv("PORT"))
			if port == "" {
				port = "8081"
			}
			u = fmt.Sprintf("http://127.0.0.1:%s%s", port, u[idx:])
		}
	}

	if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		parsedURL, errParse := url.Parse(u)
		if errParse != nil || parsedURL == nil {
			return "", fmt.Errorf("invalid image url")
		}
		host := strings.ToLower(parsedURL.Hostname())
		allowedPort := strings.TrimSpace(os.Getenv("PORT"))
		if allowedPort == "" {
			allowedPort = "8081"
		}
		isInternalUploads := host == "127.0.0.1" && parsedURL.Port() == allowedPort
		isTrustedPublic := parsedURL.Scheme == "https" && (host == "aams.kerd2sy.com" || host == "api.kerd2sy.com")
		allowed := (isInternalUploads || isTrustedPublic) &&
			strings.HasPrefix(parsedURL.Path, "/uploads/") &&
			!strings.Contains(parsedURL.Path, "..")
		if !allowed {
			return "", fmt.Errorf("blocked untrusted image source")
		}
		client := &http.Client{
			Timeout: 8 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		resp, err := client.Get(parsedURL.String())
		if err != nil {
			return "", err
		}
		defer func() { _ = resp.Body.Close() }()
		data, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
		if err != nil {
			return "", err
		}
		return base64.StdEncoding.EncodeToString(data), nil
	}
	return "", fmt.Errorf("unsupported image source")
}
