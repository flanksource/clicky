package entity

// TaskIDHeader names the task run an operation started in the background. The
// rpc executor sets it on the response of any operation whose result is a
// BackgroundTask, so a remote client can follow the run on the server's task
// API (GET {prefix}/tasks/stream?tasks=<id>) instead of only printing the id.
const TaskIDHeader = "X-Clicky-Task-Id"

// BackgroundTask is an operation result that stands for work still running on
// the server as a task run (a task.Group). A host's own result type implements
// it to keep its fields while declaring the run it started.
type BackgroundTask interface {
	BackgroundTaskID() string
}

// TaskHandle is the minimal BackgroundTask result: the id of the started run.
type TaskHandle struct {
	TaskID string `json:"taskId"`
}

func (h TaskHandle) BackgroundTaskID() string { return h.TaskID }
