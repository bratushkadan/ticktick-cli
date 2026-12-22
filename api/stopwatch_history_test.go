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

func TestTimingHistory(t *testing.T) {
	var s FocusState
	err := json.Unmarshal([]byte(`{"id":"1234567890abcdef12345678","status":2,"valid":true,"type":1,
 "startTime":"2026-01-01T10:00:00.000+0000","endTime":"2026-01-01T10:10:00.000+0000",
 "pauseLogs":[{"type":0,"time":"2026-01-01T10:03:00.000+0000"},{"type":1,"time":"2026-01-01T10:05:00.000+0000"}],
 "focusTasks":[{"id":"one","type":0,"startTime":"2026-01-01T10:00:00.000+0000","endTime":"2026-01-01T10:03:00.000+0000"},
 {"id":"two","type":0,"startTime":"2026-01-01T10:05:00.000+0000","endTime":"2026-01-01T10:10:00.000+0000"}]}`), &s)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"missing", "existing", "mismatch", "failed read", "failed write"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			c, err := NewV2Client(V2Origin, "secret", &http.Client{Transport: focusTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Header.Get("Cookie") != "t=secret" {
					t.Fatal("missing cookie")
				}
				code := 200
				raw := ""
				switch r.Method {
				case "GET":
					if r.URL.String() != timingOrigin+"/pomodoro/timing/"+s.ID {
						t.Fatal(r.URL)
					}
					if mode == "failed read" {
						code = 403
					}
					if mode == "mismatch" {
						raw = `{"id":"other"}`
					}
					if mode == "existing" || calls == 3 {
						raw = fmt.Sprintf(`{"id":%q,"startTime":%q,"endTime":%q}`, s.ID, s.Start, s.End)
					}
				case "POST":
					if r.URL.String() != timingOrigin+"/batch/pomodoro/timing" || calls != 2 {
						t.Fatal("unexpected write")
					}
					var body struct{ Add []timingRecord }
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Fatal(err)
					}
					if len(body.Add) != 1 || body.Add[0].ID != s.ID || body.Add[0].Pause != 120 || len(body.Add[0].Tasks) != 2 || body.Add[0].Tasks[1].Task != "two" {
						t.Fatal(body)
					}
					raw = `{"id2error":{}}`
					if mode == "failed write" {
						raw = `{"id2error":{"id":"failed"}}`
					}
				default:
					t.Fatal("unexpected method")
				}
				return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(raw))}, nil
			})})
			if err != nil {
				t.Fatal(err)
			}
			err = c.SaveStopwatch(context.Background(), &s)
			want := map[string]int{"missing": 3, "existing": 1, "mismatch": 1, "failed read": 1, "failed write": 2}[mode]
			if calls != want || (err == nil) != (mode == "existing" || mode == "missing") {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
		})
	}
}

func TestStopwatchAt(t *testing.T) {
	at := time.Now().UTC().Truncate(time.Second).Add(-10 * time.Minute)
	start := at.Add(-10 * time.Minute)
	for _, tc := range []struct {
		action  string
		when    time.Time
		writes  int
		success bool
	}{
		{"start", at, 1, true}, {"stop", at, 1, true}, {"stop", start, 0, false},
		{"stop", start.Add(time.Second), 0, false}, {"start", at.Add(24 * time.Hour), 0, false},
		{"start", at.Add(-13 * time.Hour), 0, false}, {"pause", at, 0, false},
	} {
		t.Run(tc.action, func(t *testing.T) {
			writes := 0
			c, err := NewV2Client(V2Origin, "secret", &http.Client{Transport: focusTransport(func(r *http.Request) (*http.Response, error) {
				var q struct{ OpList []focusOperation }
				if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
					t.Fatal(err)
				}
				var s *FocusState
				if tc.action == "stop" {
					s = &FocusState{Type: 1, ID: "watch", Valid: true, Start: start.Format(focusLayout), Targets: []FocusTarget{{ID: "task", Time: start.Add(time.Minute).Format(focusLayout)}}}
				}
				if len(q.OpList) > 0 {
					writes++
					for _, op := range q.OpList {
						if op.Time != at.Format(focusLayout) {
							t.Fatal("incorrect operation time")
						}
					}
					if tc.action == "stop" {
						s.Status = 2
						s.End = q.OpList[0].Time
					} else {
						s = &FocusState{Type: 1, Valid: true, ID: q.OpList[0].ObjectID, Start: q.OpList[0].Time}
					}
				}
				data, _ := json.Marshal(focusSync{Point: 123, Current: s})
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
			})})
			if err != nil {
				t.Fatal(err)
			}
			_, err = c.StopwatchAt(context.Background(), tc.action, nil, tc.when)
			if (err == nil) != tc.success || writes != tc.writes {
				t.Fatal(writes, err)
			}
		})
	}
}
