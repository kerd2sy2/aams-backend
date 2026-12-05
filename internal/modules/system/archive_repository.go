package system

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (r *gormSystemRepository) applyArchiveBranchFilter(q *gorm.DB, itemType string, branchID *uuid.UUID) *gorm.DB {
	if branchID == nil {
		return q
	}
	switch itemType {
	case "employees", "vehicles", "maintenance", "violations", "tickets":
		return q.Where("branch_id = ?", *branchID)
	case "documents", "work_sessions", "leaves":
		return q.Where("employee_id IN (SELECT id FROM employees WHERE branch_id = ?)", *branchID)
	case "branches":
		return q.Where("1 = 0")
	default:
		return q.Where("1 = 0")
	}
}

func (r *gormSystemRepository) GetArchivedItems(ctx context.Context, filter ArchiveFilter) ([]ArchivedItemDTO, int64, ArchiveStatsDTO, error) {
	items := make([]ArchivedItemDTO, 0)
	var total int64
	var stats ArchiveStatsDTO

	countArchived := func(itemType, table string) int64 {
		var c int64
		q := r.db.WithContext(ctx).Table(table).Unscoped().Where("deleted_at IS NOT NULL")
		q = r.applyArchiveBranchFilter(q, itemType, filter.BranchID)
		q.Count(&c)
		return c
	}

	// Branch-scoped stats counts across all archivable entities
	stats.TotalEmployees = countArchived("employees", "employees")
	stats.TotalVehicles = countArchived("vehicles", "vehicles")
	stats.TotalBranches = countArchived("branches", "branches")
	stats.TotalDocuments = countArchived("documents", "employee_documents")
	stats.TotalWorkSessions = countArchived("work_sessions", "work_sessions")
	stats.TotalLeaves = countArchived("leaves", "leave_requests")
	stats.TotalMaintenance = countArchived("maintenance", "maintenance_requests")
	stats.TotalViolations = countArchived("violations", "violations")
	stats.TotalTickets = countArchived("tickets", "support_tickets")
	stats.GrandTotal = stats.TotalEmployees + stats.TotalVehicles + stats.TotalBranches + stats.TotalDocuments +
		stats.TotalWorkSessions + stats.TotalLeaves + stats.TotalMaintenance + stats.TotalViolations + stats.TotalTickets

	likeOp := r.likeOperator()
	typeQuery := filter.Type
	if typeQuery == "" || typeQuery == "all" || typeQuery == "employees" {
		var emps []struct {
			ID         uuid.UUID `gorm:"column:id"`
			Name       string    `gorm:"column:name"`
			NationalID string    `gorm:"column:national_id"`
			Phone      string    `gorm:"column:phone"`
			DeletedAt  time.Time `gorm:"column:deleted_at"`
			CreatedAt  time.Time `gorm:"column:created_at"`
		}
		q := r.db.WithContext(ctx).Table("employees").Unscoped().Where("deleted_at IS NOT NULL")
		if filter.BranchID != nil {
			q = q.Where("branch_id = ?", *filter.BranchID)
		}
		if filter.Search != "" {
			s := "%" + filter.Search + "%"
			searchCond := fmt.Sprintf("name %s ? OR national_id %s ? OR phone %s ?", likeOp, likeOp, likeOp)
			q = q.Where(searchCond, s, s, s)
		}
		limit := filter.Limit
		if limit <= 0 {
			limit = 50
		} else if limit > 200 {
			limit = 200
		}
		_ = q.Order("deleted_at DESC").Limit(limit).Scan(&emps).Error
		for _, e := range emps {
			items = append(items, ArchivedItemDTO{
				ID:         e.ID,
				Type:       "employees",
				TypeName:   "مندوب",
				Title:      e.Name,
				Subtitle:   e.NationalID,
				Details:    e.Phone,
				ArchivedAt: e.DeletedAt,
				CreatedAt:  e.CreatedAt,
			})
		}
	}

	total = int64(len(items))
	return items, total, stats, nil
}

func (r *gormSystemRepository) RestoreItem(ctx context.Context, itemType string, id uuid.UUID, branchID *uuid.UUID) error {
	table := r.getTableName(itemType)
	if table == "" {
		return errors.New("نوع العنصر غير صالح")
	}
	if branchID != nil && itemType == "branches" {
		return errors.New("غير مصرح باستعادة الفروع من خارج الصلاحية العامة")
	}
	q := r.db.WithContext(ctx).Table(table).Unscoped().Where("id = ?", id)
	q = r.applyArchiveBranchFilter(q, itemType, branchID)
	res := q.Update("deleted_at", nil)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("العنصر غير موجود أو غير مصرح بالوصول إليه")
	}
	return nil
}

func (r *gormSystemRepository) PermanentDeleteItem(ctx context.Context, itemType string, id uuid.UUID, branchID *uuid.UUID) error {
	table := r.getTableName(itemType)
	if table == "" {
		return errors.New("نوع العنصر غير صالح")
	}
	if branchID != nil && itemType == "branches" {
		return errors.New("غير مصرح بحذف الفروع من خارج الصلاحية العامة")
	}
	q := r.db.WithContext(ctx).Table(table).Unscoped().Where("id = ?", id)
	q = r.applyArchiveBranchFilter(q, itemType, branchID)
	res := q.Delete(nil)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("العنصر غير موجود أو غير مصرح بالوصول إليه")
	}
	return nil
}

func (r *gormSystemRepository) BulkRestoreItems(ctx context.Context, itemType string, ids []uuid.UUID, branchID *uuid.UUID) error {
	table := r.getTableName(itemType)
	if table == "" {
		return errors.New("نوع العنصر غير صالح")
	}
	if branchID != nil && itemType == "branches" {
		return errors.New("غير مصرح باستعادة الفروع من خارج الصلاحية العامة")
	}
	q := r.db.WithContext(ctx).Table(table).Unscoped().Where("id IN ?", ids)
	q = r.applyArchiveBranchFilter(q, itemType, branchID)
	res := q.Update("deleted_at", nil)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("لم يتم العثور على عناصر مصرح باستعادتها")
	}
	return nil
}

func (r *gormSystemRepository) BulkPermanentDeleteItems(ctx context.Context, itemType string, ids []uuid.UUID, branchID *uuid.UUID) error {
	table := r.getTableName(itemType)
	if table == "" {
		return errors.New("نوع العنصر غير صالح")
	}
	if branchID != nil && itemType == "branches" {
		return errors.New("غير مصرح بحذف الفروع من خارج الصلاحية العامة")
	}
	q := r.db.WithContext(ctx).Table(table).Unscoped().Where("id IN ?", ids)
	q = r.applyArchiveBranchFilter(q, itemType, branchID)
	res := q.Delete(nil)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("لم يتم العثور على عناصر مصرح بحذفها")
	}
	return nil
}

func (r *gormSystemRepository) getTableName(itemType string) string {
	switch itemType {
	case "employees":
		return "employees"
	case "vehicles":
		return "vehicles"
	case "branches":
		return "branches"
	case "documents":
		return "employee_documents"
	case "work_sessions":
		return "work_sessions"
	case "leaves":
		return "leave_requests"
	case "maintenance":
		return "maintenance_requests"
	case "violations":
		return "violations"
	case "tickets":
		return "support_tickets"
	default:
		return ""
	}
}
