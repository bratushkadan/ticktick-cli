package api

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net/http"
	"time"
)

const focusEndpoint = "https://ms.ticktick.com/focus/batch/focusOp"
const focusLayout = "2006-01-02T15:04:05.000-0700"

type FocusTarget struct {
	ID    string `json:"id"`
	Type  int    `json:"type"`
	Title string `json:"title"`
	Time  string `json:"time,omitempty"`
}

type FocusState struct {
	ID       string         `json:"id"`
	Type     int            `json:"type"`
	Status   int            `json:"status"`
	Valid    bool           `json:"valid"`
	Exited   bool           `json:"exited"`
	End      string         `json:"endTime"`
	Start    string         `json:"startTime"`
	Segments []FocusSegment `json:"focusTasks"`
	Targets  []FocusTarget  `json:"focusOnLogs"`
	Pauses   []struct {
		Type int    `json:"type"`
		Time string `json:"time"`
	} `json:"pauseLogs"`
}

func (s FocusState) Target() FocusTarget {
	if len(s.Targets) == 0 {
		return FocusTarget{}
	}
	return s.Targets[len(s.Targets)-1]
}

// Elapsed excludes paused intervals, including a pause still in progress.
func (s FocusState) Elapsed(now time.Time) (time.Duration, error) {
	last, err := time.Parse(focusLayout, s.Start)
	if err != nil {
		return 0, errors.New("invalid focus start time")
	}
	var elapsed time.Duration
	for i, event := range s.Pauses {
		at, err := time.Parse(focusLayout, event.Time)
		if err != nil || at.Before(last) || event.Type != i%2 {
			return 0, errors.New("invalid focus pause history")
		}
		if event.Type == 0 {
			elapsed += at.Sub(last)
		}
		last = at
	}
	if s.Status == 2 {
		now, err = time.Parse(focusLayout, s.End)
		if err != nil {
			return 0, errors.New("invalid focus end time")
		}
	} else if len(s.Pauses)%2 != s.Status {
		return 0, errors.New("inconsistent focus status")
	}
	if now.Before(last) {
		return 0, errors.New("inconsistent focus status or clock")
	}
	if len(s.Pauses)%2 == 0 {
		elapsed += now.Sub(last)
	}
	return elapsed, nil
}

type focusOperation struct {
	ID         string `json:"id"`
	ObjectID   string `json:"oId"`
	ObjectType int    `json:"oType"`
	Op         string `json:"op"`
	Duration   int    `json:"duration"`
	First      string `json:"firstFocusId"`
	TargetID   string `json:"focusOnId"`
	TargetType *int   `json:"focusOnType,omitempty"`
	Title      string `json:"focusOnTitle,omitempty"`
	Left       int    `json:"autoPomoLeft"`
	Count      int    `json:"pomoCount"`
	Manual     bool   `json:"manual"`
	Note       string `json:"note"`
	Time       string `json:"time"`
}

type focusSync struct {
	Point   int64       `json:"point"`
	Current *FocusState `json:"current"`
}

func (c *V2Client) syncFocus(ctx context.Context, device string, point int64, ops []focusOperation) (focusSync, error) {
	body := struct {
		Point int64            `json:"lastPoint"`
		Ops   []focusOperation `json:"opList"`
	}{point, ops}
	headers := http.Header{}
	headers.Set("X-Device", `{"platform":"web","name":"ticktick-cli","id":"`+device+`"}`)
	result, err := webEndpoint[focusSync](ctx, c, "focus", http.MethodPost, focusEndpoint, nil, body, headers)
	if err != nil {
		return result, err
	}
	if result.Point <= 0 {
		return result, errors.New("missing focus sync point")
	}
	return result, nil
}

func focusID(now time.Time) (string, error) {
	var id [12]byte
	binary.BigEndian.PutUint32(id[:4], uint32(now.Unix()))
	if _, err := rand.Read(id[4:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(id[:]), nil
}

// Stopwatch reads the current state before each change. A nil target on start
// means no task. Other operations preserve the current binding except switch.
func (c *V2Client) Stopwatch(ctx context.Context, action string, target *FocusTarget) (*FocusState, error) {
	return c.StopwatchAt(ctx, action, target, time.Time{})
}

// StopwatchAt timestamps a start or stop in the past. Zero means server sync
// followed by an operation at the current time, as in Stopwatch.
func (c *V2Client) StopwatchAt(ctx context.Context, action string, target *FocusTarget, at time.Time) (*FocusState, error) {
	if !at.IsZero() {
		if action != "start" && action != "stop" {
			return nil, errors.New("only start and stop support --at")
		}
		if at.After(time.Now()) {
			return nil, errors.New("--at cannot be in the future")
		}
	}
	device, err := focusID(time.Now())
	if err != nil {
		return nil, err
	}
	snapshot, err := c.syncFocus(ctx, device, 0, []focusOperation{})
	if err != nil {
		return nil, err
	}
	current := snapshot.Current
	if current != nil && (current.Exited || current.Status == 2 || current.Status == 3) {
		current = nil
	}
	if action == "status" {
		return current, nil
	}
	now := time.Now().UTC()
	stamp := now
	if !at.IsZero() {
		stamp = at.UTC().Truncate(time.Millisecond)
		if action == "start" && now.Sub(stamp) >= 12*time.Hour {
			return nil, errors.New("stopwatch start must be less than 12 hours ago")
		}
	}
	var id string
	var binding FocusTarget
	if action == "start" {
		if current != nil {
			return nil, errors.New("a focus session already exists; check status")
		}
		id, err = focusID(now)
		if err != nil {
			return nil, err
		}
	} else {
		if current == nil {
			return nil, errors.New("no active stopwatch")
		}
		if current.Type != 1 || !current.Valid || current.ID == "" || current.Status < 0 || current.Status > 1 {
			return nil, errors.New("current focus is not an active stopwatch")
		}
		binding = current.Target()
		id = current.ID
	}
	if target != nil && (action == "switch" || action == "start") {
		binding = *target
	}
	op := action
	want := 0
	switch action {
	case "start":
	case "pause":
		if current.Status != 0 {
			return nil, errors.New("already paused")
		}
		want = 1
	case "resume":
		if current.Status != 1 {
			return nil, errors.New("already running")
		}
		op = "continue"
	case "switch":
		if target == nil || target.ID == "" {
			return nil, errors.New("task required")
		}
		op = "focus"
		want = current.Status
	case "stop":
		if !at.IsZero() {
			if err := current.checkStopTime(stamp); err != nil {
				return nil, err
			}
		}
		op = "finish"
		want = 2
	default:
		return nil, errors.New("unknown stopwatch action")
	}
	names := []string{op}
	if action == "stop" && current.Status == 0 {
		names = []string{"pause", "finish"}
	}
	var ops []focusOperation
	for _, name := range names {
		oid, err := focusID(now)
		if err != nil {
			return nil, err
		}
		operation := focusOperation{
			ID: oid, ObjectID: id, ObjectType: 1, Op: name,
			Manual: true, Time: stamp.Format(focusLayout),
			TargetID: binding.ID, Title: binding.Title,
		}
		if binding.ID != "" {
			operation.TargetType = &binding.Type
		}
		ops = append(ops, operation)
	}
	result, err := c.syncFocus(ctx, device, snapshot.Point, ops)
	if err != nil {
		return nil, err
	}
	s := result.Current
	if s == nil || s.ID != id || s.Type != 1 || !s.Valid || s.Status != want || s.Target().ID != binding.ID {
		return nil, errors.New("server did not confirm stopwatch change; check status before retrying")
	}
	if !at.IsZero() {
		actual := s.Start
		if action == "stop" {
			actual = s.End
		}
		confirmed, err := time.Parse(focusLayout, actual)
		if err != nil || !confirmed.Equal(stamp) {
			return nil, errors.New("server did not confirm requested time; check status and history before retrying")
		}
	}
	return s, nil
}

func (s FocusState) checkStopTime(at time.Time) error {
	elapsed, err := s.Elapsed(at)
	if err != nil || elapsed <= 0 {
		return errors.New("--at must follow the start and the last pause or resume")
	}
	for _, target := range s.Targets {
		changed, err := time.Parse(focusLayout, target.Time)
		if err != nil || changed.After(at) {
			return errors.New("cannot end before a task change or with unknown task timing")
		}
	}
	return nil
}
