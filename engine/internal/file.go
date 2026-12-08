// Package internal has what go-whisper's engines share, other than
// segmenting audio, which is in segmenter
package internal

import (
	"path"
	"path/filepath"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// PUBLIC FUNCTIONS

// File returns the path of a model's file in the models directory: its
// first file, in its folder when it's pulled into the cache, named by its
// path, or else the end of its URL. Returns ErrBadRequest when it has none,
// or it isn't in the directory.
func File(model *schema.Model) (string, error) {
	if model == nil || len(model.Files) == 0 {
		return "", httpresponse.ErrBadRequest.With("model has no files")
	}
	name := model.Files[0].Path
	if name == "" {
		name = path.Base(model.Files[0].URL)
	}
	rel := path.Join(model.Path, name)
	if name == "" || name == "." || name == "/" || !filepath.IsLocal(rel) {
		return "", httpresponse.ErrBadRequest.Withf("model %q has no file in the models directory", model.Id)
	}
	return filepath.FromSlash(rel), nil
}
