package schema

import (
	"slices"
	"strings"
)

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// languageCodes are the codes of languages by their names in English, as
// whisper.cpp names them
var languageCodes = map[string]string{
	"english":       "en",
	"chinese":       "zh",
	"german":        "de",
	"spanish":       "es",
	"russian":       "ru",
	"korean":        "ko",
	"french":        "fr",
	"japanese":      "ja",
	"portuguese":    "pt",
	"turkish":       "tr",
	"polish":        "pl",
	"catalan":       "ca",
	"dutch":         "nl",
	"arabic":        "ar",
	"swedish":       "sv",
	"italian":       "it",
	"indonesian":    "id",
	"hindi":         "hi",
	"finnish":       "fi",
	"vietnamese":    "vi",
	"hebrew":        "he",
	"ukrainian":     "uk",
	"greek":         "el",
	"malay":         "ms",
	"czech":         "cs",
	"romanian":      "ro",
	"danish":        "da",
	"hungarian":     "hu",
	"tamil":         "ta",
	"norwegian":     "no",
	"thai":          "th",
	"urdu":          "ur",
	"croatian":      "hr",
	"bulgarian":     "bg",
	"lithuanian":    "lt",
	"latin":         "la",
	"maori":         "mi",
	"malayalam":     "ml",
	"welsh":         "cy",
	"slovak":        "sk",
	"telugu":        "te",
	"persian":       "fa",
	"latvian":       "lv",
	"bengali":       "bn",
	"serbian":       "sr",
	"azerbaijani":   "az",
	"slovenian":     "sl",
	"kannada":       "kn",
	"estonian":      "et",
	"macedonian":    "mk",
	"breton":        "br",
	"basque":        "eu",
	"icelandic":     "is",
	"armenian":      "hy",
	"nepali":        "ne",
	"mongolian":     "mn",
	"bosnian":       "bs",
	"kazakh":        "kk",
	"albanian":      "sq",
	"swahili":       "sw",
	"galician":      "gl",
	"marathi":       "mr",
	"punjabi":       "pa",
	"sinhala":       "si",
	"khmer":         "km",
	"shona":         "sn",
	"yoruba":        "yo",
	"somali":        "so",
	"afrikaans":     "af",
	"occitan":       "oc",
	"georgian":      "ka",
	"belarusian":    "be",
	"tajik":         "tg",
	"sindhi":        "sd",
	"gujarati":      "gu",
	"amharic":       "am",
	"yiddish":       "yi",
	"lao":           "lo",
	"uzbek":         "uz",
	"faroese":       "fo",
	"haitian":       "ht",
	"pashto":        "ps",
	"turkmen":       "tk",
	"nynorsk":       "nn",
	"maltese":       "mt",
	"sanskrit":      "sa",
	"luxembourgish": "lb",
	"myanmar":       "my",
	"tibetan":       "bo",
	"tagalog":       "tl",
	"malagasy":      "mg",
	"assamese":      "as",
	"tatar":         "tt",
	"hawaiian":      "haw",
	"lingala":       "ln",
	"hausa":         "ha",
	"bashkir":       "ba",
	"javanese":      "jw",
	"sundanese":     "su",
	"cantonese":     "yue",
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// LanguageCode returns a language's code, from its code or its name in
// English, without its region, such as "en" for "en-us" or "English". It's
// empty for an empty language, or "auto", which is detected.
func LanguageCode(language string) string {
	language = strings.ToLower(strings.TrimSpace(language))
	if code, ok := languageCodes[language]; ok {
		return code
	} else if language == "auto" {
		return ""
	}
	if i := strings.IndexAny(language, "-_"); i > 0 {
		language = language[:i]
	}
	return language
}

// HasLanguage reports whether the model supports the language, which it
// does when it's empty or "auto", or the model doesn't list its languages
func (m Model) HasLanguage(language string) bool {
	code := LanguageCode(language)
	return code == "" || len(m.Languages) == 0 || slices.Contains(m.Languages, code)
}
