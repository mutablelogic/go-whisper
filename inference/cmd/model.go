package cmd

import (
	"context"
	"fmt"
	"strings"
	"time"

	// Packages
	server "github.com/mutablelogic/go-server"
	tui "github.com/mutablelogic/go-server/pkg/tui"
	httpclient "github.com/mutablelogic/go-whisper/httpclient"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

type ModelCommands struct {
	ModelList   ModelListCmd   `cmd:"" name:"models" help:"List the models: those in the engines' catalogs, then those which are only pulled." group:"MODELS"`
	ModelGet    ModelGetCmd    `cmd:"" name:"model" help:"Get a model, whether it's pulled, and whether it's loaded." group:"MODELS"`
	ModelPull   ModelPullCmd   `cmd:"" name:"model-pull" help:"Pull a model into the server's cache, and load it with --keep-alive." group:"MODELS"`
	ModelDelete ModelDeleteCmd `cmd:"" name:"model-delete" help:"Unload a model, and delete it from the server's cache." group:"MODELS"`
}

type ModelListCmd struct {
	Offset  uint64  `name:"offset" help:"Models to skip."`
	Limit   *uint64 `name:"limit" help:"Most models to return."`
	OwnedBy string  `name:"owned-by" help:"Only the models of this engine, such as whisper."`
}

type ModelGetCmd struct {
	Id string `arg:"" name:"id" help:"Model id, such as ggml-tiny.en."`
}

type ModelPullCmd struct {
	Id        string        `arg:"" name:"id" help:"Model id, such as ggml-tiny.en."`
	KeepAlive time.Duration `name:"keep-alive" help:"Load the model, and keep it loaded this long after each use, such as 1h."`
	Progress  bool          `name:"progress" default:"true" negatable:"" help:"Show the pull's progress, when the output is a terminal."`
}

type ModelDeleteCmd struct {
	Id string `arg:"" name:"id" help:"Model id."`
}

// modelRow is a model, as a row of a table
type modelRow struct {
	*schema.ModelWithStatus
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Run lists the models as a table, with a summary
func (cmd *ModelListCmd) Run(ctx server.Cmd) error {
	width, debug := ctx.IsTerm(), ctx.IsDebug()
	return WithClient(ctx, "inference.ModelListCmd", func(ctx context.Context, client *httpclient.Client) error {
		models, err := client.ListModels(ctx, schema.ModelListRequest{Offset: cmd.Offset, Limit: cmd.Limit, OwnedBy: cmd.OwnedBy})
		if err != nil {
			return err
		} else if debug {
			_, err := fmt.Fprintln(stdout, models)
			return err
		}
		rows := make([]modelRow, 0, len(models.Body))
		for _, model := range models.Body {
			rows = append(rows, modelRow{model})
		}
		if _, err := tui.TableFor[modelRow](tui.SetWidth(width)).Write(stdout, rows...); err != nil {
			return err
		}
		_, err = tui.TableSummary("models", uint(models.Count), uint(len(rows)), cmd.Offset, cmd.Limit).Write(stdout)
		return err
	})
}

// Run prints the model
func (cmd *ModelGetCmd) Run(ctx server.Cmd) error {
	return WithClient(ctx, "inference.ModelGetCmd", func(ctx context.Context, client *httpclient.Client) error {
		model, err := client.GetModel(ctx, cmd.Id)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, model)
		return err
	})
}

// Run pulls the model, showing its progress on one line, redrawn as it
// changes, when the output is a terminal
func (cmd *ModelPullCmd) Run(ctx server.Cmd) error {
	width, debug := ctx.IsTerm(), ctx.IsDebug()
	var progress httpclient.ProgressFn
	if cmd.Progress && width > 0 {
		widget := tui.Progress(tui.SetWidth(width))
		progress = func(p schema.Progress) error {
			percent := 0.0
			if p.Total > 0 {
				percent = 100 * float64(p.Current) / float64(p.Total)
			}
			fmt.Fprint(stdout, "\r")
			_, err := widget.Write(stdout, cmd.Id, percent)
			return err
		}
	}
	return WithClient(ctx, "inference.ModelPullCmd", func(ctx context.Context, client *httpclient.Client) error {
		model, err := client.PullModel(ctx, schema.ModelPullRequest{Model: cmd.Id, KeepAlive: cmd.KeepAlive}, progress)
		if progress != nil {
			fmt.Fprintln(stdout)
		}
		switch {
		case err != nil:
			return err
		case debug:
			_, err = fmt.Fprintln(stdout, model)
		case model.Loaded:
			_, err = fmt.Fprintln(stdout, "Loaded model", model.Id)
		default:
			_, err = fmt.Fprintln(stdout, "Pulled model", model.Id)
		}
		return err
	})
}

// Run deletes the model
func (cmd *ModelDeleteCmd) Run(ctx server.Cmd) error {
	debug := ctx.IsDebug()
	return WithClient(ctx, "inference.ModelDeleteCmd", func(ctx context.Context, client *httpclient.Client) error {
		model, err := client.DeleteModel(ctx, cmd.Id)
		if err != nil {
			return err
		} else if debug {
			_, err = fmt.Fprintln(stdout, model)
		} else {
			_, err = fmt.Fprintln(stdout, "Deleted model", model.Id)
		}
		return err
	})
}

///////////////////////////////////////////////////////////////////////////////
// TABLE

func (modelRow) Header() []string {
	return []string{"ID", "Engine", "Capabilities", "Size", "Loaded"}
}

func (modelRow) Width(int) int {
	return 0
}

func (m modelRow) Cell(col int) tui.CellText {
	switch col {
	case 0:
		return m.Id
	case 1:
		return m.OwnedBy
	case 2:
		capabilities := make([]string, 0, len(m.Capabilities))
		for _, capability := range m.Capabilities {
			capabilities = append(capabilities, string(capability))
		}
		return strings.Join(capabilities, ", ")
	case 3:
		if m.Path == "" {
			return ""
		}
		var total uint64
		for _, file := range m.Files {
			total += file.Size
		}
		return size(total)
	case 4:
		switch {
		case !m.Loaded:
			return ""
		case m.ExpiresAt.IsZero():
			return "yes"
		default:
			return "until " + m.ExpiresAt.Local().Format(time.DateTime)
		}
	default:
		return ""
	}
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE FUNCTIONS

// size returns a number of bytes, in the largest unit which keeps it at
// least one
func size(bytes uint64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	value, exp := float64(bytes)/unit, 0
	for value >= unit && exp < 4 {
		value /= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", value, "KMGTP"[exp])
}
