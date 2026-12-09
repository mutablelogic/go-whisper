package llamacpp

import (
	"regexp"
	"strings"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// separators are the words for the separators of an address, in a language
type separators struct {
	dot, slash, at string
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// words are the separators' words, by language, for the languages the
// models speak
var words = map[string]separators{
	"en": {"dot", "slash", "at"},
	"de": {"Punkt", "Schrägstrich", "ät"},
	"fr": {"point", "slash", "arobase"},
	"es": {"punto", "barra", "arroba"},
	"it": {"punto", "barra", "chiocciola"},
	"pt": {"ponto", "barra", "arroba"},
	"ru": {"точка", "слэш", "собака"},
	"zh": {"点", "斜杠", "at"},
	"ja": {"ドット", "スラッシュ", "アット"},
	"ko": {"점", "슬래시", "골뱅이"},
}

var (
	// reAddress is a web address, with its scheme or www, or an email
	// address
	reAddress = regexp.MustCompile(`(?i)\b(?:(?:https?://|www\.)[^\s<>"'` + "`" + `]+|[\w.+-]+@[\w-]+(?:\.[\w-]+)+)`)

	// reTrailing is what ends an address which is the text's, such as a
	// sentence's full stop
	reTrailing = regexp.MustCompile(`[.,;:!?)\]}'"]+$`)
)

///////////////////////////////////////////////////////////////////////////////
// PRIVATE FUNCTIONS

// speakable returns the text with its web and email addresses as they're
// said in the language: apache.org/licenses is "apache dot org slash
// licenses" in English, without its scheme, www, query or fragment. In a
// language which isn't known, a web address is its site, apache.org, and an
// email address is as it is.
func speakable(text, language string) string {
	sep, known := words[strings.ToLower(language)]
	return reAddress.ReplaceAllStringFunc(text, func(address string) string {
		trailing := reTrailing.FindString(address)
		address = strings.TrimSuffix(address, trailing)
		if local, domain, ok := strings.Cut(address, "@"); ok && !strings.Contains(address, "/") {
			if !known {
				return address + trailing
			}
			return said(local, sep) + " " + sep.at + " " + said(domain, sep) + trailing
		}

		// The site and path, without the scheme, www, query or fragment
		for _, prefix := range []string{"https://", "http://", "www."} {
			if len(address) >= len(prefix) && strings.EqualFold(address[:len(prefix)], prefix) {
				address = address[len(prefix):]
			}
		}
		if i := strings.IndexAny(address, "?#"); i >= 0 {
			address = address[:i]
		}
		address = strings.TrimRight(address, "/")
		site, path, _ := strings.Cut(address, "/")
		if !known {
			return site + trailing
		}
		result := said(site, sep)
		for _, part := range strings.Split(path, "/") {
			if part != "" {
				result += " " + sep.slash + " " + said(part, sep)
			}
		}
		return result + trailing
	})
}

// said returns a part of an address as it's said: its dots as words, and
// hyphens and underscores as spaces
func said(part string, sep separators) string {
	part = strings.NewReplacer("-", " ", "_", " ").Replace(part)
	var labels []string
	for label := range strings.SplitSeq(part, ".") {
		if label = strings.TrimSpace(label); label != "" {
			labels = append(labels, label)
		}
	}
	return strings.Join(labels, " "+sep.dot+" ")
}
