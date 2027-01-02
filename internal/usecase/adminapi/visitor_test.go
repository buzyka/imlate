package adminapi

import (
	"errors"
	"strings"
	"testing"

	"github.com/buzyka/imlate/internal/config"
	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/buzyka/imlate/internal/domain/provider/providertest"
	"github.com/buzyka/imlate/internal/infrastructure/util"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func intPtr(i int) *int { return &i }

func newVisitorTestAPI() (*AdminAPI, *providertest.VisitorRepositoryMock) {
	mockRepo := new(providertest.VisitorRepositoryMock)
	reportRepo := new(providertest.VisitDailyReportRepositoryMock)
	reportRepo.On("EnsureVisitorDayRow", mock.Anything, mock.Anything).Return(nil).Maybe()
	api := &AdminAPI{
		VisitorRepo:          mockRepo,
		VisitDailyReportRepo: reportRepo,
		Config: &config.Config{
			VisitorImageDir:       "/tmp/test-visitor-images",
			VisitorImageURLPrefix: "/assets/img/visitors",
		},
	}
	return api, mockRepo
}

func TestGetAllVisitors_Success(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	visitors := []*entity.Visitor{
		{Id: 1, Name: "Alice", Surname: "Smith", ErpID: 1001, ErpSchoolID: "S1001"},
		{Id: 2, Name: "Bob", Surname: "Jones"},
	}
	mockRepo.On("FindAll", []provider.VisitorFilterOption(nil)).Return(visitors, nil)
	mockRepo.On("FindKeysByVisitorId", int32(1)).Return([]string{"KEY1"}, nil)
	mockRepo.On("FindKeysByVisitorId", int32(2)).Return([]string{"KEY2", "KEY3"}, nil)

	result, err := api.GetAllVisitors()

	assert.NoError(t, err)
	assert.Len(t, result, 2)
	assert.Equal(t, []string{"KEY1"}, result[0].Keys)
	assert.Equal(t, []string{"KEY2", "KEY3"}, result[1].Keys)
	assert.True(t, result[0].ImportedFromISAMS)
	assert.False(t, result[1].ImportedFromISAMS)
	mockRepo.AssertExpectations(t)
}

func TestGetAllVisitors_Error(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	mockRepo.On("FindAll", []provider.VisitorFilterOption(nil)).Return(nil, errors.New("db error"))

	result, err := api.GetAllVisitors()

	assert.Error(t, err)
	assert.Nil(t, result)
	mockRepo.AssertExpectations(t)
}

func TestGetVisitor_Success(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	visitor := &entity.Visitor{Id: 1, Name: "Alice", Surname: "Smith", ErpID: 1001, ErpSchoolID: "S1001"}
	mockRepo.On("FindById", int32(1)).Return(visitor, nil)
	mockRepo.On("FindKeysByVisitorId", int32(1)).Return([]string{"KEY1"}, nil)

	result, err := api.GetVisitor(1)

	assert.NoError(t, err)
	assert.Equal(t, "Alice", result.Name)
	assert.Equal(t, []string{"KEY1"}, result.Keys)
	assert.True(t, result.ImportedFromISAMS)
	mockRepo.AssertExpectations(t)
}

func TestGetVisitor_NotFound(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	mockRepo.On("FindById", int32(999)).Return(&entity.Visitor{}, nil)

	result, err := api.GetVisitor(999)

	assert.Error(t, err)
	assert.Nil(t, result)
	assert.Contains(t, err.Error(), "visitor not found")
	mockRepo.AssertExpectations(t)
}

func TestCreateVisitor_Success(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	mockRepo.On("SaveVisitor", mock.AnythingOfType("*entity.Visitor")).Run(func(args mock.Arguments) {
		v := args.Get(0).(*entity.Visitor)
		v.Id = 10
	}).Return(nil)
	mockRepo.On("AddKeyToVisitor", mock.AnythingOfType("*entity.Visitor"), "KEY1").Return(nil)
	mockRepo.On("FindKeysByVisitorId", int32(10)).Return([]string{"KEY1"}, nil)

	result, err := api.CreateVisitor("Alice", "Smith", true, intPtr(5), nil, "", []string{" key1 "})

	assert.NoError(t, err)
	assert.Equal(t, int32(10), result.Id)
	assert.Equal(t, "Alice", result.Name)
	assert.Equal(t, "Smith", result.Surname)
	assert.True(t, result.IsStudent)
	assert.Equal(t, intPtr(5), result.Grade)
	assert.Equal(t, []string{"KEY1"}, result.Keys)
	assert.False(t, result.ImportedFromISAMS)
	mockRepo.AssertExpectations(t)
}

func TestCreateVisitor_IgnoreEmptyTrimmedKeys(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	mockRepo.On("SaveVisitor", mock.AnythingOfType("*entity.Visitor")).Run(func(args mock.Arguments) {
		v := args.Get(0).(*entity.Visitor)
		v.Id = 12
	}).Return(nil)
	mockRepo.On("FindKeysByVisitorId", int32(12)).Return([]string{}, nil)

	result, err := api.CreateVisitor("Alice", "Smith", false, nil, nil, "", []string{"   ", ""})

	assert.NoError(t, err)
	assert.Equal(t, int32(12), result.Id)
	assert.False(t, result.ImportedFromISAMS)
	mockRepo.AssertExpectations(t)
}

func TestCreateVisitor_SaveError(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	mockRepo.On("SaveVisitor", mock.AnythingOfType("*entity.Visitor")).Return(errors.New("db error"))

	result, err := api.CreateVisitor("Alice", "Smith", false, nil, nil, "", nil)

	assert.Error(t, err)
	assert.Nil(t, result)
	mockRepo.AssertExpectations(t)
}

func TestCreateVisitor_NoKeys(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	mockRepo.On("SaveVisitor", mock.AnythingOfType("*entity.Visitor")).Run(func(args mock.Arguments) {
		v := args.Get(0).(*entity.Visitor)
		v.Id = 11
	}).Return(nil)
	mockRepo.On("FindKeysByVisitorId", int32(11)).Return([]string{}, nil)

	result, err := api.CreateVisitor("Bob", "Jones", false, nil, nil, "", nil)

	assert.NoError(t, err)
	assert.Equal(t, int32(11), result.Id)
	assert.Equal(t, []string{}, result.Keys)
	assert.False(t, result.ImportedFromISAMS)
	mockRepo.AssertExpectations(t)
}

func TestCreateVisitor_AddsVisitorToTodaysReport(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()
	reportRepo := new(providertest.VisitDailyReportRepositoryMock)
	api.VisitDailyReportRepo = reportRepo

	mockRepo.On("SaveVisitor", mock.Anything).Run(func(args mock.Arguments) {
		args.Get(0).(*entity.Visitor).Id = 30
	}).Return(nil)
	mockRepo.On("FindKeysByVisitorId", int32(30)).Return([]string{}, nil)
	reportRepo.On("EnsureVisitorDayRow", int32(30), mock.MatchedBy(isToday)).Return(nil).Once()

	_, err := api.CreateVisitor("Alice", "Smith", true, nil, nil, "", nil)

	assert.NoError(t, err)
	reportRepo.AssertExpectations(t)
}

func TestCreateVisitor_ReportRowErrorIsLoggedNotReturned(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()
	reportRepo := new(providertest.VisitDailyReportRepositoryMock)
	logger, logs := util.NewTestLogger()
	api.VisitDailyReportRepo = reportRepo
	api.Logger = logger

	mockRepo.On("SaveVisitor", mock.Anything).Run(func(args mock.Arguments) {
		args.Get(0).(*entity.Visitor).Id = 31
	}).Return(nil)
	mockRepo.On("FindKeysByVisitorId", int32(31)).Return([]string{}, nil)
	reportRepo.On("EnsureVisitorDayRow", int32(31), mock.Anything).Return(errors.New("lock timeout"))

	result, err := api.CreateVisitor("Alice", "Smith", true, nil, nil, "", nil)

	assert.NoError(t, err)
	assert.Equal(t, int32(31), result.Id)
	assert.Contains(t, logs.String(), "ensure visitor day row failed")
	assert.Contains(t, logs.String(), "lock timeout")
	reportRepo.AssertExpectations(t)
}

// The visitor is stored even when a key is rejected, so they must be in the
// report as well.
func TestCreateVisitor_KeyErrorStillAddsVisitorToReport(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()
	reportRepo := new(providertest.VisitDailyReportRepositoryMock)
	api.VisitDailyReportRepo = reportRepo

	mockRepo.On("SaveVisitor", mock.Anything).Run(func(args mock.Arguments) {
		args.Get(0).(*entity.Visitor).Id = 32
	}).Return(nil)
	mockRepo.On("AddKeyToVisitor", mock.Anything, "TAKEN").Return(errors.New("key already assigned"))
	reportRepo.On("EnsureVisitorDayRow", int32(32), mock.Anything).Return(nil).Once()

	_, err := api.CreateVisitor("Alice", "Smith", true, nil, nil, "", []string{"taken"})

	assert.Error(t, err)
	reportRepo.AssertExpectations(t)
}

func TestCreateVisitor_SaveErrorDoesNotTouchReport(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()
	reportRepo := new(providertest.VisitDailyReportRepositoryMock)
	api.VisitDailyReportRepo = reportRepo
	mockRepo.On("SaveVisitor", mock.Anything).Return(errors.New("db error"))

	_, err := api.CreateVisitor("Alice", "Smith", true, nil, nil, "", nil)

	assert.Error(t, err)
	reportRepo.AssertNotCalled(t, "EnsureVisitorDayRow", mock.Anything, mock.Anything)
}

func TestUpdateVisitor_Success(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	existing := &entity.Visitor{Id: 1, Name: "Old", Surname: "Name"}
	mockRepo.On("FindById", int32(1)).Return(existing, nil)
	mockRepo.On("SaveVisitor", mock.AnythingOfType("*entity.Visitor")).Return(nil)
	mockRepo.On("FindKeysByVisitorId", int32(1)).Return([]string{"OLD_KEY"}, nil).Once()
	mockRepo.On("RemoveKeyFromVisitor", int32(1), "OLD_KEY").Return(nil)
	mockRepo.On("AddKeyToVisitor", mock.AnythingOfType("*entity.Visitor"), "NEW_KEY").Return(nil)
	mockRepo.On("FindKeysByVisitorId", int32(1)).Return([]string{"NEW_KEY"}, nil).Once()

	result, err := api.UpdateVisitor(1, "New", "Name", true, intPtr(3), nil, "", []string{"NEW_KEY"})

	assert.NoError(t, err)
	assert.Equal(t, "New", result.Name)
	assert.Equal(t, true, result.IsStudent)
	assert.Equal(t, intPtr(3), result.Grade)
	assert.Equal(t, []string{"NEW_KEY"}, result.Keys)
	assert.False(t, result.ImportedFromISAMS)
	mockRepo.AssertExpectations(t)
}

func TestUpdateVisitor_NotFound(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	mockRepo.On("FindById", int32(999)).Return(&entity.Visitor{}, nil)

	result, err := api.UpdateVisitor(999, "Name", "Sur", false, nil, nil, "", nil)

	assert.Error(t, err)
	assert.Nil(t, result)
	assert.Contains(t, err.Error(), "visitor not found")
	mockRepo.AssertExpectations(t)
}

func strPtr(s string) *string { return &s }

func TestValidateFormGroup(t *testing.T) {
	tests := []struct {
		name     string
		input    *string
		expected *string
		wantErr  bool
	}{
		{name: "nil", input: nil, expected: nil},
		{name: "empty becomes nil", input: strPtr(""), expected: nil},
		{name: "blank becomes nil", input: strPtr("   "), expected: nil},
		{name: "trimmed", input: strPtr(" 4 B "), expected: strPtr("4 B")},
		{name: "max length ASCII", input: strPtr(strings.Repeat("a", 32)), expected: strPtr(strings.Repeat("a", 32))},
		{name: "max length multibyte", input: strPtr(strings.Repeat("я", 32)), expected: strPtr(strings.Repeat("я", 32))},
		{name: "too long", input: strPtr(strings.Repeat("a", 33)), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := validateFormGroup(tt.input)
			if tt.wantErr {
				assert.ErrorIs(t, err, ErrInvalidRequestFormat)
				assert.Contains(t, err.Error(), "form_group")
				assert.Nil(t, result)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestCreateVisitor_WithFormGroup(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	mockRepo.On("SaveVisitor", mock.MatchedBy(func(v *entity.Visitor) bool {
		return v.FormGroup != nil && *v.FormGroup == "4 B"
	})).Run(func(args mock.Arguments) {
		args.Get(0).(*entity.Visitor).Id = 20
	}).Return(nil)
	mockRepo.On("FindKeysByVisitorId", int32(20)).Return([]string{}, nil)

	result, err := api.CreateVisitor("Alice", "Smith", true, intPtr(4), strPtr(" 4 B "), "", nil)

	assert.NoError(t, err)
	assert.Equal(t, strPtr("4 B"), result.FormGroup)
	mockRepo.AssertExpectations(t)
}

func TestCreateVisitor_EmptyFormGroupStoredAsNull(t *testing.T) {
	for _, input := range []string{"", "   "} {
		t.Run("input="+input, func(t *testing.T) {
			api, mockRepo := newVisitorTestAPI()

			mockRepo.On("SaveVisitor", mock.MatchedBy(func(v *entity.Visitor) bool {
				return v.FormGroup == nil
			})).Run(func(args mock.Arguments) {
				args.Get(0).(*entity.Visitor).Id = 21
			}).Return(nil)
			mockRepo.On("FindKeysByVisitorId", int32(21)).Return([]string{}, nil)

			result, err := api.CreateVisitor("Alice", "Smith", true, nil, strPtr(input), "", nil)

			assert.NoError(t, err)
			assert.Nil(t, result.FormGroup)
			mockRepo.AssertExpectations(t)
		})
	}
}

func TestCreateVisitor_FormGroupTooLong(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	result, err := api.CreateVisitor("Alice", "Smith", true, nil, strPtr(strings.Repeat("a", 33)), "", nil)

	assert.ErrorIs(t, err, ErrInvalidRequestFormat)
	assert.Nil(t, result)
	mockRepo.AssertNotCalled(t, "SaveVisitor", mock.Anything)
}

func TestUpdateVisitor_SetsFormGroup(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	existing := &entity.Visitor{Id: 1, Name: "Old", FormGroup: strPtr("4 A")}
	mockRepo.On("FindById", int32(1)).Return(existing, nil)
	mockRepo.On("SaveVisitor", mock.MatchedBy(func(v *entity.Visitor) bool {
		return v.FormGroup != nil && *v.FormGroup == "4 B"
	})).Return(nil)
	mockRepo.On("FindKeysByVisitorId", int32(1)).Return([]string{}, nil)

	result, err := api.UpdateVisitor(1, "New", "Name", true, nil, strPtr(" 4 B "), "", nil)

	assert.NoError(t, err)
	assert.Equal(t, strPtr("4 B"), result.FormGroup)
	mockRepo.AssertExpectations(t)
}

func TestUpdateVisitor_EmptyFormGroupClearsIt(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	existing := &entity.Visitor{Id: 1, Name: "Old", FormGroup: strPtr("4 A")}
	mockRepo.On("FindById", int32(1)).Return(existing, nil)
	mockRepo.On("SaveVisitor", mock.MatchedBy(func(v *entity.Visitor) bool {
		return v.FormGroup == nil
	})).Return(nil)
	mockRepo.On("FindKeysByVisitorId", int32(1)).Return([]string{}, nil)

	result, err := api.UpdateVisitor(1, "New", "Name", true, nil, strPtr(""), "", nil)

	assert.NoError(t, err)
	assert.Nil(t, result.FormGroup)
	mockRepo.AssertExpectations(t)
}

func TestUpdateVisitor_FormGroupTooLong(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	result, err := api.UpdateVisitor(1, "New", "Name", true, nil, strPtr(strings.Repeat("a", 33)), "", nil)

	assert.ErrorIs(t, err, ErrInvalidRequestFormat)
	assert.Nil(t, result)
	mockRepo.AssertNotCalled(t, "FindById", mock.Anything)
	mockRepo.AssertNotCalled(t, "SaveVisitor", mock.Anything)
}

func TestAddVisitorKey_Success(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	visitor := &entity.Visitor{Id: 1, Name: "Alice"}
	mockRepo.On("FindById", int32(1)).Return(visitor, nil)
	mockRepo.On("AddKeyToVisitor", visitor, "NEWKEY").Return(nil)

	err := api.AddVisitorKey(1, " newKey ")

	assert.NoError(t, err)
	mockRepo.AssertExpectations(t)
}

func TestAddVisitorKey_EmptyKey(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	visitor := &entity.Visitor{Id: 1, Name: "Alice"}
	mockRepo.On("FindById", int32(1)).Return(visitor, nil)

	err := api.AddVisitorKey(1, "  ")

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "key cannot be empty")
	mockRepo.AssertExpectations(t)
}

func TestAddVisitorKey_VisitorNotFound(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	mockRepo.On("FindById", int32(999)).Return(&entity.Visitor{}, nil)

	err := api.AddVisitorKey(999, "KEY1")

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "visitor not found")
	mockRepo.AssertExpectations(t)
}

func TestRemoveVisitorKey_Success(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	visitor := &entity.Visitor{Id: 1, Name: "Alice"}
	mockRepo.On("FindById", int32(1)).Return(visitor, nil)
	mockRepo.On("RemoveKeyFromVisitor", int32(1), "KEY1").Return(nil)

	err := api.RemoveVisitorKey(1, "KEY1")

	assert.NoError(t, err)
	mockRepo.AssertExpectations(t)
}

func TestRemoveVisitorKey_VisitorNotFound(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	mockRepo.On("FindById", int32(999)).Return(&entity.Visitor{}, nil)

	err := api.RemoveVisitorKey(999, "KEY1")

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "visitor not found")
	mockRepo.AssertExpectations(t)
}

func TestDeleteVisitor_Success(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	mockRepo.On("DeleteVisitor", int32(1)).Return(nil)

	err := api.DeleteVisitor(1)

	assert.NoError(t, err)
	mockRepo.AssertExpectations(t)
}

func TestDeleteVisitor_Error(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	mockRepo.On("DeleteVisitor", int32(999)).Return(errors.New("visitor not found or already deleted"))

	err := api.DeleteVisitor(999)

	assert.Error(t, err)
	mockRepo.AssertExpectations(t)
}

func TestUploadVisitorImage_VisitorNotFound(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	mockRepo.On("FindById", int32(999)).Return(&entity.Visitor{}, nil)

	result, err := api.UploadVisitorImage(999, "photo.jpg", []byte("data"))

	assert.Error(t, err)
	assert.Nil(t, result)
	assert.Contains(t, err.Error(), "visitor not found")
	mockRepo.AssertExpectations(t)
}

func TestNewVisitorResponse(t *testing.T) {
	assert.Nil(t, newVisitorResponse(nil))

	grade := 9
	formGroup := "4 B"
	visitor := &entity.Visitor{
		Id:           7,
		Name:         "Alice",
		Surname:      "Smith",
		Email:        "alice@example.com",
		IsStudent:    true,
		Grade:        &grade,
		Image:        "/img/alice.jpg",
		ErpID:        555,
		ErpSchoolID:  "S555",
		FormGroup:    &formGroup,
		ErpDivisions: []int32{1, 2},
		Keys:         []string{"KEY1", "KEY2"},
	}

	result := newVisitorResponse(visitor)
	list := newVisitorResponses([]*entity.Visitor{visitor})

	assert.NotNil(t, result)
	assert.True(t, result.ImportedFromISAMS)
	assert.Equal(t, []string{"KEY1", "KEY2"}, result.Keys)
	assert.Equal(t, []int32{1, 2}, result.ErpDivisions)
	assert.Equal(t, &formGroup, result.FormGroup)
	assert.Len(t, list, 1)
	assert.Equal(t, result, list[0])
}

// The uploaded name is a label from the multipart body; the stored file is named
// after the bytes, so a non-image is refused rather than stored under whatever
// extension the name carried.
func TestUploadVisitorImage_RejectsNonImageBytes(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	mockRepo.On("FindById", int32(1)).Return(&entity.Visitor{Id: 1}, nil)

	result, err := api.UploadVisitorImage(1, "photo.png", []byte("<html><script>alert(1)</script></html>"))

	assert.Error(t, err)
	assert.Nil(t, result)
	assert.Contains(t, err.Error(), "unsupported image type")
	mockRepo.AssertExpectations(t)
}

func TestGetFormGroups_MapsRows(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()
	grade := 4
	mockRepo.On("FindFormGroups", &grade).Return([]provider.FormGroupRow{
		{FormGroup: "4 A", Grade: &grade, VisitorsCount: 22},
		{FormGroup: "4 B", Grade: &grade, VisitorsCount: 23},
	}, nil)

	result, err := api.GetFormGroups(&grade)

	assert.NoError(t, err)
	assert.Equal(t, []*FormGroupResponse{
		{FormGroup: "4 A", Grade: &grade, VisitorsCount: 22},
		{FormGroup: "4 B", Grade: &grade, VisitorsCount: 23},
	}, result)
	mockRepo.AssertExpectations(t)
}

func TestGetFormGroups_EmptyReturnsEmptySlice(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()
	mockRepo.On("FindFormGroups", (*int)(nil)).Return([]provider.FormGroupRow{}, nil)

	result, err := api.GetFormGroups(nil)

	assert.NoError(t, err)
	assert.NotNil(t, result)
	assert.Empty(t, result)
	mockRepo.AssertExpectations(t)
}

func TestGetFormGroups_RepoError(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()
	mockRepo.On("FindFormGroups", (*int)(nil)).Return(nil, errors.New("db error"))

	result, err := api.GetFormGroups(nil)

	assert.Nil(t, result)
	assert.EqualError(t, err, "failed to get form groups: db error")
}

// A PUT without "keys" (nil) must not touch the visitor's keys.
func TestUpdateVisitor_NilKeysKeepsExistingKeys(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	mockRepo.On("FindById", int32(2048)).Return(&entity.Visitor{Id: 2048, Name: "Old"}, nil)
	mockRepo.On("SaveVisitor", mock.AnythingOfType("*entity.Visitor")).Return(nil)
	mockRepo.On("FindKeysByVisitorId", int32(2048)).Return([]string{"KEY1", "KEY2"}, nil).Once()

	result, err := api.UpdateVisitor(2048, "test224", "test222", false, nil, strPtr("TEST-Group"), "", nil)

	assert.NoError(t, err)
	assert.Equal(t, []string{"KEY1", "KEY2"}, result.Keys)
	mockRepo.AssertNotCalled(t, "RemoveKeyFromVisitor", mock.Anything, mock.Anything)
	mockRepo.AssertNotCalled(t, "AddKeyToVisitor", mock.Anything, mock.Anything)
	mockRepo.AssertExpectations(t)
}

// An explicit empty list removes all keys.
func TestUpdateVisitor_EmptyKeysRemovesAllKeys(t *testing.T) {
	api, mockRepo := newVisitorTestAPI()

	mockRepo.On("FindById", int32(1)).Return(&entity.Visitor{Id: 1}, nil)
	mockRepo.On("SaveVisitor", mock.AnythingOfType("*entity.Visitor")).Return(nil)
	mockRepo.On("FindKeysByVisitorId", int32(1)).Return([]string{"KEY1"}, nil).Once()
	mockRepo.On("RemoveKeyFromVisitor", int32(1), "KEY1").Return(nil)
	mockRepo.On("FindKeysByVisitorId", int32(1)).Return([]string{}, nil).Once()

	result, err := api.UpdateVisitor(1, "Name", "", false, nil, nil, "", []string{})

	assert.NoError(t, err)
	assert.Empty(t, result.Keys)
	mockRepo.AssertExpectations(t)
}
