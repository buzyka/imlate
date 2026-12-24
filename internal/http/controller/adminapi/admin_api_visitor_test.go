package adminapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/buzyka/imlate/internal/config"
	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/buzyka/imlate/internal/domain/provider/providertest"
	usecase "github.com/buzyka/imlate/internal/usecase/adminapi"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func intPtr(i int) *int { return &i }

func setupVisitorTest() (*providertest.VisitorRepositoryMock, *AdminAPIController) {
	mockRepo := new(providertest.VisitorRepositoryMock)
	reportRepo := new(providertest.VisitDailyReportRepositoryMock)
	reportRepo.On("EnsureVisitorDayRow", mock.Anything, mock.Anything).Return(nil).Maybe()
	api := &usecase.AdminAPI{
		VisitorRepo:          mockRepo,
		VisitDailyReportRepo: reportRepo,
		Config: &config.Config{
			VisitorImageDir:       "/tmp/test-visitor-images",
			VisitorImageURLPrefix: "/assets/img/visitors",
		},
	}
	controller := &AdminAPIController{AdminAPI: api}
	gin.SetMode(gin.TestMode)
	return mockRepo, controller
}

func TestListVisitorsHandler_Success(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/admin-api/visitors", nil)

	visitors := []*entity.Visitor{
		{Id: 1, Name: "Alice", Surname: "Smith", ErpID: 1001, ErpSchoolID: "S1001"},
		{Id: 2, Name: "Bob", Surname: "Jones"},
	}
	mockRepo.On("FindAll", []provider.VisitorFilterOption(nil)).Return(visitors, nil)
	mockRepo.On("FindKeysByVisitorId", int32(1)).Return([]string{"KEY1"}, nil)
	mockRepo.On("FindKeysByVisitorId", int32(2)).Return([]string{}, nil)

	controller.ListVisitorsHandler()(c)

	assert.Equal(t, http.StatusOK, w.Code)
	var result []usecase.VisitorResponse
	err := json.Unmarshal(w.Body.Bytes(), &result)
	assert.NoError(t, err)
	assert.Len(t, result, 2)
	assert.True(t, result[0].ImportedFromISAMS)
	assert.False(t, result[1].ImportedFromISAMS)
	mockRepo.AssertExpectations(t)
}

func TestListVisitorsHandler_Error(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/admin-api/visitors", nil)

	mockRepo.On("FindAll", []provider.VisitorFilterOption(nil)).Return(nil, errors.New("db error"))

	controller.ListVisitorsHandler()(c)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	mockRepo.AssertExpectations(t)
}

func TestGetVisitorHandler_Success(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/admin-api/visitors/1", nil)
	c.Params = gin.Params{{Key: "id", Value: "1"}}

	visitor := &entity.Visitor{Id: 1, Name: "Alice", Surname: "Smith", ErpID: 1001, ErpSchoolID: "S1001"}
	mockRepo.On("FindById", int32(1)).Return(visitor, nil)
	mockRepo.On("FindKeysByVisitorId", int32(1)).Return([]string{"KEY1"}, nil)

	controller.GetVisitorHandler()(c)

	assert.Equal(t, http.StatusOK, w.Code)
	var result usecase.VisitorResponse
	err := json.Unmarshal(w.Body.Bytes(), &result)
	assert.NoError(t, err)
	assert.Equal(t, "Alice", result.Name)
	assert.True(t, result.ImportedFromISAMS)
	mockRepo.AssertExpectations(t)
}

func TestGetVisitorHandler_InvalidID(t *testing.T) {
	_, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/admin-api/visitors/abc", nil)
	c.Params = gin.Params{{Key: "id", Value: "abc"}}

	controller.GetVisitorHandler()(c)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestGetVisitorHandler_NotFound(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/admin-api/visitors/999", nil)
	c.Params = gin.Params{{Key: "id", Value: "999"}}

	mockRepo.On("FindById", int32(999)).Return(&entity.Visitor{}, nil)

	controller.GetVisitorHandler()(c)

	assert.Equal(t, http.StatusNotFound, w.Code)
	mockRepo.AssertExpectations(t)
}

func TestCreateVisitorHandler_Success(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	body, _ := json.Marshal(CreateVisitorRequest{
		Name:      "Alice",
		Surname:   "Smith",
		IsStudent: true,
		Grade:     intPtr(5),
		Keys:      []string{"KEY1"},
	})
	c.Request = httptest.NewRequest(http.MethodPost, "/admin-api/visitors", bytes.NewBuffer(body))
	c.Request.Header.Set("Content-Type", "application/json")

	mockRepo.On("SaveVisitor", mock.AnythingOfType("*entity.Visitor")).Run(func(args mock.Arguments) {
		v := args.Get(0).(*entity.Visitor)
		v.Id = 10
	}).Return(nil)
	mockRepo.On("AddKeyToVisitor", mock.AnythingOfType("*entity.Visitor"), "KEY1").Return(nil)
	mockRepo.On("FindKeysByVisitorId", int32(10)).Return([]string{"KEY1"}, nil)

	controller.CreateVisitorHandler()(c)

	assert.Equal(t, http.StatusCreated, w.Code)
	var result usecase.VisitorResponse
	err := json.Unmarshal(w.Body.Bytes(), &result)
	assert.NoError(t, err)
	assert.Equal(t, int32(10), result.Id)
	assert.Equal(t, "Alice", result.Name)
	assert.False(t, result.ImportedFromISAMS)
	mockRepo.AssertExpectations(t)
}

func TestCreateVisitorHandler_BadRequest(t *testing.T) {
	_, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	c.Request = httptest.NewRequest(http.MethodPost, "/admin-api/visitors", bytes.NewBufferString(`{}`))
	c.Request.Header.Set("Content-Type", "application/json")

	controller.CreateVisitorHandler()(c)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestCreateVisitorHandler_Error(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	body, _ := json.Marshal(CreateVisitorRequest{
		Name: "Alice",
	})
	c.Request = httptest.NewRequest(http.MethodPost, "/admin-api/visitors", bytes.NewBuffer(body))
	c.Request.Header.Set("Content-Type", "application/json")

	mockRepo.On("SaveVisitor", mock.AnythingOfType("*entity.Visitor")).Return(errors.New("save error"))

	controller.CreateVisitorHandler()(c)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	mockRepo.AssertExpectations(t)
}

func TestUpdateVisitorHandler_Success(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	body, _ := json.Marshal(UpdateVisitorRequest{
		Name:      "Updated",
		Surname:   "Name",
		IsStudent: false,
		Grade:     nil,
		Keys:      []string{"KEY2"},
	})
	c.Request = httptest.NewRequest(http.MethodPut, "/admin-api/visitors/1", bytes.NewBuffer(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: "1"}}

	existing := &entity.Visitor{Id: 1, Name: "Old", Surname: "Name"}
	mockRepo.On("FindById", int32(1)).Return(existing, nil)
	mockRepo.On("SaveVisitor", mock.AnythingOfType("*entity.Visitor")).Return(nil)
	mockRepo.On("FindKeysByVisitorId", int32(1)).Return([]string{"KEY1"}, nil).Once()
	mockRepo.On("RemoveKeyFromVisitor", int32(1), "KEY1").Return(nil)
	mockRepo.On("AddKeyToVisitor", mock.AnythingOfType("*entity.Visitor"), "KEY2").Return(nil)
	mockRepo.On("FindKeysByVisitorId", int32(1)).Return([]string{"KEY2"}, nil).Once()

	controller.UpdateVisitorHandler()(c)

	assert.Equal(t, http.StatusOK, w.Code)
	var result usecase.VisitorResponse
	err := json.Unmarshal(w.Body.Bytes(), &result)
	assert.NoError(t, err)
	assert.Equal(t, "Updated", result.Name)
	assert.False(t, result.ImportedFromISAMS)
	mockRepo.AssertExpectations(t)
}

func TestUpdateVisitorHandler_InvalidID(t *testing.T) {
	_, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	c.Request = httptest.NewRequest(http.MethodPut, "/admin-api/visitors/abc", bytes.NewBufferString(`{"name":"test"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: "abc"}}

	controller.UpdateVisitorHandler()(c)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestUpdateVisitorHandler_BadRequest(t *testing.T) {
	_, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	c.Request = httptest.NewRequest(http.MethodPut, "/admin-api/visitors/1", bytes.NewBufferString(`{}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: "1"}}

	controller.UpdateVisitorHandler()(c)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestUpdateVisitorHandler_Error(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	body, _ := json.Marshal(UpdateVisitorRequest{
		Name:      "Updated",
		Surname:   "Name",
		IsStudent: false,
		Grade:     nil,
		Keys:      []string{"KEY2"},
	})
	c.Request = httptest.NewRequest(http.MethodPut, "/admin-api/visitors/1", bytes.NewBuffer(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: "1"}}

	existing := &entity.Visitor{Id: 1, Name: "Old", Surname: "Name"}
	mockRepo.On("FindById", int32(1)).Return(existing, nil)
	mockRepo.On("SaveVisitor", mock.AnythingOfType("*entity.Visitor")).Return(errors.New("save error"))

	controller.UpdateVisitorHandler()(c)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	mockRepo.AssertExpectations(t)
}

func TestAddVisitorKeyHandler_Success(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	body, _ := json.Marshal(AddKeyRequest{Key: "NEWKEY"})
	c.Request = httptest.NewRequest(http.MethodPost, "/admin-api/visitors/1/key", bytes.NewBuffer(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: "1"}}

	visitor := &entity.Visitor{Id: 1, Name: "Alice"}
	mockRepo.On("FindById", int32(1)).Return(visitor, nil)
	mockRepo.On("AddKeyToVisitor", visitor, "NEWKEY").Return(nil)

	controller.AddVisitorKeyHandler()(c)

	assert.Equal(t, http.StatusOK, w.Code)
	mockRepo.AssertExpectations(t)
}

func TestAddVisitorKeyHandler_BadRequest(t *testing.T) {
	_, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	c.Request = httptest.NewRequest(http.MethodPost, "/admin-api/visitors/1/key", bytes.NewBufferString(`{}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: "1"}}

	controller.AddVisitorKeyHandler()(c)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestAddVisitorKeyHandler_InvalidID(t *testing.T) {
	_, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	body, _ := json.Marshal(AddKeyRequest{Key: "NEWKEY"})
	c.Request = httptest.NewRequest(http.MethodPost, "/admin-api/visitors/abc/key", bytes.NewBuffer(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: "abc"}}

	controller.AddVisitorKeyHandler()(c)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestAddVisitorKeyHandler_Error(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	body, _ := json.Marshal(AddKeyRequest{Key: "NEWKEY"})
	c.Request = httptest.NewRequest(http.MethodPost, "/admin-api/visitors/1/key", bytes.NewBuffer(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: "1"}}

	visitor := &entity.Visitor{Id: 1, Name: "Alice"}
	mockRepo.On("FindById", int32(1)).Return(visitor, nil)
	mockRepo.On("AddKeyToVisitor", visitor, "NEWKEY").Return(errors.New("add key error"))

	controller.AddVisitorKeyHandler()(c)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	mockRepo.AssertExpectations(t)
}

func TestRemoveVisitorKeyHandler_Success(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	c.Request = httptest.NewRequest(http.MethodDelete, "/admin-api/visitors/1/key/KEY1", nil)
	c.Params = gin.Params{{Key: "id", Value: "1"}, {Key: "key", Value: "KEY1"}}

	visitor := &entity.Visitor{Id: 1, Name: "Alice"}
	mockRepo.On("FindById", int32(1)).Return(visitor, nil)
	mockRepo.On("RemoveKeyFromVisitor", int32(1), "KEY1").Return(nil)

	controller.RemoveVisitorKeyHandler()(c)

	assert.Equal(t, http.StatusOK, w.Code)
	mockRepo.AssertExpectations(t)
}

func TestRemoveVisitorKeyHandler_InvalidID(t *testing.T) {
	_, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	c.Request = httptest.NewRequest(http.MethodDelete, "/admin-api/visitors/abc/key/KEY1", nil)
	c.Params = gin.Params{{Key: "id", Value: "abc"}, {Key: "key", Value: "KEY1"}}

	controller.RemoveVisitorKeyHandler()(c)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestRemoveVisitorKeyHandler_MissingKey(t *testing.T) {
	_, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	c.Request = httptest.NewRequest(http.MethodDelete, "/admin-api/visitors/1/key/", nil)
	c.Params = gin.Params{{Key: "id", Value: "1"}, {Key: "key", Value: ""}}

	controller.RemoveVisitorKeyHandler()(c)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestRemoveVisitorKeyHandler_Error(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	c.Request = httptest.NewRequest(http.MethodDelete, "/admin-api/visitors/1/key/KEY1", nil)
	c.Params = gin.Params{{Key: "id", Value: "1"}, {Key: "key", Value: "KEY1"}}

	visitor := &entity.Visitor{Id: 1, Name: "Alice"}
	mockRepo.On("FindById", int32(1)).Return(visitor, nil)
	mockRepo.On("RemoveKeyFromVisitor", int32(1), "KEY1").Return(errors.New("remove key error"))

	controller.RemoveVisitorKeyHandler()(c)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	mockRepo.AssertExpectations(t)
}

func TestDeleteVisitorHandler_Success(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	c.Request = httptest.NewRequest(http.MethodDelete, "/admin-api/visitors/1", nil)
	c.Params = gin.Params{{Key: "id", Value: "1"}}

	mockRepo.On("DeleteVisitor", int32(1)).Return(nil)

	controller.DeleteVisitorHandler()(c)

	assert.Equal(t, http.StatusOK, w.Code)
	mockRepo.AssertExpectations(t)
}

func TestDeleteVisitorHandler_Error(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	c.Request = httptest.NewRequest(http.MethodDelete, "/admin-api/visitors/1", nil)
	c.Params = gin.Params{{Key: "id", Value: "1"}}

	mockRepo.On("DeleteVisitor", int32(1)).Return(errors.New("not found"))

	controller.DeleteVisitorHandler()(c)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	mockRepo.AssertExpectations(t)
}

func TestDeleteVisitorHandler_InvalidID(t *testing.T) {
	_, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	c.Request = httptest.NewRequest(http.MethodDelete, "/admin-api/visitors/abc", nil)
	c.Params = gin.Params{{Key: "id", Value: "abc"}}

	controller.DeleteVisitorHandler()(c)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestUploadVisitorImageHandler_InvalidID(t *testing.T) {
	_, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	c.Request = httptest.NewRequest(http.MethodPost, "/admin-api/visitors/abc/image", bytes.NewBuffer(nil))
	c.Params = gin.Params{{Key: "id", Value: "abc"}}

	controller.UploadVisitorImageHandler()(c)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestUploadVisitorImageHandler_UploadError(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile("image", "ok.jpg")
	assert.NoError(t, err)
	_, err = part.Write([]byte("abc"))
	assert.NoError(t, err)
	assert.NoError(t, writer.Close())

	c.Request = httptest.NewRequest(http.MethodPost, "/admin-api/visitors/1/image", body)
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())
	c.Params = gin.Params{{Key: "id", Value: "1"}}

	mockRepo.On("FindById", int32(1)).Return(&entity.Visitor{}, nil)

	controller.UploadVisitorImageHandler()(c)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	mockRepo.AssertExpectations(t)
}

func TestUploadVisitorImageHandler_Success(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	// The uploaded name says .jpg while the bytes are a PNG: the stored file is
	// named after the bytes.
	part, err := writer.CreateFormFile("image", "ok.jpg")
	assert.NoError(t, err)
	_, err = part.Write(createThemePNGBytes(t))
	assert.NoError(t, err)
	assert.NoError(t, writer.Close())

	c.Request = httptest.NewRequest(http.MethodPost, "/admin-api/visitors/1/image", body)
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())
	c.Params = gin.Params{{Key: "id", Value: "1"}}

	mockRepo.On("FindById", int32(1)).Return(&entity.Visitor{Id: 1}, nil)
	mockRepo.On("UpdateVisitorImage", int32(1), "/assets/img/visitors/1.png").Return(nil)

	controller.UploadVisitorImageHandler()(c)

	assert.Equal(t, http.StatusOK, w.Code)
	mockRepo.AssertExpectations(t)
}

func TestCreateVisitorHandler_WithFormGroup(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	c.Request = httptest.NewRequest(http.MethodPost, "/admin-api/visitors",
		bytes.NewBufferString(`{"name":"Alice","is_student":true,"form_group":"4 B"}`))
	c.Request.Header.Set("Content-Type", "application/json")

	mockRepo.On("SaveVisitor", mock.MatchedBy(func(v *entity.Visitor) bool {
		return v.FormGroup != nil && *v.FormGroup == "4 B"
	})).Run(func(args mock.Arguments) {
		args.Get(0).(*entity.Visitor).Id = 10
	}).Return(nil)
	mockRepo.On("FindKeysByVisitorId", int32(10)).Return([]string{}, nil)

	controller.CreateVisitorHandler()(c)

	assert.Equal(t, http.StatusCreated, w.Code)
	var result usecase.VisitorResponse
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
	if assert.NotNil(t, result.FormGroup) {
		assert.Equal(t, "4 B", *result.FormGroup)
	}
	mockRepo.AssertExpectations(t)
}

func TestUpdateVisitorHandler_EmptyFormGroupReturnsNull(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	c.Request = httptest.NewRequest(http.MethodPut, "/admin-api/visitors/1",
		bytes.NewBufferString(`{"name":"Updated","is_student":true,"form_group":""}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: "1"}}

	formGroup := "4 A"
	existing := &entity.Visitor{Id: 1, Name: "Old", FormGroup: &formGroup}
	mockRepo.On("FindById", int32(1)).Return(existing, nil)
	mockRepo.On("SaveVisitor", mock.MatchedBy(func(v *entity.Visitor) bool {
		return v.FormGroup == nil
	})).Return(nil)
	mockRepo.On("FindKeysByVisitorId", int32(1)).Return([]string{}, nil)

	controller.UpdateVisitorHandler()(c)

	assert.Equal(t, http.StatusOK, w.Code)
	var body map[string]interface{}
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	value, present := body["form_group"]
	assert.True(t, present)
	assert.Nil(t, value)
	mockRepo.AssertExpectations(t)
}

func TestUpdateVisitorHandler_FormGroupTooLong(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	c.Request = httptest.NewRequest(http.MethodPut, "/admin-api/visitors/1",
		bytes.NewBufferString(`{"name":"Updated","form_group":"`+strings.Repeat("a", 33)+`"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: "1"}}

	controller.UpdateVisitorHandler()(c)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "form_group")
	mockRepo.AssertNotCalled(t, "SaveVisitor", mock.Anything)
}

func TestListFormGroupsHandler_Success(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	grade := 4
	mockRepo.On("FindFormGroups", (*int)(nil)).Return([]provider.FormGroupRow{
		{FormGroup: "4 B", Grade: &grade, VisitorsCount: 23},
		{FormGroup: "Staff", Grade: nil, VisitorsCount: 5},
	}, nil)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/admin-api/visitors/form-groups", nil)

	controller.ListFormGroupsHandler()(c)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `[
		{"form_group":"4 B","grade":4,"visitors_count":23},
		{"form_group":"Staff","grade":null,"visitors_count":5}
	]`, w.Body.String())
	mockRepo.AssertExpectations(t)
}

func TestListFormGroupsHandler_GradeFilter(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	mockRepo.On("FindFormGroups", mock.MatchedBy(func(g *int) bool { return g != nil && *g == 4 })).
		Return([]provider.FormGroupRow{}, nil)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/admin-api/visitors/form-groups?grade=4", nil)

	controller.ListFormGroupsHandler()(c)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `[]`, w.Body.String())
	mockRepo.AssertExpectations(t)
}

func TestListFormGroupsHandler_InvalidGrade(t *testing.T) {
	mockRepo, controller := setupVisitorTest()

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/admin-api/visitors/form-groups?grade=x", nil)

	controller.ListFormGroupsHandler()(c)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.JSONEq(t, `{"error":"invalid 'grade': must be an integer"}`, w.Body.String())
	mockRepo.AssertNotCalled(t, "FindFormGroups", mock.Anything)
}

func TestListFormGroupsHandler_RepoError(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	mockRepo.On("FindFormGroups", (*int)(nil)).Return(nil, errors.New("db error"))

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/admin-api/visitors/form-groups", nil)

	controller.ListFormGroupsHandler()(c)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.JSONEq(t, `{"error":"failed to get form groups: db error"}`, w.Body.String())
}

// The static /visitors/form-groups route must win over /visitors/:id.
func TestListFormGroupsRoute_DoesNotHitVisitorByID(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	mockRepo.On("FindFormGroups", (*int)(nil)).Return([]provider.FormGroupRow{}, nil)

	r := gin.New()
	r.GET("/admin-api/visitors/form-groups", controller.ListFormGroupsHandler())
	r.GET("/admin-api/visitors/:id", controller.GetVisitorHandler())

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/admin-api/visitors/form-groups", nil))

	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `[]`, w.Body.String())
	mockRepo.AssertNotCalled(t, "FindById", mock.Anything)
	mockRepo.AssertExpectations(t)
}

// Regression: a PUT body without "keys" must keep the visitor's keys.
func TestUpdateVisitorHandler_WithoutKeysKeepsKeys(t *testing.T) {
	mockRepo, controller := setupVisitorTest()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	c.Request = httptest.NewRequest(http.MethodPut, "/admin-api/visitors/2048",
		bytes.NewBufferString(`{"name":"test224","surname":"test222","is_student":false,"grade":null,"form_group":"TEST-Group"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: "2048"}}

	mockRepo.On("FindById", int32(2048)).Return(&entity.Visitor{Id: 2048, Name: "Old"}, nil)
	mockRepo.On("SaveVisitor", mock.AnythingOfType("*entity.Visitor")).Return(nil)
	mockRepo.On("FindKeysByVisitorId", int32(2048)).Return([]string{"KEY1"}, nil)

	controller.UpdateVisitorHandler()(c)

	assert.Equal(t, http.StatusOK, w.Code)
	var result usecase.VisitorResponse
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
	assert.Equal(t, []string{"KEY1"}, result.Keys)
	mockRepo.AssertNotCalled(t, "RemoveKeyFromVisitor", mock.Anything, mock.Anything)
	mockRepo.AssertExpectations(t)
}
