package acquisition

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/mavioai/mavio/apps/server/internal/releases"
	"github.com/mavioai/mavio/libs/acquire"
	acmusic "github.com/mavioai/mavio/libs/acquire/music"
	"github.com/mavioai/mavio/libs/core"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/release"
)

func musicTrackIdentity(it core.Item) (acmusic.TrackIdentity, string) {
	artist := ""
	if len(it.AlbumArtists) > 0 && strings.TrimSpace(it.AlbumArtists[0]) != "" {
		artist = strings.TrimSpace(it.AlbumArtists[0])
	} else if len(it.Artists) > 0 {
		artist = strings.TrimSpace(it.Artists[0])
	}
	title := strings.TrimSpace(it.Name)
	return acmusic.TrackIdentity{
		ISRC:        it.ISRC,
		Artist:      artist,
		Title:       title,
		Album:       it.Album,
		DurationSec: int(it.Runtime.Seconds()),
	}, artist
}

func musicCandidateFromRelease(rel *Release) acmusic.MusicCandidate {
	parsed := release.ParseMusic(rel.Title)
	seeders := 0
	if rel.Seeders != nil {
		seeders = *rel.Seeders
	}
	return acmusic.MusicCandidate{
		Title:       cmp.Or(strings.TrimSpace(parsed.Album), rel.Title),
		Artist:      strings.TrimSpace(parsed.Artist),
		Album:       strings.TrimSpace(parsed.Album),
		ReleaseName: rel.Title,
		Source:      cmp.Or(rel.IndexerName, rel.IndexerID),
		Seeders:     seeders,
	}
}

// SearchMusic searches audio indexers (such as dev.mavio.music-sources via
// slskd / Tidarr or Prowlarr audio categories) for a wanted music album or
// track, ranks candidates with libs/acquire/music.ScoreCandidate, and sends
// the best approved release to the download client so importMusicDownload
// can import all tracks into the music library.
func (r *Runtime) SearchMusic(ctx context.Context, itemID core.ID, userInvoked bool) error {
	it, err := r.Store.Items().Get(ctx, itemID)
	if err != nil {
		return err
	}
	if it.Kind != core.KindMusicAlbum && it.Kind != core.KindTrack {
		return fmt.Errorf("%w: item %s is %s, not music", core.ErrInvalid, itemID, it.Kind)
	}
	if !it.Monitored && !userInvoked {
		r.logger().DebugContext(ctx, "music item is not monitored; not searching", "item", itemID)
		return nil
	}
	lib, err := r.Store.Libraries().Get(ctx, it.LibraryID)
	if err != nil {
		return err
	}

	want, artist := musicTrackIdentity(it)
	query := strings.TrimSpace(strings.TrimSpace(artist + " " + want.Title))
	if query == "" {
		return fmt.Errorf("%w: music item %s has empty search query", core.ErrInvalid, itemID)
	}

	res, err := r.searcher().Search(ctx, releases.Search{
		Query:      query,
		Categories: []int32{3000, 3040, 3010},
	})
	if err != nil {
		return err
	}
	for _, f := range res.Failures {
		r.logger().WarnContext(ctx, "music indexer failed", "plugin", f.Provider, "indexer", f.Indexer, "err", f.Message)
	}

	prof := acmusic.DefaultProfiles()[0]
	var (
		bestRel   *Release
		bestScore float64
	)
	for i := range res.Releases {
		rel := FromSearch(res.Releases[i])
		dec := acmusic.ScoreCandidate(want, musicCandidateFromRelease(rel), prof)
		if dec.Rejected || dec.ReviewHold || dec.Score < 30 {
			continue
		}
		if bestRel == nil || dec.Score > bestScore {
			bestRel = rel
			bestScore = dec.Score
		}
	}

	if bestRel != nil {
		if _, gerr := r.grabMusicRelease(ctx, it, lib, *bestRel, int(bestScore), "", ""); gerr != nil {
			r.logger().WarnContext(ctx, "music grab failed", "item", itemID, "release", bestRel.Title, "err", gerr)
		}
	}

	if w, werr := r.Store.Wanted().Get(ctx, itemID); werr == nil {
		w.LastSearchedAt = r.now()
		_ = r.Store.Wanted().Put(ctx, &w)
	}
	return nil
}

// decideMusic scores releases found during an interactive music search,
// returning approved releases first in descending score order.
func (r *Runtime) decideMusic(it core.Item, found []releases.Release) []Decided {
	want, _ := musicTrackIdentity(it)
	prof := acmusic.DefaultProfiles()[0]
	type scored struct {
		dec      Decided
		rejected bool
	}
	rows := make([]scored, 0, len(found))
	for _, f := range found {
		rel := FromSearch(f)
		res := acmusic.ScoreCandidate(want, musicCandidateFromRelease(rel), prof)
		var rej []acquire.Rejection
		if res.Rejected {
			rej = append(rej, acquire.Rejection{Reason: acquire.ReasonUnknown, Message: cmp.Or(res.Reason, "Release rejected")})
		} else if res.ReviewHold {
			rej = append(rej, acquire.Rejection{Reason: acquire.ReasonUnknown, Message: cmp.Or(res.Reason, "Needs manual review")})
		}
		rows = append(rows, scored{
			dec: Decided{
				Release:    f,
				Rejections: rej,
				Score:      int(res.Score),
			},
			rejected: res.Rejected || res.ReviewHold,
		})
	}
	slices.SortStableFunc(rows, func(a, b scored) int {
		if a.rejected != b.rejected {
			if !a.rejected {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.dec.Score, a.dec.Score)
	})
	out := make([]Decided, len(rows))
	for i := range rows {
		out[i] = rows[i].dec
	}
	return out
}

func (r *Runtime) grabMusicRelease(ctx context.Context, it core.Item, lib core.Library, rel Release, score int, pluginID, clientID string) (core.Download, error) {
	rn, err := r.newRun(ctx)
	if err != nil {
		return core.Download{}, err
	}
	ch := clientChoice{
		protocol:     rel.Protocol,
		pluginID:     pluginID,
		clientID:     clientID,
		indexer:      rel.IndexerName,
		libraryPaths: lib.Paths,
	}
	if ix, ok := rn.indexer(ctx, rel.IndexerRef()); ok {
		ch.indexerClient = ix.GetDownloadClientId()
	}
	client, err := r.chooseClient(ctx, ch)
	if err != nil {
		return core.Download{}, err
	}
	api := r.clientAPI(client.PluginID)
	if api == nil {
		return core.Download{}, fmt.Errorf("%w: plugin %s is not ready", errClientUnavailable, client.PluginID)
	}
	now := r.now()
	req := pluginv1.AddDownloadRequest_builder{
		ClientId: new(client.GetId()),
		Title:    new(rel.Title),
		Kind:     pluginv1.DownloadKind_DOWNLOAD_KIND_UNSPECIFIED.Enum(),
	}.Build()
	if rel.Protocol == core.ProtocolTorrent && rel.InfoHash != "" {
		req.SetInfoHash(rel.InfoHash)
	}
	resp, err := r.addDownload(ctx, api, client, &rel, req)
	if err != nil {
		return core.Download{}, err
	}

	d := core.Download{
		ID:         core.NewID(),
		PluginID:   client.PluginID,
		ClientID:   client.GetId(),
		DownloadID: resp.GetDownloadId(),
		ItemID:     it.ID,
		ItemIDs:    []core.ID{it.ID},
		Title:      rel.Title,
		IndexerID:  rel.IndexerRef(),
		Indexer:    rel.IndexerName,
		Protocol:   rel.Protocol,
		Size:       rel.Size,
		State:      core.DownloadDownloading,
		GrabbedAt:  now,
		UpdatedAt:  now,
	}
	switch existing, err := r.Store.Downloads().GetByDownloadID(ctx, d.PluginID, d.ClientID, d.DownloadID); {
	case err == nil:
		d.ID = existing.ID
	case !errors.Is(err, core.ErrNotFound):
		return core.Download{}, err
	}
	if err := r.Store.Downloads().Put(ctx, &d); err != nil {
		return core.Download{}, err
	}
	data := map[string]string{
		dataIndexer:            rel.IndexerName,
		dataIndexerID:          rel.IndexerRef(),
		dataDownloadClient:     client.Ref(),
		dataDownloadClientName: client.GetName(),
		dataProtocol:           string(rel.Protocol),
		dataSize:               strconv.FormatInt(rel.Size, 10),
		dataGUID:               rel.GUID,
		dataDownloadURL:        rel.DownloadURL,
		dataCustomFormatScore:  strconv.Itoa(score),
	}
	if rel.Protocol == core.ProtocolTorrent {
		data[dataTorrentInfoHash] = cmp.Or(rel.InfoHash, infoHash(d.DownloadID))
	}
	for k, v := range data {
		if v == "" {
			delete(data, k)
		}
	}
	_ = r.Store.History().Add(ctx, core.HistoryEvent{
		ID:          core.NewID(),
		Type:        core.HistoryGrabbed,
		ItemID:      d.ItemID,
		Date:        now,
		SourceTitle: rel.Title,
		DownloadID:  d.DownloadID,
		Data:        data,
	})
	return d, nil
}
