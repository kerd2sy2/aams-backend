package rewards

import "github.com/google/uuid"

type CreateRewardsRequest struct {
	EmployeeIDs []string `json:"employee_ids" binding:"required,min=1"`
	Amount      float64  `json:"amount" binding:"required"`
	Title       string   `json:"title"`
	Note        string   `json:"note"`
}

type ListRewardsFilter struct {
	BranchID *uuid.UUID
	Status   string
	Search   string
}
