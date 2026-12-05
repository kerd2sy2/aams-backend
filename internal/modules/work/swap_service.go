package work

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
)

type VehicleSwapEntry struct {
	FromPlate     string    `json:"from_plate"`
	StartKM       float64   `json:"start_km"`
	EndKM         float64   `json:"end_km"`
	Distance      float64   `json:"distance"`
	EndKMImage    string    `json:"end_km_image,omitempty"`
	ToPlate       string    `json:"to_plate"`
	NewStartKM    float64   `json:"new_start_km"`
	NewPlateImage string    `json:"new_plate_image,omitempty"`
	SwappedAt     time.Time `json:"swapped_at"`
	SwappedBy     string    `json:"swapped_by"`
	Reason        string    `json:"reason,omitempty"`
}

type SwapVehicleRequest struct {
	EmployeeID          string  `json:"employee_id"`
	OldEndKM            float64 `json:"old_end_km" binding:"gte=0"`
	OldEndKMImage       string  `json:"old_end_km_image"`
	NewMotorcycleNumber string  `json:"new_motorcycle_number" binding:"required"`
	NewVehicleType      string  `json:"new_vehicle_type"`
	NewStartKM          float64 `json:"new_start_km" binding:"gte=0"`
	NewPlateImage       string  `json:"new_plate_image"`
	Reason              string  `json:"reason"`
}

func normalizePlateCompare(p string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(p)), ""))
}

func (s *workService) SwapVehicle(
	ctx context.Context,
	req SwapVehicleRequest,
	actorName, actorRole string,
	actorBranchID *uuid.UUID,
	isSupervisor bool,
) (*WorkSession, error) {
	if math.IsNaN(req.OldEndKM) || math.IsInf(req.OldEndKM, 0) || req.OldEndKM < 0 ||
		math.IsNaN(req.NewStartKM) || math.IsInf(req.NewStartKM, 0) || req.NewStartKM < 0 {
		return nil, errors.New("قراءة العداد غير صالحة")
	}

	empID, err := uuid.Parse(strings.TrimSpace(req.EmployeeID))
	if err != nil {
		return nil, errors.New("معرف الموظف غير صالح")
	}

	newPlate := strings.TrimSpace(req.NewMotorcycleNumber)
	if newPlate == "" {
		return nil, errors.New("يرجى اختيار الدباب الجديد")
	}

	// Enforce branch isolation for non-global supervisors/admins
	var empBranchID *uuid.UUID
	if s.empProvider != nil {
		emp, empErr := s.empProvider.GetEmployee(ctx, empID)
		if empErr != nil || emp == nil {
			return nil, errors.New("الموظف غير موجود")
		}
		empBranchID = emp.BranchID
		if isSupervisor && actorBranchID != nil {
			if emp.BranchID == nil || *emp.BranchID != *actorBranchID {
				return nil, errors.New("غير مصرح لك بتبديل دباب لمندوب خارج فرعك")
			}
		}
	}

	var session *WorkSession
	var oldPlate string

	if err := s.repo.ExecInTx(ctx, func(txRepo WorkRepository) error {
		lockedSess, findErr := txRepo.FindActiveSessionByEmployeeIDForUpdate(ctx, empID)
		if findErr != nil || lockedSess == nil {
			return errors.New("لا توجد وردية نشطة حالياً لهذا المندوب")
		}
		session = lockedSess

		oldPlate = strings.TrimSpace(session.MotorcycleNumber)
		if oldPlate != "" && normalizePlateCompare(oldPlate) == normalizePlateCompare(newPlate) {
			return errors.New("الدباب الجديد هو نفسه الدباب الحالي للوردية")
		}

		// Normalize odometer readings for Bajaj Boxer (tenths digit) if applicable
		isBroken := strings.Contains(oldPlate, "7569") || strings.Contains(oldPlate, "8043")
		if oldPlate != "" && s.vehicleProvider != nil {
			if vInfo, errInfo := s.vehicleProvider.GetVehicleInfo(ctx, oldPlate); errInfo == nil && vInfo != nil {
				req.OldEndKM = normalizeOdometerByBrand(req.OldEndKM, vInfo.Brand)
				if vInfo.IsOdometerBroken {
					isBroken = true
				}
			}
		}
		if s.vehicleProvider != nil {
			if vInfo, errInfo := s.vehicleProvider.GetVehicleInfo(ctx, newPlate); errInfo == nil && vInfo != nil {
				req.NewStartKM = normalizeOdometerByBrand(req.NewStartKM, vInfo.Brand)
			}
		}

		if (!isBroken && req.OldEndKM < session.StartKM) || (isBroken && req.OldEndKM > 0 && req.OldEndKM < session.StartKM) {
			return errors.New("عداد نهاية الدباب القديم لا يمكن أن يكون أقل من عداد البداية")
		}

		segmentDist := 0.0
		if req.OldEndKM >= session.StartKM {
			segmentDist = req.OldEndKM - session.StartKM
		}

		oldImg := req.OldEndKMImage
		if s.storage != nil && strings.HasPrefix(oldImg, "data:image") {
			if savedURL, sErr := s.storage.SaveBase64Image(oldImg, "odometer"); sErr == nil && savedURL != "" {
				oldImg = savedURL
			}
		}
		newPlateImg := req.NewPlateImage
		if s.storage != nil && strings.HasPrefix(newPlateImg, "data:image") {
			if savedURL, sErr := s.storage.SaveBase64Image(newPlateImg, "plates"); sErr == nil && savedURL != "" {
				newPlateImg = savedURL
			}
		}

		var swaps []VehicleSwapEntry
		if strings.TrimSpace(session.VehicleSwapsJSON) != "" {
			_ = json.Unmarshal([]byte(session.VehicleSwapsJSON), &swaps)
		}
		swaps = append(swaps, VehicleSwapEntry{
			FromPlate:     oldPlate,
			StartKM:       session.StartKM,
			EndKM:         req.OldEndKM,
			Distance:      segmentDist,
			EndKMImage:    oldImg,
			ToPlate:       newPlate,
			NewStartKM:    req.NewStartKM,
			NewPlateImage: newPlateImg,
			SwappedAt:     time.Now(),
			SwappedBy:     actorName,
			Reason:        strings.TrimSpace(req.Reason),
		})
		if b, mErr := json.Marshal(swaps); mErr == nil {
			session.VehicleSwapsJSON = string(b)
		}

		newVehicleType := strings.TrimSpace(req.NewVehicleType)
		if newVehicleType == "" {
			newVehicleType = session.VehicleType
		}
		if newVehicleType == "" {
			newVehicleType = "motorcycle"
		}

		// Keep StartTime untouched so the shift timer runs continuously!
		session.PriorDistance += segmentDist
		session.MotorcycleNumber = newPlate
		session.VehicleType = newVehicleType
		session.StartKM = req.NewStartKM
		session.OriginalStartKM = req.NewStartKM
		if newPlateImg != "" {
			session.StartPlateImage = newPlateImg
		}
		if isSupervisor {
			session.IsEditedBySupervisor = true
			if actorName != "" {
				session.EditedByName = actorName
			}
		}

		return txRepo.Update(ctx, session)
	}); err != nil {
		return nil, err
	}

	// Update old bike odometer so oil tracking & next driver see the exact closing reading
	if s.vehicleProvider != nil {
		if oldPlate != "" && req.OldEndKM > 0 {
			_ = s.vehicleProvider.UpdateVehicleKM(ctx, oldPlate, req.OldEndKM)
		}
		_, _ = s.vehicleProvider.EnsureVehicleExists(ctx, newPlate, session.VehicleType, empBranchID, req.NewStartKM)
		if req.NewStartKM > 0 {
			_ = s.vehicleProvider.SyncVehicleKMOnStart(ctx, newPlate, req.NewStartKM)
		}
	}

	if s.empProvider != nil {
		_ = s.empProvider.UpdateEmployeeOnStartWork(ctx, empID, "", "", newPlate)
	}

	return session, nil
}
