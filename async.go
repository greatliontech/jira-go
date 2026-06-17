package jira

import "strings"

// AsyncTask is returned by operations that start a long-running server task.
// Jira answers those with HTTP 303 and a Location header pointing at the
// task-status resource; this client captures that Location instead of
// following the redirect. Poll the task with [Tasks.GetTask] and [TaskID]:
//
//	task, err := c.Issues.DeleteCustomField(ctx, "customfield_10000")
//	if err != nil {
//		return err
//	}
//	progress, err := c.Tasks.GetTask(ctx, task.TaskID())
type AsyncTask struct {
	// Location is the task-status URL from the response's Location header.
	Location string
}

// TaskID returns the task id — the last path segment of Location, ready to
// pass to [Tasks.GetTask]. It returns "" when Location is empty.
func (a AsyncTask) TaskID() string {
	loc := a.Location
	if i := strings.IndexAny(loc, "?#"); i >= 0 {
		loc = loc[:i]
	}
	loc = strings.TrimRight(loc, "/")
	if loc == "" {
		return ""
	}
	if i := strings.LastIndex(loc, "/"); i >= 0 {
		return loc[i+1:]
	}
	return loc
}
