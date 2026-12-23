package subtitles

import (
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/subtitle"
)

func TestNextSegmentCutOverlap(t *testing.T) {
	// Continuous speech for 650s (no pauses): should produce an 8s overlap.
	nWindows := int(650*time.Second/speechWindow) + 1
	continuous := make(voice, nWindows)
	for i := range continuous {
		continuous[i] = 0.9
	}
	end, nextStart := nextSegmentCut(continuous, 0, segmentLength)
	if end-nextStart != chunkOverlap {
		t.Errorf("continuous speech overlap = %s, want = %s (end=%s, nextStart=%s)", end-nextStart, chunkOverlap, end, nextStart)
	}

	// Clean 2s pause at 590s: should produce zero overlap.
	withPause := make(voice, nWindows)
	for i := range withPause {
		withPause[i] = 0.9
	}
	for ts := 589 * time.Second; ts <= 591*time.Second; ts += speechWindow {
		withPause[window(ts)] = 0.05
	}
	end, nextStart = nextSegmentCut(withPause, 0, segmentLength)
	if end != nextStart {
		t.Errorf("clean pause cut has overlap: end=%s, nextStart=%s, want equal", end, nextStart)
	}
	if end < 589*time.Second || end > 591*time.Second {
		t.Errorf("clean pause end = %s, want within [589s, 591s]", end)
	}
}

func TestMergeSegmentCues(t *testing.T) {
	t.Run("no_overlap_appends", func(t *testing.T) {
		prev := []subtitle.Cue{{Start: 1 * time.Second, End: 3 * time.Second, Text: "Hello"}}
		next := []subtitle.Cue{{Start: 5 * time.Second, End: 7 * time.Second, Text: "World"}}
		got := mergeSegmentCues(prev, next, 4*time.Second, 4*time.Second)
		if len(got) != 2 || got[0].Text != "Hello" || got[1].Text != "World" {
			t.Fatalf("got = %+v, want [Hello, World]", got)
		}
	})

	t.Run("exact_midpoint_merge", func(t *testing.T) {
		// Overlap window [592s, 600s]: 3 shared cues.
		prev := []subtitle.Cue{
			{Start: 588 * time.Second, End: 591 * time.Second, Text: "Before overlap"},
			{Start: 592 * time.Second, End: 594 * time.Second, Text: "First shared line"},
			{Start: 595 * time.Second, End: 597 * time.Second, Text: "Second shared line"},
			{Start: 598 * time.Second, End: 600 * time.Second, Text: "Third shared li"}, // slightly clipped at end
		}
		next := []subtitle.Cue{
			{Start: 592 * time.Second, End: 594 * time.Second, Text: "First shared line"},
			{Start: 595 * time.Second, End: 597 * time.Second, Text: "Second shared line"},
			{Start: 598 * time.Second, End: 600 * time.Second, Text: "Third shared line"},
			{Start: 601 * time.Second, End: 604 * time.Second, Text: "After overlap"},
		}
		got := mergeSegmentCues(prev, next, 592*time.Second, 600*time.Second)
		want := []string{"Before overlap", "First shared line", "Second shared line", "Third shared line", "After overlap"}
		if len(got) != len(want) {
			t.Fatalf("len(got) = %d (%+v), want = %d", len(got), got, len(want))
		}
		for i, w := range want {
			if got[i].Text != w {
				t.Errorf("got[%d].Text = %q, want = %q", i, got[i].Text, w)
			}
		}
	})

	t.Run("single_truncated_boundary_prefers_complete", func(t *testing.T) {
		prev := []subtitle.Cue{
			{Start: 588 * time.Second, End: 591 * time.Second, Text: "Earlier"},
			{Start: 595 * time.Second, End: 600 * time.Second, Text: "お二人とも人妻"},
		}
		next := []subtitle.Cue{
			{Start: 595 * time.Second, End: 601 * time.Second, Text: "お二人とも人妻ですよね"},
			{Start: 602 * time.Second, End: 605 * time.Second, Text: "はいそうです"},
		}
		got := mergeSegmentCues(prev, next, 592*time.Second, 600*time.Second)
		want := []string{"Earlier", "お二人とも人妻ですよね", "はいそうです"}
		if len(got) != len(want) {
			t.Fatalf("len(got) = %d (%+v), want = %d", len(got), got, len(want))
		}
		for i, w := range want {
			if got[i].Text != w {
				t.Errorf("got[%d].Text = %q, want = %q", i, got[i].Text, w)
			}
		}
	})

	t.Run("timestamp_fallback_when_no_text_match", func(t *testing.T) {
		prev := []subtitle.Cue{
			{Start: 592 * time.Second, End: 595 * time.Second, Text: "Completely different A"},
			{Start: 597 * time.Second, End: 600 * time.Second, Text: "Garbled end B"},
		}
		next := []subtitle.Cue{
			{Start: 592 * time.Second, End: 595 * time.Second, Text: "Garbled start X"},
			{Start: 597 * time.Second, End: 600 * time.Second, Text: "Clean continuation Y"},
		}
		got := mergeSegmentCues(prev, next, 592*time.Second, 600*time.Second)
		want := []string{"Completely different A", "Clean continuation Y"}
		if len(got) != len(want) {
			t.Fatalf("len(got) = %d (%+v), want = %d", len(got), got, len(want))
		}
		for i, w := range want {
			if got[i].Text != w {
				t.Errorf("got[%d].Text = %q, want = %q", i, got[i].Text, w)
			}
		}
	})
}
