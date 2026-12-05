package system

import (
	"context"

	"github.com/google/uuid"
)

type ArchiveService interface {
	GetArchivedItems(ctx context.Context, filter ArchiveFilter) (ArchiveResponseDTO, error)
	Restore(ctx context.Context, itemType string, id uuid.UUID, branchID *uuid.UUID) error
	PermanentDelete(ctx context.Context, itemType string, id uuid.UUID, branchID *uuid.UUID) error
	BulkRestore(ctx context.Context, itemType string, ids []uuid.UUID, branchID *uuid.UUID) error
	BulkPermanentDelete(ctx context.Context, itemType string, ids []uuid.UUID, branchID *uuid.UUID) error
}

type archiveService struct {
	repo SystemRepository
}

func NewArchiveService(repo SystemRepository) ArchiveService {
	return &archiveService{repo: repo}
}

func (s *archiveService) GetArchivedItems(ctx context.Context, filter ArchiveFilter) (ArchiveResponseDTO, error) {
	if filter.Limit <= 0 {
		filter.Limit = 50
	} else if filter.Limit > 200 {
		filter.Limit = 200
	}
	if filter.Page <= 0 {
		filter.Page = 1
	}

	items, total, stats, err := s.repo.GetArchivedItems(ctx, filter)
	if err != nil {
		return ArchiveResponseDTO{}, err
	}

	totalPages := int((total + int64(filter.Limit) - 1) / int64(filter.Limit))
	if totalPages == 0 {
		totalPages = 1
	}

	return ArchiveResponseDTO{
		Data:       items,
		Stats:      stats,
		Total:      total,
		Page:       filter.Page,
		Limit:      filter.Limit,
		TotalPages: totalPages,
	}, nil
}

func (s *archiveService) Restore(ctx context.Context, itemType string, id uuid.UUID, branchID *uuid.UUID) error {
	return s.repo.RestoreItem(ctx, itemType, id, branchID)
}

func (s *archiveService) PermanentDelete(ctx context.Context, itemType string, id uuid.UUID, branchID *uuid.UUID) error {
	return s.repo.PermanentDeleteItem(ctx, itemType, id, branchID)
}

func (s *archiveService) BulkRestore(ctx context.Context, itemType string, ids []uuid.UUID, branchID *uuid.UUID) error {
	return s.repo.BulkRestoreItems(ctx, itemType, ids, branchID)
}

func (s *archiveService) BulkPermanentDelete(ctx context.Context, itemType string, ids []uuid.UUID, branchID *uuid.UUID) error {
	return s.repo.BulkPermanentDeleteItems(ctx, itemType, ids, branchID)
}
