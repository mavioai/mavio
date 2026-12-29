package music

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/mavioai/mavio/libs/release"
)

// AudioQualityProfile describes the accepted audio tiers and upgrade cutoff
// for music acquisition.
type AudioQualityProfile struct {
	Name          string
	AllowedTiers  []release.AudioQualityTier
	CutoffTier    release.AudioQualityTier
	UpgradeAllow  bool
	RejectLive    bool
	RejectRemix   bool
	RejectKaraoke bool
}

// DefaultProfiles returns standard music quality profiles.
func DefaultProfiles() []AudioQualityProfile {
	return []AudioQualityProfile{
		{
			Name: "Lossless FLAC",
			AllowedTiers: []release.AudioQualityTier{
				release.AudioTierHiRes24,
				release.AudioTierLossless16,
				release.AudioTierLossy320,
			},
			CutoffTier:    release.AudioTierLossless16,
			UpgradeAllow:  true,
			RejectKaraoke: true,
		},
		{
			Name: "Hi-Res Lossless",
			AllowedTiers: []release.AudioQualityTier{
				release.AudioTierHiRes24,
				release.AudioTierLossless16,
			},
			CutoffTier:    release.AudioTierHiRes24,
			UpgradeAllow:  true,
			RejectKaraoke: true,
		},
		{
			Name: "Portable High Quality",
			AllowedTiers: []release.AudioQualityTier{
				release.AudioTierLossy320,
				release.AudioTierLossy256,
				release.AudioTierLossless16,
			},
			CutoffTier:    release.AudioTierLossy320,
			UpgradeAllow:  true,
			RejectKaraoke: true,
		},
	}
}

// ShouldUpgrade reports whether candidateTier upgrades currentTier under profile.
func ShouldUpgrade(profile AudioQualityProfile, currentTier, candidateTier release.AudioQualityTier) bool {
	if !slices.Contains(profile.AllowedTiers, candidateTier) {
		return false
	}
	if currentTier == release.AudioTierUnknown {
		return true
	}
	if !profile.UpgradeAllow {
		return false
	}
	if currentTier >= profile.CutoffTier {
		return false
	}
	return candidateTier > currentTier
}

// TrackIdentity is the canonical representation of a track used for
// cross-platform entity resolution (MusicBrainz / NetEase / QQ / YouTube /
// Soulseek / local library) modeled on Aurral's trackIdentity.ts.
type TrackIdentity struct {
	ISRC        string
	Artist      string
	Title       string
	Album       string
	DurationSec int
	Year        int
	Variants    []string // e.g. "live", "acoustic", "remix", "instrumental"
}

// MusicCandidate is a downloadable or streamable track candidate to score.
type MusicCandidate struct {
	Title       string
	Artist      string
	Album       string
	ISRC        string
	ReleaseName string
	DurationSec int
	Seeders     int
	Source      string // "slskd", "tidarr", "deemix", "torrent", "youtube"
}

// CandidateScore is the scoring decision for a music acquisition candidate.
type CandidateScore struct {
	Score       float64
	Rejected    bool
	ReviewHold  bool
	Reason      string
	QualityTier release.AudioQualityTier
}

var (
	nonAlnumRe  = regexp.MustCompile(`[^\p{L}\p{N}]+`)
	bracketRe   = regexp.MustCompile(`\s*[\(\[（【][^)\]）】]*[\)\]）】]`)
	variantKeys = []string{"live", "acoustic", "unplugged", "remix", "instrumental", "karaoke", "tribute", "cover", "demo", "radio edit", "sped up", "slowed", "nightcore"}
)

// tradToSimpReplacer folds common Traditional Chinese characters to Simplified
// Chinese so HK/TW and Mainland track/artist metadata align cleanly.
var tradToSimpReplacer = strings.NewReplacer(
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
	"鄒", "邹", "顧", "顾", "錢", "钱", "賈", "贾",
)

func foldTradToSimp(s string) string {
	return tradToSimpReplacer.Replace(s)
}

// NormalizeText canonicalizes artist/title/album names for cross-platform matching,
// including Traditional-to-Simplified folding and parenthetical noise stripping.
func NormalizeText(s string) string {
	s = foldTradToSimp(strings.ToLower(strings.TrimSpace(s)))
	// Strip featuring suffixes for primary matching.
	for _, sep := range []string{" feat.", " ft.", " featuring ", " (feat.", " [feat."} {
		if idx := strings.Index(s, sep); idx > 0 {
			s = s[:idx]
		}
	}
	// Strip parenthetical edition/commentary noise when a non-empty base remains.
	if stripped := strings.TrimSpace(bracketRe.ReplaceAllString(s, "")); stripped != "" {
		s = stripped
	}
	s = nonAlnumRe.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func splitArtists(s string) []string {
	s = foldTradToSimp(strings.ToLower(strings.TrimSpace(s)))
	if s == "" {
		return nil
	}
	repl := strings.NewReplacer(" / ", "|", "/", "|", "、", "|", " & ", "|", ", ", "|", ",", "|", " feat. ", "|", " ft. ", "|", " x ", "|")
	parts := strings.Split(repl.Replace(s), "|")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if n := NormalizeText(p); n != "" {
			out = append(out, n)
		}
	}
	return out
}

func artistMatchScore(wantArtist, candArtist string) float64 {
	wa, ca := NormalizeText(wantArtist), NormalizeText(candArtist)
	if wa == "" || ca == "" {
		return 0
	}
	if wa == ca || reversedNameMatch(wa, ca) {
		return 30
	}
	if strings.Contains(ca, wa) || strings.Contains(wa, ca) {
		return 18
	}
	wParts := splitArtists(wantArtist)
	cParts := splitArtists(candArtist)
	for _, wp := range wParts {
		for _, cp := range cParts {
			if wp == cp || reversedNameMatch(wp, cp) {
				return 24
			}
			if len(wp) >= 2 && len(cp) >= 2 && (strings.Contains(cp, wp) || strings.Contains(wp, cp)) {
				return 16
			}
		}
	}
	return -15
}

// ExtractVariants extracts semantic edition variants from a track title.
func ExtractVariants(title string) []string {
	low := strings.ToLower(title)
	var out []string
	for _, k := range variantKeys {
		if strings.Contains(low, k) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// CanonicalTrackKey computes a stable server-side deduplication key for a track
// across providers: ISRC when available, else normalized artist + title + 5s duration bucket.
func CanonicalTrackKey(id TrackIdentity) string {
	if isrc := strings.ToUpper(strings.TrimSpace(id.ISRC)); len(isrc) >= 10 {
		return "isrc:" + isrc
	}
	a := NormalizeText(id.Artist)
	t := NormalizeText(id.Title)
	durBucket := 0
	if id.DurationSec > 0 {
		durBucket = (id.DurationSec + 2) / 5 * 5
	}
	return fmt.Sprintf("meta:%s|%s|%d:%02d", a, t, durBucket/60, durBucket%60)
}

// ScoreCandidate evaluates a candidate against wanted TrackIdentity and profile.
func ScoreCandidate(want TrackIdentity, cand MusicCandidate, profile AudioQualityProfile) CandidateScore {
	parsed := release.ParseMusic(cand.ReleaseName)
	tier := parsed.Tier
	res := CandidateScore{QualityTier: tier}

	candVariants := ExtractVariants(cand.Title + " " + cand.ReleaseName)
	wantVariants := want.Variants
	if len(wantVariants) == 0 {
		wantVariants = ExtractVariants(want.Title)
	}

	// Reject karaoke/tribute/sped-up mismatches unless explicitly wanted.
	for _, bad := range []string{"karaoke", "tribute", "sped up", "slowed", "nightcore"} {
		if slices.Contains(candVariants, bad) && !slices.Contains(wantVariants, bad) {
			res.Rejected = true
			res.Reason = "unwanted variant: " + bad
			return res
		}
	}
	if profile.RejectLive && slices.Contains(candVariants, "live") && !slices.Contains(wantVariants, "live") {
		res.Rejected = true
		res.Reason = "live recording rejected by profile"
		return res
	}
	if profile.RejectRemix && slices.Contains(candVariants, "remix") && !slices.Contains(wantVariants, "remix") {
		res.Rejected = true
		res.Reason = "remix rejected by profile"
		return res
	}

	if tier != release.AudioTierUnknown && len(profile.AllowedTiers) > 0 && !slices.Contains(profile.AllowedTiers, tier) {
		res.Rejected = true
		res.Reason = "audio quality tier disallowed by profile"
		return res
	}

	score := 0.0
	isrcMatch := want.ISRC != "" && cand.ISRC != "" && strings.EqualFold(strings.TrimSpace(want.ISRC), strings.TrimSpace(cand.ISRC))
	if isrcMatch {
		score += 100
	}

	// Title / Album + Artist match (including East Asian reversed romanized order).
	artScore := artistMatchScore(want.Artist, cand.Artist)
	wt, ct := NormalizeText(want.Title), NormalizeText(cand.Title)
	if wt != "" && ct != "" {
		switch {
		case wt == ct:
			score += 40
		case strings.Contains(ct, wt) || strings.Contains(wt, ct):
			score += 25
		default:
			// Album-oriented indexers (slskd folders, Tidarr albums, Prowlarr packs)
			// title their releases by album name rather than individual track name.
			// Allow an album-level match for a wanted track only when the artist also
			// matches positively, preventing unrelated artists' homonymous albums.
			wa := NormalizeText(want.Album)
			ca := NormalizeText(cand.Album)
			if ca == "" {
				ca = ct
			}
			albumMatch := wa != "" && ca != "" && artScore > 0 && (wa == ca || strings.Contains(ca, wa) || strings.Contains(wa, ca))
			if albumMatch {
				if wa == ca {
					score += 30
				} else {
					score += 25
				}
			} else {
				score -= 20
				if !isrcMatch {
					res.ReviewHold = true
					if res.Reason == "" {
						res.Reason = "title mismatch"
					}
				}
			}
		}
	}
	score += artScore

	// Duration delta check.
	if want.DurationSec > 0 && cand.DurationSec > 0 {
		diff := math.Abs(float64(want.DurationSec - cand.DurationSec))
		switch {
		case diff <= 3:
			score += 20
		case diff <= 8:
			score += 10
		case diff > 25:
			score -= 35
			res.ReviewHold = true
			res.Reason = "duration mismatch exceeds 25s"
		}
	}

	// Quality tier bonus + source preference (YouTube fallback stays lowest priority).
	score += float64(tier) * 8
	if strings.EqualFold(cand.Source, "youtube") {
		score -= 25
	}
	if cand.Seeders > 0 {
		score += min(10, math.Log2(float64(cand.Seeders+1))*2)
	}

	res.Score = score
	if score < 30 {
		res.ReviewHold = true
		if res.Reason == "" {
			res.Reason = "low match confidence; held for review"
		}
	}
	return res
}

func reversedNameMatch(a, b string) bool {
	pa := strings.Fields(a)
	pb := strings.Fields(b)
	if len(pa) == 2 && len(pb) == 2 {
		return pa[0] == pb[1] && pa[1] == pb[0]
	}
	return false
}
