package subtitles

import (
	"slices"
	"strings"
	"time"

	"github.com/mavioai/mavio/libs/subtitle"
)

const (
	// mergeMargin widens the overlap inspection window slightly so cues
	// starting just before or ending just after the overlap boundary are
	// still candidates for alignment.
	mergeMargin = 2 * time.Second
	// mergeMaxTimeDrift is the largest start-time difference allowed
	// between two cues considered to represent the same utterance in an
	// overlapping segment boundary.
	mergeMaxTimeDrift = 5 * time.Second
	// mergeMinSimilarity is the minimum normalized rune similarity for two
	// cues in an overlap window to be treated as matching.
	mergeMinSimilarity = 0.70
)

// mergeSegmentCues stitches the cues of a new segment (next) onto the
// accumulated cues (prev). When overlapEnd <= overlapStart (a clean
// silence cut), next is appended directly. When adjacent segments overlap
// across [overlapStart, overlapEnd], mergeSegmentCues finds the best
// text-aligned run in the overlap window and splices at its midpoint so
// boundary words are neither dropped nor duplicated; if no text match is
// found, it falls back to splitting at the overlap midpoint timestamp.
func mergeSegmentCues(prev, next []subtitle.Cue, overlapStart, overlapEnd time.Duration) []subtitle.Cue {
	if len(prev) == 0 {
		return slices.Clone(next)
	}
	if len(next) == 0 {
		return prev
	}
	if overlapEnd <= overlapStart {
		return append(prev, next...)
	}

	winStart := overlapStart - mergeMargin
	winEnd := overlapEnd + mergeMargin

	prevIdx := len(prev)
	for i := len(prev) - 1; i >= 0; i-- {
		if prev[i].End < winStart {
			break
		}
		prevIdx = i
	}
	nextEnd := 0
	for nextEnd < len(next) && next[nextEnd].Start <= winEnd {
		nextEnd++
	}

	left := prev[prevIdx:]
	right := next[:nextEnd]
	if len(left) == 0 || len(right) == 0 {
		return append(prev, next...)
	}

	leftNorm := make([][]rune, len(left))
	for i, c := range left {
		leftNorm[i] = []rune(plainLetters(c.Text))
	}
	rightNorm := make([][]rune, len(right))
	for j, c := range right {
		rightNorm[j] = []rune(plainLetters(c.Text))
	}

	midTime := (overlapStart + overlapEnd) / 2
	bestI, bestJ, bestLen := -1, -1, 0
	bestAvgSim := 0.0
	bestDist := time.Duration(1<<62 - 1)

	for i := range left {
		for j := range right {
			runLen := 0
			simSum := 0.0
			for i+runLen < len(left) && j+runLen < len(right) {
				sim, ok := overlapCueMatch(left[i+runLen], right[j+runLen], leftNorm[i+runLen], rightNorm[j+runLen])
				if !ok {
					break
				}
				simSum += sim
				runLen++
			}
			if runLen == 0 {
				continue
			}
			avgSim := simSum / float64(runLen)
			runMid := (left[i].Start + left[i+runLen-1].End) / 2
			dist := runMid - midTime
			if dist < 0 {
				dist = -dist
			}
			better := runLen > bestLen ||
				(runLen == bestLen && avgSim > bestAvgSim+0.01) ||
				(runLen == bestLen && avgSim >= bestAvgSim-0.01 && dist < bestDist)
			if better {
				bestI, bestJ, bestLen = i, j, runLen
				bestAvgSim = avgSim
				bestDist = dist
			}
		}
	}

	if bestLen == 0 {
		return mergeByTimestamp(prev, next, midTime)
	}

	var out []subtitle.Cue
	if bestLen == 1 {
		// Single matched cue: prefer whichever side heard more of the
		// utterance (the other side may have been truncated at the cut).
		if len(rightNorm[bestJ]) > len(leftNorm[bestI]) {
			out = append(out, prev[:prevIdx+bestI]...)
			out = append(out, next[bestJ:]...)
		} else {
			out = append(out, prev[:prevIdx+bestI+1]...)
			out = append(out, next[bestJ+1:]...)
		}
		return out
	}

	mid := bestLen / 2
	out = append(out, prev[:prevIdx+bestI+mid]...)
	out = append(out, next[bestJ+mid:]...)
	return out
}

// overlapCueMatch reports whether two cues in an overlap window match and
// returns their similarity score in [0, 1].
func overlapCueMatch(a, b subtitle.Cue, aNorm, bNorm []rune) (float64, bool) {
	if len(aNorm) == 0 || len(bNorm) == 0 {
		return 0, false
	}
	drift := a.Start - b.Start
	if drift < 0 {
		drift = -drift
	}
	if drift > mergeMaxTimeDrift {
		return 0, false
	}
	aStr, bStr := string(aNorm), string(bNorm)
	if aStr == bStr {
		return 1.0, true
	}
	sim := runeSimilarity(aNorm, bNorm)
	if sim >= mergeMinSimilarity {
		return sim, true
	}
	// Handle one side being truncated at the segment boundary (substring
	// match covering at least half of the longer cue and >= 4 runes).
	minLen := min(len(aNorm), len(bNorm))
	maxLen := max(len(aNorm), len(bNorm))
	if minLen >= 4 && minLen*2 >= maxLen && (strings.Contains(aStr, bStr) || strings.Contains(bStr, aStr)) {
		return float64(minLen) / float64(maxLen), true
	}
	return 0, false
}

// mergeByTimestamp splices prev and next at midTime using each cue's
// midpoint timestamp when no textual alignment was found in the overlap.
func mergeByTimestamp(prev, next []subtitle.Cue, midTime time.Duration) []subtitle.Cue {
	keepPrev := len(prev)
	for keepPrev > 0 {
		c := prev[keepPrev-1]
		if (c.Start+c.End)/2 < midTime {
			break
		}
		keepPrev--
	}
	skipNext := 0
	for skipNext < len(next) {
		c := next[skipNext]
		if (c.Start+c.End)/2 >= midTime {
			break
		}
		skipNext++
	}
	out := make([]subtitle.Cue, 0, keepPrev+len(next)-skipNext)
	out = append(out, prev[:keepPrev]...)
	out = append(out, next[skipNext:]...)
	return out
}
