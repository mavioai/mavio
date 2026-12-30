package library

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/metadata"
	"github.com/mavioai/mavio/libs/naming"
)

// Lookup is what a metadata provider is told about an item.
type Lookup struct {
	Kind        core.ItemKind
	Name        string
	Year        int
	ExternalIDs map[core.Provider]string
	// SeriesExternalIDs, SeasonNumber and EpisodeNumber place seasons and
	// episodes.
	SeriesExternalIDs           map[core.Provider]string
	SeasonNumber, EpisodeNumber *int
	// SeriesName is the series' name, for seasons and episodes.
	SeriesName string
	// EpisodeNumberEnd is the last episode of the season an episode's
	// file holds, when it holds several; providers return them as one.
	EpisodeNumberEnd *int
	Album            string
	Artists          []string
	// Language (ISO 639-1) and Country (ISO 3166-1 alpha-2) are the
	// library's or the item's preferences.
	Language, Country string
	// DisplayOrder is the series' order, which numbers its seasons and
	// episodes.
	DisplayOrder core.DisplayOrder
	// AllCredits asks for a movie's or series' whole cast and crew, for a
	// title's page, rather than those libraries keep.
	AllCredits bool
	// Code and JAVSystem identify a JAV work.
	Code      string
	JAVSystem core.JAVSystem
}

// Provider fetches metadata from an external source, such as a metadata
// plugin. It returns nil when it knows nothing of the item.
type Provider interface {
	Name() string
	Metadata(ctx context.Context, l Lookup) (*metadata.Result, error)
}

// ImageProvider finds images of items in an external source, such as an
// image plugin.
type ImageProvider interface {
	Name() string
	Images(ctx context.Context, l Lookup) ([]metadata.RemoteImage, error)
}

// Refresher fills in an item's metadata from external providers and local
// NFO files. Local files win over providers, and both over what a scan
// derived from file names; locked items and fields are left alone. It also
// carries out the changes administrators make (manage.go), and writes
// metadata next to the media in libraries saving local metadata.
type Refresher struct {
	Store     core.Store
	Providers []Provider
	// Source, when set, gives the providers instead of Providers, so that
	// providers come and go while the server runs.
	Source func() []Provider
	// Images gives the image providers, which fill in the kinds of images
	// the metadata providers and local files lack; nil means none.
	Images func() []ImageProvider
	// Processors gives the metadata processors, which adjust the merged
	// metadata of items before it is saved; nil means none.
	Processors func() []Processor
	// Generators gives the image generators, which make images of the
	// kinds an item lacks after a refresh, kept in MetadataDir; nil
	// gives none.
	Generators func() []ImageGenerator
	// Local gives the local metadata readers, whose metadata counts after
	// the providers' and before the NFO file's; nil means none.
	Local func() []LocalReader
	// Savers gives the metadata savers, which write metadata beside the
	// media in libraries saving local metadata; nil means none.
	Savers func() []Saver
	// Episodes gives the episode listers, which list the episodes series
	// lack as virtual episodes; nil means none.
	Episodes func() []EpisodeLister
	// NewSeasonMonitored tells whether a season listing episodes adds to
	// a series is monitored, as a series' monitoring of new items does in
	// Sonarr's RefreshSeriesService; nil monitors those of monitored
	// series. Specials added are never monitored.
	NewSeasonMonitored func(ctx context.Context, series core.Item) bool
	// Lyrics downloads lyrics for tracks without any, in libraries that
	// download lyrics; nil downloads none.
	Lyrics *Lyrics
	// Storages opens the storage of library paths; nil opens local
	// folders only.
	Storages *Storages
	// Metadata gives the server's language and country of metadata, used
	// for libraries and items without their own; nil gives none, leaving
	// them to the providers.
	Metadata func() core.MetadataSettings
	// MetadataDir holds the artwork chosen for items whose library does
	// not save local metadata, one folder per item; empty keeps none.
	MetadataDir string
	// Fetch downloads a provider image and keeps its crop; nil leaves
	// provider images where they are instead of saving them next to the
	// media.
	Fetch  func(ctx context.Context, img core.Image) ([]byte, error)
	Logger *slog.Logger
	Now    func() time.Time
}

// ErrNoProvider means that metadata was to be replaced while no metadata
// provider could give it, such as when the library's providers are
// disabled or uninstalled; the item is left as it was.
var ErrNoProvider = errors.New("no metadata provider to replace the metadata from")

// ErrProviderUnavailable is returned by a provider that cannot look items
// up, such as a plugin not configured or stopped since it was listed. A
// refresh passes over it quietly, and does not take it for an answer.
var ErrProviderUnavailable = errors.New("metadata provider unavailable")

// RefreshOptions changes how Refresh works.
type RefreshOptions struct {
	// ReplaceMetadata forgets what providers gave before, except external
	// IDs and locked fields, and ignores the item's NFO file, so that
	// nothing stale outlives the refresh. In libraries saving local
	// metadata, the artwork beside the media is ignored too, to be
	// replaced by the providers'.
	ReplaceMetadata bool
}

func (r *Refresher) logger() *slog.Logger {
	if r.Logger != nil {
		return r.Logger
	}
	return slog.New(slog.DiscardHandler)
}

// providers returns the metadata providers a library uses, in its order.
func (r *Refresher) providers(lib core.Library) []Provider {
	all := r.Providers
	if r.Source != nil {
		all = r.Source()
	}
	return ordered(all, lib.Providers.Metadata)
}

func (r *Refresher) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Refresh refreshes one item of lib.
func (r *Refresher) Refresh(ctx context.Context, lib core.Library, itemID core.ID) error {
	_, err := r.RefreshWith(ctx, lib, itemID, RefreshOptions{})
	return err
}

// RefreshWith refreshes one item of lib and returns it.
func (r *Refresher) RefreshWith(ctx context.Context, lib core.Library, itemID core.ID, opts RefreshOptions) (core.Item, error) {
	it, err := r.Store.Items().Get(ctx, itemID)
	if err != nil {
		return it, err
	}
	if it.Locked {
		return it, nil
	}
	var local *metadata.Result
	if !opts.ReplaceMetadata {
		if local, err = r.readNFO(ctx, lib, it); err != nil {
			r.logger().WarnContext(ctx, "reading NFO failed", "item", it.ID, "err", err)
		}
	}
	// Chosen artwork comes first, then artwork beside the media, then what
	// the NFO names.
	art := r.storedArt(it)
	if !opts.ReplaceMetadata || !lib.SaveLocalMetadata {
		for _, img := range r.localArt(ctx, lib, it) {
			if !slices.ContainsFunc(art, func(a metadata.LocalImage) bool { return a.Kind == img.Kind && img.Kind != core.ImageBackdrop }) {
				art = append(art, img)
			}
		}
	}
	if len(art) > 0 {
		if local == nil {
			local = &metadata.Result{}
		}
		for _, img := range local.LocalImages {
			if !slices.ContainsFunc(art, func(a metadata.LocalImage) bool { return a.Kind == img.Kind }) {
				art = append(art, img)
			}
		}
		local.LocalImages = art
	}
	// Locks recorded in the local file hold against providers too.
	if local != nil {
		if len(local.Item.LockedFields) > 0 {
			it.LockedFields = slices.Clone(local.Item.LockedFields)
		}
		it.Locked = it.Locked || local.Item.Locked
	}
	// Replacing metadata forgets what the item has before the providers
	// are asked, so that it is not replaced when none can be: a library
	// whose providers are disabled or uninstalled keeps its metadata.
	var providers []Provider
	if it.Extra == "" && !it.Locked {
		providers = r.providers(lib)
	}
	replace := opts.ReplaceMetadata && it.Extra == "" && !it.Locked
	if replace && len(providers) == 0 {
		return it, fmt.Errorf("item %s: %w", it.ID, ErrNoProvider)
	}
	stored := it
	if opts.ReplaceMetadata {
		clearMetadata(&it)
	}
	lookup, err := r.lookup(ctx, lib, it)
	if err != nil {
		return it, err
	}
	var results []*metadata.Result
	answered := false
	for _, p := range providers {
		res, err := p.Metadata(ctx, lookup)
		switch {
		case errors.Is(err, ErrProviderUnavailable):
			continue
		case err != nil:
			// One provider failing leaves the others' metadata.
			r.logger().WarnContext(ctx, "metadata provider failed", "provider", p.Name(), "item", it.ID, "err", err)
			continue
		}
		answered = true
		if res != nil {
			results = append(results, res)
			// Later providers see what earlier ones found.
			lookup.ExternalIDs = mergeIDs(lookup.ExternalIDs, res.Item.ExternalIDs)
		}
	}
	if replace && !answered {
		return stored, fmt.Errorf("item %s: every provider failed: %w", it.ID, ErrNoProvider)
	}
	if !opts.ReplaceMetadata && it.Extra == "" && !it.Locked {
		results = append(results, r.readLocal(ctx, lib, it, lookup)...)
	}
	if local != nil {
		results = append(results, local)
	}
	var extraImages []metadata.RemoteImage
	if it.Extra == "" && !it.Locked {
		extraImages = r.providerImages(ctx, lib, lookup)
	}
	name := it.Name
	for _, res := range results {
		applyMetadata(&it, res.Item, res == local)
	}
	if it.Name == "" {
		it.Name = name
	}
	if !slices.ContainsFunc(results, func(res *metadata.Result) bool { return res.Item.Runtime != 0 }) {
		if err := r.fileRuntime(ctx, &it); err != nil {
			return it, err
		}
	}
	var processedPeople []metadata.Person
	if it.Extra == "" && !it.Locked {
		processedPeople = r.process(ctx, &it, results)
	}
	// Each kind of image comes from the most trusted source that has
	// it, then from the image providers; screenshots, a JAV work's sample
	// images, all come from that source.
	var images []core.Image
	shots := -1
	for i := len(results) - 1; i >= 0; i-- {
		for _, img := range imagesOf(it.ID, results[i]) {
			if img.Kind == core.ImageScreenshot && (shots < 0 || shots == i) {
				shots = i
				images = append(images, img)
			} else if !slices.ContainsFunc(images, func(have core.Image) bool { return have.Kind == img.Kind }) ||
				(img.Kind == core.ImageBackdrop && i == len(results)-1) {
				images = append(images, img)
			}
		}
	}
	for _, img := range imagesOf(it.ID, &metadata.Result{RemoteImages: extraImages}) {
		if !slices.ContainsFunc(images, func(have core.Image) bool { return have.Kind == img.Kind }) {
			images = append(images, img)
		}
	}
	if it.Extra == "" {
		have := images
		if len(have) == 0 {
			// Without images found, the item keeps those it has.
			if have, err = r.Store.Images().ListForOwner(ctx, it.ID); err != nil {
				return it, err
			}
		}
		if generated := r.generate(ctx, it, have, opts.ReplaceMetadata); len(generated) > 0 {
			images = append(r.withoutGenerated(have, it.ID), generated...)
		}
	}
	it.ParentalRating = ratingScore(&it, lookup.Country)
	it.MetadataRefreshedAt = r.now()
	err = r.Store.InTx(ctx, func(tx core.Store) error {
		if err := resolveGenres(ctx, tx, &it); err != nil {
			return err
		}
		candidates, err := resolveStudios(ctx, tx, &it, results)
		if err != nil {
			return err
		}
		if err := tx.Items().Upsert(ctx, it); err != nil {
			return err
		}
		// The most trusted source with people and images provides them.
		// For KindMusicVideo, always preserve CreditArtist edges from it.Artists
		// even when an NFO or scraper only supplies director/cast credits.
		credited := slices.Contains(it.LockedFields, core.FieldCast)
		if !credited && processedPeople != nil {
			ambiguous, err := replaceCredits(ctx, tx, it.ID, ensureMVArtists(&it, processedPeople))
			if err != nil {
				return err
			}
			candidates, credited = append(candidates, ambiguous...), true
		}
		for i := len(results) - 1; i >= 0 && !credited; i-- {
			if len(results[i].People) > 0 {
				ambiguous, err := replaceCredits(ctx, tx, it.ID, ensureMVArtists(&it, results[i].People))
				if err != nil {
					return err
				}
				candidates, credited = append(candidates, ambiguous...), true
			}
		}
		if !credited && it.Kind == core.KindMusicVideo && len(it.Artists) > 0 {
			people := ensureMVArtists(&it, nil)
			if len(people) > 0 {
				ambiguous, err := replaceCredits(ctx, tx, it.ID, people)
				if err != nil {
					return err
				}
				candidates, credited = append(candidates, ambiguous...), true
			}
		}
		if it.Extra == "" && !it.Locked {
			if err := tx.MetadataCandidates().ReplacePending(ctx, it.ID, candidatesOf(results, candidates...)); err != nil {
				return err
			}
		}
		if opts.ReplaceMetadata && !credited {
			if err := tx.People().ReplaceCredits(ctx, it.ID, nil); err != nil {
				return err
			}
		}
		if len(images) == 0 {
			return nil
		}
		numberImages(images)
		existing, err := tx.Images().ListForOwner(ctx, it.ID)
		if err != nil {
			return err
		}
		keepImages(images, existing)
		return tx.Images().Replace(ctx, it.ID, images)
	})
	if err != nil {
		return it, err
	}
	if r.Lyrics != nil && lib.DownloadLyrics && it.Kind == core.KindTrack {
		if err := r.Lyrics.Fetch(ctx, lib, it); err != nil {
			r.logger().WarnContext(ctx, "download lyrics", "item", it.ID, "err", err)
		}
	}
	if err := r.relocalize(ctx, lib, it); err != nil {
		r.logger().WarnContext(ctx, "fetching the item's languages again failed", "item", it.ID, "err", err)
	}
	if it.Kind == core.KindSeries {
		lookup.ExternalIDs, lookup.DisplayOrder = it.ExternalIDs, it.DisplayOrder
		if err := r.listEpisodes(ctx, lib, it, lookup); err != nil {
			r.logger().WarnContext(ctx, "listing episodes failed", "series", it.ID, "err", err)
		}
	}
	return it, r.changed(ctx, lib, it)
}

// fileRuntime gives an item whose metadata gives no runtime that of its
// file when it was probed since the item's last refresh: a probe leaves
// the runtime an item has to the refresh it queues.
func (r *Refresher) fileRuntime(ctx context.Context, it *core.Item) error {
	if slices.Contains(it.LockedFields, core.FieldRuntime) {
		return nil
	}
	sources, err := r.Store.MediaSources().ListForItem(ctx, it.ID)
	if err != nil {
		return fmt.Errorf("media sources of %s: %w", it.ID, err)
	}
	if len(sources) > 0 && sources[0].Duration > 0 && sources[0].ProbedAt.After(it.MetadataRefreshedAt) {
		it.Runtime = sources[0].Duration
	}
	return nil
}

// Processor adjusts the merged metadata of items at the end of refreshes,
// such as a metadata processor plugin.
type Processor interface {
	Name() string
	// Process returns metadata to apply over an item's, or nil to leave it
	// as it is. Its people, when given, replace the item's credits.
	Process(ctx context.Context, res *metadata.Result) (*metadata.Result, error)
}

// process has the processors adjust an item's merged metadata, in order,
// each seeing what the ones before did; locked fields are kept. It
// returns the people the last processor that gave any gave.
func (r *Refresher) process(ctx context.Context, it *core.Item, results []*metadata.Result) []metadata.Person {
	if r.Processors == nil {
		return nil
	}
	merged := &metadata.Result{}
	for i := len(results) - 1; i >= 0; i-- {
		if len(results[i].People) > 0 {
			merged.People = results[i].People
			break
		}
	}
	var people []metadata.Person
	for _, p := range r.Processors() {
		merged.Item = *it
		res, err := p.Process(ctx, merged)
		if err != nil {
			r.logger().WarnContext(ctx, "metadata processor failed", "processor", p.Name(), "item", it.ID, "err", err)
			continue
		}
		if res == nil {
			continue
		}
		res.Item.LockedFields, res.Item.Locked = nil, false
		applyMetadata(it, res.Item, false)
		if len(res.People) > 0 {
			merged.People, people = res.People, res.People
		}
	}
	return people
}

// imageProviders returns the image providers a library uses, in its
// order.
func (r *Refresher) imageProviders(lib core.Library) []ImageProvider {
	if r.Images == nil {
		return nil
	}
	return ordered(r.Images(), lib.Providers.Images)
}

// providerImages asks the image providers for the best image of each kind
// they have of an item, in provider order.
func (r *Refresher) providerImages(ctx context.Context, lib core.Library, l Lookup) []metadata.RemoteImage {
	var out []metadata.RemoteImage
	for _, p := range r.imageProviders(lib) {
		images, err := p.Images(ctx, l)
		if err != nil {
			r.logger().WarnContext(ctx, "image provider failed", "provider", p.Name(), "err", err)
			continue
		}
		out = append(out, bestOfEachKind(images)...)
	}
	return out
}

// bestOfEachKind returns the image of each kind with the highest score,
// the first on ties, in the order the kinds come.
func bestOfEachKind(images []metadata.RemoteImage) []metadata.RemoteImage {
	var out []metadata.RemoteImage
	for _, img := range images {
		i := slices.IndexFunc(out, func(o metadata.RemoteImage) bool { return o.Kind == img.Kind })
		switch {
		case i < 0:
			out = append(out, img)
		case img.Score > out[i].Score:
			out[i] = img
		}
	}
	return out
}

// metadata is the server's language and country of metadata, if known.
func (r *Refresher) metadata() core.MetadataSettings {
	if r.Metadata == nil {
		return core.MetadataSettings{}
	}
	return r.Metadata()
}

// lookup describes an item to providers, with its series and season for
// episodes and seasons.
func (r *Refresher) lookup(ctx context.Context, lib core.Library, it core.Item) (Lookup, error) {
	l := Lookup{
		Kind: it.Kind, Name: it.Name, Year: it.ProductionYear, ExternalIDs: it.ExternalIDs,
		Album: it.Album, Artists: it.Artists, Code: it.Code, JAVSystem: it.JAVSystem,
	}
	var series *core.Item
	switch it.Kind {
	case core.KindSeries:
		l.DisplayOrder = it.DisplayOrder
	case core.KindSeason:
		l.SeasonNumber = it.IndexNumber
	case core.KindEpisode:
		l.SeasonNumber, l.EpisodeNumber = it.ParentIndexNumber, it.IndexNumber
		if it.IndexNumber != nil && it.IndexNumberEnd != nil && *it.IndexNumberEnd > *it.IndexNumber {
			l.EpisodeNumberEnd = it.IndexNumberEnd
		}
	}
	if it.Kind == core.KindSeason || it.Kind == core.KindEpisode {
		// Seasons and episodes are found through their series.
		var err error
		if series, err = r.seriesOf(ctx, it); err != nil {
			return l, err
		}
		if series != nil {
			l.SeriesExternalIDs, l.DisplayOrder, l.SeriesName = series.ExternalIDs, series.DisplayOrder, series.Name
		}
	}
	if r.Metadata == nil {
		// Without the server's settings, the providers choose.
		l.Language, l.Country = cmp.Or(it.MetadataLanguage, lib.PreferredLanguage), cmp.Or(it.MetadataCountry, lib.MetadataCountry)
		if series != nil {
			l.Language = cmp.Or(it.MetadataLanguage, series.MetadataLanguage, lib.PreferredLanguage)
			l.Country = cmp.Or(it.MetadataCountry, series.MetadataCountry, lib.MetadataCountry)
		}
		return l, nil
	}
	m := r.metadata()
	l.Language, _ = MetadataLanguage(&it, series, lib, m)
	l.Country = MetadataCountry(&it, series, lib, m)
	return l, nil
}

// seriesOf returns the series of a season or episode, nil when it has
// none.
func (r *Refresher) seriesOf(ctx context.Context, it core.Item) (*core.Item, error) {
	for id := it.ParentID; !id.IsZero(); {
		p, err := r.Store.Items().Get(ctx, id)
		if errors.Is(err, core.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if p.Kind == core.KindSeries {
			return &p, nil
		}
		id = p.ParentID
	}
	return nil, nil
}

// MetadataLanguage returns the language (ISO 639-1) an item's metadata is
// kept in, which refreshes ask the providers in: the item's, else for a
// season or episode its series', else its library's, else the server's.
// With none set the item follows its clients' languages: follows is true,
// and it is kept in core.FallbackMetadataLanguage.
func MetadataLanguage(it, series *core.Item, lib core.Library, m core.MetadataSettings) (language string, follows bool) {
	language = it.MetadataLanguage
	if series != nil {
		language = cmp.Or(language, series.MetadataLanguage)
	}
	if language = cmp.Or(language, lib.PreferredLanguage, m.PreferredLanguage); language != "" {
		return language, false
	}
	return core.FallbackMetadataLanguage, true
}

// MetadataCountry returns the country (ISO 3166-1 alpha-2) an item is
// rated in, found as MetadataLanguage finds its language; empty when none
// is set.
func MetadataCountry(it, series *core.Item, lib core.Library, m core.MetadataSettings) string {
	country := it.MetadataCountry
	if series != nil {
		country = cmp.Or(country, series.MetadataCountry)
	}
	return cmp.Or(country, lib.MetadataCountry, m.Country)
}

// defaultRatingCountry is the rating system tried first for items and
// libraries without a metadata country, as in Jellyfin.
const defaultRatingCountry = "US"

// ratingScore returns the score of an item's rating, its custom rating
// before its official one, in the rating system of country; nil when
// unrated or unknown.
func ratingScore(it *core.Item, country string) *int {
	score, ok := metadata.RatingScore(cmp.Or(it.CustomRating, it.OfficialRating), cmp.Or(country, defaultRatingCountry))
	if !ok {
		return nil
	}
	return &score
}

// applyMetadata copies what src knows over dst, except locked fields
// unless src is the local NFO file, which locks do not hold against.
func applyMetadata(dst *core.Item, src core.Item, local bool) {
	locked := func(f core.MetadataField) bool { return !local && slices.Contains(dst.LockedFields, f) }
	str := func(d *string, s string, f core.MetadataField) {
		if s != "" && (f == "" || !locked(f)) {
			*d = s
		}
	}
	list := func(d *[]string, s []string, f core.MetadataField) {
		if len(s) > 0 && !locked(f) {
			*d = slices.Clone(s)
		}
	}
	str(&dst.Name, src.Name, core.FieldName)
	str(&dst.OriginalTitle, src.OriginalTitle, core.FieldName)
	str(&dst.SortName, src.SortName, core.FieldName)
	str(&dst.Overview, src.Overview, core.FieldOverview)
	str(&dst.Tagline, src.Tagline, "")
	str(&dst.OfficialRating, src.OfficialRating, core.FieldOfficialRating)
	str(&dst.CustomRating, src.CustomRating, core.FieldOfficialRating)
	str(&dst.Album, src.Album, "")
	str(&dst.CollectionName, src.CollectionName, "")
	str(&dst.OriginalLanguage, src.OriginalLanguage, "")
	str(&dst.AirTime, src.AirTime, "")
	if src.DisplayOrder != core.OrderAired {
		dst.DisplayOrder = src.DisplayOrder
	}
	if src.SeriesType != core.SeriesStandard {
		dst.SeriesType = src.SeriesType
	}
	if len(src.Genres) > 0 && !locked(core.FieldGenres) {
		dst.Genres, dst.GenreKeys = slices.Clone(src.Genres), slices.Clone(src.GenreKeys)
	}
	list(&dst.Tags, src.Tags, core.FieldTags)
	list(&dst.Studios, src.Studios, core.FieldStudios)
	list(&dst.ProductionLocations, src.ProductionLocations, core.FieldProductionLocations)
	list(&dst.Artists, src.Artists, "")
	list(&dst.AlbumArtists, src.AlbumArtists, "")
	list(&dst.RemoteTrailers, src.RemoteTrailers, "")
	list(&dst.AlternativeTitles, src.AlternativeTitles, "")
	list(&dst.TranslatedTitles, src.TranslatedTitles, "")
	if src.SecondaryYear != 0 {
		dst.SecondaryYear = src.SecondaryYear
	}
	if src.DigitalReleaseDate != nil {
		dst.DigitalReleaseDate = src.DigitalReleaseDate
	}
	if src.PhysicalReleaseDate != nil {
		dst.PhysicalReleaseDate = src.PhysicalReleaseDate
	}
	if src.ProductionYear != 0 {
		dst.ProductionYear = src.ProductionYear
	}
	if src.PremiereDate != nil {
		dst.PremiereDate = src.PremiereDate
	}
	if src.EndDate != nil {
		dst.EndDate = src.EndDate
	}
	if src.Runtime != 0 && !locked(core.FieldRuntime) {
		dst.Runtime = src.Runtime
	}
	if src.CommunityRating != 0 {
		dst.CommunityRating = src.CommunityRating
	}
	if src.CriticRating != 0 {
		dst.CriticRating = src.CriticRating
	}
	if src.SeriesStatus != "" {
		dst.SeriesStatus = src.SeriesStatus
	}
	if len(src.AirDays) > 0 {
		dst.AirDays = slices.Clone(src.AirDays)
	}
	// Numbers from files only fill gaps: the folder structure defines them.
	if dst.IndexNumber == nil {
		dst.IndexNumber = src.IndexNumber
	}
	if dst.ParentIndexNumber == nil {
		dst.ParentIndexNumber = src.ParentIndexNumber
	}
	dst.ExternalIDs = mergeIDs(dst.ExternalIDs, src.ExternalIDs)
	if len(src.LockedFields) > 0 {
		dst.LockedFields = slices.Clone(src.LockedFields)
	}
	if src.Locked {
		dst.Locked = true
	}
}

func mergeIDs(dst, src map[core.Provider]string) map[core.Provider]string {
	for k, v := range src {
		if v == "" {
			continue
		}
		if dst == nil {
			dst = map[core.Provider]string{}
		}
		dst[k] = v
	}
	return dst
}

// replaceCredits credits people on an item, matching each to a person by
// external ID, name or alias, or creating them. A person who may be
// several is credited as the first and returned as a candidate for
// review.
func replaceCredits(ctx context.Context, tx core.Store, itemID core.ID, people []metadata.Person) ([]core.MetadataCandidate, error) {
	credits := make([]core.Credit, 0, len(people))
	var candidates []core.MetadataCandidate
	for i, p := range people {
		matches, err := tx.People().Match(ctx, p.Name, p.ExternalIDs)
		if err != nil {
			return nil, err
		}
		found := len(matches) > 0
		person := core.Person{ID: core.NewID(), Name: p.Name}
		if found {
			person = matches[0]
		}
		if len(matches) > 1 && !slices.ContainsFunc(candidates, func(c core.MetadataCandidate) bool { return c.Value == p.Name }) {
			c := core.MetadataCandidate{Field: core.FieldCast, Value: p.Name, Reason: core.ReasonAmbiguous}
			for _, m := range matches {
				c.Matches = append(c.Matches, m.ID)
			}
			candidates = append(candidates, c)
		}
		changed := !found
		if len(matches) <= 1 {
			ids := mergeIDs(maps.Clone(person.ExternalIDs), p.ExternalIDs)
			changed = changed || !maps.Equal(ids, person.ExternalIDs)
			person.ExternalIDs = ids
		}
		if person.Gender == core.GenderUnknown && p.Gender != core.GenderUnknown {
			person.Gender, changed = p.Gender, true
		}
		for _, a := range p.Aliases {
			n := len(person.Aliases)
			person.AddAlias(a)
			changed = changed || len(person.Aliases) != n
		}
		if changed {
			if err := tx.People().Upsert(ctx, person); err != nil {
				return nil, err
			}
		}
		if p.ImageURL != "" {
			if err := keepHeadshot(ctx, tx, person.ID, p.ImageURL); err != nil {
				return nil, err
			}
		}
		order := i
		if p.Order != nil {
			order = *p.Order
		}
		credits = append(credits, core.Credit{PersonID: person.ID, Kind: p.Kind, Role: p.Role, Order: order})
	}
	return candidates, tx.People().ReplaceCredits(ctx, itemID, credits)
}

// keepHeadshot gives a person without images the headshot a provider names.
func keepHeadshot(ctx context.Context, tx core.Store, personID core.ID, url string) error {
	existing, err := tx.Images().ListForOwner(ctx, personID)
	if err != nil {
		return err
	}
	if len(existing) > 0 {
		return nil
	}
	return tx.Images().Replace(ctx, personID, []core.Image{{ID: core.NewID(), OwnerID: personID, Kind: core.ImagePrimary, RemoteURL: url}})
}

func imagesOf(owner core.ID, res *metadata.Result) []core.Image {
	var images []core.Image
	for _, img := range res.LocalImages {
		images = append(images, core.Image{OwnerID: owner, Kind: img.Kind, Path: img.Path})
	}
	for _, img := range res.RemoteImages {
		if img.Kind == core.ImageScreenshot || !slices.ContainsFunc(images, func(i core.Image) bool { return i.Kind == img.Kind }) {
			images = append(images, core.Image{OwnerID: owner, Kind: img.Kind, RemoteURL: img.URL, Crop: img.Crop})
		}
	}
	return images
}

// numberImages numbers the images of each kind in order.
func numberImages(images []core.Image) {
	next := map[core.ImageKind]int{}
	for i := range images {
		images[i].Index = next[images[i].Kind]
		next[images[i].Kind]++
	}
}

// localArt finds the artwork beside an item in its library folder.
func (r *Refresher) localArt(ctx context.Context, lib core.Library, it core.Item) []metadata.LocalImage {
	root, rel, ok := libraryRoot(lib, it.Path)
	if !ok {
		return nil
	}
	st, err := r.Storages.Open(ctx, root)
	if err != nil {
		return nil
	}
	defer st.Close()
	fsys := core.StorageFS(ctx, st)
	info, err := st.Stat(ctx, rel)
	if err != nil {
		return nil
	}
	mixed := false
	if !info.IsDir() {
		// A file shares its folder when other videos lie beside it.
		entries, _ := st.ReadDir(ctx, path.Dir(rel))
		videos := 0
		for _, e := range entries {
			if !e.IsDir() && naming.Default().IsVideoFile(e.Name()) {
				videos++
			}
		}
		mixed = videos > 1
	}
	images := localImages(fsys, &it, rel, info.IsDir(), mixed)
	for i := range images {
		images[i].Path = path.Join(root, images[i].Path)
	}
	return images
}

// keepImages carries the ID, size and placeholders of images found again
// over to their new records, so that refreshes keep them.
func keepImages(images, existing []core.Image) {
	for i := range images {
		img := &images[i]
		for _, old := range existing {
			if old.Kind == img.Kind && old.Index == img.Index && old.Path == img.Path && old.RemoteURL == img.RemoteURL && old.Crop == img.Crop {
				img.ID, img.Width, img.Height, img.Blurhash, img.Thumbhash = old.ID, old.Width, old.Height, old.Blurhash, old.Thumbhash
				break
			}
		}
	}
}

// readNFO reads the item's local NFO file, through the library folder that
// holds it; nil when there is none.
func (r *Refresher) readNFO(ctx context.Context, lib core.Library, it core.Item) (*metadata.Result, error) {
	root, rel, ok := libraryRoot(lib, it.Path)
	if !ok {
		return nil, nil
	}
	st, err := r.Storages.Open(ctx, root)
	if err != nil {
		return nil, err
	}
	defer st.Close()
	fsys := core.StorageFS(ctx, st)
	for _, p := range nfoPaths(it, rel, root) {
		data, err := fs.ReadFile(fsys, p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		res, err := metadata.ParseNFO(data, it.Kind, metadata.NFOOptions{
			// Local images count when they lie in the library folder.
			FileExists: func(loc string) bool {
				rel, ok := strings.CutPrefix(filepath.ToSlash(loc), root+"/")
				if !ok {
					return false
				}
				info, err := st.Stat(ctx, rel)
				return err == nil && info.Mode().IsRegular()
			},
		})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		// Local images are relative to the NFO file.
		for i, img := range res.LocalImages {
			if !path.IsAbs(img.Path) {
				res.LocalImages[i].Path = path.Join(root, path.Dir(p), img.Path)
			}
		}
		return res, nil
	}
	return nil, nil
}

// libraryRoot returns the library folder holding p, and p relative to it.
func libraryRoot(lib core.Library, p string) (string, string, bool) {
	return RootOf(lib.Paths, p)
}

// nfoPaths lists where an item's NFO file may be, relative to its library
// folder, most specific first.
func nfoPaths(it core.Item, rel, root string) []string {
	dir := path.Dir(rel)
	switch it.Kind {
	case core.KindSeries:
		return []string{path.Join(rel, "tvshow.nfo")}
	case core.KindSeason:
		return []string{path.Join(rel, "season.nfo")}
	case core.KindMusicAlbum:
		return []string{path.Join(rel, "album.nfo")}
	case core.KindMusicArtist:
		return []string{path.Join(rel, "artist.nfo")}
	case core.KindMovie, core.KindVideo, core.KindMusicVideo:
		var paths []string
		for _, p := range metadata.MovieNFOPaths(rel, metadata.MovieNFOOptions{
			// A movie at the top of a library shares its folder.
			InMixedFolder: dir == ".",
			IsMovie:       it.Kind == core.KindMovie && it.Extra == "",
		}) {
			paths = append(paths, path.Clean(p))
		}
		return paths
	}
	return []string{strings.TrimSuffix(rel, path.Ext(rel)) + ".nfo"}
}

// ensureMVArtists appends CreditArtist entries derived from it.Artists when
// refreshing a KindMusicVideo whose NFO/scraper metadata only provided
// director/cast credits, preventing artist graph edges from being wiped out.
func ensureMVArtists(it *core.Item, people []metadata.Person) []metadata.Person {
	if it == nil || it.Kind != core.KindMusicVideo || len(it.Artists) == 0 {
		return people
	}
	for _, p := range people {
		if p.Kind == core.CreditArtist {
			return people
		}
	}
	out := slices.Clone(people)
	for _, a := range it.Artists {
		if a = strings.TrimSpace(a); a != "" {
			out = append(out, metadata.Person{Name: a, Kind: core.CreditArtist})
		}
	}
	return out
}
