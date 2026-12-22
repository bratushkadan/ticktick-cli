package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type focusTransport func(*http.Request) (*http.Response, error)

func (f focusTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestStopwatch(t *testing.T) {
	task := &FocusTarget{ID: "task", Title: "Test task"}
	const running = `{"id":"watch","type":1,"valid":true,"status":0}`
	const paused = `{"id":"watch","type":1,"valid":true,"status":1}`
	for _, tc := range []struct {
		action, before string
		target         *FocusTarget
		operations     string
		status         int
		fail           bool
	}{
		{"start", "null", nil, "start", 0, false},
		{"start", `{"status":3,"type":1}`, task, "start", 0, false},
		{"pause", running, nil, "pause", 1, false},
		{"resume", paused, nil, "continue", 0, false},
		{"switch", running, task, "focus", 0, false},
		{"stop", running, nil, "pause,finish", 2, false},
		{"stop", paused, nil, "finish", 2, false},
		{"stop", `{"type":0,"valid":true,"id":"pomo"}`, nil, "", 0, true},
		{"start", paused, nil, "", 0, true},
		{"pause", paused, nil, "", 0, true},
		{"resume", "null", nil, "", 0, true},
		{"stop", running, nil, "pause,finish", 0, true},
	} {
		t.Run(tc.action, func(t *testing.T) {
			calls := 0
			var device string
			transport := focusTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != "POST" || r.URL.String() != focusEndpoint || r.Header.Get("Cookie") != "t=secret" || !json.Valid([]byte(r.Header.Get("X-Device"))) {
					t.Fatal("incorrect focus request")
				}
				var body struct {
					LastPoint int64
					OpList    []focusOperation
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				current := tc.before
				if calls == 1 {
					device = r.Header.Get("X-Device")
					if body.LastPoint != 0 || body.OpList == nil || len(body.OpList) != 0 {
						t.Fatal("expected empty sync")
					}
				} else {
					if calls > 2 || body.LastPoint != 123 || r.Header.Get("X-Device") != device || len(body.OpList) == 0 {
						t.Fatal("invalid update")
					}
					id := body.OpList[0].ObjectID
					if tc.action == "start" && len(id) != 24 || tc.action != "start" && id != "watch" {
						t.Fatal("wrong stopwatch ID")
					}
					var names []string
					var targets []FocusTarget
					for _, op := range body.OpList {
						names = append(names, op.Op)
						if op.ObjectID != id || op.ObjectType != 1 || !op.Manual || len(op.ID) != 24 || op.ID == id {
							t.Fatal("invalid operation")
						}
						if _, err := time.Parse(focusLayout, op.Time); err != nil {
							t.Fatal(err)
						}
						if tc.target != nil {
							if op.TargetType == nil || *op.TargetType != 0 || op.TargetID != task.ID || op.Title != task.Title {
								t.Fatal("wrong task")
							}
							targets = []FocusTarget{*task}
						}
					}
					if strings.Join(names, ",") != tc.operations {
						t.Fatal(names)
					}
					raw, _ := json.Marshal(FocusState{ID: id, Type: 1, Valid: true, Status: tc.status, Targets: targets})
					current = string(raw)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"point":123,"current":%s}`, current)))}, nil
			})
			c, err := NewV2Client(V2Origin, "secret", &http.Client{Transport: transport})
			if err != nil {
				t.Fatal(err)
			}
			_, err = c.Stopwatch(context.Background(), tc.action, tc.target)
			if (err != nil) != tc.fail || (calls == 2) != (tc.operations != "") {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
		})
	}
}

func TestStopwatchElapsed(t *testing.T) {
	var s FocusState
	if err := json.Unmarshal([]byte(`{"startTime":"2026-01-01T10:00:00.000+0000","pauseLogs":[{"type":0,"time":"2026-01-01T10:01:00.000+0000"},{"type":1,"time":"2026-01-01T10:03:00.000+0000"}],"endTime":"2026-01-01T10:04:00.000+0000"}`), &s); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 10, 5, 0, 0, time.UTC)
	for _, tc := range []struct{ status, count, minutes int }{{0, 2, 3}, {2, 2, 2}, {1, 1, 1}} {
		s.Status = tc.status
		s.Pauses = s.Pauses[:tc.count]
		got, err := s.Elapsed(now)
		if err != nil || got != time.Duration(tc.minutes)*time.Minute {
			t.Fatal(got, err)
		}
	}
}
