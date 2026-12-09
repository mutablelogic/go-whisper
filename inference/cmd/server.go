//go:build !client

package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	// Packages
	ff "github.com/mutablelogic/go-media/sys/ffmpeg80"
	server "github.com/mutablelogic/go-server"
	cmd "github.com/mutablelogic/go-server/pkg/cmd"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	httprouter "github.com/mutablelogic/go-server/pkg/httprouter"
	gowhisper "github.com/mutablelogic/go-whisper"
	llamacpp "github.com/mutablelogic/go-whisper/engine/llamacpp"
	parakeet "github.com/mutablelogic/go-whisper/engine/parakeet"
	whisper "github.com/mutablelogic/go-whisper/engine/whisper"
	inference "github.com/mutablelogic/go-whisper/inference"
	httphandler "github.com/mutablelogic/go-whisper/inference/httphandler"
	dictate "github.com/mutablelogic/go-whisper/inference/httphandler/dictate"
	ggml "github.com/mutablelogic/go-whisper/sys/ggml"
	task "github.com/mutablelogic/go-whisper/task"
	voice "github.com/mutablelogic/go-whisper/voice"
	errgroup "golang.org/x/sync/errgroup"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Flags are which engines load models, and how they do it
type Flags struct {
	Whisper     bool          `name:"whisper" default:"true" negatable:"" help:"Load whisper.cpp's speech to text models"`
	Parakeet    bool          `name:"parakeet" default:"true" negatable:"" help:"Load Parakeet's speech to text models"`
	LlamaCpp    bool          `name:"llamacpp" default:"true" negatable:"" help:"Load llama.cpp's text to speech models"`
	VAD         string        `name:"vad" enum:"none, quality, low-bitrate, aggressive, very-aggressive" default:"none" help:"How readily voice activity detection decides audio isn't speech: ${enum}"`
	SegmentMax  time.Duration `name:"segment-max" default:"5m" help:"The longest audio a model runs on at once, cut at a pause, between 1s and 30m"`
	SegmentLive time.Duration `name:"segment-live" default:"1s" help:"How often live audio being spoken is transcribed for its partial text, at least 250ms, or 0 for never"`
	Gap         time.Duration `name:"gap" default:"1s" help:"The shortest silence which ends a segment, so its text is returned, at least 500ms"`
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// modelsDir is the folder in the command's data folder which the models are
// pulled into, and voicesDir the one which voices are stored in
const (
	modelsDir = "models"
	voicesDir = "voices"
)

// vads are the voice activity detection flag's values
var vads = map[string]whisper.VAD{
	"none":            whisper.VADNone,
	"quality":         whisper.VADQuality,
	"low-bitrate":     whisper.VADLowBitrate,
	"aggressive":      whisper.VADAggressive,
	"very-aggressive": whisper.VADVeryAggressive,
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// WithInferenceManager creates the engines which are on, and the inference
// manager, whose model cache is in the command's data folder, with the
// command's tracer, and its client options for pulling models, such as
// logging them when it's debugging, and whose tasks the task manager runs.
// The native libraries log to the command's logger, at debug level.
// It registers the manager's HTTP API with the server, when it isn't nil,
// and calls the function with the manager, and the command, whose context
// is cancelled when the manager stops running with an error. The manager
// runs, unloading models whose keep-alive passes, until the function
// returns, and is then closed, which unloads its models.
func (flags *Flags) WithInferenceManager(ctx server.Cmd, runner *cmd.RunServer, tasks *task.Manager, fn func(server.Cmd, *inference.Manager) error) (result error) {
	// The model cache's folder, which the engines load models from
	data, err := ctx.DataDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(data, modelsDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	// The native libraries' logs, and FFmpeg's, at debug level, which shows
	// with --debug
	ggml.SetLog(func(_ ggml.LogLevel, source, text string) {
		ctx.Logger().DebugContext(ctx.Context(), text, "source", source)
	})
	defer ggml.SetLog(nil)
	defer setFFmpegLog(ctx.IsDebug())()

	// The engines, and the manager
	engines, err := flags.engines(ctx, dir)
	if err != nil {
		return err
	}
	_, clientOpts, err := ctx.ClientEndpoint()
	if err != nil {
		return err
	}
	voices, err := voice.New(filepath.Join(data, voicesDir), voice.WithTracer(ctx.Tracer()))
	if err != nil {
		return err
	}
	opts := []inference.Opt{inference.WithTracer(ctx.Tracer()), inference.WithClientOpts(clientOpts...), inference.WithVoices(voices)}
	for _, engine := range engines {
		opts = append(opts, inference.WithEngine(engine))
	}
	manager, err := inference.New(dir, tasks, opts...)
	if err != nil {
		return err
	}
	defer func() {
		result = errors.Join(result, manager.Close())
	}()

	// The manager's HTTP API
	if runner != nil {
		runner.Register(func(router *httprouter.Router) error {
			ctx.Logger().DebugContext(ctx.Context(), "registering inference handlers")
			if err := httphandler.RegisterHandlers(ctx.Context(), manager, router); err != nil {
				return err
			}
			// A page to try live transcription, until there's a frontend
			return router.RegisterFS("/dictate", dictate.FS, true, nil)
		})
	}

	// Run the manager, and the function, until the function returns, or the
	// manager stops with an error, which cancels the function's context
	group, errctx := errgroup.WithContext(ctx.Context())
	runCtx, cancel := context.WithCancel(errctx)
	group.Go(func() error {
		return manager.Run(runCtx, ctx.Logger())
	})
	group.Go(func() error {
		defer cancel()
		return fn(ctx.WithContext(errctx), manager)
	})
	return group.Wait()
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// setFFmpegLog sends FFmpeg's log, which is one for the process, to
// ggml.SetLog's function, from INFO when debugging, else none. Returns a
// function which sets it back to stderr.
func setFFmpegLog(debug bool) func() {
	level := ff.AVUtil_log_get_level()
	if debug {
		ff.AVUtil_log_set_level(ff.AV_LOG_INFO)
	} else {
		ff.AVUtil_log_set_level(ff.AV_LOG_QUIET)
	}
	ff.AVUtil_log_set_callback(func(level ff.AVLog, message string, _ any) {
		ggml.Log(ffmpegLevel(level), "ffmpeg", message)
	})
	return func() {
		ff.AVUtil_log_set_callback(nil)
		ff.AVUtil_log_set_level(level)
	}
}

// ffmpegLevel returns ggml's level for FFmpeg's
func ffmpegLevel(level ff.AVLog) ggml.LogLevel {
	switch {
	case level <= ff.AV_LOG_ERROR:
		return ggml.LogLevelError
	case level <= ff.AV_LOG_WARNING:
		return ggml.LogLevelWarn
	case level <= ff.AV_LOG_INFO:
		return ggml.LogLevelInfo
	default:
		return ggml.LogLevelDebug
	}
}

// engines returns the engines which are on, which load models from the
// folder. Returns an error when none is.
func (flags *Flags) engines(ctx server.Cmd, dir string) ([]gowhisper.Engine, error) {
	var result []gowhisper.Engine
	vad, ok := vads[flags.VAD]
	if !ok {
		return nil, httpresponse.ErrBadRequest.Withf("invalid voice activity detection %q", flags.VAD)
	}
	// The engines share their options
	opts := []whisper.Opt{
		whisper.WithTracer(ctx.Tracer()),
		whisper.WithVAD(vad),
		whisper.WithWindow(flags.SegmentMax),
		whisper.WithLive(flags.SegmentLive),
		whisper.WithSilence(0, flags.Gap, 0),
	}
	if flags.Whisper {
		e, err := whisper.New(dir, opts...)
		if err != nil {
			return nil, err
		}
		ctx.Logger().InfoContext(ctx.Context(), "engine", "name", e.Name(), "vad", flags.VAD, "segment-max", flags.SegmentMax.String(), "segment-live", flags.SegmentLive.String(), "gap", flags.Gap.String())
		result = append(result, e)
	}
	if flags.Parakeet {
		e, err := parakeet.New(dir, opts...)
		if err != nil {
			return nil, err
		}
		ctx.Logger().InfoContext(ctx.Context(), "engine", "name", e.Name(), "vad", flags.VAD, "segment-max", flags.SegmentMax.String(), "segment-live", flags.SegmentLive.String(), "gap", flags.Gap.String())
		result = append(result, e)
	}
	if flags.LlamaCpp {
		e, err := llamacpp.New(dir, llamacpp.WithTracer(ctx.Tracer()))
		if err != nil {
			return nil, err
		}
		ctx.Logger().InfoContext(ctx.Context(), "engine", "name", e.Name())
		result = append(result, e)
	}
	if len(result) == 0 {
		return nil, httpresponse.ErrBadRequest.With("no engines are on")
	}
	return result, nil
}
