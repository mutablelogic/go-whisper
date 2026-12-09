// Package voice stores voices: clips of someone speaking, under a name,
// which text to speech models clone
package voice

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	// Packages
	otel "github.com/mutablelogic/go-client/pkg/otel"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	types "github.com/mutablelogic/go-server/pkg/types"
	schema "github.com/mutablelogic/go-whisper/schema"
	llamacpp "github.com/mutablelogic/go-whisper/sys/llamacpp"
	attribute "go.opentelemetry.io/otel/attribute"
	trace "go.opentelemetry.io/otel/trace"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Manager stores voices in a directory, each in its own folder, named by the
// voice in lower case, with its clip and a manifest
type Manager struct {
	dir    string
	tracer trace.Tracer
	mu     sync.RWMutex // Held for writing to change a voice
}

// Opt is an option of the manager
type Opt func(*Manager) error

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

const (
	// manifest is the file in a voice's folder which describes it
	manifest = "manifest.json"

	// clip is the name of a voice's clip, without its format's extension
	clip = "audio"
)

const (
	// MinDuration and MaxDuration are how long a clip can be: cloning works
	// best with 5 to 15 seconds of speech
	MinDuration = 3 * time.Second
	MaxDuration = 30 * time.Second

	// MaxSize is the largest clip, in bytes
	MaxSize = 16 << 20
)

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// New returns a manager of the voices stored in a directory, which is made
// when it isn't there
func New(dir string, opt ...Opt) (*Manager, error) {
	if dir == "" {
		return nil, httpresponse.ErrBadRequest.With("no directory")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	m := &Manager{dir: dir}
	for _, fn := range opt {
		if err := fn(m); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// WithTracer sets the tracer of the manager's methods. Without it, or when
// it's nil, they aren't traced.
func WithTracer(tracer trace.Tracer) Opt {
	return func(m *Manager) error {
		m.tracer = tracer
		return nil
	}
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// CreateVoice stores a voice, from a clip of someone speaking: a WAV, MP3 or
// FLAC file of MinDuration to MaxDuration, which is kept as it is. The name
// is an identifier, a letter then letters, digits, underscores or hyphens,
// which ignores case. Returns ErrBadRequest when the name isn't one, or the
// clip isn't one of these, and ErrConflict when there's a voice with the
// name.
func (m *Manager) CreateVoice(ctx context.Context, name string, meta schema.VoiceMeta, r io.Reader) (_ *schema.Voice, err error) {
	_, endSpan := otel.StartSpan(m.tracer, ctx, "voice.CreateVoice",
		attribute.String("arg.name", name),
		attribute.String("arg.meta", meta.String()),
	)
	defer func() { endSpan(err) }()

	// Read and check the clip
	if !types.IsIdentifier(name) {
		return nil, httpresponse.ErrBadRequest.Withf("not an identifier: %q", name)
	}
	data, err := io.ReadAll(io.LimitReader(r, MaxSize+1))
	if err != nil {
		return nil, err
	} else if len(data) > MaxSize {
		return nil, httpresponse.ErrBadRequest.Withf("the clip is larger than %d bytes", MaxSize)
	}
	audio, err := llamacpp.ReadAudioMeta(data)
	if err != nil {
		return nil, httpresponse.ErrBadRequest.Withf("%v", err)
	}
	if audio.Duration < MinDuration || audio.Duration > MaxDuration {
		return nil, httpresponse.ErrBadRequest.Withf("the clip is %v, which isn't %v to %v", audio.Duration.Round(time.Millisecond), MinDuration, MaxDuration)
	}

	// Refuse a voice which exists
	m.mu.Lock()
	defer m.mu.Unlock()
	dir := m.folder(name)
	if _, err := os.Stat(filepath.Join(dir, manifest)); err == nil {
		return nil, httpresponse.ErrConflict.Withf("voice %q exists", name)
	}

	// Write the clip, then the manifest, which makes it a voice
	voice := &schema.Voice{
		VoiceMeta:  meta,
		Name:       name,
		File:       clip + "." + string(audio.Format),
		Size:       int64(len(data)),
		Format:     string(audio.Format),
		SampleRate: audio.SampleRate,
		Duration:   audio.Duration.Seconds(),
		CreatedAt:  time.Now().UTC().Truncate(time.Second),
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if err := writeFile(filepath.Join(dir, voice.File), data); err != nil {
		os.Remove(dir)
		return nil, err
	}
	if err := writeManifest(dir, voice); err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	voice.Path = filepath.Join(dir, voice.File)
	return voice, nil
}

// GetVoice returns the voice with the name. Returns ErrNotFound when there's
// none.
func (m *Manager) GetVoice(ctx context.Context, name string) (_ *schema.Voice, err error) {
	_, endSpan := otel.StartSpan(m.tracer, ctx, "voice.GetVoice",
		attribute.String("arg.name", name),
	)
	defer func() { endSpan(err) }()
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.read(name)
}

// ReadVoice returns the voice with the name, and its clip's audio, read
// together, so that a voice deleted or replaced later can't change one
// without the other. Returns ErrNotFound when there's none.
func (m *Manager) ReadVoice(ctx context.Context, name string) (_ *schema.Voice, _ []byte, err error) {
	_, endSpan := otel.StartSpan(m.tracer, ctx, "voice.ReadVoice",
		attribute.String("arg.name", name),
	)
	defer func() { endSpan(err) }()
	m.mu.RLock()
	defer m.mu.RUnlock()
	voice, err := m.read(name)
	if err != nil {
		return nil, nil, err
	}
	data, err := os.ReadFile(voice.Path)
	if err != nil {
		return nil, nil, err
	}
	return voice, data, nil
}

// ListVoices returns the voices, in the order of their names, which match
// the request's filters, from its offset and at most its limit of them
func (m *Manager) ListVoices(ctx context.Context, req schema.VoiceListRequest) (_ *schema.VoiceList, err error) {
	_, endSpan := otel.StartSpan(m.tracer, ctx, "voice.ListVoices",
		attribute.String("arg.req", req.String()),
	)
	defer func() { endSpan(err) }()

	// Read the manifests, in the order of their folders
	m.mu.RLock()
	defer m.mu.RUnlock()
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		return nil, err
	}
	voices := make([]*schema.Voice, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || !types.IsIdentifier(entry.Name()) {
			continue
		}
		voice, err := m.read(entry.Name())
		if err != nil {
			continue
		}
		if req.Language != "" && !strings.EqualFold(voice.Language, req.Language) {
			continue
		}
		voices = append(voices, voice)
	}

	// Return the voices from the offset, up to the limit
	response := &schema.VoiceList{VoiceListRequest: req, Count: uint64(len(voices))}
	start := min(req.Offset, response.Count)
	end := response.Count
	if req.Limit != nil && *req.Limit < end-start {
		end = start + *req.Limit
	}
	response.Body = voices[start:end]
	return response, nil
}

// UpdateVoice replaces what can be changed about the voice. Returns
// ErrNotFound when there's no voice with the name.
func (m *Manager) UpdateVoice(ctx context.Context, name string, meta schema.VoiceMeta) (_ *schema.Voice, err error) {
	_, endSpan := otel.StartSpan(m.tracer, ctx, "voice.UpdateVoice",
		attribute.String("arg.name", name),
		attribute.String("arg.meta", meta.String()),
	)
	defer func() { endSpan(err) }()
	m.mu.Lock()
	defer m.mu.Unlock()
	voice, err := m.read(name)
	if err != nil {
		return nil, err
	}
	voice.VoiceMeta = meta
	if err := writeManifest(m.folder(name), voice); err != nil {
		return nil, err
	}
	return voice, nil
}

// DeleteVoice deletes the voice, and returns it, as it was. Returns
// ErrNotFound when there's no voice with the name.
func (m *Manager) DeleteVoice(ctx context.Context, name string) (_ *schema.Voice, err error) {
	_, endSpan := otel.StartSpan(m.tracer, ctx, "voice.DeleteVoice",
		attribute.String("arg.name", name),
	)
	defer func() { endSpan(err) }()
	m.mu.Lock()
	defer m.mu.Unlock()
	voice, err := m.read(name)
	if err != nil {
		return nil, err
	}
	if err := os.RemoveAll(m.folder(name)); err != nil {
		return nil, err
	}
	return voice, nil
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// folder is a voice's folder: its name in lower case, so that Alice and
// alice are the same voice on every filesystem
func (m *Manager) folder(name string) string {
	return filepath.Join(m.dir, strings.ToLower(name))
}

// read returns the voice with the name, from its manifest
func (m *Manager) read(name string) (*schema.Voice, error) {
	if !types.IsIdentifier(name) {
		return nil, httpresponse.ErrBadRequest.Withf("not an identifier: %q", name)
	}
	data, err := os.ReadFile(filepath.Join(m.folder(name), manifest))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, httpresponse.ErrNotFound.Withf("voice %q", name)
	} else if err != nil {
		return nil, err
	}
	var voice schema.Voice
	if err := json.Unmarshal(data, &voice); err != nil {
		return nil, httpresponse.ErrInternalError.Withf("voice %q: %v", name, err)
	}
	voice.Path = filepath.Join(m.folder(name), voice.File)
	return &voice, nil
}

// writeManifest writes the voice's manifest in its folder
func writeManifest(dir string, voice *schema.Voice) error {
	data, err := json.MarshalIndent(voice, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(dir, manifest), data)
}

// writeFile writes a file whole, or not at all
func writeFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
