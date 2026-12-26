package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/plugins/download-clients/internal/client"
)

var (
	fieldTypes = map[client.FieldType]pluginv1.SettingFieldType{
		client.FieldText:        pluginv1.SettingFieldType_SETTING_FIELD_TYPE_TEXT,
		client.FieldNumber:      pluginv1.SettingFieldType_SETTING_FIELD_TYPE_NUMBER,
		client.FieldCheckbox:    pluginv1.SettingFieldType_SETTING_FIELD_TYPE_CHECKBOX,
		client.FieldSelect:      pluginv1.SettingFieldType_SETTING_FIELD_TYPE_SELECT,
		client.FieldMultiSelect: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_MULTI_SELECT,
		client.FieldInfo:        pluginv1.SettingFieldType_SETTING_FIELD_TYPE_INFO,
		client.FieldTag:         pluginv1.SettingFieldType_SETTING_FIELD_TYPE_TAG,
	}
	protocols = map[client.Protocol]pluginv1.DownloadProtocol{
		client.Torrent: pluginv1.DownloadProtocol_DOWNLOAD_PROTOCOL_TORRENT,
		client.Usenet:  pluginv1.DownloadProtocol_DOWNLOAD_PROTOCOL_USENET,
		client.Ed2k:    pluginv1.DownloadProtocol_DOWNLOAD_PROTOCOL_ED2K,
	}
	kinds = map[client.Kind]pluginv1.DownloadKind{
		client.Movie:  pluginv1.DownloadKind_DOWNLOAD_KIND_MOVIE,
		client.Series: pluginv1.DownloadKind_DOWNLOAD_KIND_SERIES,
		client.JAV:    pluginv1.DownloadKind_DOWNLOAD_KIND_JAV,
	}
	statusNames = map[client.Status]pluginv1.DownloadStatus{
		client.Queued:      pluginv1.DownloadStatus_DOWNLOAD_STATUS_QUEUED,
		client.Paused:      pluginv1.DownloadStatus_DOWNLOAD_STATUS_PAUSED,
		client.Downloading: pluginv1.DownloadStatus_DOWNLOAD_STATUS_DOWNLOADING,
		client.Completed:   pluginv1.DownloadStatus_DOWNLOAD_STATUS_COMPLETED,
		client.Failed:      pluginv1.DownloadStatus_DOWNLOAD_STATUS_FAILED,
		client.Warning:     pluginv1.DownloadStatus_DOWNLOAD_STATUS_WARNING,
	}
)

// ListDownloadClientDefinitions implements DownloadClientProviderService.
// Asked for the containers', it lists the clients of the container
// dependencies by name, with their definitions' settings the containers do
// not fill in.
func (p *plugin) ListDownloadClientDefinitions(_ context.Context, req *pluginv1.ListDownloadClientDefinitionsRequest) (*pluginv1.ListDownloadClientDefinitionsResponse, error) {
	if req.GetContainers() {
		var out []*pluginv1.DownloadClientDefinition
		for _, name := range slices.Sorted(maps.Keys(containerClients)) {
			d, ok := p.byID[containerClients[name].definition]
			if !ok {
				continue
			}
			out = append(out, definitionProto(name, containerClientName(d), d, func(f client.Field) bool { return !containerFilled[f.Name] }))
		}
		return pluginv1.ListDownloadClientDefinitionsResponse_builder{Definitions: out}.Build(), nil
	}
	out := make([]*pluginv1.DownloadClientDefinition, 0, len(p.defs))
	for _, d := range p.defs {
		out = append(out, definitionProto(d.ID, d.Name, d, func(client.Field) bool { return true }))
	}
	return pluginv1.ListDownloadClientDefinitionsResponse_builder{Definitions: out}.Build(), nil
}

// definitionProto returns a definition under an ID and name, with the
// fields keep keeps.
func definitionProto(id, name string, d client.Definition, keep func(client.Field) bool) *pluginv1.DownloadClientDefinition {
	fields := make([]*pluginv1.SettingField, 0, len(d.Fields))
	for _, f := range d.Fields {
		if !keep(f) {
			continue
		}
		var opts []*pluginv1.SettingFieldOption
		for _, o := range f.Options {
			opts = append(opts, pluginv1.SettingFieldOption_builder{ValueJson: proto.String(jsonValue(o.Value)), Label: proto.String(o.Label)}.Build())
		}
		fields = append(fields, pluginv1.SettingField_builder{
			Name: proto.String(f.Name), Label: proto.String(f.Label), HelpText: proto.String(f.HelpText),
			Type: fieldTypes[f.Type].Enum(), DefaultJson: proto.String(jsonValue(f.Default)),
			Options: opts, Advanced: proto.Bool(f.Advanced), Secret: proto.Bool(f.Secret),
		}.Build())
	}
	return pluginv1.DownloadClientDefinition_builder{
		Id: proto.String(id), Name: proto.String(name), Description: proto.String(d.Description),
		Protocol: protocols[d.Protocol].Enum(), Fields: fields,
	}.Build()
}

// jsonValue returns v as JSON; empty for nil.
func jsonValue(v any) string {
	if v == nil {
		return ""
	}
	data, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(data)
}

// ListDownloadClients implements DownloadClientProviderService.
func (p *plugin) ListDownloadClients(context.Context, *pluginv1.ListDownloadClientsRequest) (*pluginv1.ListDownloadClientsResponse, error) {
	p.mu.RLock()
	list := slices.Clone(p.clients)
	p.mu.RUnlock()
	out := make([]*pluginv1.DownloadClient, len(list))
	for i, c := range list {
		opts := c.options()
		b := pluginv1.DownloadClient_builder{
			Id: proto.String(c.cfg.ID), Name: proto.String(c.name()), DefinitionId: proto.String(c.def.ID),
			Protocol: protocols[c.def.Protocol].Enum(), Enabled: proto.Bool(orTrue(c.cfg.Enabled)),
			Priority:                 proto.Int32(int32(c.cfg.priority())),
			RemoveCompletedDownloads: proto.Bool(opts.RemoveCompletedDownloads), RemoveFailedDownloads: proto.Bool(opts.RemoveFailedDownloads),
			PrefersTorrentFile: proto.Bool(c.def.PrefersTorrentFile), Host: proto.String(c.client.Host()),
			SupportsFileSelection: proto.Bool(c.def.SelectsFiles), Tags: c.cfg.Tags, Container: proto.String(c.container),
		}
		if until, failure, ok := p.statuses.Disabled(c.cfg.ID); ok {
			b.DisabledUntil, b.Failure = timestamppb.New(until), proto.String(failure)
		}
		out[i] = b.Build()
	}
	return pluginv1.ListDownloadClientsResponse_builder{Clients: out}.Build(), nil
}

// TestDownloadClient implements DownloadClientProviderService.
func (p *plugin) TestDownloadClient(ctx context.Context, req *pluginv1.TestDownloadClientRequest) (*pluginv1.TestDownloadClientResponse, error) {
	var cl client.Client
	if req.GetDefinitionId() != "" {
		c, _, err := p.newClient("", req.GetDefinitionId(), []byte(req.GetSettingsJson()))
		if err != nil {
			return pluginv1.TestDownloadClientResponse_builder{Failure: proto.String(err.Error())}.Build(), nil
		}
		cl = c
	} else {
		c, err := p.client(req.GetClientId())
		if err != nil {
			return nil, err
		}
		cl = c.client
	}
	if err := cl.Test(ctx); err != nil {
		var warning *client.TestWarning
		if errors.As(err, &warning) {
			return pluginv1.TestDownloadClientResponse_builder{Warnings: []string{warning.Message}}.Build(), nil
		}
		return pluginv1.TestDownloadClientResponse_builder{Failure: proto.String(err.Error())}.Build(), nil
	}
	return &pluginv1.TestDownloadClientResponse{}, nil
}

// AddDownload implements DownloadClientProviderService.
func (p *plugin) AddDownload(ctx context.Context, req *pluginv1.AddDownloadRequest) (*pluginv1.AddDownloadResponse, error) {
	c, err := p.client(req.GetClientId())
	if err != nil {
		return nil, err
	}
	if c.def.Protocol == client.Usenet && len(req.GetData()) > 0 {
		// Radarr's UsenetClientBase validates the NZB before sending it.
		if err := client.ValidateNZB(req.GetData()); err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "%s: %v", req.GetTitle(), err).WithCause(err)
		}
	}
	d := req.GetDetails()
	r := &client.Release{
		Title: req.GetTitle(), Recent: req.GetRecent(), Data: req.GetData(), FileName: req.GetFileName(),
		MagnetURL: req.GetMagnetUrl(), Ed2kURL: req.GetEd2KUrl(), InfoHash: req.GetInfoHash(), FullSeason: req.GetFullSeason(),
		BlocklistedHashes: req.GetBlocklistedInfoHashes(),
		Details: client.Details{
			Quality: d.GetQuality(), Languages: d.GetLanguages(), ReleaseGroup: d.GetReleaseGroup(), Indexer: d.GetIndexer(),
			Year: int(d.GetYear()), Collection: d.GetCollection(), Studio: d.GetStudio(), TitleSlug: d.GetTitleSlug(),
		},
	}
	switch req.GetKind() {
	case pluginv1.DownloadKind_DOWNLOAD_KIND_SERIES:
		r.Kind = client.Series
	case pluginv1.DownloadKind_DOWNLOAD_KIND_JAV:
		r.Kind = client.JAV
	default:
		r.Kind = client.Movie
	}
	if req.HasSeedRatio() {
		r.SeedRatio = proto.Float64(req.GetSeedRatio())
	}
	if req.HasSeedTime() {
		d := req.GetSeedTime().AsDuration()
		r.SeedTime = &d
	}
	if sel := req.GetSelectedFiles(); len(sel) > 0 {
		if !c.def.SelectsFiles || len(req.GetData()) == 0 {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "%s selects files only of torrent files", c.name())
		}
		for _, i := range sel {
			r.SelectedFiles = append(r.SelectedFiles, int(i))
		}
	}
	id, err := c.client.Add(ctx, r)
	if err != nil {
		return nil, p.failure(c, err)
	}
	p.statuses.RecordSuccess(c.cfg.ID)
	return pluginv1.AddDownloadResponse_builder{DownloadId: proto.String(id)}.Build(), nil
}

// failure records a client's failure to reach or sign in to it, and
// returns the error with its code.
func (p *plugin) failure(c *configured, err error) error {
	var auth *client.AuthError
	var unavailable *client.UnavailableError
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeCanceled, err.Error()).WithCause(err)
	case errors.Is(err, client.ErrMagnetNotSupported), errors.Is(err, client.ErrNotSupported):
		return connect.NewError(connect.CodeUnimplemented, err.Error()).WithCause(err)
	case errors.Is(err, client.ErrReleaseRejected), errors.Is(err, client.ErrReleaseBlocked):
		return connect.Errorf(connect.CodeFailedPrecondition, "%s: %v", c.name(), err).WithCause(err)
	case errors.Is(err, client.ErrInvalidNZB):
		return connect.Errorf(connect.CodeInvalidArgument, "%s: %v", c.name(), err).WithCause(err)
	case errors.As(err, &auth):
		p.statuses.RecordFailure(c.cfg.ID, err.Error())
		return connect.Errorf(connect.CodePermissionDenied, "%s: %v", c.name(), err).WithCause(err)
	case errors.As(err, &unavailable):
		p.statuses.RecordFailure(c.cfg.ID, err.Error())
		return connect.Errorf(connect.CodeUnavailable, "%s: %v", c.name(), err).WithCause(err)
	}
	return connect.Errorf(connect.CodeInternal, "%s: %v", c.name(), err).WithCause(err)
}

// ListDownloads implements DownloadClientProviderService. Each client
// failing to list is recorded, as Radarr's download monitoring does.
func (p *plugin) ListDownloads(ctx context.Context, req *pluginv1.ListDownloadsRequest) (*pluginv1.ListDownloadsResponse, error) {
	var targets []*configured
	if ids := req.GetClientIds(); len(ids) > 0 {
		for _, id := range ids {
			c, err := p.client(id)
			if err != nil {
				return nil, err
			}
			targets = append(targets, c)
		}
	} else {
		p.mu.RLock()
		for _, c := range p.clients {
			if _, _, disabled := p.statuses.Disabled(c.cfg.ID); orTrue(c.cfg.Enabled) && !disabled {
				targets = append(targets, c)
			}
		}
		p.mu.RUnlock()
	}
	type result struct {
		items   []*pluginv1.Download
		status  *pluginv1.DownloadClientStatus
		failure *pluginv1.DownloadClientFailure
	}
	results := make([]result, len(targets))
	var wg sync.WaitGroup
	for i, c := range targets {
		wg.Go(func() {
			fail := func(err error) {
				p.statuses.RecordFailure(c.cfg.ID, err.Error())
				f := pluginv1.DownloadClientFailure_builder{ClientId: proto.String(c.cfg.ID), Message: proto.String(err.Error())}
				if until, _, ok := p.statuses.Disabled(c.cfg.ID); ok {
					f.DisabledUntil = timestamppb.New(until)
				}
				results[i].failure = f.Build()
			}
			items, err := c.client.Items(ctx, c.options())
			if err != nil {
				fail(err)
				return
			}
			p.statuses.RecordSuccess(c.cfg.ID)
			for _, it := range items {
				results[i].items = append(results[i].items, itemProto(c.cfg.ID, it))
			}
			if !req.GetIncludeStatuses() {
				return
			}
			info, err := c.client.Info(ctx)
			if err != nil {
				fail(err)
				return
			}
			results[i].status = pluginv1.DownloadClientStatus_builder{
				ClientId: proto.String(c.cfg.ID), IsLocalhost: proto.Bool(info.IsLocalhost), SortingMode: proto.String(info.SortingMode),
				RemovesCompletedDownloads: proto.Bool(info.RemovesCompletedDownloads), OutputRootFolders: info.OutputRootFolders,
			}.Build()
		})
	}
	wg.Wait()
	resp := &pluginv1.ListDownloadsResponse{}
	var downloads []*pluginv1.Download
	var statuses []*pluginv1.DownloadClientStatus
	var failures []*pluginv1.DownloadClientFailure
	for _, r := range results {
		downloads = append(downloads, r.items...)
		if r.status != nil {
			statuses = append(statuses, r.status)
		}
		if r.failure != nil {
			failures = append(failures, r.failure)
		}
	}
	resp.SetDownloads(downloads)
	resp.SetStatuses(statuses)
	resp.SetFailures(failures)
	return resp, nil
}

func itemProto(clientID string, it client.Item) *pluginv1.Download {
	b := pluginv1.Download_builder{
		ClientId: proto.String(clientID), Id: proto.String(it.ID), Title: proto.String(it.Title), Category: proto.String(it.Category),
		Kind: kinds[it.Kind].Enum(), TotalSize: proto.Int64(it.TotalSize), RemainingSize: proto.Int64(it.RemainingSize),
		OutputPath: proto.String(it.OutputPath), Message: proto.String(it.Message), Status: statusNames[it.Status].Enum(),
		Encrypted: proto.Bool(it.Encrypted), CanMoveFiles: proto.Bool(it.CanMoveFiles), CanBeRemoved: proto.Bool(it.CanBeRemoved),
		HasPostImportCategory: proto.Bool(it.HasPostImportCategory),
	}
	if it.RemainingTime != nil {
		b.RemainingTime = durationpb.New(*it.RemainingTime)
	}
	if it.SeedRatio != nil {
		b.SeedRatio = proto.Float64(*it.SeedRatio)
	}
	return b.Build()
}

// item finds a client's download by ID; a download not listed is one of
// that ID alone.
func (p *plugin) item(ctx context.Context, c *configured, id string) (client.Item, bool, error) {
	items, err := c.client.Items(ctx, c.options())
	if err != nil {
		return client.Item{}, false, p.failure(c, err)
	}
	for _, it := range items {
		if strings.EqualFold(it.ID, id) {
			return it, true, nil
		}
	}
	return client.Item{ID: id}, false, nil
}

// GetDownload implements DownloadClientProviderService.
func (p *plugin) GetDownload(ctx context.Context, req *pluginv1.GetDownloadRequest) (*pluginv1.GetDownloadResponse, error) {
	c, err := p.client(req.GetClientId())
	if err != nil {
		return nil, err
	}
	it, ok, err := p.item(ctx, c, req.GetDownloadId())
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, connect.Errorf(connect.CodeNotFound, "download %s not found in %s", req.GetDownloadId(), c.name())
	}
	if imp, ok := c.client.(client.Importer); ok {
		if it, err = imp.ImportItem(ctx, it, c.options()); err != nil {
			return nil, p.failure(c, err)
		}
	}
	return pluginv1.GetDownloadResponse_builder{Download: itemProto(c.cfg.ID, it)}.Build(), nil
}

// RemoveDownload implements DownloadClientProviderService.
func (p *plugin) RemoveDownload(ctx context.Context, req *pluginv1.RemoveDownloadRequest) (*pluginv1.RemoveDownloadResponse, error) {
	c, err := p.client(req.GetClientId())
	if err != nil {
		return nil, err
	}
	it, _, err := p.item(ctx, c, req.GetDownloadId())
	if err != nil {
		return nil, err
	}
	if err := c.client.Remove(ctx, it, req.GetDeleteData()); err != nil {
		return nil, p.failure(c, err)
	}
	return &pluginv1.RemoveDownloadResponse{}, nil
}

// MarkDownloadImported implements DownloadClientProviderService.
func (p *plugin) MarkDownloadImported(ctx context.Context, req *pluginv1.MarkDownloadImportedRequest) (*pluginv1.MarkDownloadImportedResponse, error) {
	c, err := p.client(req.GetClientId())
	if err != nil {
		return nil, err
	}
	m, ok := c.client.(client.Marker)
	if !ok {
		return nil, connect.Errorf(connect.CodeUnimplemented, "%s does not support marking items as imported", c.def.Name)
	}
	it, _, err := p.item(ctx, c, req.GetDownloadId())
	if err != nil {
		return nil, err
	}
	if err := m.MarkImported(ctx, it); err != nil {
		return nil, p.failure(c, err)
	}
	return &pluginv1.MarkDownloadImportedResponse{}, nil
}
