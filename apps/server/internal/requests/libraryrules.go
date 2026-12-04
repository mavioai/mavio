package requests

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/mavioai/mavio/libs/core"
)

// Destination is where a title is added: the library and the quality
// profile it is wanted with.
type Destination struct {
	// RuleID is the library rule that chose them; zero when the request
	// settings did.
	RuleID           core.ID
	LibraryID        core.ID
	QualityProfileID core.ID
	// Anime is a series Seerr tells as anime, added as SeriesAnime.
	Anime bool
}

// tmdbGenrePrefix is the namespace of the genre keys of TMDB's genres,
// which titles' genre references carry.
const tmdbGenrePrefix = "tmdb:"

// ruleSubject is what library rules look at of a title: its genre
// references are TMDB's, as the TMDB provider gives them first.
func (t *Title) ruleSubject() core.LibraryRuleSubject {
	s := core.LibraryRuleSubject{
		Kind: t.Kind, Year: t.Year, OriginalLanguage: t.OriginalLanguage, Countries: t.ProductionCountries,
	}
	for _, g := range t.GenreRefs {
		s.GenreKeys = append(s.GenreKeys, tmdbGenrePrefix+g.ID)
	}
	return s
}

// destination returns where a title goes: the first library rule that
// holds for it, else the request settings' library and profile, those of
// anime for anime series when set. A rule without a quality profile, or
// whose profile is gone, takes the settings'.
func (s *Service) destination(ctx context.Context, t *Title) (Destination, error) {
	set := s.settings()
	var d Destination
	switch t.Kind {
	case core.KindMovie:
		d.LibraryID, d.QualityProfileID = set.MovieLibraryID, set.MovieQualityProfileID
	case core.KindSeries:
		d.LibraryID, d.QualityProfileID = set.SeriesLibraryID, set.SeriesQualityProfileID
		if d.Anime = t.Anime(); d.Anime {
			d.LibraryID = cmp.Or(set.AnimeLibraryID, d.LibraryID)
			d.QualityProfileID = cmp.Or(set.AnimeQualityProfileID, d.QualityProfileID)
		}
	}
	rules, err := s.Store.LibraryRules().List(ctx)
	if err != nil {
		return Destination{}, fmt.Errorf("list library rules: %w", err)
	}
	r, ok := core.MatchLibraryRule(rules, t.ruleSubject())
	if !ok {
		return d, nil
	}
	d.RuleID, d.LibraryID = r.ID, r.LibraryID
	if r.QualityProfileID.IsZero() {
		return d, nil
	}
	switch _, err := s.Store.QualityProfiles().Get(ctx, r.QualityProfileID); {
	case err == nil:
		d.QualityProfileID = r.QualityProfileID
	case !errors.Is(err, core.ErrNotFound):
		return Destination{}, err
	}
	return d, nil
}

// Destination looks a movie or series up by its TMDB ID and returns where
// it goes when added, as approved requests are.
func (s *Service) Destination(ctx context.Context, kind core.ItemKind, tmdbID int) (Destination, error) {
	t, err := s.Title(ctx, kind, tmdbID)
	if err != nil {
		return Destination{}, err
	}
	return s.destination(ctx, &t)
}
