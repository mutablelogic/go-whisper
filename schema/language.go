package schema

import (
	"slices"
	"strings"
)

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// HasLanguage reports whether the model supports the language, a two-letter
// code, which it does when it's empty or "auto", or the model doesn't list
// its languages
func (m Model) HasLanguage(language string) bool {
	language = strings.ToLower(strings.TrimSpace(language))
	return language == "" || language == "auto" || len(m.Languages) == 0 || slices.Contains(m.Languages, language)
}
