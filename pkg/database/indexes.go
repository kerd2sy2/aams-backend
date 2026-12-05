package database

import "database/sql"

// ensurePerformanceIndexes creates composite and partial PostgreSQL indexes
// using CONCURRENTLY so live operational tables are never write-locked.
func ensurePerformanceIndexes(rawDB *sql.DB) {
	if rawDB == nil {
		return
	}

	ddls := []string{
		// work_sessions hot dashboard/history/oil queries
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_work_sessions_status_start_live ON work_sessions (status, start_time) WHERE deleted_at IS NULL`,
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_work_sessions_emp_start_live ON work_sessions (employee_id, start_time DESC) WHERE deleted_at IS NULL`,
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_work_sessions_moto_start_live ON work_sessions (motorcycle_number, start_time DESC) WHERE deleted_at IS NULL`,

		// employees active branch/status filtering
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_employees_branch_work_status_live ON employees (branch_id, work_status) WHERE deleted_at IS NULL AND COALESCE(is_test_account, false) = false`,

		// attendances daily status and YYYY-MM prefix scans
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_attendances_date_status ON attendances (date, status)`,
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_attendances_date_prefix ON attendances (date text_pattern_ops)`,

		// custody logs & expenses
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_custody_logs_branch_created ON custody_logs (branch_id, created_at DESC)`,
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_custody_logs_branch_action_created ON custody_logs (branch_id, action_type, created_at DESC)`,
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_custody_expenses_day_category ON custody_expenses (custody_day_id, category)`,

		// inventory transactions
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_inv_tx_branch_item_type ON inventory_transactions (branch_id, item_id, type)`,
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_inv_tx_branch_created ON inventory_transactions (branch_id, created_at DESC)`,
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_inv_tx_type_created ON inventory_transactions (type, created_at DESC)`,

		// investigations
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_investigations_type_status_live ON investigations (type, status, created_at DESC) WHERE deleted_at IS NULL`,
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_investigations_emp_type_live ON investigations (employee_id, type, created_at DESC) WHERE deleted_at IS NULL`,

		// vehicles
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_vehicles_branch_status_live ON vehicles (branch_id, status) WHERE deleted_at IS NULL`,

		// notifications & audit_logs
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_notifications_created_at ON notifications (created_at)`,
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_notifications_emp_type_created ON notifications (employee_id, type, created_at DESC)`,
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_audit_logs_created_at ON audit_logs (created_at DESC)`,

		// target tables
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_daily_orders_date_prefix ON daily_orders (order_date text_pattern_ops)`,
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_daily_orders_ident_date_prefix ON daily_orders (identifier_id, order_date text_pattern_ops)`,
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_ident_drivers_ident_active_seen ON identifier_drivers (identifier_id, is_active, last_seen_date DESC)`,
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_ident_drivers_driver_active ON identifier_drivers (driver_id, is_active)`,
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_target_alerts_date_resolved ON target_alerts (alert_date, is_resolved)`,
		`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_identifiers_active_name_app ON identifiers (is_active, name, app_name) WHERE deleted_at IS NULL`,
	}

	for _, stmt := range ddls {
		_, _ = rawDB.Exec(stmt)
	}

	// Trigram GIN index on identifier code (when pg_trgm extension is available)
	_, _ = rawDB.Exec(`CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_identifiers_code_gin_trgm ON identifiers USING gin (code gin_trgm_ops)`)
}
