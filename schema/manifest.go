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

// ManifestListRequest is a request to list the models which are pulled, in
// the order of their folders, which returns those which match every filter
// given
type ManifestListRequest struct {
	Offset  uint64  `json:"offset,omitempty"`
	Limit   *uint64 `json:"limit,omitempty"`
	OwnedBy string  `json:"owned_by,omitempty"` // The engine
}

// ManifestList is a page of the models which are pulled, and how many match
type ManifestList struct {
	ManifestListRequest
	Count uint64      `json:"count"`
	Body  []*Manifest `json:"body,omitempty"`
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Match returns true when a model matches the request's filters
func (r ManifestListRequest) Match(m *Manifest) bool {
	return r.OwnedBy == "" || m.OwnedBy == r.OwnedBy
}

///////////////////////////////////////////////////////////////////////////////
// STRINGIFY

func (m Manifest) String() string {
	return types.Stringify(m)
}

func (r ManifestListRequest) String() string {
	return types.Stringify(r)
}

func (l ManifestList) String() string {
	return types.Stringify(l)
}
