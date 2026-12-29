package music

import (
	"context"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/mavioai/mavio/libs/core"
)

// Common Traditional -> Simplified Chinese character folding table for music
// titles and artist names so cross-platform matching aligns HK/TW and Mainland
// metadata (e.g. 周杰倫 == 周杰伦, 鄧紫棋 == 邓紫棋, 喜歡你 == 喜欢你).
var tradToSimp = strings.NewReplacer(
	"臺", "台", "愛", "爱", "夢", "梦", "聽", "听", "說", "说", "雲", "云",
	"風", "风", "華", "华", "國", "国", "樂", "乐", "戀", "恋", "時", "时",
	"開", "开", "門", "门", "書", "书", "長", "长", "飛", "飞", "電", "电",
	"車", "车", "聲", "声", "動", "动", "無", "无", "與", "与", "為", "为",
	"裡", "里", "來", "来", "後", "后", "見", "见", "過", "过", "還", "还",
	"這", "这", "個", "个", "們", "们", "從", "从", "當", "当", "發", "发",
	"對", "对", "點", "点", "會", "会", "讓", "让", "離", "离", "別", "别",
	"舊", "旧", "歲", "岁", "經", "经", "記", "记", "憶", "忆", "藍", "蓝",
	"紅", "红", "葉", "叶", "陽", "阳", "陰", "阴", "魚", "鱼", "鳥", "鸟",
	"龍", "龙", "鳳", "凤", "傑", "杰", "倫", "伦", "陳", "陈", "張", "张",
	"劉", "刘", "鄧", "邓", "謝", "谢", "許", "许", "楊", "杨", "趙", "赵",
	"黃", "黄", "孫", "孙", "馬", "马", "羅", "罗", "鄭", "郑", "韓", "韩",
	"馮", "冯", "蘇", "苏", "盧", "卢", "蔣", "蒋", "鐘", "钟", "譚", "谭",
	"蕭", "萧", "韋", "韦", "範", "范", "齊", "齐", "魯", "鲁", "顏", "颜",
	"賴", "赖", "龔", "龚", "龐", "庞", "歡", "欢", "淚", "泪", "傷", "伤",
	" heart", " heart", "寫", "写", "給", "给", "妳", "你", "誰", "谁",
	"總", "总", "關", "关", "於", "于", "雙", "双", "萬", "万", "億", "亿",
	"變", "变", "難", "难", "遠", "远", "邊", "边", "間", "间", "問", "问",
	"題", "题", "頭", "头", "臉", "脸", "眼", "眼", "錯", "错", "對", "对",
	"實", "实", "際", "际", "樣", "样", "氣", "气", "體", "体", "親", "亲",
	"節", "节", "點", "点", "靜", "静", "輕", "轻", "響", "响", "獨", "独",
)

// VersionTag extracts a normalized track variant tag ("live", "remix",
// "instrumental", "acoustic", "demo", "dj") when present in title, or "" for
// standard studio recordings.
func VersionTag(title string) string {
	low := strings.ToLower(tradToSimp.Replace(strings.TrimSpace(title)))
	switch {
	case strings.Contains(low, "伴奏"),
		strings.Contains(low, "纯音乐"),
		strings.Contains(low, "instrumental"),
		strings.Contains(low, "karaoke"),
		strings.Contains(low, "off vocal"):
		return "instrumental"
	case strings.Contains(low, "(live"),
		strings.Contains(low, "（live"),
		strings.Contains(low, " live"),
		strings.Contains(low, "现场"),
		strings.Contains(low, "演唱会"):
		return "live"
	case strings.Contains(low, "remix"),
		strings.Contains(low, "混音"):
		return "remix"
	case strings.Contains(low, "dj版"),
		strings.Contains(low, "dj "):
		return "dj"
	case strings.Contains(low, "acoustic"),
		strings.Contains(low, "不插电"):
		return "acoustic"
	case strings.Contains(low, "demo"):
		return "demo"
	default:
		return ""
	}
}

// FirstArtist extracts the primary artist name from multi-artist strings.
func FirstArtist(s string) string {
	for _, sep := range []string{" / ", "/", ",", "、", " & ", " feat. ", " ft. "} {
		if head, _, ok := strings.Cut(s, sep); ok {
			return strings.TrimSpace(head)
		}
	}
	return strings.TrimSpace(s)
}

// NormalizeKey produces a canonical comparison key for a title or artist:
// folds Traditional/Simplified Chinese, lowercases, strips trailing parenthetical
// suffixes, and collapses punctuation/whitespace.
func NormalizeKey(s string) string {
	s = strings.ToLower(tradToSimp.Replace(strings.TrimSpace(s)))
	if idx := strings.IndexAny(s, "（([【"); idx > 0 {
		s = strings.TrimSpace(s[:idx])
	}
	var b strings.Builder
	b.Grow(len(s))
	lastSpace := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(r)
			lastSpace = false
		} else if !lastSpace && b.Len() > 0 {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

// ScoreTrackMatch scores how well a candidate track matches the requested
// (title, artist, durationMs), accounting for Traditional/Simplified folding,
// variant tag agreement (Live/Remix/Instrumental), and duration tolerance.
func ScoreTrackMatch(
	candTitle, candArtist string,
	candDurMs int64,
	candUnavailable bool,
	wantTitle, wantArtist string,
	wantDurMs int64,
) int {
	score := 0
	if !candUnavailable {
		score += 20
	}
	wt := NormalizeKey(wantTitle)
	wa := NormalizeKey(FirstArtist(wantArtist))
	tt := NormalizeKey(candTitle)
	ta := NormalizeKey(FirstArtist(candArtist))

	if wt != "" && tt == wt {
		score += 50
	} else if wt != "" && tt != "" && (strings.Contains(tt, wt) || strings.Contains(wt, tt)) {
		score += 24
	}
	if wa != "" && ta == wa {
		score += 35
	} else if wa != "" && ta != "" && (strings.Contains(ta, wa) || strings.Contains(wa, ta)) {
		score += 16
	}

	// Penalize studio <-> live/instrumental/remix mismatches.
	wv := VersionTag(wantTitle)
	cv := VersionTag(candTitle)
	if wv == cv {
		if wv != "" {
			score += 15
		}
	} else {
		score -= 40
	}

	if wantDurMs > 0 && candDurMs > 0 {
		diff := candDurMs - wantDurMs
		if diff < 0 {
			diff = -diff
		}
		switch {
		case diff <= 3000:
			score += 20
		case diff <= 8000:
			score += 8
		case diff > 20000:
			score -= 25
		}
	}
	return score
}

// indexedTrack is a lightweight in-memory projection of a real (non-virtual)
// local/cloud track used for O(1) canonical lookups across large libraries.
type indexedTrack struct {
	ID         core.ID
	LibraryID  core.ID
	ISRC       string
	NormTitle  string
	NormArtist string
	Variant    string
	DurationMs int64
}

// LibraryMatcher maintains a short-TTL in-memory canonical index over all real
// (non-virtual) tracks in the server's Music libraries so ResolveOnlineTrack,
// Search, Charts, and ArchiveOnlineMusic match in O(1) without per-request full
// table scans, even for libraries larger than 2,000 tracks.
type LibraryMatcher struct {
	store core.Store
	ttl   time.Duration

	mu        sync.RWMutex
	expiresAt time.Time
	byISRC    map[string][]indexedTrack
	byTA      map[string][]indexedTrack // normTitle + "|" + normArtist
	byTitle   map[string][]indexedTrack // normTitle
}

// NewLibraryMatcher returns a LibraryMatcher backed by store.
func NewLibraryMatcher(store core.Store) *LibraryMatcher {
	return &LibraryMatcher{
		store: store,
		ttl:   30 * time.Second,
	}
}

// Invalidate drops the cached track index so the next lookup refreshes from
// store immediately (called after archival or library modifications).
func (m *LibraryMatcher) Invalidate() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.expiresAt = time.Time{}
	m.mu.Unlock()
}

// MatchTrack looks up the best matching non-virtual local/cloud track ID that
// u is allowed to access, checking ISRC first, then canonical (title, artist,
// variant, duration).
func (m *LibraryMatcher) MatchTrack(ctx context.Context, u *core.User, isrc, title, artist string, durationMs int64) string {
	if m == nil || m.store == nil || u == nil {
		return ""
	}
	if err := m.ensureIndex(ctx); err != nil {
		return ""
	}
	access := u.EffectiveAccess()
	allowed := func(libID core.ID) bool {
		if access.Libraries == nil {
			return true
		}
		for _, id := range access.Libraries {
			if id == libID {
				return true
			}
		}
		return false
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	if cleanISRC := strings.ToUpper(strings.TrimSpace(isrc)); cleanISRC != "" {
		for _, cand := range m.byISRC[cleanISRC] {
			if allowed(cand.LibraryID) {
				return cand.ID.String()
			}
		}
	}

	nt := NormalizeKey(title)
	if nt == "" {
		return ""
	}
	na := NormalizeKey(FirstArtist(artist))
	wantVar := VersionTag(title)

	pickBest := func(cands []indexedTrack) string {
		bestScore := -1000
		var bestID string
		for _, cand := range cands {
			if !allowed(cand.LibraryID) {
				continue
			}
			sc := 0
			if cand.Variant == wantVar {
				sc += 30
			} else {
				sc -= 40
			}
			if durationMs > 0 && cand.DurationMs > 0 {
				diff := cand.DurationMs - durationMs
				if diff < 0 {
					diff = -diff
				}
				if diff <= 3000 {
					sc += 20
				} else if diff > 20000 {
					sc -= 25
				}
			}
			if sc > bestScore {
				bestScore = sc
				bestID = cand.ID.String()
			}
		}
		if bestScore < 0 {
			return ""
		}
		return bestID
	}

	if na != "" {
		if id := pickBest(m.byTA[nt+"|"+na]); id != "" {
			return id
		}
	}
	return ""
}

func (m *LibraryMatcher) ensureIndex(ctx context.Context) error {
	now := time.Now()
	m.mu.RLock()
	fresh := now.Before(m.expiresAt)
	m.mu.RUnlock()
	if fresh {
		return nil
	}

	libs, err := m.store.Libraries().List(ctx)
	if err != nil {
		return err
	}
	var musicLibIDs []core.ID
	for _, l := range libs {
		if l.Kind == core.LibraryMusic {
			musicLibIDs = append(musicLibIDs, l.ID)
		}
	}

	byISRC := make(map[string][]indexedTrack)
	byTA := make(map[string][]indexedTrack)
	byTitle := make(map[string][]indexedTrack)

	if len(musicLibIDs) > 0 {
		const pageSize = core.MaxPageSize
		for offset := 0; offset < 50_000; offset += pageSize {
			page, qerr := m.store.Items().Query(ctx, core.ItemQuery{
				Kinds:      []core.ItemKind{core.KindTrack},
				LibraryIDs: musicLibIDs,
				Limit:      pageSize,
				Offset:     offset,
			})
			if qerr != nil {
				return qerr
			}
			for _, it := range page.Items {
				if it.Virtual {
					continue
				}
				nt := NormalizeKey(it.Name)
				if nt == "" {
					continue
				}
				var na string
				if len(it.Artists) > 0 {
					na = NormalizeKey(FirstArtist(it.Artists[0]))
				}
				isrc := strings.ToUpper(strings.TrimSpace(it.ISRC))
				if isrc == "" && it.ExternalIDs != nil {
					isrc = strings.ToUpper(strings.TrimSpace(it.ExternalIDs[core.ProviderISRC]))
				}
				rec := indexedTrack{
					ID:         it.ID,
					LibraryID:  it.LibraryID,
					ISRC:       isrc,
					NormTitle:  nt,
					NormArtist: na,
					Variant:    VersionTag(it.Name),
					DurationMs: it.Runtime.Milliseconds(),
				}
				if isrc != "" {
					byISRC[isrc] = append(byISRC[isrc], rec)
				}
				if na != "" {
					k := nt + "|" + na
					byTA[k] = append(byTA[k], rec)
				}
				byTitle[nt] = append(byTitle[nt], rec)
			}
			if len(page.Items) < pageSize {
				break
			}
		}
	}

	m.mu.Lock()
	m.byISRC = byISRC
	m.byTA = byTA
	m.byTitle = byTitle
	m.expiresAt = now.Add(m.ttl)
	m.mu.Unlock()
	return nil
}
