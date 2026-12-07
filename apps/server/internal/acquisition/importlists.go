package acquisition

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/jav"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

// JobImportLists syncs the enabled import lists, every
// ImportListInterval.
const JobImportLists = "acquisition.import_lists"

// ImportListInterval is how often the import lists are synced, as
// Radarr's default list sync interval.
const ImportListInterval = 6 * time.Hour

// maxListPages is the most pages of a list a sync reads.
const maxListPages = 20

// ListProvider is a plugin providing import lists, with its metadata
// provider, which tells the TVDB IDs of the series its lists name by
// TMDB ID; nil when it provides no metadata.
type ListProvider struct {
	ID       string
	Lists    pluginv1connect.ListProviderServiceClient
	Metadata pluginv1connect.MetadataProviderServiceClient
}

// MetadataProvider is a plugin providing metadata, by which the entries
// of lists that lack a TMDB ID, such as Douban's, are found on TMDB, and
// JAV works by their code.
type MetadataProvider struct {
	ID     string
	Client pluginv1connect.MetadataProviderServiceClient
	// JAV reports whether the plugin gives JAV's metadata; Images is its
	// image provider, nil when it provides no images.
	JAV    bool
	Images pluginv1connect.ImageProviderServiceClient
}

func (r *Runtime) listProvider(id string) (ListProvider, error) {
	if r.ListProviders != nil {
		for _, p := range r.ListProviders() {
			if p.ID == id {
				return p, nil
			}
		}
	}
	return ListProvider{}, fmt.Errorf("%w: plugin %s provides no import lists, or is not ready", core.ErrInvalid, id)
}

// SyncImportLists syncs every enabled import list; a list failing is
// recorded on it and the others are synced still.
func (r *Runtime) SyncImportLists(ctx context.Context) error {
	lists, err := r.Store.ImportLists().List(ctx, core.ImportListQuery{Enabled: true})
	if err != nil {
		return err
	}
	for _, l := range lists {
		if _, err := r.SyncImportList(ctx, l.ID); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			r.logger().WarnContext(ctx, "sync import list", "list", l.ID, "name", l.Name, "err", err)
		}
	}
	return nil
}

// SyncImportList adds the titles of an import list that its library does
// not have, as Radarr's and Sonarr's import list sync: those of its kind
// released on or after its After, not blocklisted, as monitored and
// wanted or as unmonitored items as it says. It returns how many it
// added; how the sync went is recorded on the list.
func (r *Runtime) SyncImportList(ctx context.Context, id core.ID) (int, error) {
	l, err := r.Store.ImportLists().Get(ctx, id)
	if err != nil {
		return 0, err
	}
	added, syncErr := r.syncList(ctx, &l)
	if ctx.Err() != nil {
		return added, ctx.Err()
	}
	l.LastSyncedAt, l.LastError = r.now(), ""
	if syncErr != nil {
		l.LastError = syncErr.Error()
	}
	if err := r.Store.ImportLists().Update(ctx, &l); err != nil {
		return added, errors.Join(syncErr, err)
	}
	if added > 0 {
		r.logger().InfoContext(ctx, "synced import list", "list", l.ID, "name", l.Name, "added", added)
	}
	return added, syncErr
}

func (r *Runtime) syncList(ctx context.Context, l *core.ImportList) (int, error) {
	p, err := r.listProvider(l.Plugin)
	if err != nil {
		return 0, err
	}
	kind := pluginv1.MediaKind_MEDIA_KIND_MOVIE
	switch l.Kind {
	case core.KindSeries:
		kind = pluginv1.MediaKind_MEDIA_KIND_SERIES
	case core.KindJAV:
		kind = pluginv1.MediaKind_MEDIA_KIND_JAV
	}
	added, page := 0, ""
	for range maxListPages {
		resp, err := p.Lists.FetchList(ctx, pluginv1.FetchListRequest_builder{Source: &l.List, ParamsJson: l.Params, Page: &page}.Build())
		if err != nil {
			return added, fmt.Errorf("fetch list: %w", err)
		}
		for _, e := range resp.GetEntries() {
			if e.GetKind() != kind || !releasedAfter(e, l.After) {
				continue
			}
			ok, err := r.addListEntry(ctx, p, l, e)
			if err != nil {
				return added, err
			}
			if ok {
				added++
			}
		}
		if page = resp.GetNextPage(); page == "" {
			break
		}
	}
	return added, nil
}

// releasedAfter reports whether an entry was released on or after a
// time, by its date, else its year; entries without either are kept.
func releasedAfter(e *pluginv1.ListEntry, after time.Time) bool {
	if after.IsZero() {
		return true
	}
	if d, err := time.Parse(time.DateOnly, e.GetReleaseDate()); err == nil {
		return !d.Before(after.Truncate(24 * time.Hour))
	}
	return e.GetYear() == 0 || int(e.GetYear()) >= after.Year()
}

// addListEntry adds an entry of a list unless it is blocklisted or its
// library has it, reporting whether it did.
func (r *Runtime) addListEntry(ctx context.Context, p ListProvider, l *core.ImportList, e *pluginv1.ListEntry) (bool, error) {
	if l.Kind == core.KindJAV {
		return r.addListJAV(ctx, l, e)
	}
	e, p = r.resolveListEntry(ctx, p, l.Kind, e)
	tmdb, _ := strconv.Atoi(e.GetExternalIds()[string(core.ProviderTMDB)])
	if tmdb > 0 {
		_, err := r.Store.BlockedTitles().Get(ctx, core.TmdbTitle(l.Kind, tmdb))
		switch {
		case err == nil:
			return false, nil
		case !errors.Is(err, core.ErrNotFound):
			return false, err
		}
	}
	var err error
	if l.Kind == core.KindMovie {
		if tmdb <= 0 {
			return false, nil
		}
		_, _, err = r.AddMovie(ctx, NewMovie{
			LibraryID: l.LibraryID, TmdbID: tmdb, QualityProfileID: l.QualityProfileID, Tags: l.Tags,
			Unmonitored: l.Monitor == core.ListMonitorNone, AddedBy: l.ID, Search: l.SearchOnAdd,
		})
	} else {
		tvdb, terr := r.tvdbID(ctx, p, e)
		if terr != nil || tvdb <= 0 {
			return false, terr
		}
		monitor := MonitorAll
		if l.Monitor == core.ListMonitorNone {
			monitor = MonitorNone
		}
		_, _, err = r.AddSeries(ctx, NewSeries{
			LibraryID: l.LibraryID, TvdbID: tvdb, QualityProfileID: l.QualityProfileID, Tags: l.Tags, SeasonFolder: true,
			Monitor: monitor, AddedBy: l.ID, Search: l.SearchOnAdd && monitor != MonitorNone,
		})
	}
	if errors.Is(err, core.ErrConflict) {
		return false, nil
	}
	return err == nil, err
}

// resolveListEntry returns an entry lacking a TMDB ID, such as one of a
// Douban list, with the IDs another metadata provider gives the title it
// finds by the entry's IDs, name and year, and that provider to look the
// series up with; else the entry and list provider as they are.
func (r *Runtime) resolveListEntry(ctx context.Context, p ListProvider, kind core.ItemKind, e *pluginv1.ListEntry) (*pluginv1.ListEntry, ListProvider) {
	ids := e.GetExternalIds()
	if ids[string(core.ProviderTMDB)] != "" || r.MetadataProviders == nil || e.GetName() == "" {
		return e, p
	}
	mk := pluginv1.MediaKind_MEDIA_KIND_MOVIE
	if kind == core.KindSeries {
		mk = pluginv1.MediaKind_MEDIA_KIND_SERIES
	}
	known := map[string]string{}
	if imdb := ids[string(core.ProviderIMDb)]; imdb != "" {
		known[string(core.ProviderIMDb)] = imdb
	}
	for _, m := range r.MetadataProviders() {
		if m.ID == p.ID {
			continue
		}
		resp, err := m.Client.Search(ctx, pluginv1.SearchRequest_builder{
			Lookup: pluginv1.Lookup_builder{Kind: mk.Enum(), Name: new(e.GetName()), Year: new(e.GetYear()), ExternalIds: known}.Build(),
			Limit:  new(int32(1)),
		}.Build())
		if err != nil {
			r.logger().WarnContext(ctx, "finding a list entry", "plugin", m.ID, "entry", e.GetName(), "error", err)
			continue
		}
		res := resp.GetResults()
		if len(res) == 0 || res[0].GetExternalIds()[string(core.ProviderTMDB)] == "" ||
			(e.GetYear() > 0 && res[0].GetYear() > 0 && abs(res[0].GetYear()-e.GetYear()) > 1) {
			continue
		}
		out := proto.Clone(e).(*pluginv1.ListEntry)
		merged := maps.Clone(ids)
		if merged == nil {
			merged = map[string]string{}
		}
		maps.Copy(merged, res[0].GetExternalIds())
		out.SetExternalIds(merged)
		return out, ListProvider{ID: m.ID, Lists: p.Lists, Metadata: m.Client}
	}
	return e, p
}

func abs(n int32) int32 {
	if n < 0 {
		return -n
	}
	return n
}

// tvdbID returns the TVDB ID of a series entry, asking the list's
// provider for the series by its TMDB ID when the entry lacks it; zero
// when it is unknown.
func (r *Runtime) tvdbID(ctx context.Context, p ListProvider, e *pluginv1.ListEntry) (int, error) {
	if id, err := strconv.Atoi(e.GetExternalIds()[string(core.ProviderTVDB)]); err == nil {
		return id, nil
	}
	if p.Metadata == nil || e.GetExternalIds()[string(core.ProviderTMDB)] == "" {
		return 0, nil
	}
	resp, err := p.Metadata.GetMetadata(ctx, pluginv1.GetMetadataRequest_builder{
		Lookup: pluginv1.Lookup_builder{
			Kind: new(pluginv1.MediaKind_MEDIA_KIND_SERIES), Name: new(e.GetName()), Year: new(e.GetYear()),
			ExternalIds: map[string]string{string(core.ProviderTMDB): e.GetExternalIds()[string(core.ProviderTMDB)]},
		}.Build(),
	}.Build())
	if err != nil {
		return 0, fmt.Errorf("look up series %s: %w", e.GetName(), err)
	}
	id, _ := strconv.Atoi(resp.GetMetadata().GetExternalIds()[string(core.ProviderTVDB)])
	return id, nil
}

// addListJAV adds a JAV work of a list by its code unless it is
// blocklisted or its library has it, reporting whether it did.
func (r *Runtime) addListJAV(ctx context.Context, l *core.ImportList, e *pluginv1.ListEntry) (bool, error) {
	code, ok := jav.Parse(e.GetExternalIds()[string(core.ProviderCode)])
	if !ok {
		return false, nil
	}
	_, err := r.Store.BlockedTitles().Get(ctx, core.JAVTitle(code.Key))
	switch {
	case err == nil:
		return false, nil
	case !errors.Is(err, core.ErrNotFound):
		return false, err
	}
	_, _, err = r.AddJAV(ctx, NewJAV{
		LibraryID: l.LibraryID, Code: code.Display, QualityProfileID: l.QualityProfileID, Tags: l.Tags,
		Unmonitored: l.Monitor == core.ListMonitorNone, AddedBy: l.ID, Search: l.SearchOnAdd,
		Title: e.GetOriginalName(), ReleaseDate: e.GetReleaseDate(),
	})
	if errors.Is(err, core.ErrConflict) {
		return false, nil
	}
	return err == nil, err
}

// ListedEntry is an entry of a list fetched live, with what the server
// has of it.
type ListedEntry struct {
	Entry *pluginv1.ListEntry
	// ItemID is the item a library has of it; zero for none.
	ItemID          core.ID
	Wanted, Blocked bool
}

// FetchListPage fetches a page of a plugin's list live, for discovery,
// returning the next page, "" for the last; a JAV work's entry tells
// whether a library has it, it is wanted or blocklisted.
func (r *Runtime) FetchListPage(ctx context.Context, plugin, list string, params map[string]string, page string) ([]ListedEntry, string, error) {
	p, err := r.listProvider(plugin)
	if err != nil {
		return nil, "", err
	}
	resp, err := p.Lists.FetchList(ctx, pluginv1.FetchListRequest_builder{Source: &list, ParamsJson: params, Page: &page}.Build())
	if err != nil {
		return nil, "", fmt.Errorf("fetch list %s of plugin %s: %w", list, plugin, err)
	}
	out := make([]ListedEntry, 0, len(resp.GetEntries()))
	for _, e := range resp.GetEntries() {
		le := ListedEntry{Entry: e}
		if e.GetKind() == pluginv1.MediaKind_MEDIA_KIND_JAV {
			if err := r.markJAV(ctx, &le); err != nil {
				return nil, "", err
			}
		}
		out = append(out, le)
	}
	return out, resp.GetNextPage(), nil
}

// markJAV marks a JAV work's entry with the item a library has of its
// code, and whether it is wanted or blocklisted.
func (r *Runtime) markJAV(ctx context.Context, le *ListedEntry) error {
	code, ok := jav.Parse(le.Entry.GetExternalIds()[string(core.ProviderCode)])
	if !ok {
		return nil
	}
	_, err := r.Store.BlockedTitles().Get(ctx, core.JAVTitle(code.Key))
	switch {
	case err == nil:
		le.Blocked = true
	case !errors.Is(err, core.ErrNotFound):
		return err
	}
	for it, err := range r.Store.Items().Walk(ctx, core.ItemQuery{
		Kinds: []core.ItemKind{core.KindJAV}, CodeKey: code.Key, IncludeVirtual: true, IncludeMissing: true,
	}) {
		if err != nil {
			return err
		}
		le.ItemID = it.ID
		if it.Monitored {
			_, err := r.Store.Wanted().Get(ctx, it.ID)
			switch {
			case err == nil:
				le.Wanted = true
			case !errors.Is(err, core.ErrNotFound):
				return err
			}
		}
		break
	}
	return nil
}
