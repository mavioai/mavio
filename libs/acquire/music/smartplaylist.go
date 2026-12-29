package music

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mavioai/mavio/libs/core"
)

// SmartTrackFact bundles the track fields evaluated by SmartPlaylist rules.
type SmartTrackFact struct {
	Item       core.Item
	Analysis   *core.AudioAnalysis
	PlayCount  int
	Favorite   bool
	Rating     float64
	LastPlayed *time.Time
	Format     string
	Lossless   bool
}

// ParseNavidromeNSP converts a Navidrome Smart Playlist (.nsp) JSON payload
// into Mavio's canonical core.SmartRuleGroup tree.
func ParseNavidromeNSP(raw []byte) (core.SmartRuleGroup, error) {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return core.SmartRuleGroup{}, fmt.Errorf("parse nsp json: %w", err)
	}
	group := parseNSPNode(doc)
	if s, ok := doc["sort"].(string); ok {
		group.SortBy = mapNSPField(s)
	}
	if o, ok := doc["order"].(string); ok {
		group.Order = strings.ToLower(o)
	}
	if l, ok := doc["limit"].(float64); ok && l > 0 {
		group.Limit = int(l)
	}
	return group, nil
}

func parseNSPNode(obj map[string]any) core.SmartRuleGroup {
	if arr, ok := obj["all"].([]any); ok {
		return parseNSPChildren("all", arr)
	}
	if arr, ok := obj["any"].([]any); ok {
		return parseNSPChildren("any", arr)
	}
	return core.SmartRuleGroup{Match: "all"}
}

func parseNSPChildren(match string, arr []any) core.SmartRuleGroup {
	g := core.SmartRuleGroup{Match: match}
	for _, entry := range arr {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if _, hasAll := m["all"]; hasAll {
			g.Groups = append(g.Groups, parseNSPNode(m))
			continue
		}
		if _, hasAny := m["any"]; hasAny {
			g.Groups = append(g.Groups, parseNSPNode(m))
			continue
		}
		for op, val := range m {
			fieldMap, ok := val.(map[string]any)
			if !ok {
				continue
			}
			for field, rawV := range fieldMap {
				rule := core.SmartRule{
					Field:    mapNSPField(field),
					Operator: mapNSPOp(op),
				}
				switch tv := rawV.(type) {
				case []any:
					if len(tv) > 0 {
						rule.Value = fmt.Sprint(tv[0])
					}
					if len(tv) > 1 {
						rule.Value2 = fmt.Sprint(tv[1])
					}
				default:
					rule.Value = fmt.Sprint(tv)
				}
				g.Rules = append(g.Rules, rule)
			}
		}
	}
	return g
}

func mapNSPField(f string) string {
	switch strings.ToLower(f) {
	case "playcount", "play_count":
		return "play_count"
	case "loved", "favorite", "starred":
		return "favorite"
	case "lastplayed", "last_played":
		return "last_played_days"
	case "dateadded", "date_added":
		return "date_added_days"
	case "duration":
		return "duration_sec"
	default:
		return strings.ToLower(f)
	}
}

func mapNSPOp(op string) string {
	switch strings.ToLower(op) {
	case "is":
		return "is"
	case "isnot":
		return "is_not"
	case "contains":
		return "contains"
	case "notcontains":
		return "not_contains"
	case "startswith":
		return "starts_with"
	case "gt":
		return "gt"
	case "gte":
		return "gte"
	case "lt":
		return "lt"
	case "lte":
		return "lte"
	case "inrange":
		return "in_range"
	case "inthelast":
		return "in_last_days"
	case "notinthelast":
		return "not_in_last_days"
	default:
		return strings.ToLower(op)
	}
}

// EvaluateSmartRules filters, sorts, and limits tracks matching group.
func EvaluateSmartRules(group core.SmartRuleGroup, tracks []SmartTrackFact, now time.Time) []core.ID {
	matched := make([]SmartTrackFact, 0, len(tracks))
	for _, tr := range tracks {
		if matchGroup(group, tr, now) {
			matched = append(matched, tr)
		}
	}
	sortSmartTracks(matched, group.SortBy, group.Order)
	if group.Limit > 0 && len(matched) > group.Limit {
		matched = matched[:group.Limit]
	}
	out := make([]core.ID, len(matched))
	for i, m := range matched {
		out[i] = m.Item.ID
	}
	return out
}

func matchGroup(g core.SmartRuleGroup, tr SmartTrackFact, now time.Time) bool {
	isAny := strings.EqualFold(g.Match, "any")
	if len(g.Rules) == 0 && len(g.Groups) == 0 {
		return true
	}
	for _, r := range g.Rules {
		ok := matchRule(r, tr, now)
		if isAny && ok {
			return true
		}
		if !isAny && !ok {
			return false
		}
	}
	for _, sub := range g.Groups {
		ok := matchGroup(sub, tr, now)
		if isAny && ok {
			return true
		}
		if !isAny && !ok {
			return false
		}
	}
	return !isAny
}

func matchRule(r core.SmartRule, tr SmartTrackFact, now time.Time) bool {
	switch mapNSPField(r.Field) {
	case "genre":
		return matchStringSlice(tr.Item.Genres, r.Operator, r.Value)
	case "artist":
		return matchStringSlice(slices.Concat(tr.Item.Artists, tr.Item.AlbumArtists), r.Operator, r.Value)
	case "album":
		return matchString(tr.Item.Album, r.Operator, r.Value)
	case "title", "name":
		return matchString(tr.Item.Name, r.Operator, r.Value)
	case "format":
		return matchString(tr.Format, r.Operator, r.Value)
	case "key":
		k := ""
		if tr.Analysis != nil {
			k = tr.Analysis.Key
		}
		return matchString(k, r.Operator, r.Value)
	case "favorite":
		want := strings.EqualFold(r.Value, "true") || r.Value == "1"
		if r.Operator == "is_not" {
			return tr.Favorite != want
		}
		return tr.Favorite == want
	case "lossless":
		want := strings.EqualFold(r.Value, "true") || r.Value == "1"
		if r.Operator == "is_not" {
			return tr.Lossless != want
		}
		return tr.Lossless == want
	case "year":
		return matchNumber(float64(tr.Item.ProductionYear), r.Operator, r.Value, r.Value2)
	case "play_count":
		return matchNumber(float64(tr.PlayCount), r.Operator, r.Value, r.Value2)
	case "rating":
		return matchNumber(tr.Rating, r.Operator, r.Value, r.Value2)
	case "duration_sec":
		return matchNumber(tr.Item.Runtime.Seconds(), r.Operator, r.Value, r.Value2)
	case "bpm":
		if tr.Analysis == nil {
			return false
		}
		return matchNumber(tr.Analysis.BPM, r.Operator, r.Value, r.Value2)
	case "energy":
		if tr.Analysis == nil {
			return false
		}
		return matchNumber(tr.Analysis.Energy, r.Operator, r.Value, r.Value2)
	case "valence":
		if tr.Analysis == nil {
			return false
		}
		return matchNumber(tr.Analysis.Valence, r.Operator, r.Value, r.Value2)
	case "danceability":
		if tr.Analysis == nil {
			return false
		}
		return matchNumber(tr.Analysis.Danceability, r.Operator, r.Value, r.Value2)
	case "acousticness":
		if tr.Analysis == nil {
			return false
		}
		return matchNumber(tr.Analysis.Acousticness, r.Operator, r.Value, r.Value2)
	case "last_played_days":
		days := 999999.0
		if tr.LastPlayed != nil {
			days = now.Sub(*tr.LastPlayed).Hours() / 24.0
		}
		return matchDays(days, r.Operator, r.Value)
	case "date_added_days":
		days := now.Sub(tr.Item.DateAdded).Hours() / 24.0
		return matchDays(days, r.Operator, r.Value)
	default:
		return false
	}
}

func matchString(val, op, want string) bool {
	v, w := strings.ToLower(val), strings.ToLower(want)
	switch op {
	case "is":
		return v == w
	case "is_not":
		return v != w
	case "contains":
		return strings.Contains(v, w)
	case "not_contains":
		return !strings.Contains(v, w)
	case "starts_with":
		return strings.HasPrefix(v, w)
	}
	return false
}

func matchStringSlice(vals []string, op, want string) bool {
	if op == "is_not" || op == "not_contains" {
		for _, v := range vals {
			if !matchString(v, op, want) {
				return false
			}
		}
		return true
	}
	for _, v := range vals {
		if matchString(v, op, want) {
			return true
		}
	}
	return false
}

func matchNumber(val float64, op, s1, s2 string) bool {
	n1, err := strconv.ParseFloat(s1, 64)
	if err != nil {
		return false
	}
	switch op {
	case "is":
		return val == n1
	case "is_not":
		return val != n1
	case "gt":
		return val > n1
	case "gte":
		return val >= n1
	case "lt":
		return val < n1
	case "lte":
		return val <= n1
	case "in_range":
		n2, err := strconv.ParseFloat(s2, 64)
		if err != nil {
			return false
		}
		return val >= n1 && val <= n2
	}
	return false
}

func matchDays(ageDays float64, op, s string) bool {
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return false
	}
	switch op {
	case "in_last_days", "lte":
		return ageDays <= n
	case "not_in_last_days", "gt":
		return ageDays > n
	}
	return false
}

func sortSmartTracks(list []SmartTrackFact, sortBy, order string) {
	key := mapNSPField(sortBy)
	if key == "random" {
		rand.Shuffle(len(list), func(i, j int) { list[i], list[j] = list[j], list[i] })
		return
	}
	desc := strings.EqualFold(order, "desc")
	cmpFloat := func(a, b float64) int {
		if a < b {
			return -1
		}
		if a > b {
			return 1
		}
		return 0
	}
	firstArtist := func(it core.Item) string {
		if len(it.Artists) > 0 {
			return strings.ToLower(it.Artists[0])
		}
		if len(it.AlbumArtists) > 0 {
			return strings.ToLower(it.AlbumArtists[0])
		}
		return ""
	}
	slices.SortStableFunc(list, func(a, b SmartTrackFact) int {
		var d int
		switch key {
		case "play_count":
			d = a.PlayCount - b.PlayCount
		case "year":
			d = a.Item.ProductionYear - b.Item.ProductionYear
		case "date_added":
			d = a.Item.DateAdded.Compare(b.Item.DateAdded)
		case "date_added_days":
			// Age in days: smaller age (newer DateAdded) sorts first in ascending order.
			d = b.Item.DateAdded.Compare(a.Item.DateAdded)
		case "last_played_days":
			// Age in days since last play: more recently played (smaller age) sorts first ascending;
			// never-played tracks sort last in ascending order.
			switch {
			case a.LastPlayed == nil && b.LastPlayed == nil:
				d = 0
			case a.LastPlayed == nil:
				d = 1
			case b.LastPlayed == nil:
				d = -1
			default:
				d = b.LastPlayed.Compare(*a.LastPlayed)
			}
		case "rating":
			d = cmpFloat(a.Rating, b.Rating)
		case "duration_sec":
			d = cmpFloat(a.Item.Runtime.Seconds(), b.Item.Runtime.Seconds())
		case "artist":
			d = strings.Compare(firstArtist(a.Item), firstArtist(b.Item))
		case "album":
			d = strings.Compare(strings.ToLower(a.Item.Album), strings.ToLower(b.Item.Album))
		case "bpm":
			var ba, bb float64
			if a.Analysis != nil {
				ba = a.Analysis.BPM
			}
			if b.Analysis != nil {
				bb = b.Analysis.BPM
			}
			d = cmpFloat(ba, bb)
		case "energy":
			var ea, eb float64
			if a.Analysis != nil {
				ea = a.Analysis.Energy
			}
			if b.Analysis != nil {
				eb = b.Analysis.Energy
			}
			d = cmpFloat(ea, eb)
		default:
			d = strings.Compare(strings.ToLower(a.Item.Name), strings.ToLower(b.Item.Name))
		}
		if desc {
			return -d
		}
		return d
	})
}
