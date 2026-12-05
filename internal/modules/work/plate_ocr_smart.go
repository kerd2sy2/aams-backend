package work

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

func (s *workService) lookupLearnedCorrection(ctx context.Context, rawText string) (digits, enLetters, arLetters string, found bool) {
	db := s.getWorkDB()
	if db == nil {
		return "", "", "", false
	}
	key := makeCorrectionRawKey(rawText)
	if len(key) < 4 {
		return "", "", "", false
	}
	var row struct {
		ConfirmedDigits    string `gorm:"column:confirmed_digits"`
		ConfirmedEnLetters string `gorm:"column:confirmed_en_letters"`
		ConfirmedArLetters string `gorm:"column:confirmed_ar_letters"`
	}
	err := db.WithContext(ctx).Table("plate_ocr_corrections").
		Select("confirmed_digits, confirmed_en_letters, confirmed_ar_letters").
		Where("raw_key = ?", key).
		First(&row).Error
	if err == nil && row.ConfirmedDigits != "" && row.ConfirmedEnLetters != "" {
		return row.ConfirmedDigits, row.ConfirmedEnLetters, row.ConfirmedArLetters, true
	}
	return "", "", "", false
}

var digitLookalikeReplacer = strings.NewReplacer(
	"Z", "7", "L", "4", "O", "0", "Q", "0", "I", "1", "S", "5", "B", "8", "G", "6", "T", "7",
)

func hammingDist4(a, b string) int {
	if len(a) != 4 || len(b) != 4 {
		return 99
	}
	d := 0
	for i := 0; i < 4; i++ {
		if a[i] != b[i] {
			d++
		}
	}
	return d
}

func (s *workService) matchAgainstLiveFleet(ctx context.Context, rawText, digits, enLetters string) (string, string, string, bool) {
	db := s.getWorkDB()
	if db == nil {
		return digits, enLetters, formatEnToArLetters(enLetters), false
	}
	var plates []string
	if err := db.WithContext(ctx).Table("vehicles").Where("deleted_at IS NULL AND plate_number IS NOT NULL").Pluck("plate_number", &plates).Error; err != nil {
		return digits, enLetters, formatEnToArLetters(enLetters), false
	}

	rawClean := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(rawText), "KSA", ""))
	rawAlnum := nonAlnumRegex.ReplaceAllString(rawClean, "")
	rawDigitsNorm := digitLookalikeReplacer.Replace(rawAlnum)

	bestScore := 0
	secondScore := 0
	var bestPlate [3]string

	for _, p := range plates {
		fd, fe, fa := normalizePlateParts(p)
		if fd == "" || fe == "" {
			continue
		}
		score := 0

		// 1. Direct parsed digits match
		if digits == fd {
			score += 65
		} else if len(fd) == 4 && strings.Contains(rawDigitsNorm, fd) {
			// Handles noisy OCR like "204339544ZAJ" or "5LLZAJ" -> "5447AJ"!
			score += 60
		} else if len(digits) == 4 && hammingDist4(digits, fd) == 1 {
			score += 42
		} else if len(digits) == 3 && strings.HasPrefix(fd, digits) {
			score += 38
		}

		// 2. Letters match (parsed or inside rawText)
		if enLetters != "" && enLetters == fe {
			score += 40
		} else if len(fe) >= 2 && strings.Contains(rawAlnum, fe) {
			score += 36
		} else if len(fe) >= 2 && (strings.Contains(rawAlnum, string(fe[0])) || strings.Contains(rawAlnum, string(fe[1]))) {
			score += 16
		}

		if score > bestScore {
			secondScore = bestScore
			bestScore = score
			bestPlate = [3]string{fd, fe, fa}
		} else if score > secondScore {
			secondScore = score
		}
	}

	// Confident unique fleet match
	if bestScore >= 76 && bestScore > secondScore {
		return bestPlate[0], bestPlate[1], bestPlate[2], true
	}
	return digits, enLetters, formatEnToArLetters(enLetters), false
}

func (s *workService) saveLearnedSampleAsync(rawText, digits, enLetters, arLetters, engine string, conf float64, wasCorrected bool, employeeID string, imageBase64 string) {
	db := s.getWorkDB()
	if db == nil || digits == "" || enLetters == "" {
		return
	}
	go func() {
		bgCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		fullPlate := fmt.Sprintf("%s %s", digits, arLetters)

		// 1. Save learned correction mapping so local OCR improves automatically
		if key := makeCorrectionRawKey(rawText); len(key) >= 4 {
			_ = db.WithContext(bgCtx).Exec(`
				INSERT INTO plate_ocr_corrections (raw_key, confirmed_digits, confirmed_en_letters, confirmed_ar_letters, full_plate, hit_count, updated_at)
				VALUES (?, ?, ?, ?, ?, 1, NOW())
				ON CONFLICT (raw_key) DO UPDATE SET
					confirmed_digits = EXCLUDED.confirmed_digits,
					confirmed_en_letters = EXCLUDED.confirmed_en_letters,
					confirmed_ar_letters = EXCLUDED.confirmed_ar_letters,
					full_plate = EXCLUDED.full_plate,
					hit_count = plate_ocr_corrections.hit_count + 1,
					updated_at = NOW()
			`, key, digits, enLetters, arLetters, fullPlate).Error
		}

		// 2. Save labeled image to dataset folder for future YOLO/OCR fine-tuning
		savedPath := ""
		if strings.TrimSpace(imageBase64) != "" {
			cleanB64 := imageBase64
			if idx := strings.Index(cleanB64, ","); idx != -1 {
				cleanB64 = cleanB64[idx+1:]
			}
			if imgBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(cleanB64)); err == nil && len(imgBytes) > 500 && len(imgBytes) <= 5*1024*1024 {
				mimeType := http.DetectContentType(imgBytes)
				if mimeType == "image/jpeg" || mimeType == "image/png" || mimeType == "image/webp" {
					folderName := fmt.Sprintf("%s_%s", digits, enLetters)
					dir := filepath.Join("/opt/aams-backend/uploads/plate_dataset", folderName)
					if mkErr := os.MkdirAll(dir, 0750); mkErr == nil {
						fileName := fmt.Sprintf("%d_%s.jpg", time.Now().UnixMilli(), uuid.NewString()[:8])
						fullPath := filepath.Join(dir, fileName)
						if wErr := os.WriteFile(fullPath, imgBytes, 0600); wErr == nil {
							savedPath = fullPath
						}
					}
				}
			}
		}

		var empUUID *uuid.UUID
		if parsedID, err := uuid.Parse(strings.TrimSpace(employeeID)); err == nil {
			empUUID = &parsedID
		}
		_ = db.WithContext(bgCtx).Exec(`
			INSERT INTO plate_training_samples (employee_id, confirmed_plate, raw_ocr_text, engine_used, confidence, was_corrected, image_path, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, NOW())
		`, empUUID, fullPlate, rawText, engine, conf, wasCorrected, savedPath).Error
	}()
}

// ScanPlateImageSmart runs: Tier 1 Local OpenCV+RapidOCR -> Tier 2 Self-Learning Memory + Live Fleet Match -> Tier 3 Optional Gemini Vision Fallback (never fails if API has no credits!)
func (s *workService) ScanPlateImageSmart(ctx context.Context, imageBase64 string) (map[string]interface{}, error) {
	var rawText, digits, enLetters, arLetters, engine string
	var conf float64

	// Tier 1: Local Free OpenCV + RapidOCR microservice on VPS (zero API cost)
	if localRes, err := s.callLocalPlateOCR(ctx, imageBase64); err == nil && localRes != nil {
		rawText = localRes.RawText
		digits = localRes.Digits
		enLetters = localRes.EnLetters
		arLetters = localRes.ArLetters
		conf = localRes.Confidence
		engine = localRes.Engine
	}

	// Tier 2A: Check Self-Learning Correction Memory
	if rawText != "" {
		if ld, le, la, ok := s.lookupLearnedCorrection(ctx, rawText); ok {
			digits, enLetters, arLetters = ld, le, la
			conf = 0.96
			engine = "local_learned"
		}
	}

	// Tier 2B: Smart Fuzzy Match against Live Fleet DB (vehicles table)
	// CRITICAL RULE: If local OCR already read a clean 4-digit + 2-letter plate with high confidence (>= 0.78),
	// NEVER overwrite its digits with a neighbor plate (e.g. never turn 8044 BE into 8043 BE!).
	// Only run fuzzy Hamming-distance fleet recovery when OCR was partial/noisy (missing digits/letters or conf < 0.78).
	hasCleanFullRead := len(digits) == 4 && len(enLetters) >= 2 && conf >= 0.78
	if !hasCleanFullRead && (digits != "" || rawText != "") {
		fd, fe, fa, matched := s.matchAgainstLiveFleet(ctx, rawText, digits, enLetters)
		if matched {
			digits, enLetters, arLetters = fd, fe, fa
			if conf < 0.90 {
				conf = 0.90
			}
			if engine == "" || engine == "local_rapidocr" {
				engine = "local_fleet_smart"
			}
		}
	}

	// Tier 3: Optional Gemini Vision fallback ONLY if local engine couldn't get a high-confidence plate.
	// Gracefully ignored if Gemini has no quota/credits or fails!
	if (digits == "" || enLetters == "" || conf < 0.78) && strings.TrimSpace(os.Getenv("GEMINI_API_KEY")) != "" {
		if gd, ge, _, gErr := s.callGeminiPlateVision(ctx, imageBase64); gErr == nil && gd != "" && ge != "" {
			fd, fe, fa, _ := s.matchAgainstLiveFleet(ctx, gd+" "+ge, gd, ge)
			digits, enLetters, arLetters = fd, fe, fa
			conf = 0.95
			engine = "gemini_fallback"
			s.saveLearnedSampleAsync(rawText, digits, enLetters, arLetters, engine, conf, rawText != "", "", imageBase64)
		}
	} else if digits != "" && enLetters != "" && conf >= 0.85 {
		// Auto-collect high-confidence local scans for continuous self-learning
		s.saveLearnedSampleAsync(rawText, digits, enLetters, arLetters, engine, conf, false, "", imageBase64)
	}

	if digits == "" || enLetters == "" {
		return map[string]interface{}{
			"success":    false,
			"digits":     digits,
			"letters":    arLetters,
			"raw_text":   rawText,
			"engine":     engine,
			"confidence": conf,
			"message":    "لم يتم التعرف على اللوحة بوضوح",
		}, nil
	}

	if arLetters == "" {
		arLetters = formatEnToArLetters(enLetters)
	}
	fullPlate := strings.TrimSpace(digits + " " + arLetters)

	return map[string]interface{}{
		"success":         true,
		"digits":          digits,
		"letters":         arLetters,
		"arabic_digits":   toArabicPlateDigits(digits),
		"arabic_letters":  arLetters,
		"english_letters": enLetters,
		"full_plate":      fullPlate,
		"raw_text":        rawText,
		"engine":          engine,
		"confidence":      conf,
	}, nil
}

func (s *workService) RecordPlateFeedback(ctx context.Context, req PlateFeedbackRequest) error {
	digits, enLetters, arLetters := normalizePlateParts(req.ConfirmedPlate)
	if digits == "" || enLetters == "" {
		return nil
	}
	s.saveLearnedSampleAsync(
		req.RawOCRText,
		digits,
		enLetters,
		arLetters,
		req.EngineUsed,
		req.Confidence,
		req.WasCorrected,
		req.EmployeeID,
		req.Image,
	)
	return nil
}
