// The cases are ported from Peach's tests/test_fc2_metadata.py at commit
// 9ecef3d4; each is named after its Peach test method. Cases of Peach's
// scripts/fetch_fc2_metadata.py (summaries, harvests, candidates) are
// skipped: the Go port has no such script.
package fc2cmadb

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The site's comments end lines with CRLF.
const crlf = "\r\n"

// performerComment marks performers, separated by full-width spaces.
const performerComment = "2664942　ひかり\n2355314　真夏\n2802445　真夏\n1955351　みなみ"

const multiPerformerComment = "1934545　ゆう\n2589532　未歩なな\n2724256　未歩なな　皐月\n*\n1909413　すず"

// splitEquivComment writes each assertion on two lines, the second
// starting with `=`.
const splitEquivComment = "3312576-1\n= 3090722-3\n\n3312576-4\n= 2471432 = 3090722-1 = 4605413"

// inlineEquivComment writes one line each, underscore parts, and lists the
// parts that do not match after `bad:`.
const inlineEquivComment = "3090722=3312576_1++\n2471432=3312576_4\n1912367=1909413=1952605=3312576_10\n\nbad:\n#2\n#3312576-3=9"

func scriptOnly(t *testing.T) {
	t.Skip("tests Peach's scripts/fetch_fc2_metadata.py, which the Go port does not have")
}

func TestComments(t *testing.T) {
	// ParsePerformersTest
	t.Run("test_maps_video_id_to_names", func(t *testing.T) {
		found := ParsePerformers(performerComment)
		if !reflect.DeepEqual(found["2355314"], []string{"真夏"}) || !reflect.DeepEqual(found["1955351"], []string{"みなみ"}) {
			t.Errorf("got = %v, want = 2355314 真夏, 1955351 みなみ", found)
		}
	})
	t.Run("test_keeps_every_name_on_a_co_starred_line", func(t *testing.T) {
		if got, want := ParsePerformers(multiPerformerComment)["2724256"], []string{"未歩なな", "皐月"}; !reflect.DeepEqual(got, want) {
			t.Errorf("got = %v, want = %v", got, want)
		}
	})
	t.Run("test_ignores_decorations_and_equivalence_lines", func(t *testing.T) {
		if _, ok := ParsePerformers(multiPerformerComment)["*"]; ok {
			t.Errorf("got = a * entry, want = none")
		}
		if got := ParsePerformers(inlineEquivComment); len(got) != 0 {
			t.Errorf("got = %v, want = none", got)
		}
	})
	// ParseEquivalencesTest
	t.Run("test_joins_a_continuation_line_onto_its_subject", func(t *testing.T) {
		groups := ParseEquivalences(splitEquivComment, "")
		if w := []Token{{"3312576", "1"}, {"3090722", "3"}}; !containsGroup(groups, w) {
			t.Errorf("got = %v, want = containing %v", groups, w)
		}
	})
	t.Run("test_reads_underscore_parts_and_long_chains", func(t *testing.T) {
		groups := ParseEquivalences(inlineEquivComment, "")
		for _, w := range [][]Token{
			{{"2471432", ""}, {"3312576", "4"}},
			{{"1912367", ""}, {"1909413", ""}, {"1952605", ""}, {"3312576", "10"}},
		} {
			if !containsGroup(groups, w) {
				t.Errorf("got = %v, want = containing %v", groups, w)
			}
		}
	})
	t.Run("test_stops_at_the_bad_section", func(t *testing.T) {
		groups := ParseEquivalences(inlineEquivComment, "")
		for _, g := range groups {
			for _, tok := range g {
				if tok.Video == "9" {
					t.Errorf("got = %v, want = nothing after bad:", groups)
				}
			}
		}
	})
	// CollectionTest
	t.Run("test_counts_distinct_parts_of_this_id", func(t *testing.T) {
		parts := CollectionParts("3312576", ParseEquivalences(splitEquivComment+"\n"+inlineEquivComment, ""))
		if parts["1"] != "3090722" || parts["4"] != "2471432" || len(parts) < 3 {
			t.Errorf("got = %v, want = 1→3090722, 4→2471432 and at least 3 parts", parts)
		}
	})
	t.Run("test_a_standalone_work_is_not_a_collection", func(t *testing.T) {
		if got := CollectionParts("2471432", ParseEquivalences("2471432 = 4605413", "")); len(got) != 0 {
			t.Errorf("got = %v, want = none", got)
		}
	})
	// SummariseTest
	t.Run("test_withholds_the_cover_from_a_collection", scriptOnly)
	t.Run("test_keeps_the_cover_for_a_single_work", scriptOnly)
	t.Run("test_upgrades_fc2_listing_thumbnail_to_the_measured_1200px_rendition", scriptOnly)
	t.Run("test_ranks_performers_by_how_many_comments_name_them", scriptOnly)
	// MetadataCandidateTest
	t.Run("test_translates_only_reviewed_fc2_tags_and_deduplicates_synonyms", scriptOnly)
	t.Run("test_article_title_tags_and_cover_evidence_enter_the_unified_review_shape", scriptOnly)
	// HarvestTest
	t.Run("test_keeps_markings_for_video_ids_we_do_not_own", scriptOnly)
	t.Run("test_records_which_page_a_marking_came_from", scriptOnly)
	t.Run("test_equivalence_members_are_kept_both_ways", scriptOnly)
	// RealWorldShapesTest
	t.Run("test_reads_a_full_width_equals_sign", func(t *testing.T) {
		got := ParseEquivalences("＝2407240", "4143616")
		if w := [][]Token{{{"4143616", ""}, {"2407240", ""}}}; !reflect.DeepEqual(got, w) {
			t.Errorf("got = %v, want = %v", got, w)
		}
	})
	t.Run("test_an_equals_line_without_a_subject_is_dropped", func(t *testing.T) {
		if got := ParseEquivalences("＝2407240", ""); len(got) != 0 {
			t.Errorf("got = %v, want = none", got)
		}
	})
	t.Run("test_reads_a_name_followed_by_work_links", func(t *testing.T) {
		body := strings.Join([]string{"剛毛マキちゃん", "https://fc2ppvdb.com/articles/3701252", "https://fc2ppvdb.com/articles/4078398"}, crlf)
		found := ParsePerformers(body)
		for _, v := range []string{"3701252", "4078398"} {
			if !reflect.DeepEqual(found[v], []string{"剛毛マキちゃん"}) {
				t.Errorf("%s: got = %v, want = [剛毛マキちゃん]", v, found[v])
			}
		}
	})
	t.Run("test_link_listing_without_a_single_name_is_not_guessed", func(t *testing.T) {
		body := strings.Join([]string{"同一人？", "たぶん", "https://fc2ppvdb.com/articles/3701252"}, crlf)
		if got := ParsePerformers(body); len(got) != 0 {
			t.Errorf("got = %v, want = none", got)
		}
	})
	// BackfillTest
	t.Run("test_takes_performers_marked_on_another_works_page", scriptOnly)
	t.Run("test_keeps_equivalents_found_on_the_works_own_page", scriptOnly)
	// PageCommentsTest
	t.Run("test_deduplicates_the_two_overlapping_comment_lists", func(t *testing.T) {
		// Peach also checks the summary's votes, which is the script's.
		props := map[string]any{
			"comments": map[string]any{"data": []any{map[string]any{"id": 7, "body": "2355314　真夏"}}},
			"article": map[string]any{"comments": []any{
				map[string]any{"id": 7, "body": "2355314　真夏"},
				map[string]any{"id": 8, "body": "2355314　ひかり"},
			}},
		}
		if got := len(PageComments(props)); got != 2 {
			t.Errorf("got = %d, want = 2", got)
		}
	})
}

func containsGroup(groups [][]Token, want []Token) bool {
	return slices.ContainsFunc(groups, func(g []Token) bool { return slices.Equal(g, want) })
}
