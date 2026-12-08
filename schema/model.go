// Package schema has the types which go-whisper's engines and tasks share
package schema

import (
	// Packages
	types "github.com/mutablelogic/go-server/pkg/types"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Model is a model in the cache, same as OpenAI's models
type Model struct {
	Id      string `json:"id"`
	Object  string `json:"object,omitempty"`
	Path    string `json:"path,omitempty"`
	Created int64  `json:"created,omitempty"`
	OwnedBy string `json:"owned_by,omitempty"` // The engine which this model belongs to
}

///////////////////////////////////////////////////////////////////////////////
// STRINGIFY

func (m *Model) String() string {
	return types.Stringify(*m)
}
