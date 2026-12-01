package app

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// releaseLanguageCodes are the BCP 47 tags of the languages releases are
// parsed into, by their English names, as libs/release names them.
var releaseLanguageCodes = map[string]string{
	"English": "en", "French": "fr", "Spanish": "es", "German": "de", "Italian": "it", "Danish": "da", "Dutch": "nl",
	"Japanese": "ja", "Icelandic": "is", "Chinese": "zh", "Russian": "ru", "Polish": "pl", "Vietnamese": "vi",
	"Swedish": "sv", "Norwegian": "no", "Finnish": "fi", "Turkish": "tr", "Portuguese": "pt", "Flemish": "nl-BE",
	"Greek": "el", "Korean": "ko", "Hungarian": "hu", "Hebrew": "he", "Lithuanian": "lt", "Czech": "cs", "Arabic": "ar",
	"Hindi": "hi", "Bulgarian": "bg", "Malayalam": "ml", "Ukrainian": "uk", "Slovak": "sk", "Thai": "th",
	"Portuguese (Brazil)": "pt-BR", "Spanish (Latino)": "es-419", "Romanian": "ro", "Latvian": "lv", "Persian": "fa",
	"Catalan": "ca", "Croatian": "hr", "Serbian": "sr", "Bosnian": "bs", "Estonian": "et", "Tamil": "ta",
	"Indonesian": "id", "Macedonian": "mk", "Slovenian": "sl", "Bengali": "bn", "Telugu": "te", "Kannada": "kn",
	"Albanian": "sq", "Afrikaans": "af", "Marathi": "mr", "Tagalog": "tl", "Urdu": "ur", "Romansh": "rm",
	"Mongolian": "mn", "Georgian": "ka",
}

// releaseLanguages are the languages releases are parsed into, by their
// English names, as libs/release names them.
var releaseLanguages = []string{
	"English", "French", "Spanish", "German", "Italian", "Danish", "Dutch", "Japanese", "Icelandic", "Chinese", "Russian",
	"Polish", "Vietnamese", "Swedish", "Norwegian", "Finnish", "Turkish", "Portuguese", "Flemish", "Greek", "Korean",
	"Hungarian", "Hebrew", "Lithuanian", "Czech", "Arabic", "Hindi", "Bulgarian", "Malayalam", "Ukrainian", "Slovak", "Thai",
	"Portuguese (Brazil)", "Spanish (Latino)", "Romanian", "Latvian", "Persian", "Catalan", "Croatian", "Serbian", "Bosnian",
	"Estonian", "Tamil", "Indonesian", "Macedonian", "Slovenian", "Bengali", "Telugu", "Kannada", "Albanian", "Afrikaans",
	"Marathi", "Tagalog", "Urdu", "Romansh", "Mongolian", "Georgian",
}

// releaseLanguageName names in the app's language a release language the
// server names in English; one it does not know keeps its name.
func releaseLanguageName(c *ui.Context, name string) string {
	switch name {
	case "Unknown":
		return style.T(c, "acquisition.languageUnknown")
	case "Original":
		return style.T(c, "acquisition.languageOriginal")
	case "Any":
		return style.T(c, "acquisition.languageAny")
	}
	code, ok := releaseLanguageCodes[name]
	if !ok {
		return name
	}
	if n := languageName(c, code); n != "" && n != code {
		return n
	}
	return name
}

// releaseLanguageList names release languages in the app's language,
// joined.
func releaseLanguageList(c *ui.Context, names []string) string {
	shown := make([]string, len(names))
	for i, n := range names {
		shown[i] = releaseLanguageName(c, n)
	}
	return strings.Join(shown, ", ")
}

// sortedReleaseLanguages are the release languages and their names in the
// app's language, in the order of their names.
func sortedReleaseLanguages(c *ui.Context) (languages, names []string) {
	type named struct{ language, name string }
	list := make([]named, len(releaseLanguages))
	for i, l := range releaseLanguages {
		list[i] = named{l, releaseLanguageName(c, l)}
	}
	collator := collate.New(language.Make(c.Locale()))
	slices.SortStableFunc(list, func(x, y named) int { return collator.CompareString(x.name, y.name) })
	for _, n := range list {
		languages, names = append(languages, n.language), append(names, n.name)
	}
	return languages, names
}
