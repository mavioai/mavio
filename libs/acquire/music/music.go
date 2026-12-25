package music

import (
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
	variantKeys = []string{"live", "acoustic", "unplugged", "remix", "instrumental", "karaoke", "tribute", "cover", "demo", "radio edit", "sped up", "slowed", "nightcore"}
)

// NormalizeText canonicalizes artist/title/album names for cross-platform matching.
func NormalizeText(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	// Strip featuring suffixes for primary matching.
	for _, sep := range []string{" feat.", " ft.", " featuring ", " (feat.", " [feat."} {
		if idx := strings.Index(s, sep); idx > 0 {
			s = s[:idx]
		}
	}
	s = nonAlnumRe.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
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
// across providers: ISRC when available, else normalized artist + title + duration bucket.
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
	return "meta:" + a + "|" + t + "|" + string(rune('0'+(durBucket/60)%10)) + ":" + string(rune('0'+(durBucket%60)/10))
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
	if want.ISRC != "" && cand.ISRC != "" && strings.EqualFold(strings.TrimSpace(want.ISRC), strings.TrimSpace(cand.ISRC)) {
		score += 100
	}

	// Title + Artist match (including East Asian reversed romanized order).
	wt, ct := NormalizeText(want.Title), NormalizeText(cand.Title)
	if wt != "" && ct != "" {
		switch {
		case wt == ct:
			score += 40
		case strings.Contains(ct, wt) || strings.Contains(wt, ct):
			score += 25
		default:
			score -= 20
		}
	}
	wa, ca := NormalizeText(want.Artist), NormalizeText(cand.Artist)
	if wa != "" && ca != "" {
		if wa == ca || reversedNameMatch(wa, ca) {
			score += 30
		} else if strings.Contains(ca, wa) || strings.Contains(wa, ca) {
			score += 18
		} else {
			score -= 15
		}
	}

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
