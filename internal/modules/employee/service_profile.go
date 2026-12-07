package employee

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"time"

	"delivery-backend/pkg/middleware"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

func (s *employeeService) SetLocalizedName(ctx context.Context, id uuid.UUID, lang, name string) (string, error) {
	cleanLang := strings.ToLower(strings.TrimSpace(lang))
	cleanName := strings.TrimSpace(name)
	if cleanLang == "" || cleanName == "" {
		return "", errors.New("الاسم واللغة مطلوبان")
	}
	if cleanLang != "en" && cleanLang != "ur" && cleanLang != "bn" {
		return "", errors.New("لغة غير مدعومة")
	}
	emp, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return "", ErrEmployeeNotFound
	}
	namesMap := map[string]string{}
	if strings.TrimSpace(emp.LocalizedNames) != "" {
		_ = json.Unmarshal([]byte(emp.LocalizedNames), &namesMap)
	}
	namesMap[cleanLang] = cleanName
	b, err := json.Marshal(namesMap)
	if err != nil {
		return "", err
	}
	updated := string(b)
	if err := s.repo.UpdateLocalizedNames(ctx, id, updated); err != nil {
		return "", err
	}
	return updated, nil
}

func isSafeProfileImageURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return true
	}
	if len(trimmed) > 500 || strings.Contains(trimmed, "..") {
		return false
	}
	lower := strings.ToLower(trimmed)
	return strings.HasPrefix(trimmed, "/uploads/") ||
		strings.HasPrefix(trimmed, "/api/v1/uploads/") ||
		strings.HasPrefix(lower, "https://")
}

func (s *employeeService) UpdateMyProfile(ctx context.Context, id uuid.UUID, req UpdateMyProfileRequest) (*Employee, error) {
	emp, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, ErrEmployeeNotFound
	}

	// Never allow self-service modification of Arabic emp.Name; only non-Arabic localized_names
	if req.LocalizedName != nil {
		cleanLang := strings.ToLower(strings.TrimSpace(req.Language))
		cleanName := strings.TrimSpace(*req.LocalizedName)
		if (cleanLang == "en" || cleanLang == "ur" || cleanLang == "bn") && cleanName != "" {
			namesMap := map[string]string{}
			if strings.TrimSpace(emp.LocalizedNames) != "" {
				_ = json.Unmarshal([]byte(emp.LocalizedNames), &namesMap)
			}
			namesMap[cleanLang] = cleanName
			if b, errMarshal := json.Marshal(namesMap); errMarshal == nil {
				emp.LocalizedNames = string(b)
			}
		}
	}

	if req.Nationality != nil {
		emp.Nationality = strings.TrimSpace(*req.Nationality)
	}

	// Note: Manual editing of iqama_expiration_date / license_expiration_date is restricted to Supervisors & Admins.
	// For self-service drivers, expiry dates are ONLY updated automatically via verified OCR when uploading a new document photo below.

	if req.Phone != nil {
		v := strings.TrimSpace(*req.Phone)
		if v != "" {
			emp.Phone = v
		}
	}

	if req.PersonalImage != nil {
		v := strings.TrimSpace(*req.PersonalImage)
		if v != "" {
			if !isSafeProfileImageURL(v) {
				return nil, errors.New("رابط الصورة الشخصية غير صالح")
			}
			emp.PersonalImage = v
		}
	}

	if req.NationalIDImage != nil {
		v := strings.TrimSpace(*req.NationalIDImage)
		if v != "" {
			if !isSafeProfileImageURL(v) {
				return nil, errors.New("رابط صورة الهوية غير صالح")
			}
			emp.NationalIDImage = v
			// Use server-verified OCR cache from /scan-document first (instant, zero duplicate API call), else run OCR now
			ocr, fromCache := getCachedDocScan(id, v)
			if !fromCache || ocr.IqamaExpirationDate == "" {
				if imgB64, errImg := resolveDocumentImageBase64("", v); errImg == nil && imgB64 != "" {
					if !fromCache {
						ocr = callLocalDocumentOCR(imgB64, "iqama")
					}
					if ocr.IqamaExpirationDate == "" || ocr.NationalID == "" || ocr.DateOfBirth == "" || ocr.Nationality == "" {
						if gem, errG := callGeminiDocumentOCR(imgB64, "iqama"); errG == nil && gem != nil {
							if ocr.NationalID == "" {
								ocr.NationalID = gem.NationalID
							}
							if ocr.IqamaExpirationDate == "" {
								ocr.IqamaExpirationDate = gem.IqamaExpirationDate
							}
							if ocr.DateOfBirth == "" {
								ocr.DateOfBirth = gem.DateOfBirth
							}
							if ocr.Nationality == "" {
								ocr.Nationality = gem.Nationality
							}
						}
					}
				}
			}
			if ocr.NationalID != "" {
				ownID := extractASCIIOnlyDigits(emp.NationalID)
				cardID := normalizeSaudiID(ocr.NationalID)
				if len(ownID) >= 8 && len(cardID) >= 8 && !isSaudiIDMatch(ownID, cardID) {
					// Re-verify with Gemini Vision before rejecting if result came only from local OCR
					if ocr.Engine != "hybrid_local_gemini" && ocr.Engine != "gemini" {
						if imgB64, errImg := resolveDocumentImageBase64("", v); errImg == nil && imgB64 != "" {
							if gem, errG := callGeminiDocumentOCR(imgB64, "iqama"); errG == nil && gem != nil {
								if gemID := normalizeSaudiID(gem.NationalID); gemID != "" {
									cardID = gemID
									ocr.NationalID = gemID
									ocr.Engine = "hybrid_local_gemini"
								}
							}
						}
					}
					if !isSaudiIDMatch(ownID, cardID) {
						log.Printf("[IqamaOwnershipMismatch] emp=%s ownID=%s cardID=%s engine=%s", emp.ID, maskIDForLog(ownID), maskIDForLog(cardID), ocr.Engine)
						return nil, errors.New("هذه الإقامة لا تخصك — رقم الهوية في الصورة لا يطابق رقم هويتك")
					}
				}
			}
			if ocr.IqamaExpirationDate != "" {
				d := ocr.IqamaExpirationDate
				emp.IqamaExpirationDate = &d
			}
			if (emp.DateOfBirth == nil || *emp.DateOfBirth == "") && ocr.DateOfBirth != "" {
				d := ocr.DateOfBirth
				emp.DateOfBirth = &d
			}
			if emp.Nationality == "" && ocr.Nationality != "" {
				emp.Nationality = normalizeDocNationality(ocr.Nationality)
			}
		}
	}

	if req.DrivingLicenseImage != nil {
		v := strings.TrimSpace(*req.DrivingLicenseImage)
		if v != "" {
			if !isSafeProfileImageURL(v) {
				return nil, errors.New("رابط صورة الرخصة غير صالح")
			}
			emp.DrivingLicenseImage = v
			ocr, fromCache := getCachedDocScan(id, v)
			if !fromCache || ocr.LicenseExpirationDate == "" {
				if imgB64, errImg := resolveDocumentImageBase64("", v); errImg == nil && imgB64 != "" {
					if !fromCache {
						ocr = callLocalDocumentOCR(imgB64, "license")
					}
					if ocr.LicenseExpirationDate == "" || ocr.NationalID == "" || ocr.DateOfBirth == "" || ocr.Nationality == "" {
						if gem, errG := callGeminiDocumentOCR(imgB64, "license"); errG == nil && gem != nil {
							if ocr.NationalID == "" {
								ocr.NationalID = gem.NationalID
							}
							if ocr.LicenseExpirationDate == "" {
								ocr.LicenseExpirationDate = gem.LicenseExpirationDate
							}
							if ocr.DateOfBirth == "" {
								ocr.DateOfBirth = gem.DateOfBirth
							}
							if ocr.Nationality == "" {
								ocr.Nationality = gem.Nationality
							}
						}
					}
				}
			}
			if ocr.NationalID != "" {
				ownID := extractASCIIOnlyDigits(emp.NationalID)
				cardID := normalizeSaudiID(ocr.NationalID)
				if len(ownID) >= 8 && len(cardID) >= 8 && !isSaudiIDMatch(ownID, cardID) {
					log.Printf("[LicenseOwnershipMismatch] emp=%s ownID=%s cardID=%s engine=%s", emp.ID, maskIDForLog(ownID), maskIDForLog(cardID), ocr.Engine)
					return nil, errors.New("هذه الرخصة لا تخصك — رقم الهوية في الصورة لا يطابق رقم هويتك")
				}
			}
			if ocr.LicenseExpirationDate != "" {
				d := ocr.LicenseExpirationDate
				emp.LicenseExpirationDate = &d
			}
			if (emp.DateOfBirth == nil || *emp.DateOfBirth == "") && ocr.DateOfBirth != "" {
				d := ocr.DateOfBirth
				emp.DateOfBirth = &d
			}
			if emp.Nationality == "" && ocr.Nationality != "" {
				emp.Nationality = normalizeDocNationality(ocr.Nationality)
			}
		}
	}

	if err := s.repo.Update(ctx, emp); err != nil {
		return nil, err
	}
	return emp, nil
}

func (s *employeeService) ChangePassword(ctx context.Context, id uuid.UUID, oldPassword, newPassword string) error {
	emp, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return ErrEmployeeNotFound
	}

	cleanOld := strings.TrimSpace(oldPassword)
	cleanNew := strings.TrimSpace(newPassword)

	// Enforce strictly 4 ASCII digits only (no letters, no symbols)
	newDigits := extractASCIIOnlyDigits(cleanNew)
	if len(cleanNew) != 4 || len(newDigits) != 4 {
		return errors.New("كلمة المرور الجديدة يجب أن تتكون من 4 أرقام فقط (بدون حروف أو رموز)")
	}

	// Allow authenticated employee to omit old_password ONLY during mandatory first-login PIN setup (MustChangePassword == true)
	skipOldCheck := cleanOld == "" && emp.MustChangePassword
	if cleanOld == "" && !emp.MustChangePassword {
		return errors.New("يرجى إدخال كلمة المرور الحالية")
	}

	if !skipOldCheck {
		if emp.PasswordHash != "" {
			if err := bcrypt.CompareHashAndPassword([]byte(emp.PasswordHash), []byte(cleanOld)); err != nil {
				return ErrOldPasswordIncorrect
			}
		} else {
			// Default password: last 4 digits of Phone or National ID / Iqama
			matched := false
			if emp.Phone != "" {
				phoneDigits := extractASCIIOnlyDigits(emp.Phone)
				if len(phoneDigits) >= 4 && cleanOld == phoneDigits[len(phoneDigits)-4:] {
					matched = true
				}
			}
			if !matched && emp.NationalID != "" {
				natDigits := extractASCIIOnlyDigits(emp.NationalID)
				if len(natDigits) >= 4 && cleanOld == natDigits[len(natDigits)-4:] {
					matched = true
				} else if cleanOld == emp.NationalID {
					matched = true
				}
			}
			if !matched {
				return errors.New("كلمة المرور الحالية غير صحيحة (كلمة المرور الافتراضية هي آخر 4 أرقام من رقم الجوال)")
			}
		}
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(cleanNew), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	if err := s.repo.UpdatePassword(ctx, id, string(hashed)); err != nil {
		return err
	}
	s.syncLinkedAdminPassword(ctx, id, string(hashed))
	return nil
}

func isExecutiveResetCaller(role string) bool {
	r := strings.ToUpper(strings.TrimSpace(role))
	return r == "SUPER_ADMIN" || r == "SUPERADMIN" || r == "OWNER" || r == "GENERAL_MANAGER"
}

func isPrivilegedTargetRole(role string) bool {
	r := strings.ToUpper(strings.TrimSpace(role))
	return r == "ADMIN" || r == "SUPER_ADMIN" || r == "SUPERADMIN" || r == "OWNER" || r == "GENERAL_MANAGER" || r == "DEVELOPER"
}

func isProtectedDeveloperAccount(role, username, email string) bool {
	r := strings.ToUpper(strings.TrimSpace(role))
	return r == "SUPER_ADMIN" || r == "SUPERADMIN" ||
		strings.EqualFold(strings.TrimSpace(username), "aams") ||
		strings.EqualFold(strings.TrimSpace(email), "aams@aams-system.internal")
}

func (s *employeeService) CheckPasswordResetAllowed(ctx context.Context, id uuid.UUID, callerRole string) error {
	emp, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return ErrEmployeeNotFound
	}

	callerIsExec := isExecutiveResetCaller(callerRole)
	if !callerIsExec && (isPrivilegedTargetRole(emp.JobRole) || isPrivilegedTargetRole(emp.RoleName)) {
		return ErrResetPasswordForbidden
	}

	if s.adminRepo != nil {
		if linkedAdmin, findErr := s.adminRepo.FindByEmployeeID(ctx, id); findErr == nil && linkedAdmin != nil {
			if isProtectedDeveloperAccount(linkedAdmin.Role, linkedAdmin.Username, linkedAdmin.Email) {
				return ErrResetPasswordForbidden
			}
			if linkedAdmin.RoleObj != nil && isProtectedDeveloperAccount(linkedAdmin.RoleObj.Name, linkedAdmin.Username, linkedAdmin.Email) {
				return ErrResetPasswordForbidden
			}
			if !callerIsExec {
				if isPrivilegedTargetRole(linkedAdmin.Role) || (linkedAdmin.RoleObj != nil && isPrivilegedTargetRole(linkedAdmin.RoleObj.Name)) {
					return ErrResetPasswordForbidden
				}
			}
		}
	}
	return nil
}

func (s *employeeService) ResetPassword(ctx context.Context, id uuid.UUID, newPassword string) error {
	if newPassword == "" {
		emp, err := s.repo.FindByID(ctx, id)
		if err != nil {
			return ErrEmployeeNotFound
		}
		newPassword = emp.NationalID
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	if err := s.repo.UpdatePassword(ctx, id, string(hashed)); err != nil {
		return err
	}
	s.syncLinkedAdminPassword(ctx, id, string(hashed))
	return nil
}

func (s *employeeService) syncLinkedAdminPassword(ctx context.Context, empID uuid.UUID, passwordHash string) {
	if s.adminRepo == nil {
		return
	}
	if linkedAdmin, findErr := s.adminRepo.FindByEmployeeID(ctx, empID); findErr == nil && linkedAdmin != nil {
		if isProtectedDeveloperAccount(linkedAdmin.Role, linkedAdmin.Username, linkedAdmin.Email) {
			return
		}
		now := time.Now().UTC()
		linkedAdmin.Password = passwordHash
		linkedAdmin.MustChangePassword = false
		linkedAdmin.PasswordChangedAt = &now
		_ = s.adminRepo.Update(ctx, linkedAdmin)
		middleware.InvalidateAuthCache(linkedAdmin.ID)
	}
}

func maskIDForLog(id string) string {
	if len(id) <= 4 {
		return "****"
	}
	return "****" + id[len(id)-4:]
}

func extractASCIIOnlyDigits(input string) string {
	var b strings.Builder
	for _, r := range input {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= '٠' && r <= '٩':
			b.WriteRune('0' + (r - '٠'))
		case r >= '۰' && r <= '۹':
			b.WriteRune('0' + (r - '۰'))
		}
	}
	return b.String()
}

// normalizeSaudiID returns a valid 10-digit Saudi Citizen (1...) or Resident/Iqama (2...) ID.
// Explicitly rejects 7... establishment/employer IDs (هوية صاحب العمل) and malformed OCR reads.
func normalizeSaudiID(raw string) string {
	d := extractASCIIOnlyDigits(raw)
	if len(d) != 10 {
		return ""
	}
	if d[0] != '1' && d[0] != '2' {
		return ""
	}
	return d
}

// isSaudiIDMatch checks exact match or 1-digit positional OCR tolerance (9/10 exact matches)
// to prevent false rejections from a single blurry Arabic-Indic digit on digital Absher cards.
func isSaudiIDMatch(ownID, cardID string) bool {
	if ownID == cardID {
		return true
	}
	if len(ownID) != 10 || len(cardID) != 10 {
		return false
	}
	if ownID[0] != cardID[0] {
		return false
	}
	diffs := 0
	for i := 0; i < 10; i++ {
		if ownID[i] != cardID[i] {
			diffs++
		}
	}
	return diffs <= 1
}
