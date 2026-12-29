package music

import (
	"fmt"
	"math"
	"slices"

	"github.com/mavioai/mavio/libs/core"
)

// SimilarResult is a track ranked by acoustic/embedding similarity.
type SimilarResult struct {
	ItemID     core.ID
	Similarity float64 // [0, 1]
	Reason     string
}

// featureStats holds dataset mean/std for z-score normalization (clipped to [-3, 3]).
type featureStats struct {
	mean [4]float64
	std  [4]float64
}

func computeStats(all []core.AudioAnalysis) featureStats {
	var st featureStats
	if len(all) == 0 {
		st.std = [4]float64{1, 1, 1, 1}
		return st
	}
	for _, a := range all {
		st.mean[0] += a.Energy
		st.mean[1] += a.Danceability
		st.mean[2] += a.Valence
		st.mean[3] += a.Acousticness
	}
	n := float64(len(all))
	for i := range 4 {
		st.mean[i] /= n
	}
	for _, a := range all {
		vals := [4]float64{a.Energy, a.Danceability, a.Valence, a.Acousticness}
		for i := range 4 {
			d := vals[i] - st.mean[i]
			st.std[i] += d * d
		}
	}
	for i := range 4 {
		st.std[i] = math.Sqrt(st.std[i] / n)
		if st.std[i] < 0.05 {
			st.std[i] = 0.25
		}
	}
	return st
}

// octaveTempoCost implements Aurral's octave-equivalent BPM distance:
// 70 BPM and 140 BPM are close (0.07 penalty for octave shift instead of 1.0).
func octaveTempoCost(bpmA, bpmB float64) float64 {
	if bpmA <= 0 || bpmB <= 0 {
		return 0.35
	}
	gap := math.Abs(math.Log2(bpmA / bpmB))
	return min(gap, 0.07+math.Abs(1.0-gap))
}

// compatibleEmbeddings reports whether two AudioAnalysis records share the
// exact same non-empty embedding model and vector dimensionality, preventing
// cross-model dot products (e.g. 64-d spectral fallback vs. 200-d MusiCNN).
func compatibleEmbeddings(a, b core.AudioAnalysis) bool {
	return a.EmbeddingModel != "" &&
		a.EmbeddingModel == b.EmbeddingModel &&
		len(a.Embedding) > 0 &&
		len(a.Embedding) == len(b.Embedding)
}

func cosineDistance(a, b []float32) (float64, bool) {
	if len(a) == 0 || len(a) != len(b) {
		return 0, false
	}
	var dot, na, nb float64
	for i := range len(a) {
		fa, fb := float64(a[i]), float64(b[i])
		dot += fa * fb
		na += fa * fa
		nb += fb * fb
	}
	if na == 0 || nb == 0 {
		return 0, false
	}
	sim := dot / (math.Sqrt(na) * math.Sqrt(nb))
	return 1.0 - max(-1.0, min(1.0, sim)), true
}

func sonicDistance(a, b core.AudioAnalysis, st featureStats) float64 {
	va := [4]float64{a.Energy, a.Danceability, a.Valence, a.Acousticness}
	vb := [4]float64{b.Energy, b.Danceability, b.Valence, b.Acousticness}
	var sumSq float64
	for i := range 4 {
		za := max(-3.0, min(3.0, (va[i]-st.mean[i])/st.std[i]))
		zb := max(-3.0, min(3.0, (vb[i]-st.mean[i])/st.std[i]))
		d := (za - zb) / 3.0
		sumSq += d * d
	}
	dspDist := math.Sqrt(sumSq/4.0)*0.75 + octaveTempoCost(a.BPM, b.BPM)*0.25
	if compatibleEmbeddings(a, b) {
		if embDist, ok := cosineDistance(a.Embedding, b.Embedding); ok {
			return 0.55*embDist + 0.45*dspDist
		}
	}
	return dspDist
}

// FindSimilarByEar ranks candidates by acoustic & embedding proximity to seed.
func FindSimilarByEar(seed core.AudioAnalysis, pool []core.AudioAnalysis, limit int) []SimilarResult {
	if limit <= 0 {
		limit = 20
	}
	all := append([]core.AudioAnalysis{seed}, pool...)
	st := computeStats(all)
	out := make([]SimilarResult, 0, len(pool))
	for _, c := range pool {
		if c.ItemID == seed.ItemID {
			continue
		}
		d := sonicDistance(seed, c, st)
		sim := math.Exp(-d * 1.4)
		reason := fmt.Sprintf("BPM %.0f · Energy %.0f%%", c.BPM, c.Energy*100)
		if compatibleEmbeddings(seed, c) {
			reason = "Neural embedding + " + reason
		}
		out = append(out, SimilarResult{
			ItemID:     c.ItemID,
			Similarity: sim,
			Reason:     reason,
		})
	}
	slices.SortFunc(out, func(a, b SimilarResult) int {
		if b.Similarity > a.Similarity {
			return 1
		}
		if b.Similarity < a.Similarity {
			return -1
		}
		return 0
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// BridgeTwoSongs builds a smooth sonic transition playlist between start and end
// using Aurral's greedy geodesic stepping (target pull + 0.3 * continuity from
// previous track + artist repetition penalty).
func BridgeTwoSongs(start, end core.AudioAnalysis, pool []core.AudioAnalysis, artistOf map[core.ID]string, steps int) []core.ID {
	if steps <= 0 {
		steps = 6
	}
	if start.ItemID == end.ItemID {
		return []core.ID{start.ItemID}
	}
	all := make([]core.AudioAnalysis, 0, len(pool)+2)
	all = append(all, start, end)
	all = append(all, pool...)
	st := computeStats(all)

	used := map[core.ID]bool{start.ItemID: true, end.ItemID: true}
	result := []core.ID{start.ItemID}
	prev := start
	artistCounts := map[string]int{}
	if a := artistOf[start.ItemID]; a != "" {
		artistCounts[a]++
	}

	for step := 1; step <= steps; step++ {
		alpha := float64(step) / float64(steps+1)
		target := interpolateAnalysis(start, end, alpha)

		bestIdx := -1
		bestCost := math.MaxFloat64
		for i, cand := range pool {
			if used[cand.ItemID] {
				continue
			}
			cost := sonicDistance(target, cand, st) + 0.3*sonicDistance(prev, cand, st)
			if art := artistOf[cand.ItemID]; art != "" {
				if art == artistOf[prev.ItemID] {
					cost += 0.35
				}
				cost += float64(artistCounts[art]) * 0.12
			}
			if cost < bestCost {
				bestCost = cost
				bestIdx = i
			}
		}
		if bestIdx < 0 {
			break
		}
		picked := pool[bestIdx]
		used[picked.ItemID] = true
		result = append(result, picked.ItemID)
		prev = picked
		if art := artistOf[picked.ItemID]; art != "" {
			artistCounts[art]++
		}
	}
	result = append(result, end.ItemID)
	return result
}

func interpolateAnalysis(a, b core.AudioAnalysis, alpha float64) core.AudioAnalysis {
	lerp := func(x, y float64) float64 { return x + (y-x)*alpha }
	out := core.AudioAnalysis{
		BPM:          lerp(a.BPM, b.BPM),
		Energy:       lerp(a.Energy, b.Energy),
		Danceability: lerp(a.Danceability, b.Danceability),
		Valence:      lerp(a.Valence, b.Valence),
		Acousticness: lerp(a.Acousticness, b.Acousticness),
	}
	if compatibleEmbeddings(a, b) {
		n := len(a.Embedding)
		out.EmbeddingModel = a.EmbeddingModel
		out.Embedding = make([]float32, n)
		for i := range n {
			out.Embedding[i] = float32(lerp(float64(a.Embedding[i]), float64(b.Embedding[i])))
		}
	}
	return out
}

// ClusterTasteGroups groups analyzed tracks into up to 4 acoustic Sound Groups
// using deterministic k-means on (energy, valence, danceability, acousticness).
func ClusterTasteGroups(analyses []core.AudioAnalysis, items map[core.ID]core.Item) []core.TasteGroup {
	if len(analyses) == 0 {
		return nil
	}
	k := min(4, max(1, len(analyses)/3))
	centroids := make([][4]float64, k)
	for i := range k {
		a := analyses[i*len(analyses)/k]
		centroids[i] = [4]float64{a.Energy, a.Valence, a.Danceability, a.Acousticness}
	}

	assign := make([]int, len(analyses))
	for range 8 {
		sums := make([][4]float64, k)
		counts := make([]int, k)
		for idx, a := range analyses {
			v := [4]float64{a.Energy, a.Valence, a.Danceability, a.Acousticness}
			best := 0
			bestD := math.MaxFloat64
			for ci, c := range centroids {
				d := 0.0
				for j := range 4 {
					diff := v[j] - c[j]
					d += diff * diff
				}
				if d < bestD {
					bestD = d
					best = ci
				}
			}
			assign[idx] = best
			for j := range 4 {
				sums[best][j] += v[j]
			}
			counts[best]++
		}
		for ci := range k {
			if counts[ci] > 0 {
				for j := range 4 {
					centroids[ci][j] = sums[ci][j] / float64(counts[ci])
				}
			}
		}
	}

	var groups []core.TasteGroup
	for ci := range k {
		var ids []core.ID
		var sumBPM, sumE, sumV float64
		genreCounts := map[string]int{}
		for idx, a := range analyses {
			if assign[idx] != ci {
				continue
			}
			ids = append(ids, a.ItemID)
			sumBPM += a.BPM
			sumE += a.Energy
			sumV += a.Valence
			if it, ok := items[a.ItemID]; ok {
				for _, g := range it.Genres {
					genreCounts[g]++
				}
			}
		}
		if len(ids) == 0 {
			continue
		}
		n := float64(len(ids))
		meanBPM := sumBPM / n
		meanE := sumE / n
		meanV := sumV / n
		name := labelSoundGroup(meanE, meanV, centroids[ci][3], meanBPM)
		var topGenres []string
		for g := range genreCounts {
			topGenres = append(topGenres, g)
		}
		slices.SortFunc(topGenres, func(a, b string) int { return genreCounts[b] - genreCounts[a] })
		if len(topGenres) > 3 {
			topGenres = topGenres[:3]
		}
		groups = append(groups, core.TasteGroup{
			ID:          fmt.Sprintf("group-%d", ci+1),
			Name:        name,
			Description: fmt.Sprintf("%.0f BPM avg · %d tracks", meanBPM, len(ids)),
			SeedTags:    topGenres,
			TrackIDs:    ids,
			MeanBPM:     meanBPM,
			MeanEnergy:  meanE,
			MeanValence: meanV,
		})
	}
	return groups
}

func labelSoundGroup(energy, valence, acousticness, bpm float64) string {
	switch {
	case energy >= 0.65 && bpm >= 115:
		return "High Energy & Driving"
	case acousticness >= 0.65 && energy < 0.55:
		return "Acoustic & Warm"
	case energy < 0.45 && valence < 0.50:
		return "Late Night & Atmospheric"
	case valence >= 0.60:
		return "Upbeat & Bright"
	default:
		return "Balanced Groove"
	}
}
