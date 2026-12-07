package rpc

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/apps/server/internal/acquisition"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/plugin/manifest"
	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1/acquisitionv1connect"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

var (
	listMonitors = map[core.ImportListMonitor]acquisitionv1.ImportListMonitor{
		core.ListMonitorNone:   acquisitionv1.ImportListMonitor_IMPORT_LIST_MONITOR_NONE,
		core.ListMonitorWanted: acquisitionv1.ImportListMonitor_IMPORT_LIST_MONITOR_WANTED,
	}
	listMonitorsFromProto = reverse(listMonitors)
)

// ImportListService implements mavio.acquisition.v1.ImportListService.
type ImportListService struct {
	rt *acquisition.Runtime
	// PluginName names a plugin by its ID; nil names it by its ID.
	PluginName func(id string) string
	// PluginLocales returns the translations a plugin ships, by its ID,
	// which translate its list sources; nil translates none.
	PluginLocales func(id string) manifest.Locales
}

var _ acquisitionv1connect.ImportListServiceHandler = (*ImportListService)(nil)

// NewImportListService returns an ImportListService syncing lists with rt.
func NewImportListService(rt *acquisition.Runtime) *ImportListService {
	return &ImportListService{rt: rt}
}

func importListToProto(l *core.ImportList) *acquisitionv1.ImportList {
	b := acquisitionv1.ImportList_builder{
		Id: new(l.ID.String()), Kind: new(itemKinds[l.Kind]), Name: &l.Name, PluginId: &l.Plugin, Source: &l.List,
		ParamsJson: l.Params, LibraryId: new(l.LibraryID.String()), QualityProfileId: new(l.QualityProfileID.String()),
		Tags: l.Tags, Monitor: new(listMonitors[l.Monitor]), SearchOnAdd: &l.SearchOnAdd, Enabled: &l.Enabled,
		LastError: &l.LastError, CreateTime: timestamp(l.CreatedAt),
	}
	if !l.Subject.IsZero() {
		b.SubjectId = new(l.Subject.String())
	}
	if !l.After.IsZero() {
		b.After = timestamp(l.After)
	}
	if !l.LastSyncedAt.IsZero() {
		b.LastSyncTime = timestamp(l.LastSyncedAt)
	}
	return b.Build()
}

// importListFromProto converts a list as a request gives it; its ID is
// zero when the request gives none.
func importListFromProto(in *acquisitionv1.ImportList) (core.ImportList, error) {
	l := core.ImportList{
		Kind: itemKindsFromProto([]libraryv1.ItemKind{in.GetKind()})[0], Name: in.GetName(), Plugin: in.GetPluginId(),
		List: in.GetSource(), Params: in.GetParamsJson(), Tags: in.GetTags(), Monitor: listMonitorsFromProto[in.GetMonitor()],
		SearchOnAdd: in.GetSearchOnAdd(), Enabled: in.GetEnabled(),
	}
	for _, f := range []struct {
		s  string
		id *core.ID
	}{{in.GetId(), &l.ID}, {in.GetSubjectId(), &l.Subject}, {in.GetLibraryId(), &l.LibraryID}, {in.GetQualityProfileId(), &l.QualityProfileID}} {
		if f.s == "" {
			continue
		}
		id, err := core.ParseID(f.s)
		if err != nil {
			return core.ImportList{}, err
		}
		*f.id = id
	}
	if in.HasAfter() {
		l.After = in.GetAfter().AsTime()
	}
	return l, nil
}

// ListImportListSources lists the lists the ready plugins provide.
func (s *ImportListService) ListImportListSources(ctx context.Context, _ *acquisitionv1.ListImportListSourcesRequest) (*acquisitionv1.ListImportListSourcesResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	var out []*acquisitionv1.ImportListSource
	wanted := wantedLanguages(ctx)
	if s.rt.ListProviders != nil {
		for _, p := range s.rt.ListProviders() {
			resp, err := p.Lists.ListSources(ctx, &pluginv1.ListSourcesRequest{})
			if err != nil {
				return nil, connectError(ctx, fmt.Errorf("list sources of plugin %s: %w", p.ID, err))
			}
			name := p.ID
			if s.PluginName != nil {
				name = s.PluginName(p.ID)
			}
			tr := func(s string) string { return s }
			if s.PluginLocales != nil && len(wanted) > 0 {
				if l := s.PluginLocales(p.ID); len(l) > 0 {
					tr = l.Translator(wanted)
				}
			}
			name = tr(name)
			for _, src := range resp.GetSources() {
				out = append(out, acquisitionv1.ImportListSource_builder{PluginId: &p.ID, PluginName: &name, Source: localizeListSource(src, tr)}.Build())
			}
		}
	}
	return acquisitionv1.ListImportListSourcesResponse_builder{Sources: out}.Build(), nil
}

// ListImportLists lists the import lists, of a subject or all, follows or
// not.
func (s *ImportListService) ListImportLists(ctx context.Context, req *acquisitionv1.ListImportListsRequest) (*acquisitionv1.ListImportListsResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	var q core.ImportListQuery
	if req.GetSubjectId() != "" {
		q.Subject = core.MustParseID(req.GetSubjectId())
	}
	if req.HasFollows() {
		q.Follows = new(req.GetFollows())
	}
	lists, err := s.rt.Store.ImportLists().List(ctx, q)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*acquisitionv1.ImportList, len(lists))
	for i := range lists {
		out[i] = importListToProto(&lists[i])
	}
	return acquisitionv1.ListImportListsResponse_builder{ImportLists: out}.Build(), nil
}

// CreateImportList creates an import list, or a follow when it has a
// subject.
func (s *ImportListService) CreateImportList(ctx context.Context, req *acquisitionv1.CreateImportListRequest) (*acquisitionv1.CreateImportListResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	l, err := importListFromProto(req.GetImportList())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	l.ID, l.LastSyncedAt, l.LastError = core.NewID(), time.Time{}, ""
	if err := s.rt.Store.ImportLists().Create(ctx, &l); err != nil {
		return nil, connectError(ctx, err)
	}
	if l.Enabled {
		// A new list adds its titles now, then every ImportListInterval.
		if err := s.rt.QueueImportLists(ctx); err != nil {
			return nil, connectError(ctx, err)
		}
	}
	return acquisitionv1.CreateImportListResponse_builder{ImportList: importListToProto(&l)}.Build(), nil
}

// UpdateImportList changes an import list.
func (s *ImportListService) UpdateImportList(ctx context.Context, req *acquisitionv1.UpdateImportListRequest) (*acquisitionv1.UpdateImportListResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	l, err := importListFromProto(req.GetImportList())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	old, err := s.rt.Store.ImportLists().Get(ctx, l.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	l.CreatedAt, l.LastSyncedAt, l.LastError, l.Filters = old.CreatedAt, old.LastSyncedAt, old.LastError, old.Filters
	if err := s.rt.Store.ImportLists().Update(ctx, &l); err != nil {
		return nil, connectError(ctx, err)
	}
	return acquisitionv1.UpdateImportListResponse_builder{ImportList: importListToProto(&l)}.Build(), nil
}

// DeleteImportList deletes an import list; what it added stays.
func (s *ImportListService) DeleteImportList(ctx context.Context, req *acquisitionv1.DeleteImportListRequest) (*acquisitionv1.DeleteImportListResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	if err := s.rt.Store.ImportLists().Delete(ctx, core.MustParseID(req.GetId())); err != nil {
		return nil, connectError(ctx, err)
	}
	return &acquisitionv1.DeleteImportListResponse{}, nil
}

// SyncImportList syncs an import list now.
func (s *ImportListService) SyncImportList(ctx context.Context, req *acquisitionv1.SyncImportListRequest) (*acquisitionv1.SyncImportListResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	added, err := s.rt.SyncImportList(ctx, core.MustParseID(req.GetId()))
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return acquisitionv1.SyncImportListResponse_builder{Added: new(int32(added))}.Build(), nil
}

// FetchImportListPage fetches a page of a plugin's list live.
func (s *ImportListService) FetchImportListPage(ctx context.Context, req *acquisitionv1.FetchImportListPageRequest) (*acquisitionv1.FetchImportListPageResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	entries, next, err := s.rt.FetchListPage(ctx, req.GetPluginId(), req.GetSource(), req.GetParamsJson(), req.GetPage())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*acquisitionv1.ImportListEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, importListEntryToProto(&e))
	}
	return acquisitionv1.FetchImportListPageResponse_builder{Entries: out, NextPage: &next}.Build(), nil
}

// importListEntryToProto converts an entry of a list fetched live.
func importListEntryToProto(e *acquisition.ListedEntry) *acquisitionv1.ImportListEntry {
	b := acquisitionv1.ImportListEntry_builder{Entry: e.Entry, Wanted: &e.Wanted, Blocked: &e.Blocked}
	if !e.ItemID.IsZero() {
		b.ItemId = new(e.ItemID.String())
	}
	return b.Build()
}

// localizeListSource returns a copy of a list source with its name,
// description and parameters' labels, help and options translated by tr.
func localizeListSource(src *pluginv1.ListSource, tr func(string) string) *pluginv1.ListSource {
	out := proto.Clone(src).(*pluginv1.ListSource)
	out.SetName(tr(src.GetName()))
	out.SetDescription(tr(src.GetDescription()))
	for _, f := range out.GetParams() {
		f.SetLabel(tr(f.GetLabel()))
		if f.GetHelpText() != "" {
			f.SetHelpText(tr(f.GetHelpText()))
		}
		for _, o := range f.GetOptions() {
			o.SetLabel(tr(o.GetLabel()))
		}
	}
	return out
}
