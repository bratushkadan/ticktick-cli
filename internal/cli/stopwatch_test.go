package cli

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestStopwatchOutput(t *testing.T) {
	t.Setenv(v2CookieKey, "secret")
	orig, j := apiTransport, flagJSON
	t.Cleanup(func() { apiTransport, flagJSON = orig, j })
	apiTransport = v2TestTransport(func(*http.Request) (*http.Response, error) {
		const body = `{"point":123,"current":{"id":"private-watch","type":1,"valid":true,"status":1,"startTime":"2026-01-01T10:00:00.000+0000","pauseLogs":[{"type":0,"time":"2026-01-01T10:01:00.000+0000"}],"focusOnLogs":[{"id":"previous"},{"id":"private-task","title":"private-title"}]}}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	for _, flagJSON = range []bool{false, true} {
		for _, show := range []bool{false, true} {
			cmd := newV2Cmd()
			args := []string{"focus", "status"}
			if show {
				args = append(args, "--show-task")
			}
			cmd.SetArgs(args)
			out := captureOutput(t, func() {
				if err := cmd.Execute(); err != nil {
					t.Fatal(err)
				}
			})
			if strings.Contains(out, "private-watch") || strings.Contains(out, "previous") || strings.Contains(out, "private-task") != show || strings.Contains(out, "private-title") != show || !strings.Contains(out, "paused") {
				t.Fatal(out)
			}
		}
	}
}

func TestStopwatchRejectsAmbiguousTime(t *testing.T) {
	for _, action := range []string{"start", "stop"} {
		cmd := newV2Cmd()
		cmd.SetArgs([]string{"focus", action, "--at", "2026-01-02 14:30"})
		cmd.SilenceUsage = true
		cmd.SilenceErrors = true
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "RFC3339") {
			t.Fatal(err)
		}
	}
}
