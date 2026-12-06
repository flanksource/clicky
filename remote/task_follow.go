package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	flanksourceContext "github.com/flanksource/commons/context"

	"github.com/flanksource/clicky/sse"
	"github.com/flanksource/clicky/task"
)

// Follow mirrors the task run runID on target into a local clicky task, so the
// terminal shows the server's progress and log lines as they happen, until the
// run finishes. It returns the run's result — the details the run published
// (task.WithDetailsProvider / ManagedRun.SetDetailsProvider), or its RunMeta
// when it published none — and an error naming the failures when the run did
// not succeed.
func Follow(ctx context.Context, target *Target, runID string) (any, error) {
	run, err := readRun(ctx, target, runID)
	if err != nil {
		return nil, err
	}
	mirror := task.StartTask(run.group.Name, func(taskCtx flanksourceContext.Context, t *task.Task) (any, error) {
		streamCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		defer context.AfterFunc(taskCtx, cancel)()
		if err := streamRun(streamCtx, target, runID, t); err != nil {
			return nil, err
		}
		return runResult(streamCtx, target, runID)
	})
	return mirror.GetResult()
}

// runSnapshots is a run as GET {prefix}/tasks/{id} answers it: the group
// snapshot followed by its tasks.
type runSnapshots struct {
	group *task.TaskSnapshot
	tasks []task.TaskSnapshot
}

func readRun(ctx context.Context, target *Target, runID string) (*runSnapshots, error) {
	resp, err := taskRequest(ctx, target, "/tasks/"+url.PathEscape(runID), "application/json")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck
	var snapshots []task.TaskSnapshot
	if err := json.NewDecoder(resp.Body).Decode(&snapshots); err != nil {
		return nil, fmt.Errorf("task run %s on %s: decode snapshot: %w", runID, target.Name, err)
	}
	run := &runSnapshots{}
	for i := range snapshots {
		switch {
		case snapshots[i].Type == "group" && snapshots[i].GroupID == runID:
			run.group = &snapshots[i]
		case snapshots[i].Type == "task":
			run.tasks = append(run.tasks, snapshots[i])
		}
	}
	if run.group == nil {
		return nil, fmt.Errorf("task run %s on %s: the snapshot holds no group with that id", runID, target.Name)
	}
	return run, nil
}

// runResult reads the finished run and turns a run that did not succeed into
// an error listing what failed.
func runResult(ctx context.Context, target *Target, runID string) (any, error) {
	run, err := readRun(ctx, target, runID)
	if err != nil {
		return nil, err
	}
	switch task.Status(run.group.Status) {
	case task.StatusFailed, task.StatusCancelled, task.StatusFAIL, task.StatusERR:
		return nil, runFailure(target, run)
	case task.StatusRunning, task.StatusPending:
		return nil, fmt.Errorf("task run %s on %s ended its stream while still %s", runID, target.Name, run.group.Status)
	}
	if run.group.Details != nil {
		return run.group.Details, nil
	}
	return task.RunMetaFromSnapshot(*run.group), nil
}

func runFailure(target *Target, run *runSnapshots) error {
	var reasons []string
	if run.group.Error != "" {
		reasons = append(reasons, run.group.Error)
	}
	for _, t := range run.tasks {
		if t.Error != "" && t.Error != run.group.Error {
			reasons = append(reasons, t.Name+": "+t.Error)
		}
	}
	if len(reasons) == 0 {
		reasons = append(reasons, "no error was recorded")
	}
	return fmt.Errorf("task run %q on %s %s: %s", run.group.Name, target.Name, run.group.Status, strings.Join(reasons, "; "))
}

// streamRun follows the run's task stream until its done event, mirroring
// progress and log lines into t.
func streamRun(ctx context.Context, target *Target, runID string, t *task.Task) error {
	resp, err := taskRequest(ctx, target, "/tasks/stream?tasks="+url.QueryEscape(runID), "text/event-stream")
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck
	errDone := errors.New("done")
	err = sse.Read(resp.Body, func(event sse.Event) error {
		switch event.Name {
		case "done":
			return errDone
		case "error":
			var payload struct {
				Error string `json:"error"`
			}
			if json.Unmarshal([]byte(event.Data), &payload) != nil || payload.Error == "" {
				payload.Error = event.Data
			}
			return fmt.Errorf("task run %s on %s: stream failed: %s", runID, target.Name, payload.Error)
		case "task":
			return mirrorSnapshot(t, runID, event.Data)
		case "logs":
			return mirrorLogs(t, event.Data)
		}
		return nil
	})
	if errors.Is(err, errDone) {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("task run %s on %s: the stream ended before the run finished", runID, target.Name)
}

func mirrorSnapshot(t *task.Task, runID, data string) error {
	var snapshot task.TaskSnapshot
	if err := json.Unmarshal([]byte(data), &snapshot); err != nil {
		return fmt.Errorf("decode task snapshot: %w", err)
	}
	switch {
	case snapshot.Type == "group" && snapshot.GroupID == runID && snapshot.Total > 0:
		t.SetProgress(snapshot.Completed+snapshot.Failed, snapshot.Total)
	case snapshot.Type == "task" && snapshot.Status == string(task.StatusRunning):
		if snapshot.Description != "" {
			t.SetDescription(snapshot.Name + ": " + snapshot.Description)
		}
		if snapshot.MaxValue > 0 {
			t.SetProgress(snapshot.Progress, snapshot.MaxValue)
		}
	}
	return nil
}

func mirrorLogs(t *task.Task, data string) error {
	var delta struct {
		Entries []task.LogEntry `json:"entries"`
	}
	if err := json.Unmarshal([]byte(data), &delta); err != nil {
		return fmt.Errorf("decode task logs: %w", err)
	}
	for _, entry := range delta.Entries {
		switch entry.Level {
		case "error":
			t.Errorf("%s", entry.Message)
		case "warn", "warning":
			t.Warnf("%s", entry.Message)
		default:
			t.Infof("%s", entry.Message)
		}
	}
	return nil
}

// taskRequest GETs path under the target's task API with its headers and
// token, returning the response of a 2xx answer and an error for any other.
func taskRequest(ctx context.Context, target *Target, path, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(target.BaseURL, "/")+target.taskPathPrefix()+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	if err := target.authorize(ctx, req); err != nil {
		return nil, err
	}
	resp, err := target.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("task API on %s: %w", target.Name, err)
	}
	if resp.StatusCode >= 200 && resp.StatusCode <= 299 {
		return resp, nil
	}
	defer resp.Body.Close() //nolint:errcheck
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	remoteErr := &Error{Target: target.Name, Operation: "GET " + req.URL.Path, StatusCode: resp.StatusCode, ExitCode: 1, Message: strings.TrimSpace(string(body))}
	if resp.StatusCode == http.StatusUnauthorized && target.LoginHint != "" {
		remoteErr.Hint = "run: " + target.LoginHint
	}
	return nil, remoteErr
}
