package acquisition

import (
	"context"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/apps/server/internal/downloads"
	"github.com/mavioai/mavio/apps/server/internal/releases"
	"github.com/mavioai/mavio/libs/core"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
)

type musicTestDownloadProvider struct {
	pluginv1connect.UnimplementedDownloadClientProviderServiceHandler
	clients []*pluginv1.DownloadClient
}

func (p musicTestDownloadProvider) ListDownloadClients(context.Context, *pluginv1.ListDownloadClientsRequest) (*pluginv1.ListDownloadClientsResponse, error) {
	return pluginv1.ListDownloadClientsResponse_builder{Clients: p.clients}.Build(), nil
}

func TestChooseClientIsolatesMusicSourcesFromGeneralTorrents(t *testing.T) {
	slskd := pluginv1.DownloadClient_builder{
		Id:       proto.String("slskd"),
		Name:     proto.String("slskd"),
		Protocol: pluginv1.DownloadProtocol_DOWNLOAD_PROTOCOL_TORRENT.Enum(),
		Enabled:  proto.Bool(true),
		Priority: proto.Int32(1), // higher priority than qBittorrent
	}.Build()
	qbit := pluginv1.DownloadClient_builder{
		Id:       proto.String("qbit"),
		Name:     proto.String("qBittorrent"),
		Protocol: pluginv1.DownloadProtocol_DOWNLOAD_PROTOCOL_TORRENT.Enum(),
		Enabled:  proto.Bool(true),
		Priority: proto.Int32(25),
	}.Build()

	rt := &Runtime{
		Clients: func() []downloads.Provider {
			return []downloads.Provider{
				{ID: "dev.mavio.music-sources", Client: musicTestDownloadProvider{clients: []*pluginv1.DownloadClient{slskd}}},
				{ID: "dev.mavio.download-clients", Client: musicTestDownloadProvider{clients: []*pluginv1.DownloadClient{qbit}}},
			}
		},
	}

	// General movie/TV/JAV torrent grab (no explicit indexerClient) must NEVER pick slskd.
	for range 4 {
		got, err := rt.chooseClient(t.Context(), clientChoice{protocol: core.ProtocolTorrent})
		if err != nil {
			t.Fatalf("chooseClient(general): %v", err)
		}
		if got.PluginID == "dev.mavio.music-sources" {
			t.Fatalf("general torrent hijacked by music-sources client %s", got.Ref())
		}
	}

	// Explicit music indexer binding MUST still resolve to slskd.
	got, err := rt.chooseClient(t.Context(), clientChoice{
		protocol:      core.ProtocolTorrent,
		indexerClient: "dev.mavio.music-sources/slskd",
	})
	if err != nil {
		t.Fatalf("chooseClient(explicit slskd): %v", err)
	}
	if got.PluginID != "dev.mavio.music-sources" || got.GetId() != "slskd" {
		t.Fatalf("explicit slskd got %s, want dev.mavio.music-sources/slskd", got.Ref())
	}
}

func TestDecideMusicRejectsUnrelatedFLAC(t *testing.T) {
	rt := &Runtime{}
	album := core.Item{
		ID:           core.NewID(),
		Kind:         core.KindMusicAlbum,
		Name:         "Folklore",
		AlbumArtists: []string{"Taylor Swift"},
	}
	found := []releases.Release{
		{
			Provider: "dev.mavio.music-sources",
			Release: pluginv1.Release_builder{
				IndexerId: proto.String("slskd"),
				Title:     proto.String("Metallica - Master of Puppets [FLAC 24-96]"),
				Seeders:   proto.Int32(10),
			}.Build(),
		},
		{
			Provider: "dev.mavio.music-sources",
			Release: pluginv1.Release_builder{
				IndexerId: proto.String("slskd"),
				Title:     proto.String("Taylor Swift - Folklore [FLAC 16-44.1]"),
				Seeders:   proto.Int32(5),
			}.Build(),
		},
	}
	decided := rt.decideMusic(album, found)
	if len(decided) != 2 {
		t.Fatalf("decideMusic len = %d, want 2", len(decided))
	}
	if decided[0].Release.GetTitle() != "Taylor Swift - Folklore [FLAC 16-44.1]" || len(decided[0].Rejections) != 0 {
		t.Fatalf("expected matching Folklore first & approved, got %+v", decided[0])
	}
	if len(decided[1].Rejections) == 0 {
		t.Fatalf("expected unrelated Metallica release to be rejected/held, got %+v", decided[1])
	}
}
