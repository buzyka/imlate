package adminapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/buzyka/imlate/internal/infrastructure/util"
)

var ErrVisitorNotFound = errors.New("visitor not found")

const (
	trackSourceTerminal = "terminal"
	trackSourceManual   = "manual"
)

type VisitorTracksResponse struct {
	VisitorID int32  `json:"visitor_id" example:"42"`
	Date      string `json:"date" example:"2026-12-28"`
	// Tracks lists the scans of the day, oldest first. Empty when there were none.
	Tracks []VisitorTrack `json:"tracks"`
}

type VisitorTrack struct {
	ID int64 `json:"id" example:"1001"`
	// CreatedAt is the time of the track in UTC.
	CreatedAt time.Time   `json:"created_at" example:"2026-12-28T07:02:11Z"`
	Source    TrackSource `json:"source"`
}

// TrackSource tells where a track came from.
type TrackSource struct {
	// Type is terminal for a scan at a terminal and manual for everything else.
	Type string `json:"type" enums:"terminal,manual"`
	// Name of the terminal or the admin. Null when unknown, for example for scans made before terminals had accounts.
	Name *string `json:"name" example:"Main gate"`
	// Reason is present only for manual tracks. Null when no reason was given.
	Reason *string `json:"reason" example:"Forgot the card"`
}

// MarshalJSON leaves the reason out of a terminal track.
func (s TrackSource) MarshalJSON() ([]byte, error) {
	if s.Type == trackSourceTerminal {
		return json.Marshal(struct {
			Type string  `json:"type"`
			Name *string `json:"name"`
		}{s.Type, s.Name})
	}
	type plain TrackSource
	return json.Marshal(plain(s))
}

// GetVisitorTracks lists the tracks of one visitor on one day (YYYY-MM-DD).
// An empty date means today.
func (a *AdminAPI) GetVisitorTracks(visitorID int32, date string) (*VisitorTracksResponse, error) {
	day := util.Now()
	if date != "" {
		var err error
		if day, err = time.Parse(time.DateOnly, date); err != nil {
			return nil, fmt.Errorf("%w: invalid 'date', must be YYYY-MM-DD", ErrInvalidRequestFormat)
		}
	}

	exists, err := a.VisitorRepo.VisitorExists(visitorID)
	if err != nil {
		return nil, fmt.Errorf("failed to find visitor: %w", err)
	}
	if !exists {
		return nil, ErrVisitorNotFound
	}

	rows, err := a.VisitorTrackRepo.FindVisitorDayTracks(visitorID, day)
	if err != nil {
		return nil, fmt.Errorf("failed to get visitor tracks: %w", err)
	}

	tracks := make([]VisitorTrack, 0, len(rows))
	for _, row := range rows {
		tracks = append(tracks, VisitorTrack{ID: row.ID, CreatedAt: row.CreatedAt.UTC(), Source: newTrackSource(row)})
	}
	return &VisitorTracksResponse{VisitorID: visitorID, Date: day.Format(time.DateOnly), Tracks: tracks}, nil
}

// newTrackSource treats every track that is not from a terminal as manual.
// Scans made before terminals had accounts have a key but no author.
func newTrackSource(row provider.VisitorDayTrack) TrackSource {
	if row.Author != nil && row.Author.Role == entity.UserRoleTerminal {
		return TrackSource{Type: trackSourceTerminal, Name: trackAuthorName(row.Author)}
	}
	if !row.HasAuthorID && row.HasKey {
		return TrackSource{Type: trackSourceTerminal}
	}
	source := TrackSource{Type: trackSourceManual, Name: trackAuthorName(row.Author)}
	if reason := strings.TrimSpace(row.Description); reason != "" {
		source.Reason = &reason
	}
	return source
}

func trackAuthorName(author *provider.TrackAuthor) *string {
	if author == nil {
		return nil
	}
	name := strings.TrimSpace(strings.TrimSpace(author.Name) + " " + strings.TrimSpace(author.Surname))
	if name == "" {
		name = author.Username
	}
	return &name
}
