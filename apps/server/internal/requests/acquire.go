package requests

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/mavioai/mavio/apps/server/internal/acquisition"
	"github.com/mavioai/mavio/libs/core"
)

// errNoAcquisition is a server without an acquisition runtime.
var errNoAcquisition = errors.New("acquisition is not running")

// acquire makes an approved request's movie or seasons wanted, as Seerr's
// MediaRequestSubscriber sends approved requests to Radarr and Sonarr,
// and sets the request's item.
func (s *Service) acquire(ctx context.Context, r *core.Request) error {
	if s.Acquisition == nil {
		return errNoAcquisition
	}
	if r.Kind == core.KindMovie {
		return s.acquireMovie(ctx, r)
	}
	return s.acquireSeries(ctx, r)
}

// acquireMovie adds the movie to the requests' movie library, searching
// for it, unless a library has it: a movie with its file or wanted is
// left as it is, another one is wanted and searched for.
func (s *Service) acquireMovie(ctx context.Context, r *core.Request) error {
	set := s.settings()
	dest := Destination{LibraryID: set.MovieLibraryID, QualityProfileID: set.MovieQualityProfileID}
	switch t, err := s.Title(ctx, core.KindMovie, r.TmdbID); {
	case err == nil:
		if dest, err = s.destination(ctx, &t); err != nil {
			return err
		}
	case ctx.Err() != nil:
		return ctx.Err()
	default:
		s.logger().WarnContext(ctx, "couldn't look movie up; library rules not applied", "tmdb", r.TmdbID, "err", err)
	}
	m, err := s.findMedia(ctx, core.KindMovie, r.TmdbID, 0)
	if err != nil {
		return err
	}
	status, itemID, err := s.movieStatus(ctx, m)
	if err != nil {
		return err
	}
	switch {
	case status == StatusAvailable || status == StatusWanted:
		r.ItemID = itemID
		if status == StatusWanted {
			_, err = s.Acquisition.QueueSearch(ctx, []core.ID{itemID}, false)
		}
		return err
	case dest.QualityProfileID.IsZero():
		return errors.New("no quality profile is set for movie requests")
	case !itemID.IsZero():
		it, err := s.Store.Items().Get(ctx, itemID)
		if err != nil {
			return err
		}
		if err := s.want(ctx, &it, core.Wanted{QualityProfileID: dest.QualityProfileID, MinimumAvailability: set.MinimumAvailability}); err != nil {
			return err
		}
		r.ItemID = it.ID
		_, err = s.Acquisition.QueueSearch(ctx, []core.ID{it.ID}, false)
		return err
	case dest.LibraryID.IsZero():
		return errors.New("no library is set for movie requests")
	}
	it, _, err := s.Acquisition.AddMovie(ctx, acquisition.NewMovie{
		LibraryID: dest.LibraryID, TmdbID: r.TmdbID, QualityProfileID: dest.QualityProfileID,
		MinimumAvailability: set.MinimumAvailability, Search: true,
	})
	if err != nil {
		return fmt.Errorf("add movie: %w", err)
	}
	r.ItemID = it.ID
	return nil
}

// want makes an item of a library wanted, monitored.
func (s *Service) want(ctx context.Context, it *core.Item, w core.Wanted) error {
	w.ItemID, w.AddedAt = it.ID, s.now()
	if w.MinimumAvailability == "" && it.Kind == core.KindMovie {
		w.MinimumAvailability = core.AvailabilityReleased
	}
	if err := s.Store.Wanted().Put(ctx, &w); err != nil {
		return err
	}
	if !it.Monitored {
		it.Monitored = true
		return s.Store.Items().Upsert(ctx, *it)
	}
	return nil
}

// acquireSeries adds the series to the requests' show library, unless a
// library has it, which is then wanted; the requested seasons are
// monitored and searched for, as Seerr asks Sonarr to.
func (s *Service) acquireSeries(ctx context.Context, r *core.Request) error {
	set := s.settings()
	// The library rules choose the library and profile; else anime series
	// go to the anime library and profile when set, as Seerr's
	// MediaRequestSubscriber picks activeAnimeDirectory and
	// activeAnimeProfileId. Anime series are numbered as anime.
	dest := Destination{LibraryID: set.SeriesLibraryID, QualityProfileID: set.SeriesQualityProfileID}
	switch t, err := s.Title(ctx, core.KindSeries, r.TmdbID); {
	case err == nil:
		if r.TvdbID == 0 {
			r.TvdbID = t.TvdbID
		}
		if dest, err = s.destination(ctx, &t); err != nil {
			return err
		}
	case ctx.Err() != nil:
		return ctx.Err()
	case r.TvdbID == 0:
		return err
	default:
		s.logger().WarnContext(ctx, "couldn't look series up; taken as not anime", "tmdb", r.TmdbID, "err", err)
	}
	libraryID, profileID := dest.LibraryID, dest.QualityProfileID
	var seriesType *core.SeriesType
	if dest.Anime {
		seriesType = new(core.SeriesAnime)
	}
	if r.TvdbID == 0 && r.TmdbID == 0 {
		return errors.New("no metadata provider knows the series' TVDB or TMDB ID")
	}
	m, err := s.findMedia(ctx, core.KindSeries, r.TmdbID, r.TvdbID)
	if err != nil {
		return err
	}
	st, err := s.seriesState(ctx, m)
	if err != nil {
		return err
	}
	if profileID.IsZero() && !st.wanted {
		return errors.New("no quality profile is set for series requests")
	}
	var series core.Item
	switch {
	case !st.itemID.IsZero():
		if series, err = s.Store.Items().Get(ctx, st.itemID); err != nil {
			return err
		}
		if !st.wanted {
			w := core.Wanted{QualityProfileID: profileID, MonitorNewItems: set.MonitorNewItems, SeasonFolder: set.SeasonFolder}
			if err := s.want(ctx, &series, w); err != nil {
				return err
			}
		}
	case libraryID.IsZero():
		return errors.New("no library is set for series requests")
	default:
		series, _, err = s.Acquisition.AddSeries(ctx, acquisition.NewSeries{
			LibraryID: libraryID, TvdbID: r.TvdbID, TmdbID: r.TmdbID, QualityProfileID: profileID, SeriesType: seriesType,
			SeasonFolder: set.SeasonFolder, Monitor: acquisition.MonitorNone, MonitorNewItems: set.MonitorNewItems,
		})
		if err != nil {
			return fmt.Errorf("add series: %w", err)
		}
	}
	r.ItemID = series.ID
	wholeNumbers := map[int]bool{}
	episodeRequests := map[int]map[int]bool{}
	for _, sr := range r.Seasons {
		if len(sr.Episodes) == 0 {
			wholeNumbers[sr.Number] = true
		} else {
			m := map[int]bool{}
			for _, ep := range sr.Episodes {
				m[ep] = true
			}
			episodeRequests[sr.Number] = m
		}
	}

	var monitorIDs []core.ID
	var foundWhole []int
	foundEpisodes := map[int][]core.ID{}

	if len(wholeNumbers) > 0 {
		for it, err := range s.Store.Items().Walk(ctx, core.ItemQuery{
			ParentID: series.ID, Kinds: []core.ItemKind{core.KindSeason}, IncludeVirtual: true, IncludeMissing: true,
		}) {
			if err != nil {
				return err
			}
			if it.IndexNumber != nil && wholeNumbers[*it.IndexNumber] {
				monitorIDs = append(monitorIDs, it.ID)
				foundWhole = append(foundWhole, *it.IndexNumber)
			}
		}
	}
	if len(episodeRequests) > 0 {
		for it, err := range s.Store.Items().Walk(ctx, core.ItemQuery{
			ParentID: series.ID, Recursive: true, Kinds: []core.ItemKind{core.KindEpisode}, IncludeVirtual: true, IncludeMissing: true,
		}) {
			if err != nil {
				return err
			}
			if it.ParentIndexNumber == nil || it.IndexNumber == nil {
				continue
			}
			if want := episodeRequests[*it.ParentIndexNumber]; want[*it.IndexNumber] {
				monitorIDs = append(monitorIDs, it.ID)
				foundEpisodes[*it.ParentIndexNumber] = append(foundEpisodes[*it.ParentIndexNumber], it.ID)
			}
		}
	}
	if len(monitorIDs) == 0 {
		return fmt.Errorf("%s has none of seasons %v", series.Name, r.SeasonNumbers())
	}
	if err := s.Acquisition.SetMonitored(ctx, monitorIDs, true); err != nil {
		return err
	}
	slices.Sort(foundWhole)
	for _, n := range foundWhole {
		if _, err := s.Acquisition.QueueEpisodeSearch(ctx, acquisition.EpisodeSearchPayload{
			Scope: acquisition.ScopeSeason, SeriesID: series.ID, SeasonNumber: n,
		}); err != nil {
			return err
		}
	}
	// For episode-specific requests, search each episode individually when a
	// handful are requested; for larger batches, queue one season search so
	// indexers are not flooded (acquisition only grabs monitored episodes).
	const episodeSearchThreshold = 10
	epSeasons := make([]int, 0, len(foundEpisodes))
	for n := range foundEpisodes {
		epSeasons = append(epSeasons, n)
	}
	slices.Sort(epSeasons)
	for _, n := range epSeasons {
		ids := foundEpisodes[n]
		if len(ids) > episodeSearchThreshold {
			if _, err := s.Acquisition.QueueEpisodeSearch(ctx, acquisition.EpisodeSearchPayload{
				Scope: acquisition.ScopeSeason, SeriesID: series.ID, SeasonNumber: n,
			}); err != nil {
				return err
			}
			continue
		}
		if _, err := s.Acquisition.QueueEpisodeSearch(ctx, acquisition.EpisodeSearchPayload{
			Scope: acquisition.ScopeEpisodes, SeriesID: series.ID, SeasonNumber: n, EpisodeIDs: ids,
		}); err != nil {
			return err
		}
	}
	return nil
}
