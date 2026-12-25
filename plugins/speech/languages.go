// The languages Whisper recognizes, by its codes and names, and their BCP 47 tags.

package main

import "strings"

// whisperLanguages lists Whisper's 99 languages as its tokenizer names them ("jw" is Javanese).
var whisperLanguages = map[string]string{
	"en":  "English",
	"zh":  "Chinese",
	"de":  "German",
	"es":  "Spanish",
	"ru":  "Russian",
	"ko":  "Korean",
	"fr":  "French",
	"ja":  "Japanese",
	"pt":  "Portuguese",
	"tr":  "Turkish",
	"pl":  "Polish",
	"ca":  "Catalan",
	"nl":  "Dutch",
	"ar":  "Arabic",
	"sv":  "Swedish",
	"it":  "Italian",
	"id":  "Indonesian",
	"hi":  "Hindi",
	"fi":  "Finnish",
	"vi":  "Vietnamese",
	"he":  "Hebrew",
	"uk":  "Ukrainian",
	"el":  "Greek",
	"ms":  "Malay",
	"cs":  "Czech",
	"ro":  "Romanian",
	"da":  "Danish",
	"hu":  "Hungarian",
	"ta":  "Tamil",
	"no":  "Norwegian",
	"th":  "Thai",
	"ur":  "Urdu",
	"hr":  "Croatian",
	"bg":  "Bulgarian",
	"lt":  "Lithuanian",
	"la":  "Latin",
	"mi":  "Maori",
	"ml":  "Malayalam",
	"cy":  "Welsh",
	"sk":  "Slovak",
	"te":  "Telugu",
	"fa":  "Persian",
	"lv":  "Latvian",
	"bn":  "Bengali",
	"sr":  "Serbian",
	"az":  "Azerbaijani",
	"sl":  "Slovenian",
	"kn":  "Kannada",
	"et":  "Estonian",
	"mk":  "Macedonian",
	"br":  "Breton",
	"eu":  "Basque",
	"is":  "Icelandic",
	"hy":  "Armenian",
	"ne":  "Nepali",
	"mn":  "Mongolian",
	"bs":  "Bosnian",
	"kk":  "Kazakh",
	"sq":  "Albanian",
	"sw":  "Swahili",
	"gl":  "Galician",
	"mr":  "Marathi",
	"pa":  "Punjabi",
	"si":  "Sinhala",
	"km":  "Khmer",
	"sn":  "Shona",
	"yo":  "Yoruba",
	"so":  "Somali",
	"af":  "Afrikaans",
	"oc":  "Occitan",
	"ka":  "Georgian",
	"be":  "Belarusian",
	"tg":  "Tajik",
	"sd":  "Sindhi",
	"gu":  "Gujarati",
	"am":  "Amharic",
	"yi":  "Yiddish",
	"lo":  "Lao",
	"uz":  "Uzbek",
	"fo":  "Faroese",
	"ht":  "Haitian Creole",
	"ps":  "Pashto",
	"tk":  "Turkmen",
	"nn":  "Nynorsk",
	"mt":  "Maltese",
	"sa":  "Sanskrit",
	"lb":  "Luxembourgish",
	"my":  "Myanmar",
	"bo":  "Tibetan",
	"tl":  "Tagalog",
	"mg":  "Malagasy",
	"as":  "Assamese",
	"tt":  "Tatar",
	"haw": "Hawaiian",
	"ln":  "Lingala",
	"ha":  "Hausa",
	"ba":  "Bashkir",
	"jw":  "Javanese",
	"su":  "Sundanese",
}

// writtenAs maps languages Whisper recognizes as another they are written in.
var writtenAs = map[string]string{
	"gsw": "de",
}

// whisperCode returns Whisper's code of a BCP 47 tag, or empty if unrecognized.
func whisperCode(tag string) string {
	base := strings.ToLower(strings.Split(strings.ReplaceAll(tag, "_", "-"), "-")[0])
	if mapped, ok := writtenAs[base]; ok {
		base = mapped
	}
	if base == "jv" {
		base = "jw"
	}
	if _, ok := whisperLanguages[base]; ok {
		return base
	}
	return ""
}

// tagOf returns the BCP 47 tag of a language Whisper names by its code or its
// name, as OpenAI-compatible services answer; empty for an unknown one.
func tagOf(language string) string {
	s := strings.ToLower(strings.TrimSpace(language))
	for code, name := range whisperLanguages {
		if s == code || s == strings.ToLower(name) {
			if code == "jw" {
				return "jv"
			}
			return code
		}
	}
	return ""
}
