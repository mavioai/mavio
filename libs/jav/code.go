// Ported from https://github.com/peach-mitao/peach/blob/9ecef3d4ec4694218efabf03551eb40a48d559a4/src/peach/catalog_rules.py
// (compact_label, is_repost_site_label, tokyo_hot_code, is_code_body_stopword,
// western_release_identity, normalise_code_key, code_serial,
// code_serial_pattern, is_jav_code, is_korean_mib_code, code_query_variants,
// without_store_prefix, release_identity, same_release_code, is_amateur_code)

package jav

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const mmddyy = `(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])\d{2}`

// kirariBody is Mugen's uncensored KIRARI series: MKD-S is the DVD,
// MKBD-S the Blu-ray.
const kirariBody = `MKB?D-S\d{2,4}`

// digitLabels are the labels written as a letter and digits; only these
// are read as codes, longest first so S2MCR is not eaten by S2M.
var digitLabels = []string{"CW3D2DBD", "S2MCR", "S2M", "T28", "T38"}

var digitLabelPattern = "(?:" + strings.Join(digitLabels, "|") + ")"

// labelSuffixes are labels whose trailing letter belongs to the code
// (IBW-483z); other trailing letters are editions.
var labelSuffixes = map[string]string{"IBW": "Z"}

// makerNumberPrefix maps a label to the digit prefix its amateur
// releases are also searched by. It makes query terms only.
var makerNumberPrefix = map[string]string{
	"ARA": "261", "ENE": "550", "FKOS": "762", "GANA": "200", "GYAN": "278",
	"HHH": "451", "INST": "413", "JAC": "390", "JNT": "390", "KAI": "308",
	"KBI": "336", "LUXU": "259", "MAAN": "300", "MFC": "435", "MIUM": "300",
	"MLA": "476", "NTK": "300", "NTR": "348", "ORETD": "230", "OTIM": "393",
	"SIMM": "345", "SUKE": "428",
}

// storePrefixes are MGStage's shop prefixes of SOD works (107STARS-325 is
// STARS-325).
var storePrefixes = [][2]string{{"107", "STARS"}, {"107", "START"}, {"107", "STZY"}}

// releasePrefixAliases are the verified prefixed forms that name the same
// work as the bare code.
var releasePrefixAliases = append([][2]string{
	{"259", "LUXU"},
	{"7", "BAZX"},
	{"49", "HA"},
	{"230", "ORETD"},
	{"278", "GYAN"},
	{"336", "KBI"},
	{"345", "SIMM"},
	{"413", "INST"},
	{"428", "SUKE"},
	{"435", "MFC"},
	{"476", "MLA"},
	{"762", "FKOS"},
}, storePrefixes...)

// repostSiteLabels are reposting sites' watermarks, shaped like codes.
var repostSiteLabels = []string{
	"18my", "22sht", "7mmtv", "7sht", "91home", "98t", "aavv333", "bbsxv",
	"bei88", "big2048", "fuckbe", "gc2048", "hhd800", "hjd2048", "huachishe",
	"javday", "javme", "jitumi", "kfa11", "kfa33", "madoubt", "mtfdz",
	"nyap2p", "ses23", "supjav", "thz", "thzu", "u3c3", "yy2048",
}

// codeBodyStopwords say what a file is, shaped like a code's letters.
var codeBodyStopwords = []string{"IMG", "NO", "PART", "VID", "VIDEO"}

// koreanMIBPrefixes are Korean MIB's prefixes, its performers' initials:
// not JAV, and never asked of JAV sources.
var koreanMIBPrefixes = []string{
	"WX", "AR", "JH", "CA", "IY", "JA", "MY", "SH", "HA", "MH", "DB", "JI",
	"ES", "SR", "SY", "CD", "YH", "UY", "NN", "SA", "JE", "YR",
	"CHU", "ENS", "ERI", "HAL", "HNL", "MIJ", "MIN", "SAR", "SEY", "SIA",
	"SOY", "SRN", "SUY", "SYN",
	"CY", "DK", "JM", "JW", "RA", "RI", "SJ", "UB", "YL",
	"AIN", "GUL", "HRI", "JIE", "KJI", "MGL", "MOI", "MOR", "SEI", "SEO",
	"XIA", "YEL", "YJI", "YNS", "YWN",
	"MOSA", "MOSY", "NOAH", "SJSK",
}

// shortSerialPrefixes are labels whose short and padded serials are two
// works (MCDV-24 and MCDV-024).
var shortSerialPrefixes = []string{"MCDV"}

// serialWidths are the labels padded to a width other than 3.
var serialWidths = map[string]int{"HEYZO": 4, "S2MCR": 2, "CW3D2DBD": 2}

const promoDomain = `(?:www\.)?[a-z0-9][a-z0-9-]{1,30}\.` +
	`(?:com|net|la|xyz|cc|me|top|vip|club|info|org|tv|app|co|pw|gg|cn)`

const mediaExtension = `\.(?:mp4|mkv|avi|wmv|mov|m4v|webm|ts|m2ts|mts|mpg|mpeg|flv|rm|rmvb|iso|strm)$`

var (
	reCodeStudio      = compile(`^[A-Z]{2,8}-\d{2,5}(?:[A-Z]{1,2})?$`, false)
	reCodeAmateur     = compile(`^\d{3}[A-Z]{2,8}-\d{2,5}(?:[A-Z]{1,2})?$`, false)
	reCodeDate        = compile(`^`+mmddyy+`[-_]\d{2,4}$`, false)
	reKirariCode      = compile(`^`+kirariBody+`$`, true)
	reDigitLabelText  = compile(`^(`+digitLabelPattern+`)[-_. ]?(\d{2,5})$`, true)
	reDigitLabelCode  = compile(`^`+digitLabelPattern+`-\d{2,5}$`, false)
	reTokyoHotBody    = compile(`^(?:([nk])(\d{3,5})|red[-_]?(\d{2,4}))$`, true)
	reTokyoHotSite    = compile(`(?i)(?<![a-z0-9])`+tokyoHotSiteToken+`(?![a-z0-9])`, false)
	reTokyoHotPrefix  = compile(`(?i)^`+tokyoHotSiteToken+`[-_. ]*`, false)
	reTokyoHotHead    = compile(`^(?:[nk]\d{4}|red[-_]\d{3})(?![0-9])`, true)
	reTokyoHotInline  = compile(`(?<![a-z0-9])((?:[nk]\d{3,5}|red[-_]?\d{2,4}))(?![a-z0-9])`, true)
	reDatedCompact    = compile(`^`+mmddyy+`\d{2,4}$`, false)
	reMakerPrefixed   = compile(`^(\d{3})([A-Z]{2,8})-(\d{2,5})$`, false)
	reReleaseID       = compile(`^(\d{1,4})?([A-Z]{2,8})(0*\d{1,5})([A-Z]{0,2})$`, false)
	reDMMLabelPrefix  = compile(`^H_(?=\d)`, false)
	reMediaExtension  = compile(mediaExtension, true)
	rePromoDomain     = compile(promoDomain, true)
	reAssetExtension  = compile(`(?:`+mediaExtension+`|\.(?:jpg|jpeg|png|webp|gif|bmp)$)`, true)
	reWesternDate     = compile(`^([A-Za-z][A-Za-z0-9]{1,23})\.(\d{4}|\d{2})\.(0[1-9]|1[0-2])\.(0[1-9]|[12]\d|3[01])(?![0-9])`, false)
	reWesternTokenSep = compile(`[\s_@\[\]【】()（）]+`, false)
	reFC2ID           = compile(`^(?:FC2(?:[-_. ]?PPV)?[-_. ]?|FC[-_])(\d{5,})$`, true)
	reKoreanMIBCode   = compile(`^([A-Z]{2,4})-\d+$`, false)
	reNonAlnumLower   = compile(`[^a-z0-9]`, false)
	reCompactShape    = compile(`([a-z]+)(\d+)`, false)
	reNonLetter       = compile(`[^A-Za-z]`, false)
	reFiveDigits      = compile(`(\d{5,})`, false)
	reCodeShape       = compile(`(\d{3})?([A-Z]+)-?(\d+)([A-Z]{0,2})`, false)
	reIdentitySep     = compile(`[\s._\-]+`, false)
	reIdentityLabel   = compile(`(\d{1,4})?(`+digitLabelPattern+`)(\d{2,5})`, false)
	reDateSep         = compile(`[-_]`, false)
)

const tokyoHotSiteToken = `tokyo[-_. ]?hot`

func compactLabel(value string) string {
	text := reNonAlnumLower.Sub(strings.ToLower(value), "", 0)
	if shape := reCompactShape.Full(text); shape.ok() {
		return shape.group(1) + number(shape.group(2))
	}
	return text
}

// IsRepostSiteLabel reports whether value is a reposting site's watermark
// (a whole domain, or a listed label in any padding) rather than a code.
func IsRepostSiteLabel(value string) bool {
	text := strip(value)
	if text == "" {
		return false
	}
	if rePromoDomain.Full(text).ok() {
		return true
	}
	return slices.Contains(repostSiteLabels, compactLabel(text))
}

// TokyoHotCode returns a Tokyo-Hot number in its canonical lowercase form
// (n0762, red-123), the site's name before it allowed, or "".
func TokyoHotCode(value string) string {
	shape := reTokyoHotBody.Match(reTokyoHotPrefix.Sub(strip(value), "", 0))
	if !shape.ok() {
		return ""
	}
	if red := shape.group(3); red != "" {
		return "red-" + pad(red, 3)
	}
	return strings.ToLower(shape.group(1)) + pad(shape.group(2), 4)
}

// IsStopword reports whether value's letters only name a kind of file
// (IMG, VID, PART …), never a label.
func IsStopword(value string) bool {
	return slices.Contains(codeBodyStopwords, strings.ToUpper(reNonLetter.Sub(value, "", 0)))
}

// WesternIdentity returns a Western release's identity, its series and
// release date (DORCELCLUB.2024-12-02), or "" for other names.
func WesternIdentity(value string) string {
	stem := reAssetExtension.Sub(strip(value), "", 0)
	for _, token := range reWesternTokenSep.Split(stem) {
		shape := reWesternDate.Match(token)
		if !shape.ok() {
			continue
		}
		year := shape.group(2)
		if len(year) == 2 {
			if smallInt(year) < 70 {
				year = "20" + year
			} else {
				year = "19" + year
			}
		}
		return strings.ToUpper(shape.group(1)) + "." + year + "-" + shape.group(3) + "-" + shape.group(4)
	}
	return ""
}

// Normalize returns a code's canonical display form: upper case, a hyphen
// between letters and serial, the serial padded. Date codes keep their
// separator, Tokyo-Hot is lowercase, every FC2 form is FC2-PPV-<number>,
// and a reposting site's watermark is returned as it is.
func Normalize(code string) string {
	raw := strip(strings.ToUpper(code))
	if tokyo := TokyoHotCode(raw); tokyo != "" {
		return tokyo
	}
	if reCodeDate.Match(raw).ok() {
		return raw
	}
	value := strip(strings.ReplaceAll(strings.ReplaceAll(raw, "_", "-"), " ", "-"))
	if value == "" {
		return ""
	}
	if IsRepostSiteLabel(value) {
		return value
	}
	if strings.HasPrefix(value, "FC2") {
		if digits := reFiveDigits.Search(value); digits.ok() {
			return "FC2-PPV-" + digits.group(1)
		}
		return value
	}
	if short := reFC2ID.Match(value); short.ok() {
		return "FC2-PPV-" + short.group(1)
	}
	if label := reDigitLabelText.Full(value); label.ok() {
		return label.group(1) + "-" + codeSerial(label.group(1), label.group(2))
	}
	shape := reCodeShape.Full(value)
	if !shape.ok() {
		return value
	}
	letters := shape.group(2)
	return shape.group(1) + letters + "-" + codeSerial(letters, shape.group(3)) + shape.group(4)
}

func keepsWidth(letters, digits string) bool {
	return utf8.RuneCountInString(digits) < 3 && slices.Contains(shortSerialPrefixes, strings.ToUpper(letters))
}

// codeSerial pads a serial to 3 digits, or its label's width; the short
// serials of shortSerialPrefixes stay as written.
func codeSerial(letters, digits string) string {
	if keepsWidth(letters, digits) {
		return digits
	}
	width, ok := serialWidths[strings.ToUpper(letters)]
	if !ok {
		width = 3
	}
	return pad(digits, width)
}

// codeSerialPattern matches a serial in any padding codeSerial accepts.
func codeSerialPattern(letters, digits string) string {
	if keepsWidth(letters, digits) {
		return digits
	}
	n := number(digits)
	least := 0
	if slices.Contains(shortSerialPrefixes, strings.ToUpper(letters)) {
		least = max(0, 3-len(n))
	}
	return "0{" + itoa(least) + ",}" + n
}

func itoa(n int) string { return strconv.Itoa(n) }

// smallInt is Python's int() for a short run of digits.
func smallInt(digits string) int {
	n := 0
	for _, r := range digits {
		n = n*10 + digitValue(r)
	}
	return n
}

// IsCode reports whether code has the shape of a code as written, its
// separator kept.
func IsCode(code string) bool {
	value := strip(strings.ToUpper(code))
	if value == "" || IsRepostSiteLabel(value) || IsStopword(value) {
		return false
	}
	if strings.HasPrefix(value, "MKBD-") || strings.HasPrefix(value, "MKD-") {
		return reKirariCode.Full(value).ok()
	}
	if strings.HasPrefix(value, "FC2") {
		return reFiveDigits.Search(value).ok()
	}
	return reCodeStudio.Match(value).ok() ||
		reCodeAmateur.Match(value).ok() ||
		reCodeDate.Match(value).ok() ||
		reKirariCode.Match(value).ok() ||
		reDigitLabelCode.Match(value).ok() ||
		TokyoHotCode(value) != ""
}

// IsKoreanMIB reports whether code is Korean MIB's, by its prefix.
func IsKoreanMIB(code string) bool {
	shape := reKoreanMIBCode.Match(Normalize(code))
	return shape.ok() && slices.Contains(koreanMIBPrefixes, shape.group(1))
}

// queryVariants are the forms a code is searched by, the canonical one
// first. They are search terms, not identities.
func queryVariants(code string) []string {
	primary := Normalize(code)
	if primary == "" {
		return nil
	}
	if strings.HasPrefix(primary, "FC2") {
		return []string{primary}
	}
	if prefixed := reMakerPrefixed.Full(primary); prefixed.ok() {
		return []string{primary, prefixed.group(2) + "-" + prefixed.group(3)}
	}
	if reCodeStudio.Match(primary).ok() {
		letters, _, _ := strings.Cut(primary, "-")
		if prefix, ok := makerNumberPrefix[letters]; ok {
			return []string{primary, prefix + primary}
		}
	}
	return []string{primary}
}

// WithoutStorePrefix drops a shop's prefix: 107STZY-019 is STZY-019.
func WithoutStorePrefix(code string) string {
	primary := Normalize(code)
	if prefixed := reMakerPrefixed.Full(primary); prefixed.ok() &&
		slices.Contains(storePrefixes, [2]string{prefixed.group(1), prefixed.group(2)}) {
		return prefixed.group(2) + "-" + prefixed.group(3)
	}
	return primary
}

// Identity returns the identity of a work that a code or a source's ID
// names, the code key: digit prefixes are kept except the verified aliases
// and DMM's h_, and unknown shapes equal only themselves.
func Identity(code string) string {
	return identity(strip(strings.ToUpper(code)))
}

func identity(code string) string {
	raw := reDMMLabelPrefix.Sub(code, "", 0)
	if tokyo := TokyoHotCode(raw); tokyo != "" {
		return tokyo
	}
	if reCodeDate.Match(raw).ok() {
		return raw
	}
	if western := WesternIdentity(raw); western != "" {
		return western
	}
	value := reIdentitySep.Sub(raw, "", 0)
	if value == "" {
		return ""
	}
	if strings.HasPrefix(value, "FC2") {
		if digits := reFiveDigits.Search(value[3:]); digits.ok() {
			return "FC2-" + number(digits.group(1))
		}
		return value
	}
	if reDatedCompact.Full(value).ok() {
		return value
	}
	if label := reIdentityLabel.Full(value); label.ok() {
		return label.group(1) + label.group(2) + "-" + codeSerial(label.group(2), label.group(3))
	}
	if shape := reReleaseID.Full(value); shape.ok() {
		prefix, letters, serial, suffix := shape.group(1), shape.group(2), shape.group(3), shape.group(4)
		if prefix == "49" && letters == "HA" && suffix == "R" {
			suffix = ""
		}
		if slices.Contains(releasePrefixAliases, [2]string{prefix, letters}) || strings.HasPrefix(code, "H_") {
			prefix = ""
		}
		return prefix + letters + "-" + codeSerial(letters, serial) + suffix
	}
	return value
}

// SameRelease reports whether two codes or source IDs name one work.
// Empty values are never the same.
func SameRelease(left, right string) bool {
	first, second := Identity(left), Identity(right)
	if first == "" || second == "" {
		return false
	}
	if first == second {
		return true
	}
	// A compact date code names no maker, so either separator matches it.
	compact := ""
	for _, value := range []string{first, second} {
		if reDatedCompact.Full(value).ok() {
			compact = value
			break
		}
	}
	if compact != "" {
		dated := second
		if second == compact {
			dated = first
		}
		if reCodeDate.Match(dated).ok() && reDateSep.Sub(dated, "", 0) == compact {
			return true
		}
	}
	// FC2's sources give bare numbers, which match only an FC2 code.
	fc2 := ""
	for _, value := range []string{first, second} {
		if strings.HasPrefix(value, "FC2-") {
			fc2 = value
			break
		}
	}
	other := second
	if second == fc2 {
		other = first
	}
	return fc2 != "" && isDigits(other) && fc2 == "FC2-"+number(other)
}

func isAmateurCode(code string) bool {
	return reCodeAmateur.Match(strip(strings.ToUpper(code))).ok()
}
