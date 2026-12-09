//go:build !client

package cmd_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	// Packages
	kong "github.com/alecthomas/kong"
	client "github.com/mutablelogic/go-client"
	server "github.com/mutablelogic/go-server"
	servercmd "github.com/mutablelogic/go-server/pkg/cmd"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	inference "github.com/mutablelogic/go-whisper/inference"
	cmd "github.com/mutablelogic/go-whisper/inference/cmd"
	schema "github.com/mutablelogic/go-whisper/schema"
	test "github.com/mutablelogic/go-whisper/test"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
	trace "go.opentelemetry.io/otel/trace"
)

const (
	testTimeout = 5 * time.Second
	testTick    = 10 * time.Millisecond
)

func Test_Flags_001(t *testing.T) {
	// Whisper, Parakeet and llama.cpp are on, without voice activity
	// detection, and with the default segments and gap, unless they're set
	assert := assert.New(t)
	flags, err := parse(t)
	if assert.NoError(err) {
		assert.Equal(cmd.Flags{Whisper: true, Parakeet: true, LlamaCpp: true, VAD: "none", SegmentMax: 5 * time.Minute, SegmentLive: time.Second, Gap: time.Second}, flags)
	}
	flags, err = parse(t, "--no-whisper", "--no-parakeet", "--no-llamacpp", "--vad", "aggressive", "--segment-max", "10s", "--segment-live", "0", "--gap", "2s")
	if assert.NoError(err) {
		assert.Equal(cmd.Flags{Whisper: false, Parakeet: false, LlamaCpp: false, VAD: "aggressive", SegmentMax: 10 * time.Second, Gap: 2 * time.Second}, flags)
	}
	_, err = parse(t, "--vad", "loud")
	assert.Error(err)
}

func Test_WithInferenceManager_001(t *testing.T) {
	// The manager runs while the function does, with the whisper engine and
	// its models in the data folder, and is closed when it returns, with the
	// function's error
	assert := assert.New(t)
	flags := defaults(t)
	data := t.TempDir()
	var runner servercmd.RunServer
	var manager *inference.Manager
	errFn := errors.New("done")
	err := flags.WithInferenceManager(inDir(context.Background(), data), &runner, test.NewTaskManager(t), func(ctx server.Cmd, m *inference.Manager) error {
		manager = m
		assert.NoError(ctx.Context().Err())
		assert.Eventually(m.Running, testTimeout, testTick)
		if model, err := m.GetModel(ctx.Context(), "ggml-tiny.en"); assert.NoError(err) {
			assert.Equal(schema.EngineWhisper, model.OwnedBy)
		}
		if model, err := m.GetModel(ctx.Context(), "ggml-parakeet-tdt-0.6b-v3-q4_0"); assert.NoError(err) {
			assert.Equal(schema.EngineParakeet, model.OwnedBy)
		}
		if model, err := m.GetModel(ctx.Context(), "Kokoro-82M-F32"); assert.NoError(err) {
			assert.Equal(schema.EngineLlamaCpp, model.OwnedBy)
		}
		assert.NotNil(m.Voices())
		return errFn
	})
	assert.ErrorIs(err, errFn)
	assert.DirExists(filepath.Join(data, "models"))
	assert.DirExists(filepath.Join(data, "voices"))
	if assert.NotNil(manager) {
		assert.False(manager.Running())
	}
}

func Test_WithInferenceManager_005(t *testing.T) {
	// Each engine which is on is logged
	assert := assert.New(t)
	flags := defaults(t)
	var buf bytes.Buffer
	ctx := inDir(context.Background(), t.TempDir())
	ctx.logger = slog.New(slog.NewTextHandler(&buf, nil))
	assert.NoError(flags.WithInferenceManager(ctx, nil, test.NewTaskManager(t), func(server.Cmd, *inference.Manager) error {
		return nil
	}))
	assert.Contains(buf.String(), "level=INFO msg=engine name=whisper vad=none segment-max=5m0s segment-live=1s gap=1s")
	assert.Contains(buf.String(), "level=INFO msg=engine name=parakeet vad=none segment-max=5m0s segment-live=1s gap=1s")
	assert.Contains(buf.String(), "level=INFO msg=engine name=llamacpp")
}

func Test_WithInferenceManager_002(t *testing.T) {
	// Flags which aren't valid make no manager
	assert := assert.New(t)
	for _, flags := range []cmd.Flags{
		{Whisper: false, Parakeet: false, VAD: "none", SegmentMax: 5 * time.Minute, SegmentLive: time.Second, Gap: time.Second},
		{Whisper: true, VAD: "loud", SegmentMax: 5 * time.Minute, SegmentLive: time.Second, Gap: time.Second},
		{Whisper: true, VAD: "none", SegmentMax: time.Hour, SegmentLive: time.Second, Gap: time.Second},
		{Whisper: true, VAD: "none", SegmentMax: 5 * time.Minute, SegmentLive: 100 * time.Millisecond, Gap: time.Second},
		{Whisper: true, VAD: "none", SegmentMax: 5 * time.Minute, SegmentLive: time.Second, Gap: 100 * time.Millisecond},
	} {
		err := flags.WithInferenceManager(inDir(context.Background(), t.TempDir()), nil, test.NewTaskManager(t), func(server.Cmd, *inference.Manager) error {
			t.Error("the function isn't called")
			return nil
		})
		assert.ErrorIs(err, httpresponse.ErrBadRequest, flags)
	}
}

func Test_WithInferenceManager_003(t *testing.T) {
	// The function's context is cancelled with the command's, and the
	// manager stops, without an error, when the function returns
	assert := assert.New(t)
	flags := defaults(t)
	parent, cancel := context.WithCancel(context.Background())
	err := flags.WithInferenceManager(inDir(parent, t.TempDir()), nil, test.NewTaskManager(t), func(ctx server.Cmd, m *inference.Manager) error {
		assert.Eventually(m.Running, testTimeout, testTick)
		cancel()
		<-ctx.Context().Done()
		return nil
	})
	assert.NoError(err)
}

func Test_WithInferenceManager_004(t *testing.T) {
	// There's no manager without a data folder
	flags := defaults(t)
	errDir := errors.New("no folder")
	err := flags.WithInferenceManager(command{ctx: context.Background(), dataDir: func() (string, error) {
		return "", errDir
	}}, nil, test.NewTaskManager(t), func(server.Cmd, *inference.Manager) error {
		t.Error("the function isn't called")
		return nil
	})
	assert.ErrorIs(t, err, errDir)
}

///////////////////////////////////////////////////////////////////////////////
// HELPERS

// command is a server.Cmd for the tests, with a context, a logger, which
// discards unless it's set, and a data folder
type command struct {
	server.Cmd
	ctx      context.Context
	logger   *slog.Logger
	dataDir  func() (string, error)
	endpoint string       // The client's endpoint
	speaker  *test.Engine // The engine whose model speaks
	term     int          // The terminal's width, or zero when it isn't one
	debug    bool
}

func (c command) Context() context.Context { return c.ctx }
func (c command) WithContext(ctx context.Context) server.Cmd {
	c.ctx = ctx
	return c
}
func (c command) Logger() *slog.Logger {
	if c.logger == nil {
		return slog.New(slog.DiscardHandler)
	}
	return c.logger
}
func (c command) Tracer() trace.Tracer { return nil }
func (c command) ClientEndpoint() (string, []client.ClientOpt, error) {
	return c.endpoint, []client.ClientOpt{client.OptTimeout(5 * time.Second)}, nil
}
func (c command) IsTerm() int   { return c.term }
func (c command) IsDebug() bool { return c.debug }
func (c command) DataDir() (string, error) {
	if c.dataDir == nil {
		return "", os.ErrNotExist
	}
	return c.dataDir()
}

// inDir returns a command whose data folder is the directory
func inDir(ctx context.Context, dir string) command {
	return command{ctx: ctx, dataDir: func() (string, error) { return dir, nil }}
}

// parse returns the flags, embedded without a prefix, from the arguments
func parse(t *testing.T, args ...string) (cmd.Flags, error) {
	t.Helper()
	var cli struct {
		Inference cmd.Flags `embed:""`
	}
	parser, err := kong.New(&cli)
	require.NoError(t, err)
	_, err = parser.Parse(args)
	return cli.Inference, err
}

// defaults returns the flags' defaults
func defaults(t *testing.T) cmd.Flags {
	t.Helper()
	flags, err := parse(t)
	require.NoError(t, err)
	return flags
}
