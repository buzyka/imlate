package providertest

import "github.com/stretchr/testify/mock"

type SettingsRepositoryMock struct {
	mock.Mock
}

func (m *SettingsRepositoryMock) Get(key string) (string, bool, error) {
	args := m.Called(key)
	return args.String(0), args.Bool(1), args.Error(2)
}

func (m *SettingsRepositoryMock) Set(key, value string) error {
	args := m.Called(key, value)
	return args.Error(0)
}
