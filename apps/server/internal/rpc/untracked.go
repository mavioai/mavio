package rpc

import (
	"context"

	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
)

// ListUntrackedDownloads lists the completed downloads of the clients that
// no grab tracks.
func (s *DownloadService) ListUntrackedDownloads(ctx context.Context, _ *acquisitionv1.ListUntrackedDownloadsRequest) (*acquisitionv1.ListUntrackedDownloadsResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	list, failed, err := s.rt.ListUntracked(ctx)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*acquisitionv1.UntrackedDownload, len(list))
	for i, u := range list {
		out[i] = acquisitionv1.UntrackedDownload_builder{
			ClientPluginId: new(u.Client.PluginID), ClientId: new(u.Client.GetId()), ClientName: new(u.Client.GetName()),
			DownloadId: new(u.DownloadID), Title: new(u.Title), Size: new(u.Size),
			OutputPath: new(u.OutputPath), Path: new(u.Path),
		}.Build()
	}
	return acquisitionv1.ListUntrackedDownloadsResponse_builder{Downloads: out, FailedClients: failed}.Build(), nil
}
