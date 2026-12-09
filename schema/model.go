// Package schema has the types which go-whisper's engines and tasks share
package schema

import (
	"slices"
	"time"

	// Packages
	types "github.com/mutablelogic/go-server/pkg/types"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Model is a model, same as OpenAI's models. In an engine's catalog it says
// where its files are pulled from, and once pulled, where they are in the
// cache.
type Model struct {
	Id           string       `json:"id"`
	Object       string       `json:"object,omitempty"`
	Created      int64        `json:"created,omitempty"`
	OwnedBy      string       `json:"owned_by,omitempty"`     // The engine which this model belongs to
	Capabilities []Capability `json:"capabilities,omitempty"` // What the model can do
	Voices       []string     `json:"voices,omitempty"`       // A speaker's own voices, the first its default
	Clones       bool         `json:"clones,omitempty"`       // Whether a speaker clones a voice from a clip
	Languages    []string     `json:"languages,omitempty"`    // Languages a speaker speaks, as two-letter codes
	Files        []ModelFile  `json:"files,omitempty"`
	Path         string       `json:"path,omitempty"`     // Its folder in the cache once pulled, such as ggerganov/whisper.cpp/ggml-base
	PulledAt     time.Time    `json:"pulled_at,omitzero"` // When it was pulled
}

// ModelFile is a file of a model
type ModelFile struct {
	URL    string `json:"url"`              // Where it's pulled from, such as hf://ggerganov/whisper.cpp/ggml-base.bin
	Path   string `json:"path,omitempty"`   // Within the model's folder once pulled, such as voices/af_heart.bin
	Size   uint64 `json:"size,omitempty"`   // Once pulled
	SHA256 string `json:"sha256,omitempty"` // Once pulled
}

// ModelListRequest is a request to list the models which are pulled, in the
// order of their folders, which returns those which match every filter given
type ModelListRequest struct {
	Offset  uint64  `json:"offset,omitempty" help:"Models to skip"`
	Limit   *uint64 `json:"limit,omitempty" help:"Most models to return"`
	OwnedBy string  `json:"owned_by,omitempty" help:"Only the models of this engine, such as whisper"`
}

// ModelList is a page of the models which are pulled, and how many match
type ModelList struct {
	ModelListRequest
	Count uint64   `json:"count"`
	Body  []*Model `json:"body,omitempty"`
}

// ModelPullRequest is a request to pull a model into the cache, and to
// load it when it's kept alive
type ModelPullRequest struct {
	Model     string        `json:"model" help:"Model id"`
	KeepAlive time.Duration `json:"keep_alive,omitempty" help:"How long the model is kept loaded after it's used, in nanoseconds, or zero not to load it"`
}

// ModelWithStatus is a model, and whether it's loaded
type ModelWithStatus struct {
	Model
	Loaded    bool      `json:"loaded"`
	LoadedAt  time.Time `json:"loaded_at,omitzero"`
	ExpiresAt time.Time `json:"expires_at,omitzero"` // When it's kept loaded until
	Voices    []string  `json:"voices,omitempty"`    // A loaded speaker's own voices, the first its default
	Clones    bool      `json:"clones,omitempty"`    // Whether a loaded speaker clones stored voices
}

// ModelWithStatusList is a page of models with their status, and how many
// match
type ModelWithStatusList struct {
	ModelListRequest
	Count uint64             `json:"count"`
	Body  []*ModelWithStatus `json:"body,omitempty"`
}

// Capability is something a model can do
type Capability string

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

const (
	CapabilityTranscribe Capability = "transcribe" // Speech to text, in the language spoken
	CapabilityTranslate  Capability = "translate"  // Speech to English text
	CapabilityDiarize    Capability = "diarize"    // Marks where the speaker changes
	CapabilitySpeak      Capability = "speak"      // Text to speech
)

///////////////////////////////////////////////////////////////////////////////
// STRINGIFY

func (m *Model) String() string {
	return types.Stringify(*m)
}

func (r ModelPullRequest) String() string {
	return types.Stringify(r)
}

func (m ModelWithStatus) String() string {
	return types.Stringify(m)
}

func (l ModelWithStatusList) String() string {
	return types.Stringify(l)
}

func (r ModelListRequest) String() string {
	return types.Stringify(r)
}

func (l ModelList) String() string {
	return types.Stringify(l)
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Can returns true when the model has the capability
func (m *Model) Can(c Capability) bool {
	return slices.Contains(m.Capabilities, c)
}

// Match returns true when a model matches the request's filters
func (r ModelListRequest) Match(m *Model) bool {
	return r.OwnedBy == "" || m.OwnedBy == r.OwnedBy
}
