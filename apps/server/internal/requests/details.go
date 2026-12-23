package requests

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/metadata"
)

// TitleDetails is a title's page, as Seerr's GET /movie/:id and /tv/:id
// (server/routes/movie.ts, tv.ts): what the metadata providers tell of
// it, marked with what the server has of it and of each season.
type TitleDetails struct {
	Title
	Status MediaStatus
	// ItemID is its movie or series in a library, if any.
	ItemID core.ID
	// Requests are its active requests, newest first.
	Requests    []core.Request
	Requestable bool
	// Seasons are a series' seasons, by number; specials only when the
	// request settings allow them.
	Seasons []SeasonStatus
}

// SeasonStatus is what the server has of a season of a series, as
// Seerr's season statuses.
type SeasonStatus struct {
	Number, Episodes int
	// PremiereDate is its first episode's air date, if known.
	PremiereDate *time.Time
	Status       MediaStatus
	// RequestID is the active request asking for it, if any.
	RequestID     core.ID
	RequestStatus core.RequestStatus
	Requestable   bool
}

// GetTitle returns a title's page for a user: titles above the user's
// rating limit fail with ErrRating, as Seerr's movie and series routes
// hide them, and titles no metadata provider knows with core.ErrNotFound.
// Its names, overview and credits are in a language (ISO 639-1), the
// server's metadata language when empty.
func (s *Service) GetTitle(ctx context.Context, caller core.User, kind core.ItemKind, tmdbID int, language string) (TitleDetails, error) {
	t, err := s.titleIn(ctx, kind, tmdbID, language)
	if err != nil {
		return TitleDetails{}, err
	}
	if !RatingAllowed(&caller, t.Rating, t.Country) {
		return TitleDetails{}, fmt.Errorf("%w: %s is rated %q", ErrRating, t.Name, t.Rating)
	}
	x, err := s.index(ctx, kind)
	if err != nil {
		return TitleDetails{}, err
	}
	st, err := s.titleState(ctx, &caller, &x, kind, tmdbID, t.TvdbID)
	if err != nil {
		return TitleDetails{}, err
	}
	out := TitleDetails{Title: t, Status: st.status, ItemID: st.itemID, Requests: st.active, Requestable: st.requestable}
	if kind == core.KindSeries {
		if out.Seasons, err = s.seasonStatuses(ctx, &caller, t, st); err != nil {
			return TitleDetails{}, err
		}
		// A series known season by season is requestable while a season
		// is.
		if len(out.Seasons) > 0 {
			out.Requestable = slices.ContainsFunc(out.Seasons, func(ss SeasonStatus) bool { return ss.Requestable })
		}
	}
	return out, nil
}

// seasonStatuses marks a series' seasons, those the episode listers tell
// of and those the libraries have, as the series is marked: what the
// libraries have of it, requested when an active request asks for it,
// deleted when they have nothing and a completed request asked for it.
func (s *Service) seasonStatuses(ctx context.Context, u *core.User, t Title, st titleState) ([]SeasonStatus, error) {
	infos, err := s.seasonInfos(ctx, t)
	if err != nil && !errors.Is(err, core.ErrNotFound) {
		return nil, err
	}
	byNumber := map[int]*SeasonStatus{}
	for _, si := range infos {
		byNumber[si.number] = &SeasonStatus{Number: si.number, Episodes: si.episodes, PremiereDate: si.premiere}
	}
	for n, ss := range st.series.seasons {
		if byNumber[n] == nil {
			byNumber[n] = &SeasonStatus{Number: n, Episodes: ss.episodes}
		}
	}
	specials := s.settings().Specials
	may := mayRequest(u, core.KindSeries)
	out := make([]SeasonStatus, 0, len(byNumber))
	for n, season := range byNumber {
		if n == 0 && !specials {
			continue
		}
		if ss := st.series.seasons[n]; ss != nil {
			switch {
			case ss.available():
				season.Status = StatusAvailable
			case ss.files > 0:
				season.Status = StatusPartial
			case ss.wanted:
				season.Status = StatusWanted
			}
		}
		asks := func(r core.Request) bool {
			return slices.ContainsFunc(r.Seasons, func(sr core.SeasonRequest) bool { return sr.Number == n })
		}
		asksWhole := func(r core.Request) bool {
			return slices.ContainsFunc(r.Seasons, func(sr core.SeasonRequest) bool { return sr.Number == n && len(sr.Episodes) == 0 })
		}
		wholeRequested := false
		if i := slices.IndexFunc(st.active, asks); i >= 0 {
			r := st.active[i]
			season.RequestID, season.RequestStatus = r.ID, r.Status
			wholeRequested = slices.ContainsFunc(st.active, asksWhole)
			if season.Status == StatusNone {
				season.Status = StatusRequested
			}
		}
		if season.Status == StatusNone && slices.ContainsFunc(st.all, func(r core.Request) bool {
			return r.Status == core.RequestCompleted && asks(r)
		}) {
			season.Status = StatusDeleted
		}
		if st.blocked {
			season.Status = StatusBlocklisted
		}
		// A season remains requestable when not available, not blocklisted,
		// not whole-season monitored, and not covered by an active whole-season
		// request (so users can incrementally request additional episodes).
		wholeWanted := st.series.seasons[n] != nil && st.series.seasons[n].wanted
		season.Requestable = may && !st.blocked && !wholeWanted && !wholeRequested && season.Status != StatusAvailable
		out = append(out, *season)
	}
	slices.SortFunc(out, func(a, b SeasonStatus) int { return cmp.Compare(a.Number, b.Number) })
	return out, nil
}

// Episode is an episode of a season, as Seerr's season page lists it.
type Episode struct {
	Number   int
	Name     string
	Overview string
	// AirDate is when it first aired, if known.
	AirDate *time.Time
	// StillURL is a frame of it, if any.
	StillURL string
	// Status is what the server has of this episode: available, wanted,
	// requested, or none.
	Status MediaStatus
}

// GetSeason lists the episodes of a series' season for a user, in episode
// order, with their names and overviews in a language (ISO 639-1), the
// server's metadata language when empty: series above the user's rating
// limit fail with ErrRating, and seasons no episode lister knows with
// core.ErrNotFound.
func (s *Service) GetSeason(ctx context.Context, caller core.User, tmdbID, number int, language string) ([]Episode, error) {
	t, err := s.titleIn(ctx, core.KindSeries, tmdbID, language)
	if err != nil {
		return nil, err
	}
	if !RatingAllowed(&caller, t.Rating, t.Country) {
		return nil, fmt.Errorf("%w: %s is rated %q", ErrRating, t.Name, t.Rating)
	}
	_, server := s.region()
	list, err := s.episodeList(ctx, t, cmp.Or(language, server))
	if err != nil {
		return nil, err
	}
	var ss *seasonState
	if m, err := s.findMedia(ctx, core.KindSeries, tmdbID, t.TvdbID); err == nil {
		if st, err := s.seriesState(ctx, m); err == nil {
			ss = st.seasons[number]
		}
	}
	active, _ := s.activeRequests(ctx, core.KindSeries, tmdbID)
	epRequested := func(ep int) bool {
		for _, r := range active {
			for _, sr := range r.Seasons {
				if sr.Number == number && (len(sr.Episodes) == 0 || slices.Contains(sr.Episodes, ep)) {
					return true
				}
			}
		}
		return false
	}
	var out []Episode
	for _, ep := range list.Episodes {
		it := ep.Item
		if it.ParentIndexNumber == nil || *it.ParentIndexNumber != number || it.IndexNumber == nil {
			continue
		}
		num := *it.IndexNumber
		e := Episode{Number: num, Name: it.Name, Overview: it.Overview, AirDate: it.PremiereDate}
		if i := slices.IndexFunc(ep.RemoteImages, func(im metadata.RemoteImage) bool { return im.Kind == core.ImagePrimary }); i >= 0 {
			e.StillURL = ep.RemoteImages[i].URL
		}
		switch {
		case ss != nil && ss.episodeFiles[num]:
			e.Status = StatusAvailable
		case ss != nil && (ss.wanted || ss.episodeWanted[num]):
			e.Status = StatusWanted
		case epRequested(num):
			e.Status = StatusRequested
		}
		out = append(out, e)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: season %d of the series with TMDB ID %d", core.ErrNotFound, number, tmdbID)
	}
	slices.SortFunc(out, func(a, b Episode) int { return cmp.Compare(a.Number, b.Number) })
	return out, nil
}
