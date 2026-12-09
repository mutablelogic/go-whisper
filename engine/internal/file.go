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

// File returns the path of a model's first file in the models directory, as
// Files does
func File(model *schema.Model) (string, error) {
	files, err := Files(model)
	if err != nil {
		return "", err
	}
	return files[0], nil
}

// Files returns the paths of a model's files in the models directory: each
// in its folder when it's pulled into the cache, named by its path, or else
// the end of its URL. Returns ErrBadRequest when it has none, or one isn't
// in the directory.
func Files(model *schema.Model) ([]string, error) {
	if model == nil || len(model.Files) == 0 {
		return nil, httpresponse.ErrBadRequest.With("model has no files")
	}
	result := make([]string, 0, len(model.Files))
	for _, file := range model.Files {
		name := file.Path
		if name == "" {
			name = path.Base(file.URL)
		}
		rel := path.Join(model.Path, name)
		if name == "" || name == "." || name == "/" || !filepath.IsLocal(rel) {
			return nil, httpresponse.ErrBadRequest.Withf("model %q has no file in the models directory", model.Id)
		}
		result = append(result, filepath.FromSlash(rel))
	}
	return result, nil
}
