package music

import (
	"context"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/sync/singleflight"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/naming"
)

// Common Traditional -> Simplified Chinese character folding table for music
// titles and artist names so cross-platform matching aligns HK/TW and Mainland
// metadata (e.g. 周杰倫 == 周杰伦, 鄧紫棋 == 邓紫棋, 浮誇 == 浮夸, 海闊天空 == 海阔天空).
var tradToSimp = strings.NewReplacer(
	"臺", "台", "愛", "爱", "夢", "梦", "聽", "听", "說", "说", "雲", "云",
	"風", "风", "華", "华", "國", "国", "樂", "乐", "戀", "恋", "時", "时",
	"開", "开", "門", "门", "書", "书", "長", "长", "飛", "飞", "電", "电",
	"車", "车", "聲", "声", "動", "动", "無", "无", "與", "与", "為", "为",
	"裡", "里", "裏", "里", "來", "来", "後", "后", "見", "见", "過", "过",
	"還", "还", "這", "这", "個", "个", "們", "们", "從", "从", "當", "当",
	"發", "发", "髮", "发", "對", "对", "點", "点", "會", "会", "讓", "让",
	"離", "离", "別", "别", "舊", "旧", "歲", "岁", "經", "经", "記", "记",
	"憶", "忆", "藍", "蓝", "紅", "红", "葉", "叶", "陽", "阳", "陰", "阴",
	"魚", "鱼", "鳥", "鸟", "龍", "龙", "鳳", "凤", "傑", "杰", "倫", "伦",
	"陳", "陈", "張", "张", "劉", "刘", "鄧", "邓", "謝", "谢", "許", "许",
	"楊", "杨", "趙", "赵", "黃", "黄", "孫", "孙", "馬", "马", "羅", "罗",
	"鄭", "郑", "韓", "韩", "馮", "冯", "蘇", "苏", "盧", "卢", "蔣", "蒋",
	"鐘", "钟", "譚", "谭", "蕭", "萧", "韋", "韦", "範", "范", "齊", "齐",
	"魯", "鲁", "顏", "颜", "賴", "赖", "龔", "龚", "龐", "庞", "歡", "欢",
	"淚", "泪", "傷", "伤", "寫", "写", "給", "给", "妳", "你", "誰", "谁",
	"總", "总", "關", "关", "於", "于", "雙", "双", "萬", "万", "億", "亿",
	"變", "变", "難", "难", "遠", "远", "邊", "边", "間", "间", "問", "问",
	"題", "题", "頭", "头", "臉", "脸", "錯", "错", "實", "实", "際", "际",
	"樣", "样", "氣", "气", "體", "体", "親", "亲", "節", "节", "靜", "静",
	"輕", "轻", "響", "响", "獨", "独", "誇", "夸", "轉", "转", "輝", "辉",
	"闊", "阔", "溫", "温", "曖", "暧", "強", "强", "語", "语", "粵", "粤",
	"終", "终", "願", "愿", "櫻", "樱", "盡", "尽", "遲", "迟", "選", "选",
	"擇", "择", "擁", "拥", "覺", "觉", "試", "试", "話", "话", "機", "机",
	"畫", "画", "詩", "诗", "詞", "词", "團", "团", "場", "场", "錄", "录",
	"輯", "辑", "紀", "纪", "純", "纯", "鋼", "钢", "線", "线", "結", "结",
	"緣", "缘", "燈", "灯", "煙", "烟", "號", "号", "碼", "码", "橋", "桥",
	"隻", "只", "條", "条", "頁", "页", "層", "层", "樓", "楼", "閉", "闭",
	"鏡", "镜", "寬", "宽", "淺", "浅", "涼", "凉", "熱", "热", "濕", "湿",
	"乾", "干", "滿", "满", "虛", "虚", "惡", "恶", "醜", "丑", "癡", "痴",
	"瘋", "疯", "聰", "聪", "綠", "绿", "銀", "银", "鐵", "铁", "銅", "铜",
	"鑽", "钻", "寶", "宝", "貝", "贝", "買", "买", "賣", "卖", "貴", "贵",
	"窮", "穷", "極", "极", "頂", "顶", "側", "侧", "內", "内", "鄰", "邻",
	"鄉", "乡", "鎮", "镇", "縣", "县", "區", "区", "島", "岛", "灣", "湾",
	"濱", "滨", "灘", "滩", "瀾", "澜", "濤", "涛", "湧", "涌", "滾", "滚",
	"燒", "烧", "爛", "烂", "燦", "灿", "閃", "闪", "霧", "雾", "凍", "冻",
	"曆", "历", "針", "针", "鍊", "链", "鎖", "锁", "鑰", "钥", "盤", "盘",
	"帶", "带", "網", "网", "絡", "络", "訊", "讯", "傳", "传", "遞", "递",
	"棄", "弃", "駐", "驻", "躍", "跃", "趕", "赶", "隱", "隐", "顯", "显",
	"現", "现", "視", "视", "觀", "观", "覽", "览", "聞", "闻", "講", "讲",
	"談", "谈", "論", "论", "議", "议", "評", "评", "讚", "赞", "罵", "骂",
	"責", "责", "訴", "诉", "應", "应", "諾", "诺", "請", "请", "換", "换",
	"決", "决", "斷", "断", "續", "续", "繼", "继", "載", "载", "運", "运",
	"搖", "摇", "擺", "摆", "撫", "抚", "牽", "牵", "舉", "举", "揚", "扬",
	"揮", "挥", "讀", "读", "唸", "念", "誦", "诵", "懷", "怀", "憐", "怜",
	"驗", "验", "練", "练", "習", "习", "學", "学", "師", "师", "輩", "辈",
	"侶", "侣", "敵", "敌", "戰", "战", "爭", "争", "勝", "胜", "敗", "败",
	"輸", "输", "贏", "赢", "榮", "荣", "譽", "誉", "恥", "耻", "罰", "罚",
	"賞", "赏", "獎", "奖", "勵", "励", "奮", "奋", "鬥", "斗", "堅", "坚",
	"軟", "软", "剛", "刚", "順", "顺", "險", "险", "複", "复", "雜", "杂",
	"簡", "简", "單", "单", "淒", "凄", "慘", "惨", "暢", "畅", "緩", "缓",
	"閒", "闲", "懶", "懒", "憊", "惫", "甦", "苏", "壽", "寿", "滅", "灭",
	"喪", "丧", "靈", "灵", "聖", "圣", "賢", "贤", "喬", "乔", "嚴", "严",
	"鄒", "邹", "顧", "顾", "錢", "钱", "賈", "贾", "風", "风",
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

// SplitArtists splits a multi-artist string into individual trimmed artist names.
func SplitArtists(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	repl := strings.NewReplacer(
		" / ", "\n",
		"/", "\n",
		",", "\n",
		"、", "\n",
		";", "\n",
		" & ", "\n",
		" feat. ", "\n",
		" ft. ", "\n",
		" Feat. ", "\n",
		" Ft. ", "\n",
	)
	parts := strings.Split(repl.Replace(s), "\n")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// FirstArtist extracts the primary artist name from multi-artist strings.
func FirstArtist(s string) string {
	if parts := SplitArtists(s); len(parts) > 0 {
		return parts[0]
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
// multi-artist collaboration matching, variant tag agreement (Live/Remix/Instrumental),
// and duration tolerance.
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
	tt := NormalizeKey(candTitle)

	if wt != "" && tt == wt {
		score += 50
	} else if wt != "" && tt != "" && (strings.Contains(tt, wt) || strings.Contains(wt, tt)) {
		score += 24
	}

	wantArtists := SplitArtists(wantArtist)
	candArtists := SplitArtists(candArtist)
	if len(wantArtists) > 0 && len(candArtists) > 0 {
		bestArtist := 0
		for _, waRaw := range wantArtists {
			wa := NormalizeKey(waRaw)
			if wa == "" {
				continue
			}
			for _, caRaw := range candArtists {
				ta := NormalizeKey(caRaw)
				if ta == "" {
					continue
				}
				if ta == wa {
					bestArtist = 35
					break
				}
				if bestArtist < 16 && (strings.Contains(ta, wa) || strings.Contains(wa, ta)) {
					bestArtist = 16
				}
			}
			if bestArtist == 35 {
				break
			}
		}
		if bestArtist > 0 {
			score += bestArtist
		} else {
			score -= 25
		}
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

// indexedMV is an in-memory projection of a local/cloud KindMusicVideo item
// retaining the full core.Item so every match enforces user.CanAccess(&item)
// (library ACLs and ContentLimits).
type indexedMV struct {
	Item       core.Item
	NormTitle  string
	NormArtist string
	DurationMs int64
}

// LibraryMatcher maintains a short-TTL in-memory canonical index over all real
// (non-virtual) tracks in the server's Music libraries and music videos in
// LibraryMusicVideos so ResolveOnlineTrack, ResolveOnlineMusicVideo, Search,
// Charts, and ArchiveOnlineMusic match in O(1) without per-request full table
// scans, even for libraries larger than 2,000 items.
type LibraryMatcher struct {
	store core.Store
	ttl   time.Duration

	sf        singleflight.Group
	mu        sync.RWMutex
	expiresAt time.Time
	byMBID    map[string][]indexedTrack // recording MBID (musicbrainz_track)
	byISRC    map[string][]indexedTrack
	byTA      map[string][]indexedTrack // normTitle + "|" + normArtist (including MusicBrainz artist aliases)
	byTitle   map[string][]indexedTrack // normTitle (for bilingual/collab artist fallback)
	mvByTA    map[string][]indexedMV    // normTitle + "|" + normArtist
	mvByTitle map[string][]indexedMV    // normTitle
	allMVs    []indexedMV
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

// MatchTrackByMBID looks up a local/cloud track directly by its canonical
// MusicBrainz recording MBID (musicbrainz_track), respecting u's library ACLs.
func (m *LibraryMatcher) MatchTrackByMBID(ctx context.Context, u *core.User, recordingMBID string) string {
	if m == nil || m.store == nil || u == nil {
		return ""
	}
	clean := strings.ToLower(strings.TrimSpace(recordingMBID))
	if clean == "" {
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
	for _, cand := range m.byMBID[clean] {
		if allowed(cand.LibraryID) {
			return cand.ID.String()
		}
	}
	return ""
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

	// Fallback via byTitle for bilingual/collaborator artist mismatches
	// (e.g. "G.E.M.邓紫棋" vs "邓紫棋", "周杰伦 / 费玉清" vs "周杰伦", or exact
	// duration + title + variant match when one side uses romanized artist).
	if titleCands := m.byTitle[nt]; len(titleCands) > 0 {
		var filtered []indexedTrack
		for _, cand := range titleCands {
			if !allowed(cand.LibraryID) || cand.Variant != wantVar {
				continue
			}
			artistOverlap := na != "" && cand.NormArtist != "" &&
				(strings.Contains(na, cand.NormArtist) || strings.Contains(cand.NormArtist, na))
			durTightMatch := durationMs > 0 && cand.DurationMs > 0 && absInt64(cand.DurationMs-durationMs) <= 2500
			if artistOverlap || durTightMatch {
				filtered = append(filtered, cand)
			}
		}
		if id := pickBest(filtered); id != "" {
			return id
		}
	}
	return ""
}

// MatchMusicVideo looks up the best matching non-virtual local/cloud
// KindMusicVideo item ID that u is permitted to access (enforcing both library
// ACLs and parental ContentLimits via u.CanAccess).
func (m *LibraryMatcher) MatchMusicVideo(ctx context.Context, u *core.User, title, artist string, durationMs int64) string {
	if m == nil || m.store == nil || u == nil {
		return ""
	}
	if err := m.ensureIndex(ctx); err != nil {
		return ""
	}
	nt := NormalizeKey(cleanMVTitleForMatch(title))
	if nt == "" {
		return ""
	}
	na := NormalizeKey(FirstArtist(artist))

	m.mu.RLock()
	defer m.mu.RUnlock()

	pickBest := func(cands []indexedMV) string {
		bestScore := -1000
		var bestID string
		for i := range cands {
			cand := &cands[i]
			if !u.CanAccess(&cand.Item) {
				continue
			}
			sc := 20
			if na != "" && cand.NormArtist != "" {
				if na == cand.NormArtist {
					sc += 30
				} else if strings.Contains(na, cand.NormArtist) || strings.Contains(cand.NormArtist, na) {
					sc += 18
				} else {
					sc -= 30
				}
			}
			if durationMs > 0 && cand.DurationMs > 0 {
				diff := absInt64(cand.DurationMs - durationMs)
				if diff <= 15000 {
					sc += 15
				} else if diff > 180000 {
					// Avoid matching a 90-minute concert to a 4-minute single MV.
					sc -= 40
				}
			}
			if sc > bestScore {
				bestScore = sc
				bestID = cand.Item.ID.String()
			}
		}
		if bestScore < 10 {
			return ""
		}
		return bestID
	}

	if na != "" {
		if id := pickBest(m.mvByTA[nt+"|"+na]); id != "" {
			return id
		}
	}
	if titleCands := m.mvByTitle[nt]; len(titleCands) > 0 {
		var filtered []indexedMV
		for i := range titleCands {
			cand := &titleCands[i]
			if !u.CanAccess(&cand.Item) {
				continue
			}
			if na != "" && cand.NormArtist != "" &&
				!strings.Contains(na, cand.NormArtist) && !strings.Contains(cand.NormArtist, na) {
				continue
			}
			filtered = append(filtered, *cand)
		}
		if id := pickBest(filtered); id != "" {
			return id
		}
	}
	return ""
}

// ListLocalMusicVideos returns authorized local/cloud KindMusicVideo items
// filtered optionally by artistName and/or search query, enforcing u.CanAccess.
func (m *LibraryMatcher) ListLocalMusicVideos(ctx context.Context, u *core.User, artistName, query string, limit int) []core.Item {
	if m == nil || m.store == nil || u == nil {
		return nil
	}
	if err := m.ensureIndex(ctx); err != nil {
		return nil
	}
	if limit <= 0 {
		limit = 50
	}
	normArtist := NormalizeKey(FirstArtist(artistName))
	normQuery := NormalizeKey(query)

	m.mu.RLock()
	defer m.mu.RUnlock()

	var out []core.Item
	for i := range m.allMVs {
		mv := &m.allMVs[i]
		if !u.CanAccess(&mv.Item) {
			continue
		}
		if normArtist != "" {
			matchedArtist := false
			if mv.NormArtist != "" && (mv.NormArtist == normArtist || strings.Contains(mv.NormArtist, normArtist) || strings.Contains(normArtist, mv.NormArtist)) {
				matchedArtist = true
			}
			if !matchedArtist {
				for _, a := range mv.Item.Artists {
					na := NormalizeKey(a)
					if na != "" && (na == normArtist || strings.Contains(na, normArtist) || strings.Contains(normArtist, na)) {
						matchedArtist = true
						break
					}
				}
			}
			if !matchedArtist {
				continue
			}
		}
		if normQuery != "" {
			if !strings.Contains(mv.NormTitle, normQuery) && !strings.Contains(mv.NormArtist, normQuery) {
				continue
			}
		}
		out = append(out, mv.Item)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func cleanMVTitleForMatch(title string) string {
	mv := naming.ParseMusicVideoPath(title + ".mkv")
	if mv.Title != "" {
		return mv.Title
	}
	return title
}

func absInt64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func (m *LibraryMatcher) ensureIndex(ctx context.Context) error {
	now := time.Now()
	m.mu.RLock()
	fresh := now.Before(m.expiresAt)
	m.mu.RUnlock()
	if fresh {
		return nil
	}

	_, err, _ := m.sf.Do("rebuild", func() (any, error) {
		now := time.Now()
		m.mu.RLock()
		if now.Before(m.expiresAt) {
			m.mu.RUnlock()
			return nil, nil
		}
		m.mu.RUnlock()

		libs, err := m.store.Libraries().List(ctx)
		if err != nil {
			return nil, err
		}
		var musicLibIDs []core.ID
		var mvLibIDs []core.ID
		for _, l := range libs {
			switch l.Kind {
			case core.LibraryMusic:
				musicLibIDs = append(musicLibIDs, l.ID)
			case core.LibraryMusicVideos:
				mvLibIDs = append(mvLibIDs, l.ID)
			}
		}

		byMBID := make(map[string][]indexedTrack)
		byISRC := make(map[string][]indexedTrack)
		byTA := make(map[string][]indexedTrack)
		byTitle := make(map[string][]indexedTrack)
		mvByTA := make(map[string][]indexedMV)
		mvByTitle := make(map[string][]indexedMV)
		var allMVs []indexedMV

		// Build multilingual artist alias graph from local KindMusicArtist items
		// (populated via MusicBrainz aliases / OriginalTitle / AlternativeTitles)
		// so cross-language queries like "Jay Chou" <-> "周杰伦" hit O(1).
		artistAliases := make(map[string][]string)
		if len(musicLibIDs) > 0 {
			const pageSize = core.MaxPageSize
			for offset := 0; ; offset += pageSize {
				page, qerr := m.store.Items().Query(ctx, core.ItemQuery{
					Kinds:      []core.ItemKind{core.KindMusicArtist},
					LibraryIDs: musicLibIDs,
					Limit:      pageSize,
					Offset:     offset,
				})
				if qerr != nil {
					break
				}
				for _, art := range page.Items {
					keys := make([]string, 0, 2+len(art.AlternativeTitles))
					addKey := func(raw string) {
						k := NormalizeKey(raw)
						if k == "" {
							return
						}
						for _, existing := range keys {
							if existing == k {
								return
							}
						}
						keys = append(keys, k)
					}
					addKey(art.Name)
					addKey(art.OriginalTitle)
					for _, alt := range art.AlternativeTitles {
						addKey(alt)
					}
					if len(keys) > 1 {
						for _, k := range keys {
							artistAliases[k] = append(artistAliases[k], keys...)
						}
					}
				}
				if len(page.Items) < pageSize {
					break
				}
			}
		}

		if len(musicLibIDs) > 0 {
			const pageSize = core.MaxPageSize
			for offset := 0; ; offset += pageSize {
				page, qerr := m.store.Items().Query(ctx, core.ItemQuery{
					Kinds:      []core.ItemKind{core.KindTrack},
					LibraryIDs: musicLibIDs,
					Limit:      pageSize,
					Offset:     offset,
				})
				if qerr != nil {
					return nil, qerr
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
					if it.ExternalIDs != nil {
						if mbid := strings.ToLower(strings.TrimSpace(it.ExternalIDs[core.ProviderMusicBrainzTrack])); mbid != "" {
							byMBID[mbid] = append(byMBID[mbid], rec)
						}
					}
					if isrc != "" {
						byISRC[isrc] = append(byISRC[isrc], rec)
					}
					if na != "" {
						seenA := map[string]struct{}{na: {}}
						byTA[nt+"|"+na] = append(byTA[nt+"|"+na], rec)
						for _, alias := range artistAliases[na] {
							if _, dup := seenA[alias]; !dup {
								seenA[alias] = struct{}{}
								byTA[nt+"|"+alias] = append(byTA[nt+"|"+alias], rec)
							}
						}
					}
					byTitle[nt] = append(byTitle[nt], rec)
				}
				if len(page.Items) < pageSize {
					break
				}
			}
		}

		if len(mvLibIDs) > 0 {
			const pageSize = core.MaxPageSize
			for offset := 0; ; offset += pageSize {
				page, qerr := m.store.Items().Query(ctx, core.ItemQuery{
					Kinds:      []core.ItemKind{core.KindMusicVideo},
					LibraryIDs: mvLibIDs,
					Limit:      pageSize,
					Offset:     offset,
				})
				if qerr != nil {
					return nil, qerr
				}
				for _, it := range page.Items {
					if it.Virtual {
						continue
					}
					nt := NormalizeKey(cleanMVTitleForMatch(it.Name))
					if nt == "" {
						continue
					}
					var na string
					if len(it.Artists) > 0 {
						na = NormalizeKey(FirstArtist(it.Artists[0]))
					}
					rec := indexedMV{
						Item:       it,
						NormTitle:  nt,
						NormArtist: na,
						DurationMs: it.Runtime.Milliseconds(),
					}
					allMVs = append(allMVs, rec)
					if na != "" {
						mvByTA[nt+"|"+na] = append(mvByTA[nt+"|"+na], rec)
					}
					for _, a := range it.Artists {
						if k := NormalizeKey(a); k != "" && k != na {
							mvByTA[nt+"|"+k] = append(mvByTA[nt+"|"+k], rec)
						}
					}
					mvByTitle[nt] = append(mvByTitle[nt], rec)
				}
				if len(page.Items) < pageSize {
					break
				}
			}
		}

		m.mu.Lock()
		m.byMBID = byMBID
		m.byISRC = byISRC
		m.byTA = byTA
		m.byTitle = byTitle
		m.mvByTA = mvByTA
		m.mvByTitle = mvByTitle
		m.allMVs = allMVs
		m.expiresAt = time.Now().Add(m.ttl)
		m.mu.Unlock()
		return nil, nil
	})
	return err
}
