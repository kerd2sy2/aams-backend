package hr_legal

import (
	"context"
	"fmt"
	"strings"
	"time"

	"delivery-backend/pkg/database"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 4. Leave Request
func (r *gormHRLegalRepository) CreateLeaveRequest(ctx context.Context, req *LeaveRequest) error {
	return r.db.WithContext(ctx).Create(req).Error
}

func (r *gormHRLegalRepository) UpdateLeaveRequest(ctx context.Context, req *LeaveRequest) error {
	return r.db.WithContext(ctx).Save(req).Error
}

func (r *gormHRLegalRepository) DeleteLeaveRequest(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Delete(&LeaveRequest{}, "id = ?", id).Error
}

func (r *gormHRLegalRepository) FindLeaveRequestByID(ctx context.Context, id uuid.UUID) (*LeaveRequest, error) {
	var req LeaveRequest
	if err := r.db.WithContext(ctx).First(&req, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &req, nil
}

func (r *gormHRLegalRepository) FindLeaveRequests(ctx context.Context, filter LeaveRequestFilter) ([]LeaveRequest, int64, error) {
	var list []LeaveRequest
	var total int64
	db := r.db.WithContext(ctx).Model(&LeaveRequest{})

	if filter.BranchID != nil && *filter.BranchID != uuid.Nil {
		db = db.Joins("JOIN employees emp ON emp.id = leave_requests.employee_id").
			Where("emp.branch_id = ?", *filter.BranchID)
	}
	if filter.EmployeeID != nil {
		db = db.Where("leave_requests.employee_id = ?", *filter.EmployeeID)
	}
	if filter.Status != "" {
		db = db.Where("leave_requests.status = ?", filter.Status)
	}
	if filter.LeaveType != "" {
		db = db.Where("leave_requests.leave_type = ?", filter.LeaveType)
	}

	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	limit := filter.GetEffectiveLimit()
	page := filter.GetEffectivePage()
	offset := (page - 1) * limit

	err := db.Order("leave_requests.created_at DESC").Offset(offset).Limit(limit).Find(&list).Error
	return list, total, err
}

func (r *gormHRLegalRepository) CountPendingLeaveRequests(ctx context.Context, branchID *uuid.UUID) (int64, error) {
	var count int64
	q := r.db.WithContext(ctx).Model(&LeaveRequest{}).Where("leave_requests.status = ?", "PENDING")
	if branchID != nil && *branchID != uuid.Nil {
		q = q.Joins("JOIN employees emp ON emp.id = leave_requests.employee_id").
			Where("emp.branch_id = ?", *branchID)
	}
	err := q.Count(&count).Error
	return count, err
}

// 5. Traffic Violation
func (r *gormHRLegalRepository) CreateViolation(ctx context.Context, v *TrafficViolation) error {
	return r.db.WithContext(ctx).Create(v).Error
}

func (r *gormHRLegalRepository) UpdateViolation(ctx context.Context, v *TrafficViolation) error {
	return r.db.WithContext(ctx).Save(v).Error
}

func (r *gormHRLegalRepository) DeleteViolation(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Delete(&TrafficViolation{}, "id = ?", id).Error
}

func (r *gormHRLegalRepository) FindViolationByID(ctx context.Context, id uuid.UUID) (*TrafficViolation, error) {
	var v TrafficViolation
	if err := r.db.WithContext(ctx).First(&v, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &v, nil
}

func (r *gormHRLegalRepository) FindViolationByIDForUpdate(ctx context.Context, id uuid.UUID) (*TrafficViolation, error) {
	var v TrafficViolation
	q := r.db.WithContext(ctx).Where("id = ?", id)
	if r.db.Name() == "postgres" {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.First(&v).Error; err != nil {
		return nil, err
	}
	return &v, nil
}

func (r *gormHRLegalRepository) FindViolations(ctx context.Context, filter TrafficViolationFilter) ([]TrafficViolation, int64, float64, float64, error) {
	var list []TrafficViolation
	var total int64
	var totalAmount float64
	var deductedAmount float64

	db := r.db.WithContext(ctx).Model(&TrafficViolation{})

	if filter.EmployeeID != nil {
		db = db.Where("traffic_violations.employee_id = ?", *filter.EmployeeID)
	} else if filter.BranchID != nil {
		db = db.Where("traffic_violations.branch_id = ?", *filter.BranchID)
	}

	if filter.Status != "" {
		db = db.Where("traffic_violations.status = ?", filter.Status)
	}
	if rt := strings.ToUpper(strings.TrimSpace(filter.RecordType)); rt == "PENALTY" {
		db = db.Where("traffic_violations.record_type = ?", "PENALTY")
	} else if rt == "TRAFFIC" {
		db = db.Where("(traffic_violations.record_type = ? OR traffic_violations.record_type = '' OR traffic_violations.record_type IS NULL)", "TRAFFIC")
	}
	if filter.StartDate != "" {
		if t, err := time.Parse("2006-01-02", strings.TrimSpace(filter.StartDate)); err == nil {
			db = db.Where("traffic_violations.violation_date >= ?", t.Format("2006-01-02")+" 00:00:00")
		}
	}
	if filter.EndDate != "" {
		if t, err := time.Parse("2006-01-02", strings.TrimSpace(filter.EndDate)); err == nil {
			db = db.Where("traffic_violations.violation_date <= ?", t.Format("2006-01-02")+" 23:59:59")
		}
	}
	if filter.Search != "" {
		s := "%" + database.EscapeLike(filter.Search) + "%"
		like := r.likeOp()
		db = db.Where(fmt.Sprintf("traffic_violations.violation_number %s ? OR traffic_violations.vehicle_plate %s ? OR traffic_violations.reason %s ?", like, like, like), s, s, s)
	}

	if err := db.Count(&total).Error; err != nil {
		return nil, 0, 0, 0, err
	}

	type Sums struct {
		TotalAmount    float64 `gorm:"column:total_amount"`
		DeductedAmount float64 `gorm:"column:deducted_amount"`
	}
	var sums Sums
	_ = db.Session(&gorm.Session{}).
		Select("COALESCE(SUM(amount), 0) AS total_amount, COALESCE(SUM(paid_amount), 0) AS deducted_amount").
		Scan(&sums).Error
	totalAmount = sums.TotalAmount
	deductedAmount = sums.DeductedAmount

	limit := filter.GetEffectiveLimit()
	page := filter.GetEffectivePage()
	offset := (page - 1) * limit

	err := db.Session(&gorm.Session{}).
		Order("traffic_violations.violation_date DESC, traffic_violations.created_at DESC").
		Offset(offset).
		Limit(limit).
		Find(&list).Error
	if err != nil {
		return nil, 0, 0, 0, err
	}

	empIDSet := make(map[uuid.UUID]struct{})
	var empIDs []uuid.UUID
	for _, v := range list {
		if v.EmployeeID != nil && *v.EmployeeID != uuid.Nil {
			if _, ok := empIDSet[*v.EmployeeID]; !ok {
				empIDSet[*v.EmployeeID] = struct{}{}
				empIDs = append(empIDs, *v.EmployeeID)
			}
		}
	}
	if len(empIDs) > 0 {
		var emps []ViolationEmployeeSummary
		if empErr := r.db.WithContext(ctx).Table("employees").
			Select("id, name, key_number, phone, national_id").
			Where("id IN ?", empIDs).
			Find(&emps).Error; empErr == nil {
			empMap := make(map[uuid.UUID]*ViolationEmployeeSummary, len(emps))
			for i := range emps {
				e := emps[i]
				empMap[e.ID] = &e
			}
			for i := range list {
				if list[i].EmployeeID != nil {
					if summary, ok := empMap[*list[i].EmployeeID]; ok {
						list[i].Employee = summary
					}
				}
			}
		}
	}

	return list, total, totalAmount, deductedAmount, nil
}

func (r *gormHRLegalRepository) GetEmployeeInfo(ctx context.Context, empID uuid.UUID) (*EmployeeInfo, error) {
	var emp EmployeeInfo
	err := r.db.WithContext(ctx).Table("employees").Where("id = ? AND deleted_at IS NULL", empID).First(&emp).Error
	if err != nil {
		return nil, err
	}
	return &emp, nil
}

func (r *gormHRLegalRepository) SaveNotification(ctx context.Context, empID uuid.UUID, branchID *uuid.UUID, title, body, notifType string) error {
	return r.db.WithContext(ctx).Table("notifications").Create(map[string]interface{}{
		"id":          uuid.New(),
		"employee_id": empID,
		"branch_id":   branchID,
		"title":       title,
		"body":        body,
		"type":        notifType,
		"status":      "unread",
		"created_at":  time.Now(),
		"updated_at":  time.Now(),
	}).Error
}

func (r *gormHRLegalRepository) SaveNotificationsBatch(ctx context.Context, empIDs []uuid.UUID, branchID *uuid.UUID, title, body, notifType string) error {
	if len(empIDs) == 0 {
		return nil
	}
	now := time.Now()
	rows := make([]map[string]interface{}, 0, len(empIDs))
	for _, empID := range empIDs {
		rows = append(rows, map[string]interface{}{
			"id":          uuid.New(),
			"employee_id": empID,
			"branch_id":   branchID,
			"title":       title,
			"body":        body,
			"type":        notifType,
			"status":      "unread",
			"created_at":  now,
			"updated_at":  now,
		})
	}
	return r.db.WithContext(ctx).Table("notifications").CreateInBatches(rows, 50).Error
}

// 6. Fuel Log
func (r *gormHRLegalRepository) CreateFuelLog(ctx context.Context, log *FuelLog) error {
	return r.db.WithContext(ctx).Create(log).Error
}

func (r *gormHRLegalRepository) UpdateFuelLog(ctx context.Context, log *FuelLog) error {
	return r.db.WithContext(ctx).Save(log).Error
}

func (r *gormHRLegalRepository) DeleteFuelLog(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Delete(&FuelLog{}, "id = ?", id).Error
}

func (r *gormHRLegalRepository) FindFuelLogByID(ctx context.Context, id uuid.UUID) (*FuelLog, error) {
	var log FuelLog
	if err := r.db.WithContext(ctx).First(&log, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &log, nil
}

func (r *gormHRLegalRepository) FindFuelLogs(ctx context.Context, filter FuelLogFilter) ([]FuelLog, int64, error) {
	var list []FuelLog
	var total int64
	db := r.db.WithContext(ctx).Model(&FuelLog{})

	if filter.BranchID != nil {
		db = db.Where("branch_id = ?", *filter.BranchID)
	}
	if filter.EmployeeID != nil {
		db = db.Where("employee_id = ?", *filter.EmployeeID)
	}
	if filter.Plate != "" {
		db = db.Where("vehicle_plate = ?", filter.Plate)
	}
	if filter.StartDate != "" {
		if t, err := time.Parse("2006-01-02", strings.TrimSpace(filter.StartDate)); err == nil {
			db = db.Where("fuel_date >= ?", t.Format("2006-01-02")+" 00:00:00")
		}
	}
	if filter.EndDate != "" {
		if t, err := time.Parse("2006-01-02", strings.TrimSpace(filter.EndDate)); err == nil {
			db = db.Where("fuel_date <= ?", t.Format("2006-01-02")+" 23:59:59")
		}
	}
	if filter.Search != "" {
		s := "%" + database.EscapeLike(filter.Search) + "%"
		like := r.likeOp()
		db = db.Where(fmt.Sprintf("station_name %s ? OR vehicle_plate %s ?", like, like), s, s)
	}

	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	limit := filter.GetEffectiveLimit()
	page := filter.GetEffectivePage()
	offset := (page - 1) * limit

	err := db.Order("fuel_date DESC, created_at DESC").Offset(offset).Limit(limit).Find(&list).Error
	return list, total, err
}
