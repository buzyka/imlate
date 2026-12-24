package synchroniser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/buzyka/imlate/internal/config"
	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/erp"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/buzyka/imlate/internal/infrastructure/imageutil"
	"github.com/buzyka/imlate/internal/infrastructure/integration/isams"
	"github.com/buzyka/imlate/internal/infrastructure/util"
	"go.uber.org/zap"
)

const PageSize = 100

type StudentSync struct {
	Config               *config.Config                      `container:"type"`
	ERPFactory           erp.Factory                         `container:"type"`
	VisitorRepo          provider.VisitorRepository          `container:"type"`
	VisitDailyReportRepo provider.VisitDailyReportRepository `container:"type"`
	Logger               *zap.SugaredLogger                  `container:"type"`
	currentVisitors      []*entity.Visitor
	ctx                  context.Context
	currentClient        erp.Client
	yearGroupDivisions   map[int32][]int32
}

func (s *StudentSync) cleanUpSyncSession() {
	s.currentClient = nil
	s.ctx = nil
	s.yearGroupDivisions = nil
}

func (s *StudentSync) startSyncSession(ctx context.Context) error {
	ERPClient, err := s.ERPFactory.NewClient(ctx)
	if err != nil {
		return err
	}
	s.currentClient = ERPClient
	return nil
}

func (s *StudentSync) SyncAllStudents() error {
	ctx := context.Background()
	err := s.startSyncSession(ctx)
	if err != nil {
		s.Logger.Errorw("sync all students: create ERP client failed", "error", err)
		return err
	}
	defer s.cleanUpSyncSession()
	s.yearGroupDivisions = make(map[int32][]int32)

	s.currentVisitors, err = s.VisitorRepo.GetAll()
	if err != nil {
		s.Logger.Errorw("sync all students: get all visitors failed", "error", err)
		return err
	}

	var pageNumber int32 = 1

	for {
		s.Logger.Infof("Syncing students, page %d", pageNumber)
		resp, err := s.currentClient.GetStudents(pageNumber, PageSize)
		if err != nil {
			s.Logger.Errorw("sync all students: get students step failed", "pageNumber", pageNumber, "pageSize", PageSize, "error", err)
			return err
		}

		updatedStudentsCnt := 0

		for _, student := range resp.Students {
			if updated, err := s.SaveStudent(student); err != nil {
				s.Logger.Errorw("sync all students: save student step failed", "studentID", student.ID, "schoolID", student.SchoolID, "error", err)
				return err
			} else if updated {
				updatedStudentsCnt++
			}
		}
		if resp.TotalPages <= pageNumber {
			break
		}
		s.Logger.Infof("Total updated students from page %d: %d", pageNumber, updatedStudentsCnt)
		pageNumber++
	}
	return nil
}

func (s *StudentSync) SyncRegistrationCodesDictionaries() error {
	ctx := context.Background()
	err := s.startSyncSession(ctx)
	if err != nil {
		s.Logger.Errorw("sync registration codes: create ERP client failed", "error", err)
		return err
	}
	defer s.cleanUpSyncSession()

	codesDict := &entity.RegistrationCodeDictionary{
		Codes:      make(map[int32]*entity.RegistrationCode),
		UploadedAt: time.Now().Truncate(time.Second),
	}

	// Absence codes
	absenceCodesResp, err := s.currentClient.GetRegistrationAbsenceCodes()
	if err != nil {
		s.Logger.Errorw("sync registration codes: get absence codes failed", "error", err)
		return err
	}
	for _, code := range absenceCodesResp.AbsenceCodes {
		codesDict.Codes[code.ID] = &entity.RegistrationCode{
			ID:            code.ID,
			Code:          code.Code,
			Name:          code.Name,
			IsAbsenceCode: true,
		}
	}
	entity.SetAbsenceCodeDictionary(codesDict)

	codesDict = &entity.RegistrationCodeDictionary{
		Codes:      make(map[int32]*entity.RegistrationCode),
		UploadedAt: time.Now().Truncate(time.Second),
	}

	// Present codes
	presentCodesResp, err := s.currentClient.GetRegistrationPresentCodes()
	if err != nil {
		s.Logger.Errorw("sync registration codes: get present codes failed", "error", err)
		return err
	}
	for _, code := range presentCodesResp.PresentCodes {
		codesDict.Codes[code.ID] = &entity.RegistrationCode{
			ID:            code.ID,
			Code:          code.Code,
			Name:          code.Name,
			IsAbsenceCode: false,
		}
	}

	entity.SetPresentsCodeDictionary(codesDict)
	return nil
}

var osWriteFile = func(name string, data []byte, perm os.FileMode) error {
	return os.WriteFile(name, data, perm)
}

// studentPhotoFileName builds the on-disk name for one student photo. Both the
// school ID and the image type arrive in the ERP response, so the ID is checked
// against the shape an ID actually has and the extension is read from the bytes
// rather than from anything the response names.
func studentPhotoFileName(erpSchoolID string, data []byte) (string, bool) {
	if !isPlainIDToken(erpSchoolID) {
		return "", false
	}
	_, ext, ok := imageutil.DetectImageExtension(data)
	if !ok {
		return "", false
	}
	return erpSchoolID + ext, true
}

// isPlainIDToken reports whether s is 1-64 ASCII letters, digits, '-' or '_' —
// everything a school ID is, and nothing that means something to a file path.
func isPlainIDToken(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
		default:
			return false
		}
	}
	return true
}

func (s *StudentSync) SyncStudentPhotos() error {
	ctx := context.Background()
	err := s.startSyncSession(ctx)
	if err != nil {
		s.Logger.Errorw("sync students photos: create ERP client failed", "error", err)
		return err
	}
	defer s.cleanUpSyncSession()

	visitors, err := s.VisitorRepo.GetAll()
	if err != nil {
		s.Logger.Errorw("sync students photos: get all visitors failed", "error", err)
		return err
	}
	for _, visitor := range visitors {
		if !visitor.IsStudent {
			continue
		}
		photoResp, err := s.currentClient.GetStudentPhoto(visitor.ErpSchoolID)
		if err != nil {
			if !errors.Is(err, isams.ErrStudentPhotoNotFound) {
				s.Logger.Warnw("sync students photos: get student photo failed", "studentSchoolID", visitor.ErpSchoolID, "error", err)
			}
			continue
		}
		if photoResp.Data == nil {
			continue
		}
		filePath := s.Config.StudentsImagePhotoDir
		if err := os.MkdirAll(filePath, 0755); err != nil {
			return fmt.Errorf("failed to create image directory: %w", err)
		}
		fileName, ok := studentPhotoFileName(visitor.ErpSchoolID, photoResp.Data)
		if !ok {
			s.Logger.Warnw("sync students photos: photo skipped, cannot name the file",
				"studentSchoolID", visitor.ErpSchoolID)
			continue
		}
		if err := osWriteFile(filepath.Join(filePath, fileName), photoResp.Data, 0644); err != nil {
			return err
		} else {
			visitor.Image = s.Config.StudentsImagePhotoURLPrefix + "/" + fileName
			if err := s.VisitorRepo.SaveVisitor(visitor); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *StudentSync) SaveStudent(student isams.Student) (updated bool, err error) {
	var fullName, forename, surname string

	updated = false

	if student.Surname != nil && *student.Surname != "" && student.Forename != nil && *student.Forename != "" {
		surname = *student.Surname
		forename = *student.Forename
		fullName = forename + " " + surname
	}

	if student.FullName != nil && *student.FullName != "" {
		fullName = *student.FullName
	}

	var grade, yearGroup int
	if student.YearGroup != nil {
		grade = *student.YearGroup
		yearGroup = *student.YearGroup
	}

	divisions, err := s.getDivisionsByYearGroup(int32(yearGroup))
	if err != nil {
		s.Logger.Errorw("get divisions by year group failed", "yearGroupID", yearGroup, "error", err)
		return updated, err
	}

	var UpdatedAt time.Time
	if student.LastUpdated != nil {
		parsedTime, err := time.Parse(time.RFC3339, *student.LastUpdated)
		if err == nil {
			UpdatedAt = parsedTime.Truncate(time.Second)
		}
	}

	visitor := &entity.Visitor{
		Name:           forename,
		Surname:        surname,
		FullName:       fullName,
		IsStudent:      true,
		Grade:          &grade,
		ErpID:          student.ID,
		ErpSchoolID:    student.SchoolID,
		ErpYearGroupID: int32(yearGroup),
		FormGroup:      entity.NormalizeFormGroup(student.FormGroup),
		ErpDivisions:   divisions,
		UpdatedAt:      UpdatedAt,
	}

	// Check if visitor needs to be updated or added
	// and set visitor.Id if exists
	if !s.IsUpToDate(visitor) {
		s.Logger.Infof("Saving student visitor: ERP ID %d, Name: %s", visitor.ErpID, visitor.FullName)
		isNew := visitor.Id == 0
		if err := s.VisitorRepo.SaveVisitor(visitor); err != nil {
			return true, err
		}
		if isNew {
			s.ensureTodayRow(visitor.Id)
		}
		return true, nil
	}
	return false, nil
}

func (s *StudentSync) ensureTodayRow(visitorID int32) {
	today := util.Now()
	if err := s.VisitDailyReportRepo.EnsureVisitorDayRow(visitorID, today); err != nil {
		s.Logger.Errorw("sync student: ensure visitor day row failed",
			"visitorID", visitorID, "day", today.Format(time.DateOnly), "error", err)
	}
}

func (s *StudentSync) IsUpToDate(newVisitor *entity.Visitor) bool {
	for _, currentVisitor := range s.currentVisitors {
		if currentVisitor.ErpID == newVisitor.ErpID {
			newVisitor.Id = currentVisitor.Id
			if currentVisitor.GetSyncHash() == newVisitor.GetSyncHash() {
				return true
			}
		}
	}
	if newVisitor.UpdatedAt.IsZero() {
		newVisitor.UpdatedAt = time.Now().Truncate(time.Second)
	}
	return false
}

func (s *StudentSync) getDivisionsByYearGroup(erpID int32) ([]int32, error) {
	if divisions, ok := s.yearGroupDivisions[erpID]; ok {
		return divisions, nil
	}

	resp, err := s.currentClient.GetYearGroupDivisions(erpID)
	if err != nil {
		return nil, err
	}
	var divisions []int32
	for _, division := range resp.Divisions {
		divisions = append(divisions, division.ID)
	}
	s.yearGroupDivisions[erpID] = divisions
	return divisions, nil
}
