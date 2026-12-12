package subtitle

import (
	"path"
	"regexp"
	"strings"
)

// bilingualTerms are the Chinese words release groups name a subtitle
// holding Chinese and another language by, with that language.
var bilingualTerms = []struct {
	terms []string
	other string
}{
	{[]string{"中英", "简英", "簡英", "繁英"}, "eng"},
	{[]string{"中日", "简日", "簡日", "繁日"}, "jpn"},
	{[]string{"中韩", "中韓", "简韩", "簡韓", "繁韩", "繁韓"}, "kor"},
}

// bilingualPair matches two language codes or names joined by &, +, _ or
// ., or by a slash between words: a Chinese one and English, Japanese or
// Korean, in either order.
var bilingualPair = func() *regexp.Regexp {
	chinese := `chs|cht|sc|tc|chi|zho|zh|gb|big5|chinese|简体|繁体|繁體|简中|繁中|中文|简|繁`
	other := `eng|en|english|英文|英语|英語|jpn|ja|jp|japanese|日文|日语|日語|kor|ko|kr|korean|韩文|韓文|韩语|韓語`
	sep := `\s*[&+_./／]\s*`
	edge := `(?:^|[^a-z0-9])`
	end := `(?:[^a-z0-9]|$)`
	return regexp.MustCompile(edge + `(?:(` + chinese + `)` + sep + `(` + other + `)|(` + other + `)` + sep + `(` + chinese + `))` + end)
}()

// otherLanguages maps the other language's codes and names in a bilingual
// pair to ISO 639-2/B.
var otherLanguages = map[string]string{
	"eng": "eng", "en": "eng", "english": "eng", "英文": "eng", "英语": "eng", "英語": "eng",
	"jpn": "jpn", "ja": "jpn", "jp": "jpn", "japanese": "jpn", "日文": "jpn", "日语": "jpn", "日語": "jpn",
	"kor": "kor", "ko": "kor", "kr": "kor", "korean": "kor", "韩文": "kor", "韓文": "kor", "韩语": "kor", "韓語": "kor",
}

// Bilingual returns the two languages, as ISO 639-2/B codes with Chinese
// first, of a subtitle that holds both, as release groups' bilingual
// subtitles do, known by its title or the base name of its file: the
// words 中英, 简英, 中日, 中韩 and their kin, two languages joined as in
// "chs&eng", "sc.en" or "简体&英文", or 双语 alone, taken as Chinese and
// English. It returns nil for any other subtitle.
func Bilingual(title, file string) []string {
	if file != "" {
		file = path.Base(strings.ReplaceAll(file, `\`, "/"))
		file = strings.TrimSuffix(file, path.Ext(file))
	}
	for _, s := range []string{title, file} {
		s = strings.ToLower(s)
		if s == "" {
			continue
		}
		for _, t := range bilingualTerms {
			for _, term := range t.terms {
				if strings.Contains(s, term) {
					return []string{"chi", t.other}
				}
			}
		}
		if m := bilingualPair.FindStringSubmatch(s); m != nil {
			return []string{"chi", otherLanguages[m[2]+m[3]]}
		}
		if strings.Contains(s, "双语") || strings.Contains(s, "雙語") {
			return []string{"chi", "eng"}
		}
	}
	return nil
}
