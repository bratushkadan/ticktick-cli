package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"ticktick-cli/api"
)

func stopwatchTask(id string) (*api.FocusTarget, error) {
	dir, err := taskCacheDir()
	if err != nil {
		return nil, err
	}
	cache, err := readTaskCache(filepath.Join(dir, "cache.json"))
	if err != nil {
		return nil, err
	}
	records, _, err := cacheEntries(cache, "tasks")
	if err != nil {
		return nil, err
	}
	var task struct {
		ID, Title       string
		Status, Deleted int
	}
	if json.Unmarshal(records[id].Payload, &task) != nil || task.ID != id || task.Title == "" || task.Status != 0 || task.Deleted != 0 {
		return nil, errors.New("open task not found in cache; run ticktick v3 active --cache-ids --json first")
	}
	return &api.FocusTarget{ID: id, Title: task.Title}, nil
}

func stopwatchCommand(action, description string) *cobra.Command {
	var id string
	var show bool
	cmd := &cobra.Command{Use: action, Short: description, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		client, out, err := newV2CLIClient()
		if err != nil {
			return err
		}
		var task *api.FocusTarget
		if cmd.Flags().Changed("task") {
			task, err = stopwatchTask(id)
			if err != nil {
				return err
			}
		}
		s, err := client.Stopwatch(cmd.Context(), action, task)
		if err != nil {
			return err
		}
		view := struct {
			State    string `json:"state"`
			Kind     string `json:"kind,omitempty"`
			ID       string `json:"id,omitempty"`
			Elapsed  *int64 `json:"elapsedSeconds,omitempty"`
			TargetID string `json:"focusOnId,omitempty"`
			Title    string `json:"focusOnTitle,omitempty"`
		}{State: "idle"}
		if s != nil {
			view.Kind = "stopwatch"
			if s.Type != 1 {
				view.Kind = "pomo"
			}
			view.State = map[int]string{0: "running", 1: "paused", 2: "stopped"}[s.Status]
			view.ID = out.id(s.ID)
			view.TargetID = out.id(s.Target().ID)
			if show {
				view.Title = s.Target().Title
				view.TargetID = s.Target().ID
			}
			if s.Type == 1 {
				elapsed, err := s.Elapsed(time.Now())
				if err != nil {
					return err
				}
				seconds := int64(elapsed / time.Second)
				view.Elapsed = &seconds
			}
		}
		if flagJSON {
			return PrintJSON(view)
		}
		line := view.State
		if s != nil {
			line = view.Kind + " " + view.State
			if view.Elapsed != nil {
				line += fmt.Sprintf(" %ds", *view.Elapsed)
			}
			if view.TargetID != "" {
				line += " " + view.TargetID
			}
			if view.Title != "" {
				line += " " + view.Title
			}
		}
		_, err = fmt.Fprintln(os.Stdout, line)
		return err
	}}
	if action == "start" || action == "switch" {
		cmd.Flags().StringVar(&id, "task", "", "open task ID from the local v3 cache")
		if action == "switch" {
			_ = cmd.MarkFlagRequired("task")
		}
	}
	cmd.Flags().BoolVar(&show, "show-task", false, "include original target ID and title in output")
	return cmd
}
