package api

import (
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"time"
)

// FocusSegment is a period attributed to one target by the live sync service.
type FocusSegment struct {
	FocusTarget
	Start string `json:"startTime"`
	End   string `json:"endTime"`
}

type timingTask struct {
	Task      string `json:"taskId,omitempty"`
	Habit     string `json:"habitId,omitempty"`
	Timer     string `json:"timerId,omitempty"`
	TimerName string `json:"timerName,omitempty"`
	Title     string `json:"title,omitempty"`
	Start     string `json:"startTime"`
	End       string `json:"endTime"`
}

type timingRecord struct {
	ID     string       `json:"id"`
	Start  string       `json:"startTime"`
	End    string       `json:"endTime"`
	Pause  int64        `json:"pauseDuration"`
	Status int          `json:"status"`
	Tasks  []timingTask `json:"tasks"`
}

func (s FocusState) timingRecord() (timingRecord, error) {
	var record timingRecord
	if _, err := hex.DecodeString(s.ID); err != nil || len(s.ID) != 24 || s.Status != 2 || s.Type != 1 || !s.Valid {
		return record, errors.New("expected a finished stopwatch")
	}
	elapsed, err := s.Elapsed(time.Time{})
	if err != nil {
		return record, err
	}
	start, _ := time.Parse(focusLayout, s.Start)
	end, _ := time.Parse(focusLayout, s.End)
	record = timingRecord{ID: s.ID, Start: s.Start, End: s.End, Pause: int64((end.Sub(start) - elapsed) / time.Second), Status: 1, Tasks: []timingTask{}}
	for _, seg := range s.Segments {
		if seg.End == "" {
			continue
		}
		t := timingTask{Start: seg.Start, End: seg.End, Title: seg.Title}
		switch seg.Type {
		case 0:
			t.Task = seg.ID
		case 1:
			t.Habit = seg.ID
		case 2:
			t.Timer = seg.ID
			t.TimerName = seg.Title
		default:
			return record, errors.New("unsupported focus target")
		}
		record.Tasks = append(record.Tasks, t)
	}
	if len(record.Tasks) == 0 && s.Target().ID != "" {
		return record, errors.New("missing timing segments")
	}
	return record, nil
}

const timingOrigin = "https://api.ticktick.com/api/v2"

// SaveStopwatch mirrors the web client's history sync. A finished live session
// may not be in history until a client submits it under the same ID.
func (c *V2Client) SaveStopwatch(ctx context.Context, s *FocusState) error {
	record, err := s.timingRecord()
	if err != nil {
		return err
	}
	read := func() error {
		stored, err := webEndpoint[timingRecord](ctx, c, "v2", http.MethodGet, timingOrigin+"/pomodoro/timing/"+record.ID, nil, nil, nil)
		if err != nil {
			return err
		}
		if stored.ID != record.ID || stored.Start != record.Start || stored.End != record.End {
			return errors.New("history interval mismatch")
		}
		return nil
	}
	// This endpoint returns HTTP 200 with an empty body for a missing ID.
	if err := read(); !errors.Is(err, errEmptyWebResponse) {
		return err
	}
	body := map[string]any{"add": []timingRecord{record}, "update": []timingRecord{}, "delete": []string{}}
	type result struct {
		Errors map[string]any `json:"id2error"`
	}
	response, err := webEndpoint[result](ctx, c, "v2", http.MethodPost, timingOrigin+"/batch/pomodoro/timing", nil, body, nil)
	if err != nil {
		return err
	}
	if len(response.Errors) > 0 {
		return errors.New("server rejected timing record")
	}
	return read()
}
