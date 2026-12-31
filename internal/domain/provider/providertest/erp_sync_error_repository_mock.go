package providertest

import (
	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/stretchr/testify/mock"
)

type ERPSyncErrorRepositoryMock struct {
	mock.Mock
}

func (m *ERPSyncErrorRepositoryMock) Create(e *entity.ERPSyncError) (int64, error) {
	args := m.Called(e)
	return args.Get(0).(int64), args.Error(1)
}

func (m *ERPSyncErrorRepositoryMock) GetReport(filter provider.ERPSyncErrorFilter) (*provider.ERPSyncErrorReport, error) {
	args := m.Called(filter)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*provider.ERPSyncErrorReport), args.Error(1)
}
