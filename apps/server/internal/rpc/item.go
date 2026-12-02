package rpc

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/mavioai/mavio/apps/server/internal/browse"
	"github.com/mavioai/mavio/apps/server/internal/events"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/jav"
	"github.com/mavioai/mavio/libs/library"
	"github.com/mavioai/mavio/libs/metadata"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1/libraryv1connect"
	"github.com/mavioai/mavio/libs/subtitle"
)

var (
	itemKinds = map[core.ItemKind]libraryv1.ItemKind{
		core.KindMovie: libraryv1.ItemKind_ITEM_KIND_MOVIE, core.KindSeries: libraryv1.ItemKind_ITEM_KIND_SERIES,
		core.KindSeason: libraryv1.ItemKind_ITEM_KIND_SEASON, core.KindEpisode: libraryv1.ItemKind_ITEM_KIND_EPISODE,
		core.KindVideo: libraryv1.ItemKind_ITEM_KIND_VIDEO, core.KindMusicArtist: libraryv1.ItemKind_ITEM_KIND_MUSIC_ARTIST,
		core.KindMusicAlbum: libraryv1.ItemKind_ITEM_KIND_MUSIC_ALBUM, core.KindTrack: libraryv1.ItemKind_ITEM_KIND_TRACK,
		core.KindMusicVideo: libraryv1.ItemKind_ITEM_KIND_MUSIC_VIDEO, core.KindAudioBook: libraryv1.ItemKind_ITEM_KIND_AUDIOBOOK,
		core.KindBook: libraryv1.ItemKind_ITEM_KIND_BOOK, core.KindPhotoAlbum: libraryv1.ItemKind_ITEM_KIND_PHOTO_ALBUM,
		core.KindPhoto: libraryv1.ItemKind_ITEM_KIND_PHOTO, core.KindFolder: libraryv1.ItemKind_ITEM_KIND_FOLDER,
		core.KindCollection: libraryv1.ItemKind_ITEM_KIND_COLLECTION, core.KindPlaylist: libraryv1.ItemKind_ITEM_KIND_PLAYLIST,
		core.KindJAV: libraryv1.ItemKind_ITEM_KIND_JAV,
	}
	javSystems = map[core.JAVSystem]libraryv1.JavSystem{
		core.JAVSystemCensored: libraryv1.JavSystem_JAV_SYSTEM_CENSORED, core.JAVSystemAmateur: libraryv1.JavSystem_JAV_SYSTEM_AMATEUR,
		core.JAVSystemUncensored: libraryv1.JavSystem_JAV_SYSTEM_UNCENSORED, core.JAVSystemFC2: libraryv1.JavSystem_JAV_SYSTEM_FC2,
		core.JAVSystemMIB: libraryv1.JavSystem_JAV_SYSTEM_MIB, core.JAVSystemUnsure: libraryv1.JavSystem_JAV_SYSTEM_UNSURE,
	}
	extraKinds = map[core.ExtraKind]libraryv1.ExtraKind{
		core.ExtraTrailer: libraryv1.ExtraKind_EXTRA_KIND_TRAILER, core.ExtraClip: libraryv1.ExtraKind_EXTRA_KIND_CLIP,
		core.ExtraBehindTheScene: libraryv1.ExtraKind_EXTRA_KIND_BEHIND_THE_SCENES, core.ExtraDeletedScene: libraryv1.ExtraKind_EXTRA_KIND_DELETED_SCENE,
		core.ExtraInterview: libraryv1.ExtraKind_EXTRA_KIND_INTERVIEW, core.ExtraScene: libraryv1.ExtraKind_EXTRA_KIND_SCENE,
		core.ExtraSample: libraryv1.ExtraKind_EXTRA_KIND_SAMPLE, core.ExtraFeaturette: libraryv1.ExtraKind_EXTRA_KIND_FEATURETTE,
		core.ExtraShort: libraryv1.ExtraKind_EXTRA_KIND_SHORT, core.ExtraThemeSong: libraryv1.ExtraKind_EXTRA_KIND_THEME_SONG,
		core.ExtraThemeVideo: libraryv1.ExtraKind_EXTRA_KIND_THEME_VIDEO, core.ExtraOther: libraryv1.ExtraKind_EXTRA_KIND_OTHER,
	}
	seriesStatuses = map[core.SeriesStatus]libraryv1.SeriesStatus{
		core.SeriesContinuing: libraryv1.SeriesStatus_SERIES_STATUS_CONTINUING,
		core.SeriesEnded:      libraryv1.SeriesStatus_SERIES_STATUS_ENDED,
		core.SeriesUnreleased: libraryv1.SeriesStatus_SERIES_STATUS_UNRELEASED,
	}
	seriesTypes = map[core.SeriesType]libraryv1.SeriesType{
		core.SeriesStandard: libraryv1.SeriesType_SERIES_TYPE_STANDARD,
		core.SeriesDaily:    libraryv1.SeriesType_SERIES_TYPE_DAILY,
		core.SeriesAnime:    libraryv1.SeriesType_SERIES_TYPE_ANIME,
	}
	displayOrders = map[core.DisplayOrder]libraryv1.DisplayOrder{
		core.OrderAired: libraryv1.DisplayOrder_DISPLAY_ORDER_AIRED, core.OrderOriginalAirDate: libraryv1.DisplayOrder_DISPLAY_ORDER_ORIGINAL_AIR_DATE,
		core.OrderAbsolute: libraryv1.DisplayOrder_DISPLAY_ORDER_ABSOLUTE, core.OrderDVD: libraryv1.DisplayOrder_DISPLAY_ORDER_DVD,
		core.OrderDigital: libraryv1.DisplayOrder_DISPLAY_ORDER_DIGITAL, core.OrderStoryArc: libraryv1.DisplayOrder_DISPLAY_ORDER_STORY_ARC,
		core.OrderProduction: libraryv1.DisplayOrder_DISPLAY_ORDER_PRODUCTION, core.OrderTV: libraryv1.DisplayOrder_DISPLAY_ORDER_TV,
	}
	imageKinds = map[core.ImageKind]libraryv1.ImageKind{
		core.ImagePrimary: libraryv1.ImageKind_IMAGE_KIND_PRIMARY, core.ImageBackdrop: libraryv1.ImageKind_IMAGE_KIND_BACKDROP,
		core.ImageLogo: libraryv1.ImageKind_IMAGE_KIND_LOGO, core.ImageThumb: libraryv1.ImageKind_IMAGE_KIND_THUMB,
		core.ImageBanner: libraryv1.ImageKind_IMAGE_KIND_BANNER, core.ImageArt: libraryv1.ImageKind_IMAGE_KIND_ART,
		core.ImageDisc: libraryv1.ImageKind_IMAGE_KIND_DISC, core.ImageScreenshot: libraryv1.ImageKind_IMAGE_KIND_SCREENSHOT,
	}
	creditKinds = map[core.CreditKind]libraryv1.CreditKind{
		core.CreditActor: libraryv1.CreditKind_CREDIT_KIND_ACTOR, core.CreditGuestStar: libraryv1.CreditKind_CREDIT_KIND_GUEST_STAR,
		core.CreditDirector: libraryv1.CreditKind_CREDIT_KIND_DIRECTOR, core.CreditWriter: libraryv1.CreditKind_CREDIT_KIND_WRITER,
		core.CreditProducer: libraryv1.CreditKind_CREDIT_KIND_PRODUCER, core.CreditCreator: libraryv1.CreditKind_CREDIT_KIND_CREATOR,
		core.CreditComposer: libraryv1.CreditKind_CREDIT_KIND_COMPOSER, core.CreditConductor: libraryv1.CreditKind_CREDIT_KIND_CONDUCTOR,
		core.CreditLyricist: libraryv1.CreditKind_CREDIT_KIND_LYRICIST, core.CreditArtist: libraryv1.CreditKind_CREDIT_KIND_ARTIST,
		core.CreditAuthor: libraryv1.CreditKind_CREDIT_KIND_AUTHOR, core.CreditNarrator: libraryv1.CreditKind_CREDIT_KIND_NARRATOR,
		core.CreditOther: libraryv1.CreditKind_CREDIT_KIND_OTHER,
	}
	valueKinds = map[libraryv1.ValueKind]core.ValueKind{
		libraryv1.ValueKind_VALUE_KIND_GENRE: core.ValueGenre, libraryv1.ValueKind_VALUE_KIND_TAG: core.ValueTag,
		libraryv1.ValueKind_VALUE_KIND_STUDIO: core.ValueStudio, libraryv1.ValueKind_VALUE_KIND_ARTIST: core.ValueArtist,
		libraryv1.ValueKind_VALUE_KIND_YEAR: core.ValueYear,
	}
	sortFields = map[libraryv1.SortField]core.SortField{
		libraryv1.SortField_SORT_FIELD_NAME: core.SortName, libraryv1.SortField_SORT_FIELD_DATE_ADDED: core.SortDateAdded,
		libraryv1.SortField_SORT_FIELD_PREMIERE_DATE: core.SortPremiereDate, libraryv1.SortField_SORT_FIELD_PRODUCTION_YEAR: core.SortProductionYear,
		libraryv1.SortField_SORT_FIELD_COMMUNITY_RATING: core.SortCommunityRating, libraryv1.SortField_SORT_FIELD_RUNTIME: core.SortRuntime,
		libraryv1.SortField_SORT_FIELD_INDEX: core.SortIndex, libraryv1.SortField_SORT_FIELD_RANDOM: core.SortRandom,
		libraryv1.SortField_SORT_FIELD_LAST_PLAYED: core.SortLastPlayed, libraryv1.SortField_SORT_FIELD_PLAY_COUNT: core.SortPlayCount,
		libraryv1.SortField_SORT_FIELD_LIST_ORDER: core.SortListOrder,
	}
	streamKinds = map[core.StreamKind]libraryv1.StreamKind{
		core.StreamVideo: libraryv1.StreamKind_STREAM_KIND_VIDEO, core.StreamAudio: libraryv1.StreamKind_STREAM_KIND_AUDIO,
		core.StreamSubtitle: libraryv1.StreamKind_STREAM_KIND_SUBTITLE, core.StreamAttachment: libraryv1.StreamKind_STREAM_KIND_ATTACHMENT,
		core.StreamImage: libraryv1.StreamKind_STREAM_KIND_IMAGE, core.StreamData: libraryv1.StreamKind_STREAM_KIND_DATA,
	}
	videoRanges = map[core.VideoRangeType]libraryv1.VideoRange{
		core.RangeTypeSDR: libraryv1.VideoRange_VIDEO_RANGE_SDR, core.RangeTypeHDR10: libraryv1.VideoRange_VIDEO_RANGE_HDR10,
		core.RangeTypeHDR10Plus: libraryv1.VideoRange_VIDEO_RANGE_HDR10_PLUS, core.RangeTypeHLG: libraryv1.VideoRange_VIDEO_RANGE_HLG,
	}
)

// ItemService implements mavio.library.v1.ItemService. Users see the
// items their policy allows; only administrators see file paths.
type ItemService struct {
	store   core.Store
	browser *browse.Browser
	// Wake is told of the media of each item a client opens, which it may
	// play next; nil tells no one.
	Wake func(sources []core.MediaSource)
	// ExternalIDKinds lists the kinds of external IDs, to link items and
	// persons to their pages; nil lists the built-in kinds.
	ExternalIDKinds func() []metadata.ExternalIDKind
	// Storages opens the storage of library paths; nil opens local
	// folders only.
	Storages *library.Storages
	// PersonDetails tells of the people clients open, whose biographies
	// are kept for a while; nil keeps people as their credits made them.
	PersonDetails PersonDetails
}

var _ libraryv1connect.ItemServiceHandler = (*ItemService)(nil)

// defaultListLimit is the length of the latest and next up lists when the
// request does not set one.
const defaultListLimit = 20

// NewItemService returns an ItemService backed by store.
func NewItemService(store core.Store) *ItemService {
	return &ItemService{store: store, browser: browse.New(store)}
}

// GetItem returns an item with its media sources and credits.
func (s *ItemService) GetItem(ctx context.Context, req *libraryv1.GetItemRequest) (*libraryv1.GetItemResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	item, err := s.store.Items().Get(ctx, core.MustParseID(req.GetId()))
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if !p.User.CanAccess(&item) {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no such item"))
	}
	sources, err := s.store.MediaSources().ListForItem(ctx, item.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if s.Wake != nil && len(sources) > 0 {
		s.Wake(sources)
	}
	credits, err := s.store.People().CreditsForItem(ctx, item.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	people := make([]core.Person, len(credits))
	owners := []core.ID{item.ID}
	for i, c := range credits {
		if people[i], err = s.store.People().Get(ctx, c.PersonID); err != nil {
			return nil, connectError(ctx, err)
		}
		owners = append(owners, c.PersonID)
	}
	images, err := s.store.Images().ListForOwners(ctx, owners)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	anc := newAncestry(s.store)
	loc, err := newLocalizer(ctx, s.store)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if err := loc.apply(ctx, []*core.Item{&item}, anc); err != nil {
		return nil, connectError(ctx, err)
	}
	out := itemToProto(ctx, &item, images[item.ID], p.User.IsAdmin())
	kinds, err := studioKindsOf(ctx, s.store.Studios(), item.StudioIDs)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out.SetStudioKinds(kinds)
	switch d, err := s.store.UserData().Get(ctx, p.User.ID, item.ID); {
	case err == nil:
		out.SetUserData(events.UserDataToProto(&d))
	case !errors.Is(err, core.ErrNotFound):
		return nil, connectError(ctx, err)
	}
	out.SetExternalUrls(externalURLsToProto(metadata.ItemExternalURLs(externalIDKinds(s.ExternalIDKinds), item.Kind, item.ExternalIDs)))
	if err := anc.describe(ctx, &item, out); err != nil {
		return nil, connectError(ctx, err)
	}

	resp := libraryv1.GetItemResponse_builder{Item: out}
	for i := range sources {
		resp.MediaSources = append(resp.MediaSources, mediaSourceToProto(ctx, &sources[i], p.User.IsAdmin()))
	}
	for i, c := range credits {
		resp.Credits = append(resp.Credits, libraryv1.Credit_builder{
			Person: personToProto(ctx, &people[i], images[c.PersonID]),
			Kind:   new(creditKinds[c.Kind]),
			Role:   &c.Role,
			Order:  new(int32(c.Order)),
		}.Build())
	}
	tricks, err := s.store.Trickplay().List(ctx, item.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	for _, t := range tricks {
		resp.Trickplay = append(resp.Trickplay, libraryv1.Trickplay_builder{
			Width: new(int32(t.Width)), Height: new(int32(t.Height)), TileWidth: new(int32(t.TileWidth)),
			TileHeight: new(int32(t.TileHeight)), ThumbnailCount: new(int32(t.ThumbnailCount)),
			Interval: durationpb.New(t.Interval), Bandwidth: new(int32(t.Bandwidth)), SheetCount: new(int32(t.Sheets())),
			Url: new(imageURL(ctx, fmt.Sprintf("images/trickplay/%s/%d", item.ID, t.Width), 4)),
		}.Build())
	}
	segments, err := s.store.MediaSegments().List(ctx, item.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	for _, m := range segments {
		resp.Segments = append(resp.Segments, libraryv1.MediaSegment_builder{
			Id: new(m.ID.String()), Kind: new(segmentKinds[m.Kind]), Start: durationpb.New(m.Start), End: durationpb.New(m.End),
		}.Build())
	}
	return resp.Build(), nil
}

var segmentKinds = map[core.SegmentKind]libraryv1.SegmentKind{
	core.SegmentIntro: libraryv1.SegmentKind_SEGMENT_KIND_INTRO, core.SegmentOutro: libraryv1.SegmentKind_SEGMENT_KIND_OUTRO,
	core.SegmentRecap: libraryv1.SegmentKind_SEGMENT_KIND_RECAP, core.SegmentPreview: libraryv1.SegmentKind_SEGMENT_KIND_PREVIEW,
	core.SegmentCommercial: libraryv1.SegmentKind_SEGMENT_KIND_COMMERCIAL,
}

// GetLyrics reads the lyric file beside a track.
func (s *ItemService) GetLyrics(ctx context.Context, req *libraryv1.GetLyricsRequest) (*libraryv1.GetLyricsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	notFound := connect.NewError(connect.CodeNotFound, errors.New("no lyrics"))
	item, err := s.store.Items().Get(ctx, core.MustParseID(req.GetItemId()))
	if errors.Is(err, core.ErrNotFound) || err == nil && !p.User.CanAccess(&item) {
		return nil, notFound
	} else if err != nil {
		return nil, connectError(ctx, err)
	}
	lib, err := s.store.Libraries().Get(ctx, item.LibraryID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	name, content, ok := s.lyricFile(ctx, &lib, item.Path)
	if !ok {
		return nil, notFound
	}
	l, ok := metadata.ParseLyrics(name, content)
	if !ok {
		return nil, notFound
	}
	return lyricsToProto(l), nil
}

// lyricsToProto converts parsed lyrics.
func lyricsToProto(l *metadata.Lyrics) *libraryv1.GetLyricsResponse {
	out := libraryv1.GetLyricsResponse_builder{
		Artist: &l.Metadata.Artist, Album: &l.Metadata.Album, Title: &l.Metadata.Title, Synced: &l.Metadata.Synced,
	}.Build()
	for _, line := range l.Lines {
		pl := libraryv1.LyricLine_builder{Text: &line.Text}.Build()
		if line.Start != nil {
			pl.SetStart(durationpb.New(*line.Start))
		}
		for _, c := range line.Cues {
			pc := libraryv1.LyricCue_builder{
				Position: new(int32(c.Position)), EndPosition: new(int32(c.EndPosition)), Start: durationpb.New(c.Start),
			}.Build()
			if c.End != nil {
				pc.SetEnd(durationpb.New(*c.End))
			}
			pl.SetCues(append(pl.GetCues(), pc))
		}
		out.SetLines(append(out.GetLines(), pl))
	}
	return out
}

// maxLyrics bounds a lyric file read.
const maxLyrics = 1 << 20

// lyricFile reads the lyric file beside a media file within its library
// folder, the preferred extension first.
func (s *ItemService) lyricFile(ctx context.Context, lib *core.Library, media string) (string, string, bool) {
	root, rel, ok := library.RootOf(lib.Paths, media)
	if !ok {
		return "", "", false
	}
	st, err := s.Storages.Open(ctx, root)
	if err != nil {
		return "", "", false
	}
	defer st.Close()
	stem := strings.TrimSuffix(rel, path.Ext(rel))
	for _, ext := range metadata.LyricExtensions {
		f, err := st.Open(ctx, stem+ext)
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(f, maxLyrics))
		_ = f.Close()
		if err != nil {
			continue
		}
		if utf8, _, err := subtitle.ToUTF8(data); err == nil {
			data = utf8
		}
		return path.Base(stem + ext), string(data), true
	}
	return "", "", false
}

// ListItems lists the items matching the request among those the caller
// may access.
func (s *ItemService) ListItems(ctx context.Context, req *libraryv1.ListItemsRequest) (*libraryv1.ListItemsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	access := p.User.EffectiveAccess()
	policy := &access
	q := core.ItemQuery{
		Recursive:     req.GetRecursive(),
		TopLevel:      req.GetTopLevel(),
		IncludeExtras: req.GetIncludeExtras(),
		Search:        req.GetSearch(),
		Genres:        req.GetGenres(),
		Tags:          req.GetTags(),
		Studios:       req.GetStudios(),
		StudioIDs:     ids(req.GetStudioIds()),
		YearFrom:      int(req.GetYearFrom()),
		YearTo:        int(req.GetYearTo()),
		Limits:        scopeLimits(policy, req.GetLibraryIds()),
		UserID:        p.User.ID,
		Resumable:     req.GetResumable(),
		Limit:         int(req.GetLimit()),
		Offset:        int(req.GetOffset()),
	}
	// A search for a code also finds the works of that code, adult ones
	// across libraries too, for a user who may see them.
	if code, ok := jav.Parse(q.Search); ok {
		q.SearchCodeKey = code.Key
		q.Limits.HideAdult = policy.HideAdult
	}
	var ok bool
	if q.LibraryIDs, ok = libraryScope(policy, req.GetLibraryIds()); !ok {
		return &libraryv1.ListItemsResponse{}, nil
	}
	if req.HasParentId() {
		q.ParentID = core.MustParseID(req.GetParentId())
		// The items of a collection or playlist are linked into it and
		// listed in its order unless sorted otherwise.
		parent, err := s.store.Items().Get(ctx, q.ParentID)
		switch {
		case errors.Is(err, core.ErrNotFound) || err == nil && !p.User.CanAccess(&parent):
			return nil, connect.NewError(connect.CodeNotFound, errors.New("no such parent"))
		case err != nil:
			return nil, connectError(ctx, err)
		case parent.Kind.IsCurated():
			q.ParentID, q.MemberOf = core.NilID, parent.ID
			if len(req.GetSort()) == 0 {
				q.Sort = []core.SortSpec{{Field: core.SortListOrder}}
			}
		}
	}
	if req.HasPersonId() {
		q.PersonID = core.MustParseID(req.GetPersonId())
	}
	if !q.PersonID.IsZero() || len(q.StudioIDs) > 0 {
		// A person's or a Studio's page lists their works in every library
		// the user may see, adult ones too when the user may see them
		// (docs/jav.md §10).
		q.Limits = policy.ContentLimits
	}
	if req.HasCode() {
		c, ok := jav.Parse(req.GetCode())
		if !ok {
			return &libraryv1.ListItemsResponse{}, nil
		}
		q.CodeKey = c.Key
	}
	if req.HasOwnerId() {
		q.OwnerID = core.MustParseID(req.GetOwnerId())
	}
	for p, id := range req.GetExternalIds() {
		if q.ExternalIDs == nil {
			q.ExternalIDs = map[core.Provider]string{}
		}
		q.ExternalIDs[core.Provider(p)] = id
	}
	if req.HasPlayed() {
		q.Played = new(req.GetPlayed())
	}
	if req.HasFavorite() {
		q.Favorite = new(req.GetFavorite())
	}
	q.IncludeVirtual = req.GetIncludeVirtual()
	if req.HasMonitored() {
		q.Monitored = new(req.GetMonitored())
	}
	q.Kinds = itemKindsFromProto(req.GetKinds())
	for _, sort := range req.GetSort() {
		q.Sort = append(q.Sort, core.SortSpec{Field: sortFields[sort.GetField()], Desc: sort.GetDescending()})
	}
	if q.SortLanguage, err = sortLanguage(ctx, s.store); err != nil {
		return nil, connectError(ctx, err)
	}
	if err := q.Validate(); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	page, err := s.store.Items().Query(ctx, q)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out, err := itemsToProto(ctx, s.store, page.Items, p.User.IsAdmin(), p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return libraryv1.ListItemsResponse_builder{Items: out, Total: new(int32(page.Total))}.Build(), nil
}

// ListLatestItems lists the items added last.
func (s *ItemService) ListLatestItems(ctx context.Context, req *libraryv1.ListLatestItemsRequest) (*libraryv1.ListLatestItemsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	scope, ok := browseScope(&p.User, req.GetLibraryIds())
	if !ok {
		return &libraryv1.ListLatestItemsResponse{}, nil
	}
	q := browse.LatestQuery{
		Kinds: itemKindsFromProto(req.GetKinds()),
		Group: !req.GetUngrouped(),
		Limit: cmp.Or(int(req.GetLimit()), defaultListLimit),
	}
	if req.HasPlayed() {
		q.Played = new(req.GetPlayed())
	}
	items, err := s.browser.Latest(ctx, scope, q)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out, err := itemsToProto(ctx, s.store, items, p.User.IsAdmin(), p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return libraryv1.ListLatestItemsResponse_builder{Items: out}.Build(), nil
}

// ListNextUp lists the next episodes of the series the caller has played.
func (s *ItemService) ListNextUp(ctx context.Context, req *libraryv1.ListNextUpRequest) (*libraryv1.ListNextUpResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	scope, ok := browseScope(&p.User, req.GetLibraryIds())
	if !ok {
		return &libraryv1.ListNextUpResponse{}, nil
	}
	q := browse.NextUpQuery{
		IncludeResumable: req.GetIncludeResumable(),
		Limit:            cmp.Or(int(req.GetLimit()), defaultListLimit),
		Offset:           int(req.GetOffset()),
	}
	if req.HasSeriesId() {
		q.SeriesID = core.MustParseID(req.GetSeriesId())
	}
	if req.HasSince() {
		q.Since = req.GetSince().AsTime()
	}
	items, err := s.browser.NextUp(ctx, scope, q)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out, err := itemsToProto(ctx, s.store, items, p.User.IsAdmin(), p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return libraryv1.ListNextUpResponse_builder{Items: out}.Build(), nil
}

// ListSimilarItems lists the items most like an item, of its kind.
func (s *ItemService) ListSimilarItems(ctx context.Context, req *libraryv1.ListSimilarItemsRequest) (*libraryv1.ListSimilarItemsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	it, err := s.store.Items().Get(ctx, core.MustParseID(req.GetId()))
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if !p.User.CanAccess(&it) {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no such item"))
	}
	// Episodes and seasons stand for their series.
	for (it.Kind == core.KindEpisode || it.Kind == core.KindSeason) && !it.ParentID.IsZero() {
		if it, err = s.store.Items().Get(ctx, it.ParentID); err != nil {
			return nil, connectError(ctx, err)
		}
	}
	access := p.User.EffectiveAccess()
	policy := &access
	// An adult item's similar items are of its own library.
	var libraries []string
	if it.Adult {
		libraries = []string{it.LibraryID.String()}
	}
	ids, ok := libraryScope(policy, libraries)
	if !ok {
		return &libraryv1.ListSimilarItemsResponse{}, nil
	}
	q := core.ItemQuery{
		LibraryIDs: ids,
		Kinds:      []core.ItemKind{it.Kind},
		SimilarTo:  it.ID,
		Limits:     scopeLimits(policy, libraries),
		UserID:     p.User.ID,
		Limit:      cmp.Or(int(req.GetLimit()), defaultListLimit),
	}
	if req.HasPlayed() {
		q.Played = new(req.GetPlayed())
	}
	page, err := s.store.Items().Query(ctx, q)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out, err := itemsToProto(ctx, s.store, page.Items, p.User.IsAdmin(), p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return libraryv1.ListSimilarItemsResponse_builder{Items: out}.Build(), nil
}

// browseScope limits browsing to the requested libraries and the rating
// the user may see; it reports false when no library remains.
func browseScope(u *core.User, libraries []string) (browse.Scope, bool) {
	access := u.EffectiveAccess()
	ids, ok := libraryScope(&access, libraries)
	return browse.Scope{
		UserID:     u.ID,
		LibraryIDs: ids,
		Limits:     scopeLimits(&access, libraries),
	}, ok
}

// itemsToProto describes items with their images, series, seasons and
// albums, and with the state of the user viewer when it is set.
func itemsToProto(ctx context.Context, store core.Store, items []core.Item, admin bool, viewer core.ID) ([]*libraryv1.Item, error) {
	owners := make([]core.ID, len(items))
	for i := range items {
		owners[i] = items[i].ID
	}
	images, err := store.Images().ListForOwners(ctx, owners)
	if err != nil {
		return nil, err
	}
	var data map[core.ID]core.UserData
	if !viewer.IsZero() {
		if data, err = store.UserData().GetMany(ctx, viewer, owners); err != nil {
			return nil, err
		}
	}
	anc := newAncestry(store)
	// Items are presented in the caller's language, the caller's slice
	// left as it is.
	items = slices.Clone(items)
	loc, err := newLocalizer(ctx, store)
	if err != nil {
		return nil, err
	}
	ptrs := make([]*core.Item, len(items))
	for i := range items {
		ptrs[i] = &items[i]
	}
	if err := loc.apply(ctx, ptrs, anc); err != nil {
		return nil, err
	}
	out := make([]*libraryv1.Item, len(items))
	for i := range items {
		out[i] = itemToProto(ctx, &items[i], images[items[i].ID], admin)
		if d, ok := data[items[i].ID]; ok {
			out[i].SetUserData(events.UserDataToProto(&d))
		}
		if err := anc.describe(ctx, &items[i], out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ancestry looks up the series, seasons and albums of items once per
// response.
type ancestry struct {
	store core.Store
	items map[core.ID]*core.Item
}

func newAncestry(store core.Store) *ancestry {
	return &ancestry{store: store, items: map[core.ID]*core.Item{}}
}

func (a *ancestry) get(ctx context.Context, id core.ID) (*core.Item, error) {
	if id.IsZero() {
		return nil, nil
	}
	if it, ok := a.items[id]; ok {
		return it, nil
	}
	it, err := a.store.Items().Get(ctx, id)
	switch {
	case errors.Is(err, core.ErrNotFound):
		a.items[id] = nil
		return nil, nil
	case err != nil:
		return nil, err
	}
	a.items[id] = &it
	return &it, nil
}

// series returns the series of a season or episode, nil when it has
// none.
func (a *ancestry) series(ctx context.Context, it *core.Item) (*core.Item, error) {
	for id := it.ParentID; !id.IsZero(); {
		p, err := a.get(ctx, id)
		if err != nil || p == nil {
			return nil, err
		}
		if p.Kind == core.KindSeries {
			return p, nil
		}
		id = p.ParentID
	}
	return nil, nil
}

// describe sets the series and season of an episode or season and the
// album of a track.
func (a *ancestry) describe(ctx context.Context, it *core.Item, out *libraryv1.Item) error {
	switch it.Kind {
	case core.KindEpisode, core.KindSeason, core.KindTrack:
	default:
		return nil
	}
	parent, err := a.get(ctx, it.ParentID)
	if err != nil || parent == nil {
		return err
	}
	switch {
	case it.Kind == core.KindTrack:
		if parent.Kind == core.KindMusicAlbum {
			out.SetAlbumId(parent.ID.String())
			out.SetAlbumName(parent.Name)
		}
		return nil
	case parent.Kind == core.KindSeason && it.Kind == core.KindEpisode:
		out.SetSeasonId(parent.ID.String())
		out.SetSeasonName(parent.Name)
		if parent, err = a.get(ctx, parent.ParentID); err != nil || parent == nil {
			return err
		}
	}
	if parent.Kind == core.KindSeries {
		out.SetSeriesId(parent.ID.String())
		out.SetSeriesName(parent.Name)
	}
	return nil
}

// GetPerson returns a person with their images, asking for their
// biography first when it was never asked for or is stale.
func (s *ItemService) GetPerson(ctx context.Context, req *libraryv1.GetPersonRequest) (*libraryv1.GetPersonResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	person, err := s.store.People().Get(ctx, core.MustParseID(req.GetId()))
	if err != nil {
		return nil, connectError(ctx, err)
	}
	images, err := s.store.Images().ListForOwner(ctx, person.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if err := s.fillPerson(ctx, &person, &images); err != nil {
		return nil, connectError(ctx, err)
	}
	out := personToProto(ctx, &person, images)
	out.SetExternalUrls(externalURLsToProto(metadata.PersonExternalURLs(externalIDKinds(s.ExternalIDKinds), person.ExternalIDs)))
	return libraryv1.GetPersonResponse_builder{Person: out}.Build(), nil
}

// ListValues lists attribute values of the items the caller may access.
func (s *ItemService) ListValues(ctx context.Context, req *libraryv1.ListValuesRequest) (*libraryv1.ListValuesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	access := p.User.EffectiveAccess()
	filter, ok := itemFilter(&access, req.GetLibraryIds(), req.GetItemKinds())
	if !ok {
		return &libraryv1.ListValuesResponse{}, nil
	}
	q := core.ValueQuery{
		Kind:   valueKinds[req.GetKind()],
		Items:  filter,
		Search: req.GetSearch(),
		Limit:  int(req.GetLimit()),
		Offset: int(req.GetOffset()),
	}
	if err := q.Validate(); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	values, err := s.store.Items().Values(ctx, q)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*libraryv1.ValueCount, len(values))
	for i, v := range values {
		out[i] = libraryv1.ValueCount_builder{Value: &v.Value, ItemCount: new(int32(v.Count))}.Build()
	}
	return libraryv1.ListValuesResponse_builder{Values: out}.Build(), nil
}

// ListPeople lists the people credited on the items the caller may access.
func (s *ItemService) ListPeople(ctx context.Context, req *libraryv1.ListPeopleRequest) (*libraryv1.ListPeopleResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	access := p.User.EffectiveAccess()
	filter, ok := itemFilter(&access, req.GetLibraryIds(), req.GetItemKinds())
	if !ok {
		return &libraryv1.ListPeopleResponse{}, nil
	}
	q := core.PersonQuery{Items: filter, Search: req.GetSearch(), Limit: int(req.GetLimit()), Offset: int(req.GetOffset())}
	for _, k := range req.GetCreditKinds() {
		for ck, pk := range creditKinds {
			if pk == k {
				q.CreditKinds = append(q.CreditKinds, ck)
			}
		}
	}
	people, err := s.store.People().Search(ctx, q)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	owners := make([]core.ID, len(people))
	for i := range people {
		owners[i] = people[i].Person.ID
	}
	images, err := s.store.Images().ListForOwners(ctx, owners)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*libraryv1.PersonCount, len(people))
	for i := range people {
		pc := &people[i]
		out[i] = libraryv1.PersonCount_builder{
			Person:    personToProto(ctx, &pc.Person, images[pc.Person.ID]),
			ItemCount: new(int32(pc.Count)),
		}.Build()
	}
	return libraryv1.ListPeopleResponse_builder{People: out}.Build(), nil
}

// scopeLimits returns the access's content limits for a request of the
// libraries: adult content shows only where the request names them,
// unless the user mixes it into places across libraries (docs/jav.md §10).
func scopeLimits(policy *core.LibraryAccess, libraries []string) core.ContentLimits {
	limits := policy.ContentLimits
	limits.HideAdult = limits.HideAdult || len(libraries) == 0 && !policy.MixAdult
	return limits
}

// libraryScope restricts the requested libraries, or all when none are
// requested, to those the access allows: nil means every library. It
// reports false when no library remains.
func libraryScope(policy *core.LibraryAccess, requested []string) ([]core.ID, bool) {
	if len(requested) == 0 {
		return policy.Libraries, policy.Libraries == nil || len(policy.Libraries) > 0
	}
	var ids []core.ID
	for _, id := range requested {
		if lib := core.MustParseID(id); policy.CanAccessLibrary(lib) {
			ids = append(ids, lib)
		}
	}
	return ids, len(ids) > 0
}

// itemFilter selects the items of the requested libraries and kinds that
// the access allows; it reports false when no library remains.
func itemFilter(policy *core.LibraryAccess, libraries []string, kinds []libraryv1.ItemKind) (core.ItemFilter, bool) {
	ids, ok := libraryScope(policy, libraries)
	return core.ItemFilter{
		LibraryIDs: ids,
		Kinds:      itemKindsFromProto(kinds),
		Limits:     scopeLimits(policy, libraries),
	}, ok
}

func itemKindsFromProto(kinds []libraryv1.ItemKind) []core.ItemKind {
	var out []core.ItemKind
	for _, k := range kinds {
		for ck, pk := range itemKinds {
			if pk == k {
				out = append(out, ck)
			}
		}
	}
	return out
}

// studioKindsOf returns the kinds of the studios of ids, in order;
// unspecified for a studio that no longer exists.
func studioKindsOf(ctx context.Context, repo core.StudioRepository, ids []core.ID) ([]libraryv1.StudioKind, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	studios, err := repo.GetMany(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("get studios: %w", err)
	}
	byID := make(map[core.ID]core.StudioKind, len(studios))
	for _, st := range studios {
		byID[st.ID] = st.Kind
	}
	kinds := make([]libraryv1.StudioKind, len(ids))
	for i, id := range ids {
		kinds[i] = studioKinds[byID[id]]
	}
	return kinds, nil
}

func itemToProto(ctx context.Context, it *core.Item, images []core.Image, admin bool) *libraryv1.Item {
	b := libraryv1.Item_builder{
		Id:                new(it.ID.String()),
		LibraryId:         new(it.LibraryID.String()),
		Kind:              new(itemKinds[it.Kind]),
		Name:              &it.Name,
		SortName:          &it.SortName,
		OriginalTitle:     &it.OriginalTitle,
		Overview:          &it.Overview,
		Tagline:           &it.Tagline,
		ProductionYear:    new(int32(it.ProductionYear)),
		OfficialRating:    &it.OfficialRating,
		CommunityRating:   &it.CommunityRating,
		CriticRating:      &it.CriticRating,
		Genres:            it.Genres,
		Tags:              it.Tags,
		Studios:           it.Studios,
		StudioIds:         idStrings(it.StudioIDs),
		GenreKeys:         it.GenreKeys,
		Code:              &it.Code,
		JavSystem:         new(javSystems[it.JAVSystem]),
		Adult:             &it.Adult,
		Artists:           it.Artists,
		AlbumArtists:      it.AlbumArtists,
		DateAdded:         timestamp(it.DateAdded),
		Images:            imagesToProto(ctx, images),
		CustomRating:      &it.CustomRating,
		CollectionName:    &it.CollectionName,
		NormalizationGain: it.NormalizationGain(),
		Virtual:           &it.Virtual,
		Monitored:         &it.Monitored,
		AbsoluteNumber:    int32Ptr(it.AbsoluteNumber),

		ProductionLocations: it.ProductionLocations,
		OriginalLanguage:    &it.OriginalLanguage,
		RemoteTrailers:      it.RemoteTrailers,
	}
	if it.CustomRating != "" {
		b.OfficialRating = &it.CustomRating
	}
	if admin {
		b.Path = &it.Path
		b.Locked = &it.Locked
		b.MetadataLanguage, b.MetadataCountry = &it.MetadataLanguage, &it.MetadataCountry
		for _, f := range it.LockedFields {
			b.LockedFields = append(b.LockedFields, metadataFields[f])
		}
	}
	if !it.ParentID.IsZero() {
		b.ParentId = new(it.ParentID.String())
	}
	b.IndexNumber, b.ParentIndexNumber, b.IndexNumberEnd = int32Ptr(it.IndexNumber), int32Ptr(it.ParentIndexNumber), int32Ptr(it.IndexNumberEnd)
	if it.PremiereDate != nil {
		b.PremiereDate = timestamppb.New(*it.PremiereDate)
	}
	if it.EndDate != nil {
		b.EndDate = timestamppb.New(*it.EndDate)
	}
	if it.DigitalReleaseDate != nil {
		b.DigitalReleaseDate = timestamppb.New(*it.DigitalReleaseDate)
	}
	if it.PhysicalReleaseDate != nil {
		b.PhysicalReleaseDate = timestamppb.New(*it.PhysicalReleaseDate)
	}
	if it.Runtime > 0 {
		b.Runtime = durationpb.New(it.Runtime)
	}
	if len(it.ExternalIDs) > 0 {
		b.ExternalIds = make(map[string]string, len(it.ExternalIDs))
		for k, v := range it.ExternalIDs {
			b.ExternalIds[string(k)] = v
		}
	}
	if st, ok := seriesStatuses[it.SeriesStatus]; ok {
		b.SeriesStatus = &st
	}
	if it.Kind == core.KindSeries {
		b.SeriesType, b.DisplayOrder = new(seriesTypes[it.SeriesType]), new(displayOrders[it.DisplayOrder])
	}
	if it.Extra != "" {
		b.Extra = new(extraKinds[it.Extra])
		b.OwnerId = new(it.OwnerID.String())
	}
	return b.Build()
}

func mediaSourceToProto(ctx context.Context, ms *core.MediaSource, admin bool) *libraryv1.MediaSource {
	b := libraryv1.MediaSource_builder{
		Id:        new(ms.ID.String()),
		ItemId:    new(ms.ItemID.String()),
		Name:      &ms.Name,
		Container: &ms.Container,
		SizeBytes: &ms.Size,
		Bitrate:   &ms.Bitrate,
		ProbeTime: timestamp(ms.ProbedAt),
	}
	if admin {
		b.Path = &ms.Path
	}
	if ms.Duration > 0 {
		b.Duration = durationpb.New(ms.Duration)
	}
	for i := range ms.Streams {
		b.Streams = append(b.Streams, streamToProto(&ms.Streams[i], admin))
	}
	for i, c := range ms.Chapters {
		ch := libraryv1.Chapter_builder{Start: durationpb.New(c.Start), Title: &c.Title, HasImage: new(c.ImagePath != "")}
		if c.ImagePath != "" {
			ch.ImageUrl = new(imageURL(ctx, fmt.Sprintf("images/chapters/%s/%s/%d", ms.ItemID, ms.ID, i), 5))
		}
		b.Chapters = append(b.Chapters, ch.Build())
	}
	return b.Build()
}

func streamToProto(st *core.MediaStream, admin bool) *libraryv1.MediaStream {
	b := libraryv1.MediaStream_builder{
		Index:           new(int32(st.Index)),
		Kind:            new(streamKinds[st.Kind]),
		Codec:           &st.Codec,
		CodecTag:        &st.CodecTag,
		Profile:         &st.Profile,
		Level:           new(int32(st.Level)),
		Bitrate:         &st.Bitrate,
		Language:        &st.Language,
		Title:           &st.Title,
		Default:         &st.Default,
		Forced:          &st.Forced,
		HearingImpaired: &st.HearingImpaired,
	}
	if admin && st.ExternalPath != "" {
		b.ExternalPath = &st.ExternalPath
	}
	switch st.Kind {
	case core.StreamVideo:
		b.Width, b.Height = new(int32(st.Width)), new(int32(st.Height))
		b.FrameRate = rationalToProto(st.FrameRate)
		b.PixelFormat, b.BitDepth = &st.PixelFormat, new(int32(st.BitDepth))
		b.ColorRange, b.ColorPrimaries, b.ColorTransfer, b.ColorSpace = &st.ColorRange, &st.ColorPrimaries, &st.ColorTransfer, &st.ColorSpace
		r, ok := videoRanges[st.VideoRangeType()]
		if !ok && st.DolbyVision != nil {
			r, ok = libraryv1.VideoRange_VIDEO_RANGE_DOLBY_VISION, true
		}
		if ok {
			b.Range = &r
		}
		if dv := st.DolbyVision; dv != nil {
			b.DolbyVision = libraryv1.DolbyVision_builder{
				Profile: new(int32(dv.Profile)), Level: new(int32(dv.Level)), BlCompatibilityId: new(int32(dv.BLCompatibilityID)),
				RpuPresent: &dv.RPUPresent, ElPresent: &dv.ELPresent, BlPresent: &dv.BLPresent,
			}.Build()
		}
		b.Interlaced, b.Rotation = &st.Interlaced, new(int32(st.Rotation))
		b.SampleAspectRatio = rationalToProto(st.SampleAspectRatio)
	case core.StreamAudio:
		b.Channels, b.ChannelLayout, b.SampleRate = new(int32(st.Channels)), &st.ChannelLayout, new(int32(st.SampleRate))
	case core.StreamSubtitle:
		b.TextBased = new(st.IsTextSubtitle())
	}
	return b.Build()
}

func rationalToProto(r core.Rational) *libraryv1.Rational {
	if r.Den == 0 {
		return nil
	}
	return libraryv1.Rational_builder{Num: &r.Num, Den: &r.Den}.Build()
}

func personToProto(ctx context.Context, p *core.Person, images []core.Image) *libraryv1.Person {
	b := libraryv1.Person_builder{
		Id:         new(p.ID.String()),
		Name:       &p.Name,
		SortName:   &p.SortName,
		Overview:   &p.Overview,
		BirthPlace: &p.BirthPlace,
		Images:     imagesToProto(ctx, images),
		Gender:     new(genders[p.Gender]),
		Aliases:    aliasesToProto(p.Aliases),
	}
	if p.BirthDate != nil {
		b.BirthDate = timestamppb.New(*p.BirthDate)
	}
	if p.DeathDate != nil {
		b.DeathDate = timestamppb.New(*p.DeathDate)
	}
	if len(p.ExternalIDs) > 0 {
		b.ExternalIds = make(map[string]string, len(p.ExternalIDs))
		for k, v := range p.ExternalIDs {
			b.ExternalIds[string(k)] = v
		}
	}
	return b.Build()
}

// externalIDKinds returns the kinds of external IDs list gives, or the
// built-in kinds when it is nil.
func externalIDKinds(list func() []metadata.ExternalIDKind) []metadata.ExternalIDKind {
	if list == nil {
		return metadata.BuiltinExternalIDKinds()
	}
	return list()
}

func externalURLsToProto(urls []metadata.ExternalURL) []*libraryv1.ExternalUrl {
	out := make([]*libraryv1.ExternalUrl, len(urls))
	for i, u := range urls {
		out[i] = libraryv1.ExternalUrl_builder{Name: &u.Name, Url: &u.URL}.Build()
	}
	return out
}

// imagesToProto describes images without their file paths or source URLs;
// clients fetch them from their URLs signed for the caller's session.
func imagesToProto(ctx context.Context, images []core.Image) []*libraryv1.Image {
	out := make([]*libraryv1.Image, len(images))
	for i := range images {
		img := &images[i]
		out[i] = libraryv1.Image_builder{
			Id:        new(img.ID.String()),
			Kind:      new(imageKinds[img.Kind]),
			Index:     new(int32(img.Index)),
			Width:     new(int32(img.Width)),
			Height:    new(int32(img.Height)),
			Blurhash:  &img.Blurhash,
			Thumbhash: img.Thumbhash,
			Url:       new(imageURL(ctx, "images/"+img.ID.String(), 2)),
		}.Build()
	}
	return out
}

func int32Ptr(p *int) *int32 {
	if p == nil {
		return nil
	}
	return new(int32(*p))
}

func timestamp(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

// searchKinds are the kinds the clients' searches find: titles, not the
// seasons and folders inside them.
var searchKinds = []core.ItemKind{
	core.KindMovie, core.KindSeries, core.KindEpisode, core.KindVideo, core.KindMusicArtist, core.KindMusicAlbum,
	core.KindTrack, core.KindMusicVideo, core.KindAudioBook, core.KindBook, core.KindPhotoAlbum, core.KindCollection,
	core.KindPlaylist,
}

// Popular searches.
const (
	// defaultPopularSearches is how many popular searches are listed when
	// the request does not say.
	defaultPopularSearches = 10
	// popularSearchCandidates is how many ranked queries are tried for
	// each one listed, those that find nothing for the caller skipped.
	popularSearchCandidates = 3
)

// searchFinds reports whether a search for text finds anything u may access
// that is not adult: popular searches are shown to every user.
func (s *ItemService) searchFinds(ctx context.Context, u *core.User, text string) (bool, error) {
	access := u.EffectiveAccess()
	limits := access.ContentLimits
	limits.HideAdult = true
	ids, ok := libraryScope(&access, nil)
	if !ok {
		return false, nil
	}
	page, err := s.store.Items().Query(ctx, core.ItemQuery{
		LibraryIDs: ids, Kinds: searchKinds, Search: text, Limits: limits, UserID: u.ID, Limit: 1,
	})
	if err != nil {
		return false, err
	}
	return len(page.Items) > 0, nil
}

// RecordSearch records a search that finds something the caller may
// access, as the caller's record of its query.
func (s *ItemService) RecordSearch(ctx context.Context, req *libraryv1.RecordSearchRequest) (*libraryv1.RecordSearchResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	text := core.SearchText(req.GetQuery())
	if text == "" || len([]rune(text)) > core.MaxSearchLength {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("a query of 1 to %d characters is required", core.MaxSearchLength))
	}
	found, err := s.searchFinds(ctx, &p.User, text)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if !found {
		return &libraryv1.RecordSearchResponse{}, nil
	}
	key := core.SearchKey(text)
	rec := core.SearchRecord{Key: key, Text: text, Voter: core.SearchVoter(p.User.ID, key), SearchedAt: time.Now()}
	if err := s.store.Searches().Record(ctx, &rec); err != nil {
		return nil, connectError(ctx, err)
	}
	return libraryv1.RecordSearchResponse_builder{Recorded: new(true)}.Build(), nil
}

// ListPopularSearches lists the server's popular searches that the caller
// may be shown and that find something the caller may access.
func (s *ItemService) ListPopularSearches(ctx context.Context, req *libraryv1.ListPopularSearchesRequest) (*libraryv1.ListPopularSearchesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	limit := cmp.Or(int(req.GetLimit()), defaultPopularSearches)
	now := time.Now()
	records, err := s.store.Searches().List(ctx, now.Add(-core.SearchRetention), core.MaxSearchRecords)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	ranked := core.RankSearches(records, now, p.User.ID)
	queries := make([]string, 0, limit)
	for i, q := range ranked {
		if len(queries) == limit || i == limit*popularSearchCandidates {
			break
		}
		found, err := s.searchFinds(ctx, &p.User, q.Text)
		if err != nil {
			return nil, connectError(ctx, err)
		}
		if found {
			queries = append(queries, q.Text)
		}
	}
	return libraryv1.ListPopularSearchesResponse_builder{Queries: queries}.Build(), nil
}
