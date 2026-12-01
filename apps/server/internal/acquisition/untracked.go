package acquisition

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/mavioai/mavio/libs/acquire"
	"github.com/mavioai/mavio/libs/core"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// Untracked is a completed download of a client that no grab tracks.
type Untracked struct {
	Client     Client
	DownloadID string
	Title      string
	// Size is in bytes.
	Size int64
	// OutputPath is where the download's files are, as the client sees
	// them.
	OutputPath string
	// Path is where the server reads them, as a ManualImportQuery's
	// Folder; empty when no path mapping makes them the server's.
	Path string
}

// ListUntracked lists the completed downloads of the clients in their
// categories for movies and series that no grab tracks, by title, with
// the names of the clients that failed.
func (r *Runtime) ListUntracked(ctx context.Context) ([]Untracked, []string, error) {
	providers := r.clients()
	if len(providers) == 0 {
		return nil, nil, nil
	}
	clients, failures := r.ListClients(ctx)
	byRef := map[string]Client{}
	for _, c := range clients {
		byRef[c.Ref()] = c
	}
	mappings, err := r.downloadPathMappings(ctx, clients)
	if err != nil {
		return nil, nil, err
	}
	var out []Untracked
	var failed []string
	for _, p := range providers {
		if _, ok := failures[p.ID]; ok {
			failed = append(failed, p.ID)
			continue
		}
		resp, err := p.Client.ListDownloads(ctx, &pluginv1.ListDownloadsRequest{})
		if err != nil {
			if ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			r.logger().WarnContext(ctx, "couldn't list downloads", "plugin", p.ID, "err", err)
			failed = append(failed, p.ID)
			continue
		}
		for _, f := range resp.GetFailures() {
			name := f.GetClientId()
			if c, ok := byRef[p.ID+"/"+f.GetClientId()]; ok {
				name = c.GetName()
			}
			failed = append(failed, name)
		}
		for _, item := range resp.GetDownloads() {
			if item.GetStatus() != pluginv1.DownloadStatus_DOWNLOAD_STATUS_COMPLETED {
				continue
			}
			_, err := r.Store.Downloads().GetByDownloadID(ctx, p.ID, item.GetClientId(), item.GetId())
			if err == nil {
				continue
			}
			if !errors.Is(err, core.ErrNotFound) {
				return nil, nil, fmt.Errorf("download %s: %w", item.GetTitle(), err)
			}
			c, ok := byRef[p.ID+"/"+item.GetClientId()]
			if !ok {
				c = Client{PluginID: p.ID, DownloadClient: pluginv1.DownloadClient_builder{Id: new(item.GetClientId())}.Build()}
			}
			u := Untracked{
				Client: c, DownloadID: item.GetId(), Title: item.GetTitle(),
				Size: item.GetTotalSize(), OutputPath: item.GetOutputPath(),
			}
			if strings.TrimSpace(u.OutputPath) != "" {
				if local, ok := downloadPath(acquire.RemapDownloadPath(mappings, c.Ref(), u.OutputPath)); ok {
					u.Path = local
				}
			}
			out = append(out, u)
		}
	}
	slices.SortStableFunc(out, func(a, b Untracked) int { return cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)) })
	return out, failed, nil
}
