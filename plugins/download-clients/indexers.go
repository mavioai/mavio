package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/plugins/download-clients/internal/client"
	"github.com/mavioai/mavio/plugins/download-clients/internal/clients/amule"
)

// The clients that search their networks, such as aMule, are indexers
// too, as the INDEXER_PROVIDER capability: each such client is an
// indexer of the same ID. Its releases go to whichever eD2k client the
// server chooses, such as a cloud drive's offline downloads, since any
// takes an eD2k link.

// searchDefinition is the indexers' definition.
const searchDefinition = "client-search"

// The Newznab categories of the releases the clients find.
const (
	categoryMovies = 2000
	categoryTV     = 5000
	categoryOther  = 8000
)

// searchPriority is the indexers' priority, Radarr's default.
const searchPriority = 25

// searchers returns the configured clients that search.
func (p *plugin) searchers() []*configured {
	p.mu.RLock()
	defer p.mu.RUnlock()
	var out []*configured
	for _, c := range p.clients {
		if s, ok := c.client.(client.Searcher); ok && s.Searches() {
			out = append(out, c)
		}
	}
	return out
}

// ListDefinitions implements IndexerProviderService.
func (p *plugin) ListDefinitions(context.Context, *pluginv1.ListDefinitionsRequest) (*pluginv1.ListDefinitionsResponse, error) {
	def := pluginv1.IndexerDefinition_builder{
		Id: proto.String(searchDefinition), Name: proto.String("Download client search"),
		Description: proto.String("The searches of download clients that search their networks, such as aMule's of the eD2k servers and Kad; set up with the client"),
		Protocol:    pluginv1.DownloadProtocol_DOWNLOAD_PROTOCOL_ED2K.Enum(), Privacy: pluginv1.IndexerPrivacy_INDEXER_PRIVACY_PUBLIC.Enum(),
	}.Build()
	return pluginv1.ListDefinitionsResponse_builder{Definitions: []*pluginv1.IndexerDefinition{def}}.Build(), nil
}

// ListIndexers implements IndexerProviderService.
func (p *plugin) ListIndexers(context.Context, *pluginv1.ListIndexersRequest) (*pluginv1.ListIndexersResponse, error) {
	caps := pluginv1.IndexerCapabilities_builder{
		SearchParams: []string{"q"}, MovieSearchParams: []string{"q"}, TvSearchParams: []string{"q", "season", "ep"},
		Categories: []*pluginv1.IndexerCategory{
			pluginv1.IndexerCategory_builder{Id: proto.Int32(categoryMovies), Name: proto.String("Movies")}.Build(),
			pluginv1.IndexerCategory_builder{Id: proto.Int32(categoryTV), Name: proto.String("TV")}.Build(),
			pluginv1.IndexerCategory_builder{Id: proto.Int32(categoryOther), Name: proto.String("Other")}.Build(),
		},
	}.Build()
	var out []*pluginv1.Indexer
	for _, c := range p.searchers() {
		out = append(out, pluginv1.Indexer_builder{
			Id: proto.String(c.cfg.ID), Name: proto.String(c.name()), DefinitionId: proto.String(searchDefinition),
			Protocol: protocols[c.def.Protocol].Enum(), Privacy: pluginv1.IndexerPrivacy_INDEXER_PRIVACY_PUBLIC.Enum(),
			Enabled: proto.Bool(orTrue(c.cfg.Enabled)), Priority: proto.Int32(searchPriority), Capabilities: caps,
			Tags: c.cfg.Tags,
		}.Build())
	}
	return pluginv1.ListIndexersResponse_builder{Indexers: out}.Build(), nil
}

// TestIndexer implements IndexerProviderService: the client is tested.
func (p *plugin) TestIndexer(ctx context.Context, req *pluginv1.TestIndexerRequest) (*pluginv1.TestIndexerResponse, error) {
	resp, err := p.TestDownloadClient(ctx, pluginv1.TestDownloadClientRequest_builder{ClientId: proto.String(req.GetIndexerId())}.Build())
	if err != nil {
		return nil, err
	}
	return pluginv1.TestIndexerResponse_builder{Failure: proto.String(resp.GetFailure())}.Build(), nil
}

// SearchReleases implements IndexerProviderService. Searches without
// text, such as reading recent releases, find nothing.
func (p *plugin) SearchReleases(ctx context.Context, req *pluginv1.SearchReleasesRequest) (*pluginv1.SearchReleasesResponse, error) {
	var targets []*configured
	for _, c := range p.searchers() {
		if orTrue(c.cfg.Enabled) && (len(req.GetIndexerIds()) == 0 || slices.Contains(req.GetIndexerIds(), c.cfg.ID)) {
			targets = append(targets, c)
		}
	}
	text := searchText(req)
	if text == "" || len(targets) == 0 {
		return &pluginv1.SearchReleasesResponse{}, nil
	}
	var mu sync.Mutex
	var releases []*pluginv1.Release
	var failures []*pluginv1.IndexerFailure
	var wg sync.WaitGroup
	for _, c := range targets {
		wg.Go(func() {
			found, err := c.client.(client.Searcher).Search(ctx, client.SearchQuery{Text: text, MinSize: req.GetMinSize(), MaxSize: req.GetMaxSize()})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				p.log.WarnContext(ctx, "search", "client", c.name(), "err", err)
				failures = append(failures, pluginv1.IndexerFailure_builder{IndexerId: proto.String(c.cfg.ID), Message: proto.String(err.Error())}.Build())
				return
			}
			for _, r := range found {
				if keep(r, req) {
					releases = append(releases, searchRelease(c, r, req))
				}
			}
		})
	}
	wg.Wait()
	if limit := int(req.GetLimit()); limit > 0 {
		releases = releases[:min(limit, len(releases))]
	}
	return pluginv1.SearchReleasesResponse_builder{Releases: releases, Failures: failures}.Build(), nil
}

// searchText returns what a request searches for: its text, with a TV
// search's season and episode as S01E02.
func searchText(req *pluginv1.SearchReleasesRequest) string {
	text := strings.TrimSpace(cmp.Or(req.GetQuery(), req.GetTitle()))
	if text == "" || req.GetType() != pluginv1.IndexerSearchType_INDEXER_SEARCH_TYPE_TV || req.GetSeason() <= 0 {
		return text
	}
	text += fmt.Sprintf(" S%02d", req.GetSeason())
	if ep, err := strconv.Atoi(req.GetEpisode()); err == nil && ep > 0 {
		text += fmt.Sprintf("E%02d", ep)
	}
	return text
}

// keep reports whether a file is within the request's sizes and is
// video, as releases are.
func keep(r client.SearchResult, req *pluginv1.SearchReleasesRequest) bool {
	if req.GetMinSize() > 0 && r.Size < req.GetMinSize() || req.GetMaxSize() > 0 && r.Size > req.GetMaxSize() {
		return false
	}
	i := strings.LastIndexByte(r.Name, '.')
	return i >= 0 && videoExtensions[strings.ToLower(r.Name[i+1:])]
}

// videoExtensions are the extensions of the files releases are.
var videoExtensions = map[string]bool{
	"mkv": true, "mp4": true, "avi": true, "m2ts": true, "ts": true, "iso": true, "rmvb": true, "rm": true,
	"wmv": true, "mov": true, "mpg": true, "mpeg": true, "m4v": true, "vob": true, "flv": true, "webm": true,
}

// searchRelease returns the release of a file a client found: its
// complete sources are its seeders.
func searchRelease(c *configured, r client.SearchResult, req *pluginv1.SearchReleasesRequest) *pluginv1.Release {
	category := int32(categoryOther)
	switch req.GetType() {
	case pluginv1.IndexerSearchType_INDEXER_SEARCH_TYPE_MOVIE:
		category = categoryMovies
	case pluginv1.IndexerSearchType_INDEXER_SEARCH_TYPE_TV:
		category = categoryTV
	}
	return pluginv1.Release_builder{
		IndexerId: proto.String(c.cfg.ID), Guid: proto.String("ed2k:" + r.Hash), Title: proto.String(r.Name),
		Size: proto.Int64(r.Size), DownloadUrl: proto.String(r.Link), InfoHash: proto.String(r.Hash),
		Protocol: protocols[c.def.Protocol].Enum(), Categories: []int32{category},
		Seeders: proto.Int32(int32(r.CompleteSources)), Peers: proto.Int32(int32(r.Sources)),
	}.Build()
}

// GetReleaseFile implements IndexerProviderService: a found file's link
// is its download.
func (p *plugin) GetReleaseFile(_ context.Context, req *pluginv1.GetReleaseFileRequest) (*pluginv1.GetReleaseFileResponse, error) {
	if _, ok := amule.ParseLink(req.GetDownloadUrl()); !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("not an eD2k file link"))
	}
	return pluginv1.GetReleaseFileResponse_builder{Ed2KUrl: proto.String(req.GetDownloadUrl())}.Build(), nil
}
