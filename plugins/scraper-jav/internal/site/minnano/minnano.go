// Package minnano reads minnano-av.com's actresses, as Peach's minnano_av:
// a people source, not a source of works. Its search, its profile table,
// and its agencies' rosters are read.
//
// Only a redirect or a single person is trusted: the search either lands
// on the one actress's page (actressNNN.html) or stays on the search page,
// whose body links many actresses ("related" ones among them); only its
// table of results counts, and a person is one ID however many of her
// names it lists. The profile table (`act-profile`) is read cell by cell;
// works and comments elsewhere on the page are not hers. An agency's
// roster is read from the page's JSON-LD, whose names are the names (the
// anchors' text appends 女優情報), and pages follow <link rel="next">.
package minnano

import (
	"context"
	"encoding/json"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/site/seesaa"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// Config is the site's configuration; Peach asks it at 3 seconds between
// requests.
var Config = source.Config{Name: "minnano", Label: "みんなのAV.com", BaseURL: "https://www.minnano-av.com", Stage: source.StageCommunity, Interval: 3 * time.Second}

// Home is the site's root.
const Home = "https://www.minnano-av.com/"

const search = Home + "search_result.php?search_scope=actress&search_word="

// The profile table's labels (Peach's source_page_words.MINNANO_FIELDS).
const (
	labelAliases    = "別名"
	labelBirthDate  = "生年月日"
	labelSizes      = "サイズ"
	labelBloodType  = "血液型"
	labelBirthplace = "出身地"
	labelHobbies    = "趣味・特技"
	labelActive     = "AV出演期間"
	labelDebut      = "デビュー作品"
	labelBlog       = "ブログ"
	labelSite       = "公式サイト"
	labelTags       = "タグ"
	labelProduction = "所属事務所"
	// RawName is the key of the page's main name in Profile.Raw; it is not
	// in the table.
	RawName = "名前"
	// noteSuffix ends a note (舞ワイフ名義); remarkNote starts a cell that
	// is a remark, not names.
	noteSuffix = "名義"
	remarkNote = "注"
)

// formerNotes say a name is her former one, not a channel's.
var formerNotes = []string{"旧名", "旧名義", "旧芸名", "旧"}

var (
	actressPage = regexp.MustCompile(`/actress(\d+)\.html`)
	field       = regexp.MustCompile(`(?s)<td[^>]*>\s*<span[^>]*>(.*?)</span>(.*?)</td>`)
	href        = regexp.MustCompile(`href=["']([^"']+)["']`)
	production  = regexp.MustCompile(`(?s)href=["'][^"']*production=(\d+)[^"']*["'][^>]*>(.*?)</a>`)
	ldJSON      = regexp.MustCompile(`(?is)<script[^>]+type=["']application/ld\+json["'][^>]*>(.*?)</script>`)
	next        = regexp.MustCompile(`(?i)<link[^>]+rel=["']next["'][^>]+href=["']([^"']+)["']`)
	canonical   = regexp.MustCompile(`(?i)<link[^>]+rel=["']canonical["'][^>]+href=["']([^"']+)["']`)
	h1          = regexp.MustCompile(`(?s)<h1[^>]*>(.*?)</h1>`)
	span        = regexp.MustCompile(`(?s)<span[^>]*>.*?</span>`)
	spanInner   = regexp.MustCompile(`(?s)<span[^>]*>(.*?)</span>`)
	actProfile  = regexp.MustCompile(`(?s)<div[^>]+class=["']act-profile["'][^>]*>(.*?)</table>`)
	resultTable = regexp.MustCompile(`(?s)<table[^>]+class=["']tbllist actress["'][^>]*>(.*?)</table>`)
	resultName  = regexp.MustCompile(`(?s)<h2[^>]+class=["']ttl["'][^>]*>\s*<a[^>]+href=["'][^"']*actress(\d+)\.html["'][^>]*>(.*?)</a>`)
	tag         = regexp.MustCompile(`<[^>]+>`)
	spaces      = regexp.MustCompile(`\s+`)

	date         = regexp.MustCompile(`(\d{4})\s*年\s*(\d{1,2})\s*月\s*(\d{1,2})\s*日`)
	period       = regexp.MustCompile(`(\d{4})\s*年?\s*[-－~〜～]\s*(?:(\d{4})\s*年?)?`)
	size         = regexp.MustCompile(`([TBWH])\s*(\d{2,3})(?:\s*[(（]\s*([A-Z]{1,2})\s*カップ\s*[)）])?`)
	blood        = regexp.MustCompile(`^(AB|A|B|O)\s*型$`)
	trailingNote = regexp.MustCompile(`[（(][^（()）]*[）)]\s*$`)
	anchorText   = regexp.MustCompile(`(?s)<a[^>]*>(.*?)</a>`)
	paren        = regexp.MustCompile(`[（(【]([^（()）【】]*)[）)】]`)
	kanaReading  = regexp.MustCompile(`^[぀-ゟ゠-ヿ\s]*$`)
	brackets     = regexp.MustCompile(`[（(【\[][^（()）【】\[\]]*[）)】\]]`)
)

// Site is minnano-av.com.
type Site struct{}

// New returns the site.
func New() Site { return Site{} }

// Config returns the site's configuration.
func (Site) Config() source.Config { return Config }

// SearchURL is the search of an actress's name, encoded in UTF-8.
func SearchURL(name string) string { return search + url.QueryEscape(name) }

// ActressURL is an actress's page.
func ActressURL(id string) string { return Home + "actress" + id + ".html" }

// RosterURL is an agency's roster page; the first carries no page=, as
// the site's canonical.
func RosterURL(production string, page int) string {
	tail := ""
	if page > 1 {
		tail = "&page=" + strconv.Itoa(page)
	}
	return Home + "actress_list.php?production=" + production + tail
}

// Actress returns the profile of the actress the name finds: the page the
// search lands on, or the one person its results list under the name. A
// Failure of ReasonNotFound when it finds no one, or several.
func (Site) Actress(ctx context.Context, s *source.Session, name string) (*Profile, error) {
	p, err := s.Get(ctx, Config, SearchURL(name), nil)
	if err != nil {
		return nil, err
	}
	if PageActressID(p.Text()) == "" {
		var ids []string
		for _, h := range SearchHits(p.Text()) {
			if matchKey(clean(h.Shown)) == matchKey(name) && !slices.Contains(ids, h.ID) {
				ids = append(ids, h.ID)
			}
		}
		switch len(ids) {
		case 0:
			return nil, source.Fail(source.ReasonNotFound, "minnano-av has no actress %s", name)
		case 1:
		default:
			return nil, source.Fail(source.ReasonNotFound, "minnano-av has %d actresses named %s", len(ids), name)
		}
		if p, err = s.Get(ctx, Config, ActressURL(ids[0]), nil); err != nil {
			return nil, err
		}
	}
	prof := ParseProfile(p.Text())
	if prof == nil {
		return nil, source.Fail(source.ReasonParse, "%s is not an actress's page", p.URL)
	}
	return prof, nil
}

// ActressID is the actress's ID in a page's address, empty when it is not
// an actress's page.
func ActressID(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	if m := actressPage.FindStringSubmatch(u.Path); m != nil {
		return m[1]
	}
	return ""
}

// PageActressID is the ID an actress's page gives itself in its
// canonical link, empty when it is not one: the search's address does not
// say whose page it landed on.
func PageActressID(page string) string {
	if m := canonical.FindStringSubmatch(page); m != nil {
		return ActressID(m[1])
	}
	return ""
}

// text is a fragment's text: tags removed, entities unescaped, white
// space collapsed.
func text(fragment string) string { return source.StripTags(fragment) }

func stripLabel(fragment string) string { return strings.TrimSpace(tag.ReplaceAllString(fragment, "")) }

// ProfileFields are the profile table's links off the site, by label. The
// site's own links (actress_list.php?blood_type=A) are searches, not hers.
func ProfileFields(page string) map[string][]string {
	found := map[string][]string{}
	for _, m := range field.FindAllStringSubmatch(page, -1) {
		label := stripLabel(m[1])
		for _, h := range href.FindAllStringSubmatch(m[2], -1) {
			if external(h[1]) {
				found[label] = append(found[label], h[1])
			}
		}
	}
	return found
}

func external(address string) bool {
	u, err := url.Parse(address)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https")
}

// ProfileText is a profile cell's text, at most 80 characters.
func ProfileText(page, label string) string {
	for _, m := range field.FindAllStringSubmatch(page, -1) {
		if stripLabel(m[1]) == label {
			t := []rune(strings.TrimSpace(spaces.ReplaceAllString(tag.ReplaceAllString(m[2], " "), " ")))
			return string(t[:min(len(t), 80)])
		}
	}
	return ""
}

// Hit is a row of the search's results.
type Hit struct {
	ID string
	// Shown is the name the row shows.
	Shown string
}

// SearchHits are the rows of the search's results table, in order. One
// actress may have several rows, one per name.
func SearchHits(page string) []Hit {
	t := resultTable.FindStringSubmatch(page)
	if t == nil {
		return nil
	}
	var out []Hit
	for _, m := range resultName.FindAllStringSubmatch(t[1], -1) {
		out = append(out, Hit{ID: m[1], Shown: text(m[2])})
	}
	return out
}

// ProfileNames are an actress's page's main name, the <h1> without its
// reading, and the raw text of every 別名 row of the profile table; empty
// when the page is not an actress's.
func ProfileNames(page string) (string, []string) {
	if PageActressID(page) == "" {
		return "", nil
	}
	main := ""
	if m := h1.FindStringSubmatch(page); m != nil {
		main = text(span.ReplaceAllString(m[1], ""))
	}
	var aliases []string
	for _, m := range profileCells(page) {
		if text(m[1]) == labelAliases {
			if a := text(m[2]); a != "" {
				aliases = append(aliases, a)
			}
		}
	}
	return main, aliases
}

func profileCells(page string) [][]string {
	block := actProfile.FindStringSubmatch(page)
	if block == nil {
		return nil
	}
	return field.FindAllStringSubmatch(block[1], -1)
}

// Profile is an actress's profile; a field the page does not give, or
// gives in a form not understood, is empty.
type Profile struct {
	// ID is the actress's ID on the site.
	ID  string
	URL string
	// Name is the main name; Kana and Romaji its reading.
	Name, Kana, Romaji string
	// Aliases are the writings of the 別名 rows, readings and notes
	// removed; Names the same with them.
	Aliases []string
	Names   []Name
	// Birthday is an ISO 8601 date.
	Birthday string
	// Height and the measurements are in centimeters.
	Height, Bust, Waist, Hip int
	Cup                      string
	BloodType                string
	Birthplace, Hobbies      string
	// DebutYear is the first year of the career, ActiveUntil the last,
	// 0 while she is active.
	DebutYear, ActiveUntil int
	// Debut is the debut work's title, DebutDate its ISO 8601 date.
	Debut, DebutDate string
	Blog, Site       string
	Tags             []string
	// Production is the agency as the site writes it and ProductionID its
	// ID on the site, the entry to its roster.
	Production, ProductionID string
	// Raw is every cell's text by label, the main name under RawName;
	// RawAliases the 別名 rows'.
	Raw        map[string]string
	RawAliases []string
}

// ParseProfile reads an actress's page; nil when the page is not one.
func ParseProfile(page string) *Profile {
	id := PageActressID(page)
	if id == "" {
		return nil
	}
	p := &Profile{ID: id, URL: ActressURL(id), Raw: map[string]string{}, Tags: []string{}}
	heading := h1.FindStringSubmatch(page)
	if heading != nil {
		reading := ""
		if m := spanInner.FindStringSubmatch(heading[1]); m != nil {
			reading = text(m[1])
		}
		kana, romaji, _ := strings.Cut(reading, "/")
		p.Kana, p.Romaji = strings.TrimSpace(kana), strings.TrimSpace(romaji)
		p.Name = text(span.ReplaceAllString(heading[1], ""))
	}
	cells := map[string]string{}
	for _, m := range profileCells(page) {
		label, value := text(m[1]), m[2]
		if label == "" {
			continue
		}
		if label == labelAliases {
			p.RawAliases = append(p.RawAliases, text(value))
			continue
		}
		if _, ok := cells[label]; !ok {
			cells[label] = value
			p.Raw[label] = text(value)
		}
	}
	if p.Name != "" {
		p.Raw[RawName] = p.Name
	}
	for _, raw := range p.RawAliases {
		for _, n := range NameEntries(raw) {
			p.Names = append(p.Names, n)
			if !slices.Contains(p.Aliases, n.Name) {
				p.Aliases = append(p.Aliases, n.Name)
			}
		}
	}
	p.Birthday = isoDate(text(cells[labelBirthDate]))
	for _, m := range size.FindAllStringSubmatch(text(cells[labelSizes]), -1) {
		n, _ := strconv.Atoi(m[2])
		switch m[1] {
		case "T":
			p.Height = cmpOr(p.Height, n)
		case "B":
			p.Bust = cmpOr(p.Bust, n)
			if p.Cup == "" {
				p.Cup = m[3]
			}
		case "W":
			p.Waist = cmpOr(p.Waist, n)
		case "H":
			p.Hip = cmpOr(p.Hip, n)
		}
	}
	if m := blood.FindStringSubmatch(text(cells[labelBloodType])); m != nil {
		p.BloodType = m[1]
	}
	p.Birthplace = text(cells[labelBirthplace])
	p.Hobbies = text(cells[labelHobbies])
	latest := -1
	for _, m := range period.FindAllStringSubmatch(text(cells[labelActive]), -1) {
		year, _ := strconv.Atoi(m[1])
		if p.DebutYear == 0 || year < p.DebutYear {
			p.DebutYear = year
		}
		if year > latest {
			latest = year
			p.ActiveUntil, _ = strconv.Atoi(m[2])
		}
	}
	debut := text(cells[labelDebut])
	p.DebutDate = isoDate(debut)
	p.Debut = debut
	if p.DebutDate != "" {
		p.Debut = strings.TrimSpace(trailingNote.ReplaceAllString(debut, ""))
	}
	p.Blog = firstExternal(cells[labelBlog])
	p.Site = firstExternal(cells[labelSite])
	for _, m := range anchorText.FindAllStringSubmatch(cells[labelTags], -1) {
		if t := text(m[1]); t != "" {
			p.Tags = append(p.Tags, t)
		}
	}
	p.ProductionID, p.Production = ProductionRef(page)
	return p
}

func cmpOr(have, n int) int {
	if have != 0 {
		return have
	}
	return n
}

// isoDate is 2001年12月08日 as 2001-12-08; empty when the date is not
// whole or not a date.
func isoDate(s string) string {
	m := date.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	y, _ := strconv.Atoi(m[1])
	mo, _ := strconv.Atoi(m[2])
	d, _ := strconv.Atoi(m[3])
	t := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC)
	if t.Year() != y || int(t.Month()) != mo || t.Day() != d || y < 1 {
		return ""
	}
	return t.Format(time.DateOnly)
}

// firstExternal is a cell's first link off the site: its href, the text
// often being only http://.
func firstExternal(fragment string) string {
	for _, h := range href.FindAllStringSubmatch(fragment, -1) {
		if external(h[1]) {
			return h[1]
		}
	}
	return ""
}

// Name is a writing of a 別名 cell.
type Name struct {
	Name, Reading, Romaji string
	// Note is the channel or shop the name belongs to (舞ワイフ).
	Note string
}

func note(s string) string {
	n := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(spaces.ReplaceAllString(s, " ")), noteSuffix))
	if slices.Contains(formerNotes, n) {
		return ""
	}
	return n
}

// NameEntries splits a 別名 cell, `writing（note） （reading / romaji）`,
// into its writings, as Peach's name_entries. The bracket with a slash is
// the reading; the others are notes, which a cell's names before them
// share. A reading whose left half is not kana is a note (a shop the site
// put in the reading). A reading is kept only when the cell has one name.
// A cell that starts with (注) is a remark and has none.
func NameEntries(cell string) []Name {
	t := text(cell)
	groups := paren.FindAllStringSubmatchIndex(t, -1)
	inner := func(g []int) string { return t[g[2]:g[3]] }
	if len(groups) > 0 && groups[0][0] == 0 && strings.TrimSpace(inner(groups[0])) == remarkNote {
		return nil
	}
	readingAt := -1
	for i := len(groups) - 1; i >= 0; i-- {
		if strings.Contains(inner(groups[i]), "/") {
			readingAt = i
			break
		}
	}
	var reading, romaji, readingNote string
	if readingAt >= 0 {
		left, right, _ := strings.Cut(inner(groups[readingAt]), "/")
		romaji = strings.TrimSpace(right)
		if kanaReading.MatchString(left) {
			reading = spaces.ReplaceAllString(left, "")
		} else {
			readingNote = note(left)
		}
	}
	var entries []Name
	var pending []int
	cursor := 0
	for i := 0; i <= len(groups); i++ {
		end := len(t)
		if i < len(groups) {
			end = groups[i][0]
		}
		for _, n := range seesaa.SplitNames(t[cursor:end]) {
			entries = append(entries, Name{Name: n})
			pending = append(pending, len(entries)-1)
		}
		if i == len(groups) {
			break
		}
		cursor = groups[i][1]
		if i == readingAt {
			continue
		}
		n := note(inner(groups[i]))
		for _, e := range pending {
			entries[e].Note = n
		}
		pending = nil
	}
	if readingNote != "" {
		for i := range entries {
			if entries[i].Note == "" {
				entries[i].Note = readingNote
			}
		}
	}
	if len(entries) == 1 {
		entries[0].Reading, entries[0].Romaji = reading, romaji
	}
	return entries
}

// ProductionRef is the 所属事務所 cell's agency: its ID on the site, the
// only entry to its roster, and its name as the site writes it, to check
// the ID by. Empty when the cell has no link.
func ProductionRef(page string) (id, name string) {
	for _, m := range field.FindAllStringSubmatch(page, -1) {
		if stripLabel(m[1]) != labelProduction {
			continue
		}
		p := production.FindStringSubmatch(m[2])
		if p == nil {
			return "", ""
		}
		return p[1], strings.TrimSpace(spaces.ReplaceAllString(tag.ReplaceAllString(p[2], ""), " "))
	}
	return "", ""
}

// Member is an actress of a roster.
type Member struct{ Name, ID string }

// RosterPage reads a roster page: its actresses, the agency's headcount as
// the site declares it (numberOfItems, to reconcile a walk of the pages
// with), and the next page's address, empty on the last. The address is
// resolved against base, the site's root when empty.
func RosterPage(page, base string) (members []Member, total int, following string) {
	if base == "" {
		base = Home
	}
	for _, m := range ldJSON.FindAllStringSubmatch(page, -1) {
		var data any
		if json.Unmarshal([]byte(m[1]), &data) != nil {
			continue
		}
		nodes, ok := data.([]any)
		if !ok {
			nodes = []any{data}
		}
		for _, n := range nodes {
			node, ok := n.(map[string]any)
			if !ok || node["@type"] != "CollectionPage" {
				continue
			}
			listing, _ := node["mainEntity"].(map[string]any)
			total = max(total, count(listing["numberOfItems"]))
			items, _ := listing["itemListElement"].([]any)
			for _, it := range items {
				item, _ := it.(map[string]any)
				person, _ := item["item"].(map[string]any)
				name, _ := person["name"].(string)
				address, _ := person["url"].(string)
				if name = strings.TrimSpace(name); name != "" {
					members = append(members, Member{Name: name, ID: ActressID(address)})
				}
			}
		}
	}
	m := next.FindStringSubmatch(page)
	if m == nil {
		return members, total, ""
	}
	// The attribute's &amp; must be &: the site reads amp;page as nothing
	// and serves the first page again.
	b, err := url.Parse(base)
	if err != nil {
		return members, total, ""
	}
	ref, err := url.Parse(html.UnescapeString(m[1]))
	if err != nil {
		return members, total, ""
	}
	return members, total, b.ResolveReference(ref).String()
}

func count(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case string:
		i, _ := strconv.Atoi(n)
		return i
	}
	return 0
}

// clean is a name without its readings and notes in brackets.
func clean(raw string) string {
	t := raw
	for {
		s := brackets.ReplaceAllString(t, "")
		if s == t {
			break
		}
		t = s
	}
	return source.Clean(t)
}

// matchKey compares names: width, white space and case folded (Peach's
// name_key, without its folding of Japanese glyph variants).
func matchKey(name string) string {
	return strings.Join(strings.Fields(strings.ToLower(norm.NFKC.String(name))), "")
}
