package service

import (
	"context"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
)

// mockSyncJobRepoForProgress serves one job and records progress writes.
type mockSyncJobRepoForProgress struct {
	repository.SyncJobRepository
	job *entity.SyncJob
}

func (m *mockSyncJobRepoForProgress) FindByID(_ context.Context, id uuid.UUID) (*entity.SyncJob, error) {
	if m.job != nil && m.job.ID == id {
		return m.job, nil
	}
	return nil, nil
}

func (m *mockSyncJobRepoForProgress) UpdateProgress(_ context.Context, _ uuid.UUID, total, completed int) error {
	if m.job != nil {
		m.job.TotalItems, m.job.CompletedItems = total, completed
	}
	return nil
}

func (m *mockSyncJobRepoForProgress) FindByParentJobID(context.Context, uuid.UUID) ([]*entity.SyncJob, error) {
	return nil, nil
}
