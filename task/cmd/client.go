package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"
	"uuid"

	// Packages
	server "github.com/mutablelogic/go-server"
	tui "github.com/mutablelogic/go-server/pkg/tui"
	httpclient "github.com/mutablelogic/go-whisper/httpclient"
	inferencecmd "github.com/mutablelogic/go-whisper/inference/cmd"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// ClientCommands are the commands which call the task API
type ClientCommands struct {
	TaskList   TaskListCmd   `cmd:"" name:"tasks" help:"List the tasks, in the order they were queued." group:"TASKS"`
	TaskGet    TaskGetCmd    `cmd:"" name:"task" help:"Get a task: its state, its progress, and why it failed." group:"TASKS"`
	TaskCancel TaskCancelCmd `cmd:"" name:"task-cancel" help:"Cancel a task which is queued or running." group:"TASKS"`
	TaskDelete TaskDeleteCmd `cmd:"" name:"task-delete" help:"Delete the record of a task which has finished." group:"TASKS"`
}

type TaskListCmd struct {
	Offset uint64       `name:"offset" help:"Tasks to skip."`
	Limit  *uint64      `name:"limit" help:"Most tasks to return."`
	State  schema.State `name:"state" enum:",queued,running,done,error,cancelled" default:"" help:"Only the tasks in this state: queued, running, done, error or cancelled."`
	Kind   string       `name:"kind" help:"Only the tasks of this kind, such as transcribe."`
}

type TaskGetCmd struct {
	Id uuid.UUID `arg:"" name:"id" help:"Task id."`
}

type TaskCancelCmd struct {
	Id uuid.UUID `arg:"" name:"id" help:"Task id."`
}

type TaskDeleteCmd struct {
	Id uuid.UUID `arg:"" name:"id" help:"Task id."`
}

// taskRow is a task, as a row of a table
type taskRow struct {
	*schema.Task
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// stdout is where the commands write, which the tests replace
var stdout io.Writer = os.Stdout

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Run lists the tasks as a table, with a summary
func (cmd *TaskListCmd) Run(ctx server.Cmd) error {
	width, debug := ctx.IsTerm(), ctx.IsDebug()
	return inferencecmd.WithClient(ctx, "task.TaskListCmd", func(ctx context.Context, client *httpclient.Client) error {
		tasks, err := client.ListTasks(ctx, schema.TaskListRequest{Offset: cmd.Offset, Limit: cmd.Limit, State: cmd.State, Kind: cmd.Kind})
		if err != nil {
			return err
		} else if debug {
			_, err := fmt.Fprintln(stdout, tasks)
			return err
		}
		rows := make([]taskRow, 0, len(tasks.Body))
		for _, task := range tasks.Body {
			rows = append(rows, taskRow{task})
		}
		if _, err := tui.TableFor[taskRow](tui.SetWidth(width)).Write(stdout, rows...); err != nil {
			return err
		}
		_, err = tui.TableSummary("tasks", uint(tasks.Count), uint(len(rows)), cmd.Offset, cmd.Limit).Write(stdout)
		return err
	})
}

// Run prints the task
func (cmd *TaskGetCmd) Run(ctx server.Cmd) error {
	return inferencecmd.WithClient(ctx, "task.TaskGetCmd", func(ctx context.Context, client *httpclient.Client) error {
		task, err := client.GetTask(ctx, cmd.Id)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, task)
		return err
	})
}

// Run cancels the task, once it's cancelled
func (cmd *TaskCancelCmd) Run(ctx server.Cmd) error {
	debug := ctx.IsDebug()
	return inferencecmd.WithClient(ctx, "task.TaskCancelCmd", func(ctx context.Context, client *httpclient.Client) error {
		task, err := client.CancelTask(ctx, cmd.Id)
		if err != nil {
			return err
		} else if debug {
			_, err = fmt.Fprintln(stdout, task)
		} else {
			_, err = fmt.Fprintln(stdout, "Cancelled task", task.Id)
		}
		return err
	})
}

// Run deletes the task's record
func (cmd *TaskDeleteCmd) Run(ctx server.Cmd) error {
	debug := ctx.IsDebug()
	return inferencecmd.WithClient(ctx, "task.TaskDeleteCmd", func(ctx context.Context, client *httpclient.Client) error {
		task, err := client.DeleteTask(ctx, cmd.Id)
		if err != nil {
			return err
		} else if debug {
			_, err = fmt.Fprintln(stdout, task)
		} else {
			_, err = fmt.Fprintln(stdout, "Deleted task", task.Id)
		}
		return err
	})
}

///////////////////////////////////////////////////////////////////////////////
// TABLE

func (taskRow) Header() []string {
	return []string{"ID", "Kind", "State", "Progress", "Queued", "Took", "Error"}
}

func (taskRow) Width(int) int {
	return 0
}

func (t taskRow) Cell(col int) tui.CellText {
	switch col {
	case 0:
		return t.Id.String()
	case 1:
		return t.Kind
	case 2:
		return string(t.State)
	case 3:
		switch {
		case t.Progress == nil:
			return ""
		case t.Progress.Total > 0:
			return fmt.Sprintf("%.0f%%", 100*float64(t.Progress.Current)/float64(t.Progress.Total))
		default:
			return fmt.Sprint(t.Progress.Current)
		}
	case 4:
		return t.QueuedAt.Local().Format(time.DateTime)
	case 5:
		switch {
		case t.StartedAt.IsZero():
			return ""
		case t.FinishedAt.IsZero():
			return time.Since(t.StartedAt).Truncate(time.Second).String()
		default:
			return t.FinishedAt.Sub(t.StartedAt).Truncate(time.Millisecond).String()
		}
	case 6:
		if t.Error == nil {
			return ""
		}
		return t.Error.Reason
	default:
		return ""
	}
}
