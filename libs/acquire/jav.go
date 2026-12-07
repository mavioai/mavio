package acquire

import (
	"context"
	"regexp"
	"strings"

	"github.com/mavioai/mavio/libs/jav"
	"github.com/mavioai/mavio/libs/release"
)

// FindJAV finds the wanted JAV work of a code key: the work and its item,
// or nil when no wanted work has it.
type FindJAV func(ctx context.Context, key string, r *Release, s *Search) (*Target, *Item, error)

// ReasonCompilation rejects a release of several works.
const ReasonCompilation Reason = "compilation"

var (
	// reTrailer marks trailers and samples, which are no works.
	reTrailer = regexp.MustCompile(`(?i)(^|[^a-z])(trailers?|samples?|previews?)([^a-z]|$)|予告|预告|サンプル|样片`)
	// reTokens splits a title into the tokens codes are read from.
	reTokens = regexp.MustCompile(`[^\s\[\]()（）【】{}、,，/|_+]+`)
)

// DecideJAV makes decisions on JAV releases as DecideMovies does on
// movies, matching them by code: a release names the work whose code key
// it carries, only that work. Its quality is parsed as a movie's, its
// language is the work's (Japanese, or Korean for MIB) unless it says
// otherwise, and its variant is what libs/jav reads beside the code.
// Trailers, samples and compilations of several codes are rejected.
// Releases without a code are left out, unless they were searched for.
func (e *Engine) DecideJAV(ctx context.Context, releases []*Release, s *Search, pushed bool, find FindJAV) []Decision {
	var decisions []Decision
	for _, r := range releases {
		if d, ok := e.decideJAV(ctx, r, s, pushed, find); ok {
			decisions = append(decisions, d)
		}
	}
	return decisions
}

func (e *Engine) decideJAV(ctx context.Context, r *Release, s *Search, pushed bool, find FindJAV) (Decision, bool) {
	code, hints, ok := jav.FromRelease(r.Title)
	c := &Candidate{
		Release: r, Source: sourceOf(s, pushed),
		Quality:   ModelOf(javQuality(r.Title)),
		Languages: release.ParseLanguages(r.Title, release.Movie),
		Variant:   hints.Variant,
		JAV:       true,
	}
	if !ok {
		if s == nil {
			return Decision{}, false
		}
		return Decision{Candidate: c, Rejections: []Rejection{*Reject(ReasonUnableToParse, "unableToParse", "Unable to parse release")}}, true
	}
	target, item, err := find(ctx, code.Key, r, s)
	if err != nil {
		e.logger().ErrorContext(ctx, "couldn't process release", "release", r.Title, "error", err)
		return Decision{Candidate: c, Rejections: []Rejection{*Reject(ReasonError, "error", "Unexpected error processing release")}}, true
	}
	if target == nil {
		return Decision{Candidate: c, Rejections: []Rejection{*Reject(ReasonUnknownTarget, "unknownWork", "Unknown work. No wanted work has the code {code}", "code", code.Display)}}, true
	}
	c.Target = target
	if item != nil {
		c.Items = []*Item{item}
	}
	if len(c.Languages) == 0 || (len(c.Languages) == 1 && c.Languages[0] == release.LanguageUnknown) {
		c.Languages = []release.Language{target.OriginalLanguage}
	}
	c.Formats = MatchFormats(e.Env.Formats, c.formatInput(r.Title))
	if target.Profile != nil {
		c.FormatScore = target.Profile.FormatScore(c.Formats)
	}
	switch {
	case reTrailer.MatchString(r.Title):
		return Decision{Candidate: c, Rejections: []Rejection{*Reject(ReasonSample, "trailer", "Trailer or sample, not the work")}}, true
	case compilation(r.Title, code.Key):
		return Decision{Candidate: c, Rejections: []Rejection{*Reject(ReasonCompilation, "compilation", "Compilation of several works")}}, true
	}
	return e.Evaluate(ctx, c, s), true
}

// javQuality parses a JAV release's quality as a movie's, but a quality
// only a file extension gives (SSIS-338C.mp4 as SDTV) is Unknown: JAV's
// releases are named after their files, so the extension says nothing of
// the video, and an Unknown release is ranked by its formats instead of
// below every titled .mp4.
func javQuality(title string) release.ParsedQuality {
	q := release.ParseQuality(title, release.Movie)
	if q.ResolutionDetection == release.DetectedExtension {
		q.Quality = release.Unknown
	}
	return q
}

// compilation reports whether a title names a work besides key's.
func compilation(title, key string) bool {
	for _, token := range reTokens.FindAllString(title, -1) {
		if code, _, ok := jav.FromRelease(token); ok && code.Key != key && !strings.EqualFold(code.Key, key) {
			return true
		}
	}
	return false
}
