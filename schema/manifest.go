package schema

import (
	"time"

	// Packages
	types "github.com/mutablelogic/go-server/pkg/types"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Manifest is a model pulled into the cache, which is complete once its
// manifest is written
type Manifest struct {
	Id       string         `json:"id"`
	OwnedBy  string         `json:"owned_by,omitempty"` // The engine which the model belongs to
	Path     string         `json:"path"`               // The model's folder in the cache, such as ggerganov/whisper.cpp/ggml-base
	PulledAt time.Time      `json:"pulled_at"`
	Files    []ManifestFile `json:"files"`
}

// ManifestFile is a file of a model, in its folder
type ManifestFile struct {
	Path   string `json:"path"` // Within the model's folder, such as voices/af_heart.bin
	URL    string `json:"url"`  // Where it was pulled from
	Size   uint64 `json:"size"`
	SHA256 string `json:"sha256"`
}

///////////////////////////////////////////////////////////////////////////////
// STRINGIFY

func (m Manifest) String() string {
	return types.Stringify(m)
}
