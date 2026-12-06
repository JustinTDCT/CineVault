package subtitles

import (
	"sort"
	"strings"
)

// languages maps ISO 639-2 codes (both B and T forms) to English names.
// It covers the languages subtitles usually come in; others show their code.
var languages = map[string]string{
	"ara": "Arabic", "bul": "Bulgarian", "cat": "Catalan", "ces": "Czech", "cze": "Czech",
	"chi": "Chinese", "zho": "Chinese", "dan": "Danish", "deu": "German", "ger": "German",
	"ell": "Greek", "gre": "Greek", "eng": "English", "est": "Estonian", "eus": "Basque", "baq": "Basque",
	"fas": "Persian", "per": "Persian", "fil": "Filipino", "fin": "Finnish", "fra": "French", "fre": "French",
	"gle": "Irish", "glg": "Galician", "heb": "Hebrew", "hin": "Hindi", "hrv": "Croatian", "hun": "Hungarian",
	"ind": "Indonesian", "isl": "Icelandic", "ice": "Icelandic", "ita": "Italian", "jpn": "Japanese",
	"kor": "Korean", "lav": "Latvian", "lit": "Lithuanian", "may": "Malay", "msa": "Malay",
	"nld": "Dutch", "dut": "Dutch", "nor": "Norwegian", "nob": "Norwegian", "nno": "Norwegian",
	"pol": "Polish", "por": "Portuguese", "ron": "Romanian", "rum": "Romanian", "rus": "Russian",
	"slk": "Slovak", "slo": "Slovak", "slv": "Slovenian", "spa": "Spanish", "srp": "Serbian",
	"swe": "Swedish", "tam": "Tamil", "tel": "Telugu", "tha": "Thai", "tur": "Turkish",
	"ukr": "Ukrainian", "urd": "Urdu", "vie": "Vietnamese", "cym": "Welsh", "wel": "Welsh",
	"afr": "Afrikaans", "ben": "Bengali", "mal": "Malayalam", "kan": "Kannada", "mar": "Marathi",
}

// twoLetter maps ISO 639-1 codes to ISO 639-2.
var twoLetter = map[string]string{
	"ar": "ara", "bg": "bul", "ca": "cat", "cs": "ces", "zh": "zho", "da": "dan", "de": "deu",
	"el": "ell", "en": "eng", "et": "est", "eu": "eus", "fa": "fas", "fi": "fin", "fr": "fra",
	"ga": "gle", "gl": "glg", "he": "heb", "iw": "heb", "hi": "hin", "hr": "hrv", "hu": "hun", "id": "ind",
	"is": "isl", "it": "ita", "ja": "jpn", "ko": "kor", "lv": "lav", "lt": "lit", "ms": "msa",
	"nl": "nld", "no": "nor", "nb": "nob", "nn": "nno", "pl": "pol", "pt": "por", "ro": "ron", "ru": "rus",
	"sk": "slk", "sl": "slv", "es": "spa", "sr": "srp", "sv": "swe", "ta": "tam", "te": "tel",
	"th": "tha", "tr": "tur", "uk": "ukr", "ur": "urd", "vi": "vie", "cy": "cym", "af": "afr",
	"bn": "ben", "ml": "mal", "kn": "kan", "mr": "mar", "tl": "fil",
}

// canonical turns B codes into the T code used everywhere else, so "ger" and
// "deu" are one language.
var canonical = map[string]string{
	"cze": "ces", "chi": "zho", "ger": "deu", "gre": "ell", "baq": "eus", "per": "fas", "fre": "fra",
	"ice": "isl", "may": "msa", "dut": "nld", "rum": "ron", "slo": "slk", "wel": "cym", "nob": "nor", "nno": "nor",
}

// Code reads a language from a code ("en", "eng", "pt-BR") or an English
// name ("English"), returning the ISO 639-2 code, or "" when it isn't one.
func Code(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || s == "und" {
		return ""
	}
	if i := strings.IndexAny(s, "-_"); i > 0 && i <= 3 {
		s = s[:i] // pt-br → pt
	}
	if c, ok := twoLetter[s]; ok {
		s = c
	}
	if c, ok := canonical[s]; ok {
		s = c
	}
	if _, ok := languages[s]; ok {
		return s
	}
	for code, name := range languages {
		if strings.ToLower(name) == s {
			if c, ok := canonical[code]; ok {
				return c
			}
			return code
		}
	}
	return ""
}

// Name is a language's English name, or its code in capitals when unknown.
func Name(code string) string {
	if code == "" {
		return ""
	}
	if n, ok := languages[code]; ok {
		return n
	}
	return strings.ToUpper(code)
}

// Codes lists the languages CineVault knows (one code each), by name.
func Codes() []string {
	var out []string
	for code := range languages {
		if _, alias := canonical[code]; alias {
			continue
		}
		out = append(out, code)
	}
	sort.Slice(out, func(i, j int) bool { return languages[out[i]] < languages[out[j]] })
	return out
}
