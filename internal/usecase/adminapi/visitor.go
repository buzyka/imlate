package adminapi

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/infrastructure/imageutil"
	"github.com/buzyka/imlate/internal/infrastructure/util"
)

type VisitorResponse struct {
	Id                int32      `json:"id"`
	Name              string     `json:"name"`
	Surname           string     `json:"surname"`
	FullName          string     `json:"full_name"`
	Email             string     `json:"email"`
	IsStudent         bool       `json:"is_student"`
	Grade             *int       `json:"grade"`
	Image             string     `json:"image"`
	ErpID             int64      `json:"isams_id"`
	ErpSchoolID       string     `json:"isams_school_id"`
	ErpYearGroupID    int32      `json:"isams_year_group_id"`
	FormGroup         *string    `json:"form_group"`
	ErpDivisions      []int32    `json:"isams_divisions"`
	UpdatedAt         time.Time  `json:"updated_at"`
	DeletedAt         *time.Time `json:"deleted_at,omitempty"`
	Keys              []string   `json:"keys"`
	ImportedFromISAMS bool       `json:"imported_from_isams"`
}

// FormGroupResponse is one form group in use, with the number of visitors in it.
type FormGroupResponse struct {
	FormGroup     string `json:"form_group"`
	Grade         *int   `json:"grade"`
	VisitorsCount int    `json:"visitors_count"`
}

func newVisitorResponse(visitor *entity.Visitor) *VisitorResponse {
	if visitor == nil {
		return nil
	}

	keys := make([]string, len(visitor.Keys))
	copy(keys, visitor.Keys)

	divisions := make([]int32, len(visitor.ErpDivisions))
	copy(divisions, visitor.ErpDivisions)

	return &VisitorResponse{
		Id:                visitor.Id,
		Name:              visitor.Name,
		Surname:           visitor.Surname,
		FullName:          visitor.FullName,
		Email:             visitor.Email,
		IsStudent:         visitor.IsStudent,
		Grade:             visitor.Grade,
		Image:             visitor.Image,
		ErpID:             visitor.ErpID,
		ErpSchoolID:       visitor.ErpSchoolID,
		ErpYearGroupID:    visitor.ErpYearGroupID,
		FormGroup:         visitor.FormGroup,
		ErpDivisions:      divisions,
		UpdatedAt:         visitor.UpdatedAt,
		DeletedAt:         visitor.DeletedAt,
		Keys:              keys,
		ImportedFromISAMS: visitor.IsImportedFromISAMS(),
	}
}

func newVisitorResponses(visitors []*entity.Visitor) []*VisitorResponse {
	responses := make([]*VisitorResponse, 0, len(visitors))
	for _, visitor := range visitors {
		responses = append(responses, newVisitorResponse(visitor))
	}

	return responses
}

func (a *AdminAPI) GetAllVisitors() ([]*VisitorResponse, error) {
	visitors, err := a.VisitorRepo.FindAll()
	if err != nil {
		return nil, fmt.Errorf("failed to get visitors: %w", err)
	}

	for _, v := range visitors {
		keys, err := a.VisitorRepo.FindKeysByVisitorId(v.Id)
		if err != nil {
			return nil, fmt.Errorf("failed to get keys for visitor %d: %w", v.Id, err)
		}
		v.Keys = keys
	}

	return newVisitorResponses(visitors), nil
}

func (a *AdminAPI) GetVisitor(id int32) (*VisitorResponse, error) {
	visitor, err := a.VisitorRepo.FindById(id)
	if err != nil {
		return nil, fmt.Errorf("failed to find visitor: %w", err)
	}
	if visitor.Id == 0 {
		return nil, fmt.Errorf("visitor not found")
	}

	keys, err := a.VisitorRepo.FindKeysByVisitorId(visitor.Id)
	if err != nil {
		return nil, fmt.Errorf("failed to get keys: %w", err)
	}
	visitor.Keys = keys

	return newVisitorResponse(visitor), nil
}

// GetFormGroups lists the form groups in use, optionally for one grade, so the
// admin UI can suggest existing values.
func (a *AdminAPI) GetFormGroups(grade *int) ([]*FormGroupResponse, error) {
	rows, err := a.VisitorRepo.FindFormGroups(grade)
	if err != nil {
		return nil, fmt.Errorf("failed to get form groups: %w", err)
	}

	responses := make([]*FormGroupResponse, 0, len(rows))
	for _, row := range rows {
		responses = append(responses, &FormGroupResponse{
			FormGroup:     row.FormGroup,
			Grade:         row.Grade,
			VisitorsCount: row.VisitorsCount,
		})
	}
	return responses, nil
}

// validateFormGroup normalizes a form group from a request and checks it fits
// the visitors.form_group column.
func validateFormGroup(formGroup *string) (*string, error) {
	normalized := entity.NormalizeFormGroup(formGroup)
	if normalized != nil && utf8.RuneCountInString(*normalized) > entity.FormGroupMaxLength {
		return nil, fmt.Errorf("%w: 'form_group' must be at most %d characters", ErrInvalidRequestFormat, entity.FormGroupMaxLength)
	}
	return normalized, nil
}

func (a *AdminAPI) CreateVisitor(name, surname string, isStudent bool, grade *int, formGroup *string, email string, keys []string) (*VisitorResponse, error) {
	formGroup, err := validateFormGroup(formGroup)
	if err != nil {
		return nil, err
	}

	visitor := &entity.Visitor{
		Name:      name,
		Surname:   surname,
		Email:     email,
		IsStudent: isStudent,
		Grade:     grade,
		FormGroup: formGroup,
		UpdatedAt: time.Now(),
	}

	if err := a.VisitorRepo.SaveVisitor(visitor); err != nil {
		return nil, fmt.Errorf("failed to create visitor: %w", err)
	}

	today := util.Now()
	if err := a.VisitDailyReportRepo.EnsureVisitorDayRow(visitor.Id, today); err != nil {
		a.logError("create visitor: ensure visitor day row failed",
			"visitor_id", visitor.Id, "day", today.Format(time.DateOnly), "error", err)
	}

	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		key = strings.ToUpper(key)
		if err := a.VisitorRepo.AddKeyToVisitor(visitor, key); err != nil {
			return nil, fmt.Errorf("failed to add key %q: %w", key, err)
		}
	}

	savedKeys, err := a.VisitorRepo.FindKeysByVisitorId(visitor.Id)
	if err != nil {
		return nil, fmt.Errorf("failed to get keys: %w", err)
	}
	visitor.Keys = savedKeys

	return newVisitorResponse(visitor), nil
}

func (a *AdminAPI) UpdateVisitor(id int32, name, surname string, isStudent bool, grade *int, formGroup *string, email string, keys []string) (*VisitorResponse, error) {
	formGroup, err := validateFormGroup(formGroup)
	if err != nil {
		return nil, err
	}

	visitor, err := a.VisitorRepo.FindById(id)
	if err != nil {
		return nil, fmt.Errorf("failed to find visitor: %w", err)
	}
	if visitor.Id == 0 {
		return nil, fmt.Errorf("visitor not found")
	}

	visitor.Name = name
	visitor.Surname = surname
	visitor.Email = email
	visitor.IsStudent = isStudent
	visitor.Grade = grade
	visitor.FormGroup = formGroup
	visitor.UpdatedAt = time.Now()

	if err := a.VisitorRepo.SaveVisitor(visitor); err != nil {
		return nil, fmt.Errorf("failed to update visitor: %w", err)
	}

	// A request without "keys" leaves the keys untouched; an explicit empty
	// list removes them all.
	if keys != nil {
		if err := a.syncVisitorKeys(visitor, keys); err != nil {
			return nil, err
		}
	}

	savedKeys, err := a.VisitorRepo.FindKeysByVisitorId(id)
	if err != nil {
		return nil, fmt.Errorf("failed to get keys: %w", err)
	}
	visitor.Keys = savedKeys

	return newVisitorResponse(visitor), nil
}

// syncVisitorKeys makes the visitor's keys equal to keys: removes old ones not
// in the new set and adds new ones not in the old set.
func (a *AdminAPI) syncVisitorKeys(visitor *entity.Visitor, keys []string) error {
	existingKeys, err := a.VisitorRepo.FindKeysByVisitorId(visitor.Id)
	if err != nil {
		return fmt.Errorf("failed to get existing keys: %w", err)
	}

	newKeysMap := make(map[string]bool)
	for _, k := range keys {
		k = strings.TrimSpace(k)
		if k != "" {
			newKeysMap[strings.ToUpper(k)] = true
		}
	}

	existingKeysMap := make(map[string]bool)
	for _, k := range existingKeys {
		existingKeysMap[k] = true
	}

	// Remove keys that are no longer in the set
	for _, k := range existingKeys {
		if !newKeysMap[k] {
			if err := a.VisitorRepo.RemoveKeyFromVisitor(visitor.Id, k); err != nil {
				return fmt.Errorf("failed to remove key %q: %w", k, err)
			}
		}
	}

	// Add keys that are new
	for k := range newKeysMap {
		if !existingKeysMap[k] {
			if err := a.VisitorRepo.AddKeyToVisitor(visitor, k); err != nil {
				return fmt.Errorf("failed to add key %q: %w", k, err)
			}
		}
	}
	return nil
}

func (a *AdminAPI) UploadVisitorImage(id int32, filename string, data []byte) (*VisitorResponse, error) {
	visitor, err := a.VisitorRepo.FindById(id)
	if err != nil {
		return nil, fmt.Errorf("failed to find visitor: %w", err)
	}
	if visitor.Id == 0 {
		return nil, fmt.Errorf("visitor not found")
	}

	dir := a.Config.VisitorImageDir
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create image directory: %w", err)
	}

	// The extension comes from the bytes, not from filename: filename is a label
	// out of the multipart body and the directory it would land in is served
	// over HTTP, so the stored name decides the Content-Type browsers get.
	_, ext, ok := imageutil.DetectImageExtension(data)
	if !ok {
		return nil, fmt.Errorf("unsupported image type")
	}
	storedFilename := fmt.Sprintf("%d%s", id, ext)
	filePath := filepath.Join(dir, storedFilename)

	if err := os.WriteFile(filePath, data, 0644); err != nil {
		return nil, fmt.Errorf("failed to write image file: %w", err)
	}

	imageURL := a.Config.VisitorImageURLPrefix + "/" + storedFilename
	if err := a.VisitorRepo.UpdateVisitorImage(id, imageURL); err != nil {
		return nil, fmt.Errorf("failed to update visitor image: %w", err)
	}

	visitor.Image = imageURL
	return newVisitorResponse(visitor), nil
}

func (a *AdminAPI) AddVisitorKey(visitorID int32, key string) error {
	visitor, err := a.VisitorRepo.FindById(visitorID)
	if err != nil {
		return fmt.Errorf("failed to find visitor: %w", err)
	}
	if visitor.Id == 0 {
		return fmt.Errorf("visitor not found")
	}

	key = strings.TrimSpace(key)
	if key == "" {
		return fmt.Errorf("key cannot be empty")
	}
	key = strings.ToUpper(key)

	if err := a.VisitorRepo.AddKeyToVisitor(visitor, key); err != nil {
		return fmt.Errorf("failed to add key: %w", err)
	}

	return nil
}

func (a *AdminAPI) RemoveVisitorKey(visitorID int32, key string) error {
	visitor, err := a.VisitorRepo.FindById(visitorID)
	if err != nil {
		return fmt.Errorf("failed to find visitor: %w", err)
	}
	if visitor.Id == 0 {
		return fmt.Errorf("visitor not found")
	}

	if err := a.VisitorRepo.RemoveKeyFromVisitor(visitorID, key); err != nil {
		return fmt.Errorf("failed to remove key: %w", err)
	}

	return nil
}

func (a *AdminAPI) DeleteVisitor(id int32) error {
	if err := a.VisitorRepo.DeleteVisitor(id); err != nil {
		return fmt.Errorf("failed to delete visitor: %w", err)
	}
	return nil
}
