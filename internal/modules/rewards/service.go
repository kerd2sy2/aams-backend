package rewards

import (
	"context"
	"math"
	"strings"
	"time"

	"delivery-backend/internal/domain"

	"github.com/google/uuid"
)

type RewardsService interface {
	GetMyActiveRewards(ctx context.Context, empID uuid.UUID) ([]domain.ScratchReward, error)
	ScratchMyReward(ctx context.Context, rewardID, empID uuid.UUID) (*domain.ScratchReward, error)
	ListRewards(ctx context.Context, branchID *uuid.UUID, statusFilter, search string) ([]domain.ScratchReward, error)
	CreateRewards(ctx context.Context, req CreateRewardsRequest, branchID *uuid.UUID, actorID *uuid.UUID, actorName string) ([]domain.ScratchReward, error)
	ConfirmPayout(ctx context.Context, rewardID uuid.UUID, allowsBranch func(*uuid.UUID) bool, actorID *uuid.UUID, actorName string) (*domain.ScratchReward, error)
	DeleteReward(ctx context.Context, rewardID uuid.UUID, allowsBranch func(*uuid.UUID) bool) error
}

type rewardsService struct {
	repo RewardsRepository
}

func NewRewardsService(repo RewardsRepository) RewardsService {
	return &rewardsService{repo: repo}
}

func (s *rewardsService) GetMyActiveRewards(ctx context.Context, empID uuid.UUID) ([]domain.ScratchReward, error) {
	return s.repo.FindActiveByEmployee(ctx, empID)
}

func (s *rewardsService) ScratchMyReward(ctx context.Context, rewardID, empID uuid.UUID) (*domain.ScratchReward, error) {
	reward, err := s.repo.FindByIDAndEmployee(ctx, rewardID, empID)
	if err != nil {
		return nil, ErrNotFound
	}
	if reward.Status == "PAID" {
		return nil, ErrAlreadyPaid
	}
	if reward.Status == "PENDING" {
		if err := s.repo.MarkScratched(ctx, rewardID, empID, time.Now()); err != nil {
			return nil, err
		}
		reward, err = s.repo.FindByIDAndEmployee(ctx, rewardID, empID)
		if err != nil {
			return nil, err
		}
		if reward.Status == "PAID" {
			return nil, ErrAlreadyPaid
		}
	}
	return reward, nil
}

func (s *rewardsService) ListRewards(ctx context.Context, branchID *uuid.UUID, statusFilter, search string) ([]domain.ScratchReward, error) {
	status := strings.ToUpper(strings.TrimSpace(statusFilter))
	if status != "" && status != "ALL" {
		switch status {
		case "PENDING", "SCRATCHED", "PAID":
		default:
			return nil, ErrInvalidStatus
		}
	} else {
		status = ""
	}
	return s.repo.List(ctx, ListRewardsFilter{
		BranchID: branchID,
		Status:   status,
		Search:   strings.TrimSpace(search),
	})
}

func (s *rewardsService) CreateRewards(
	ctx context.Context,
	req CreateRewardsRequest,
	branchID *uuid.UUID,
	actorID *uuid.UUID,
	actorName string,
) ([]domain.ScratchReward, error) {
	if len(req.EmployeeIDs) > 200 {
		return nil, ErrTooManyEmployees
	}
	if math.IsNaN(req.Amount) || math.IsInf(req.Amount, 0) || req.Amount <= 0 || req.Amount > 50000 {
		return nil, ErrInvalidAmount
	}

	parsedIDs := make([]uuid.UUID, 0, len(req.EmployeeIDs))
	seen := make(map[uuid.UUID]struct{}, len(req.EmployeeIDs))
	for _, rawID := range req.EmployeeIDs {
		uid, parseErr := uuid.Parse(strings.TrimSpace(rawID))
		if parseErr != nil || uid == uuid.Nil {
			continue
		}
		if _, dup := seen[uid]; dup {
			continue
		}
		seen[uid] = struct{}{}
		parsedIDs = append(parsedIDs, uid)
	}
	if len(parsedIDs) == 0 {
		return nil, ErrNoValidEmployees
	}

	employees, err := s.repo.FindEmployeesByIDs(ctx, parsedIDs, branchID)
	if err != nil || len(employees) == 0 {
		return nil, ErrEmployeesMissing
	}

	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "مكافأة خاصة"
	} else if len([]rune(title)) > 120 {
		title = string([]rune(title)[:120])
	}
	note := strings.TrimSpace(req.Note)
	if len([]rune(note)) > 1000 {
		note = string([]rune(note)[:1000])
	}

	amount := math.Round(req.Amount*100) / 100
	items := make([]domain.ScratchReward, 0, len(employees))
	for _, emp := range employees {
		items = append(items, domain.ScratchReward{
			BranchID:         emp.BranchID,
			EmployeeID:       emp.ID,
			EmployeeName:     emp.Name,
			Amount:           amount,
			Title:            title,
			Note:             note,
			Status:           "PENDING",
			CreatedByAdminID: actorID,
			CreatedByName:    actorName,
		})
	}
	return s.repo.CreateBatch(ctx, items)
}

func (s *rewardsService) ConfirmPayout(
	ctx context.Context,
	rewardID uuid.UUID,
	allowsBranch func(*uuid.UUID) bool,
	actorID *uuid.UUID,
	actorName string,
) (*domain.ScratchReward, error) {
	return s.repo.ConfirmPayoutTx(ctx, rewardID, allowsBranch, actorID, actorName, time.Now())
}

func (s *rewardsService) DeleteReward(ctx context.Context, rewardID uuid.UUID, allowsBranch func(*uuid.UUID) bool) error {
	reward, err := s.repo.FindByID(ctx, rewardID)
	if err != nil {
		return ErrNotFound
	}
	if !allowsBranch(reward.BranchID) {
		return ErrForbiddenBranch
	}
	if reward.Status == "PAID" {
		return ErrCannotDeletePaid
	}
	return s.repo.Delete(ctx, reward)
}
