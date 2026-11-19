// Ported from https://github.com/peach-mitao/peach/blob/9ecef3d4ec4694218efabf03551eb40a48d559a4/src/peach/catalog_rules.py
// (release_code_from_product, release_code_from_text, _suffixed_code,
// _tokyo_hot_from_text, release_code_from_filename without user patterns,
// _titled_release_code, _jav_code_pattern, strip_promo_markers)

package jav

import (
	"regexp"
	"slices"
	"strings"
)

const bracketOpen, bracketClose = `[\[【(（]`, `[\]】)）]`

// barePromo is a bare domain at the head or tail; its label has no hyphen,
// or ABP-762-fuckbe.com would lose its code.
const barePromo = `(?:www\.)?[a-z0-9]{2,31}\.(?:com|net|la|xyz|cc|me|top|vip|club|info|org|tv|app|co|pw|gg|cn)`

var (
	reQualityHead = compile(`^(?:hd|fhd|sd|uhd|4k|2160p?|1080p?|720p?)[-_. ]+`, true)
	reVersionTail = compile(`[-_. ]?(?:ch|sub|uc|fhd|4k|hd|c|u)$`, true)
	reDateCode    = compile(`(?<!\d)(`+mmddyy+`)([-_])(\d{2,4})(?!\d)`, false)
	reUUIDLike    = compile(`[0-9A-F]{8}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{12}`, true)
	reFileNoise   = compile(`(?:[-_. ]?(?:1080p?|720p?|2160p?|4k|fhd|hd|uc|sub|ch|c|u)`+
		`|[-_. ]\d{1,2}|\(\d{1,2}\)|[a-z])+$`, true)
	reStandsAlone      = compile(`[-_ ]|\d{3}`, false)
	reCodeBody         = compile(`^(?:\d{3})?[A-Za-z]{2,8}[-_. ]?\d{2,5}$`, false)
	reForumURLWrapper  = compile(`^\[url\](.+)\[(?:\||/)url\]$`, true)
	reRemuxCodeTail    = compile(`\(([A-Za-z]{2,8}-\d{2,5})\)\[BD[ ._-]Remux\]$`, true)
	reInlineStudioCode = compile(`(?<![A-Za-z0-9])(?:(?:\d{3})?[A-Za-z]{2,8}-\d{2,5}|`+kirariBody+`|`+
		digitLabelPattern+`-\d{2,5})(?![A-Za-z0-9])`, true)
	reDMMDelivery   = compile(`^\d{4}([A-Za-z]{2,8}\d{2,5})[-_](?:h264|h265|hhb|mhb|dmb|dm|hq|sd|hd|mhbw|dmbw)$`, true)
	reHeyzoName     = compile(`(?i)(?<![A-Z0-9])heyzo[-_ ]*(?:hd|lt|sd|fhd)?[-_ ]*(\d{3,5})(?![0-9])`, false)
	reStopwordHead  = compile(`^(?:VIDEO|PART|IMG|VID|NO)(?![A-Za-z])`, true)
	reKoreanMIBName = compile(`^(?:\[K-?MIB\]\s*)?([A-Za-z]{2,4})[-_](\d{3,4})(?=$|[\s(\[._-])`, true)
	reTitleToken    = compile(`[A-Za-z0-9](?:[A-Za-z0-9._-]*[A-Za-z0-9])?`, false)
	reQualityToken  = compile(`^(?:hd|fhd|sd|uhd|4k|2160p?|1080p?|720p?)$`, true)
	reHyphenated    = compile(`^(?:`+kirariBody+`(?![0-9])|(?:(?:\d{3})?[A-Z]{2,8}|`+digitLabelPattern+
		`)-\d{3,5}(?![0-9]|-\d{2}-\d))`, true)
	reFC2InTitle       = compile(`(?i)(?<![A-Z0-9])FC2[-_ ]*(?:PPV[-_ ]*)?(\d{5,8})(?!\d)`, false)
	reSuffixed         = compile(`^(IBW)[-_. ]?(\d{2,5})(Z)(?![A-Za-z0-9])`, true)
	reProductCode      = compile(`(?:\d{3})?[A-Za-z]{2,8}[-_]?\d{2,5}[A-Za-z]{1,2}`, false)
	rePromoPrefix      = compile(`^(?:`+bracketOpen+`\s*(?:`+promoDomain+`)\s*`+bracketClose+`|(?:`+barePromo+`))[-_@.\s]*`, true)
	rePromoSuffix      = compile(`[-_@.\s]*(?:`+bracketOpen+`\s*(?:`+promoDomain+`)\s*`+bracketClose+`|(?:`+barePromo+`))$`, true)
	reFC2Canonical     = compile(`FC2-PPV-(\d+)`, false)
	reAmateurCanonical = compile(`(\d{3})?([A-Z]+)-(\d+)([A-Z]{0,2})`, false)
	reDatedCanonical   = compile(`(\d{6})[-_](\d{2,4})`, false)
)

// productCode reads a product ID, keeping its trailing letters; file
// names' subtitle and quality marks are left to textCode.
func productCode(value string) string {
	raw := reAssetExtension.Sub(strip(value), "", 0)
	if reProductCode.Full(raw).ok() {
		if code := Normalize(raw); IsCode(code) {
			return code
		}
		return ""
	}
	return textCode(raw)
}

// textCode reads the code a folder name or file name stem is, or "".
func textCode(value string) string {
	text := strip(value)
	if text == "" || reUUIDLike.Search(text).ok() {
		return ""
	}
	text = reAssetExtension.Sub(text, "", 0)
	if IsRepostSiteLabel(text) || WesternIdentity(text) != "" {
		return ""
	}
	text = StripPromo(text)
	if fc2 := reFC2ID.Match(text); fc2.ok() {
		return Normalize("FC2-PPV-" + fc2.group(1))
	}
	if tokyo := tokyoHotFromText(text); tokyo != "" {
		return tokyo
	}
	if reStopwordHead.Match(text).ok() {
		return ""
	}
	if date := reDateCode.Search(text); date.ok() {
		return date.group(1) + date.group(2) + date.group(3)
	}
	body := reVersionTail.Sub(reQualityHead.Sub(text, "", 0), "", 0)
	if suffixed := suffixedCode(body, true); suffixed != "" {
		return suffixed
	}
	canonical := Normalize(body)
	shaped := reCodeBody.Full(body).ok() || reKirariCode.Full(canonical).ok() || reDigitLabelText.Full(body).ok()
	if !shaped || IsStopword(body) {
		return ""
	}
	if IsCode(canonical) {
		return canonical
	}
	return ""
}

// suffixedCode reads a code of labelSuffixes; whole requires text to be
// only that.
func suffixedCode(text string, whole bool) string {
	shape := reSuffixed.Match(text)
	if !shape.ok() || (whole && shape.end() != len(text)) {
		return ""
	}
	label, digits, suffix := strings.ToUpper(shape.group(1)), shape.group(2), strings.ToUpper(shape.group(3))
	if labelSuffixes[label] != suffix {
		return ""
	}
	return Normalize(label + "-" + digits + suffix)
}

// tokyoHotFromText reads a Tokyo-Hot number at the head of the text, or
// anywhere once the site is named.
func tokyoHotFromText(text string) string {
	if head := reTokyoHotHead.Match(text); head.ok() {
		return TokyoHotCode(head.group(0))
	}
	if reTokyoHotSite.Search(text).ok() {
		if inline := reTokyoHotInline.Search(text); inline.ok() {
			return TokyoHotCode(inline.group(1))
		}
	}
	return ""
}

// filenameCode reads the code of a file name with its parts, qualities
// and copy counts, or "".
func filenameCode(name string) string {
	name = strip(name)
	stem := reAssetExtension.Sub(name, "", 0)
	if wrapper := reForumURLWrapper.Full(stem); wrapper.ok() {
		name = wrapper.group(1)
		stem = reAssetExtension.Sub(name, "", 0)
	}
	if WesternIdentity(stem) != "" {
		return ""
	}
	cleaned := StripPromo(stem)
	if remux := reRemuxCodeTail.Search(cleaned); remux.ok() {
		candidate := Normalize(remux.group(1))
		codes := reInlineStudioCode.FindAll(cleaned)
		same := len(codes) > 0
		for _, code := range codes {
			same = same && Normalize(code) == candidate
		}
		if same && IsCode(candidate) {
			return candidate
		}
		return ""
	}
	partless := reAssetExtension.Sub(rePartMarker.Sub(strip(name), "", 0), "", 0)
	stripped := reFileNoise.Sub(StripPromo(partless), "", 0)
	if code := textCode(stem); code != "" {
		return code
	}
	if reStandsAlone.Search(partless).ok() {
		if code := textCode(partless); code != "" {
			return code
		}
	}
	if reStandsAlone.Search(stripped).ok() {
		if code := textCode(stripped); code != "" {
			return code
		}
	}
	if delivery := reDMMDelivery.Match(stem); delivery.ok() {
		return Normalize(delivery.group(1))
	}
	if heyzo := reHeyzoName.Search(stem); heyzo.ok() {
		return Normalize("HEYZO-" + heyzo.group(1))
	}
	if mib := reKoreanMIBName.Match(stem); mib.ok() && slices.Contains(koreanMIBPrefixes, strings.ToUpper(mib.group(1))) {
		return Normalize(mib.group(1) + "-" + mib.group(2))
	}
	return titledCode(stem)
}

// titledCode reads "code + title": an FC2 number anywhere, any other code
// only as the first run of half-width letters and digits.
func titledCode(stem string) string {
	if fc2 := reFC2InTitle.Search(stem); fc2.ok() {
		return Normalize("FC2-PPV-" + fc2.group(1))
	}
	for _, token := range reTitleToken.FindAll(StripPromo(stem)) {
		if reQualityToken.Match(token).ok() {
			continue
		}
		head := reHyphenated.Match(token)
		if !head.ok() {
			return ""
		}
		if suffixed := suffixedCode(token, false); suffixed != "" {
			return suffixed
		}
		return textCode(head.group(0))
	}
	return ""
}

// codePattern returns an expression matching a code in a file name, in
// compact and separated forms, or "".
func codePattern(code string) string {
	canonical := Normalize(code)
	if reKirariCode.Full(canonical).ok() {
		letters, serial, _ := strings.Cut(canonical, "-")
		return regexp.QuoteMeta(letters) + `[-_ ]` + regexp.QuoteMeta(serial)
	}
	if fc2 := reFC2Canonical.Full(canonical); fc2.ok() {
		return `FC2(?:[-_ ]?PPV)?[-_ ]*0*` + regexp.QuoteMeta(fc2.group(1))
	}
	if reDigitLabelCode.Full(canonical).ok() {
		label, serial, _ := strings.Cut(canonical, "-")
		return label + `[-_ ]*` + codeSerialPattern(label, serial)
	}
	if shape := reAmateurCanonical.Full(canonical); shape.ok() {
		return regexp.QuoteMeta(shape.group(1)) + regexp.QuoteMeta(shape.group(2)) +
			`[-_ ]*` + codeSerialPattern(shape.group(2), shape.group(3)) + regexp.QuoteMeta(shape.group(4))
	}
	if tokyo := reTokyoHotBody.Full(canonical); tokyo.ok() {
		if red := tokyo.group(3); red != "" {
			return `red[-_ ]*0*` + number(red)
		}
		return tokyo.group(1) + `0*` + number(tokyo.group(2))
	}
	if dated := reDatedCanonical.Full(canonical); dated.ok() {
		return regexp.QuoteMeta(dated.group(1)) + `[-_ ]*` + regexp.QuoteMeta(dated.group(2))
	}
	return ""
}

// StripPromo removes promotional domains from the head and tail of a name,
// layer by layer, and nothing else: bracketed domains in the middle are
// often studios ([Vixen.com]).
func StripPromo(name string) string {
	text := name
	for {
		stripped := rePromoSuffix.Sub(rePromoPrefix.Sub(text, "", 1), "", 1)
		if stripped == text {
			break
		}
		text = stripped
	}
	if text == name {
		return name
	}
	return strings.Trim(text, " ._-—@")
}
