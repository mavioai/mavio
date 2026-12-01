package acquisition

import (
	"path/filepath"
	"testing"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

func TestListUntracked(t *testing.T) {
	e := newEnv(t)
	it := e.addMovie()
	e.indexer.set(e.both(), nil)
	if err := e.rt.SearchMovie(e.ctx, it.ID, false); err != nil {
		t.Fatal(err)
	}
	dir := filepath.ToSlash(filepath.Join(e.dlDir, "Other"))
	e.client.setDownloads(
		// Tracked: left out.
		pluginv1.Download_builder{ClientId: new("qb"), Id: new(hash1080), Title: new(title1080), Status: new(pluginv1.DownloadStatus_DOWNLOAD_STATUS_COMPLETED)}.Build(),
		// Not completed: left out.
		pluginv1.Download_builder{ClientId: new("qb"), Id: new("busy"), Title: new("Busy"), Status: new(pluginv1.DownloadStatus_DOWNLOAD_STATUS_DOWNLOADING)}.Build(),
		pluginv1.Download_builder{
			ClientId: new("qb"), Id: new("other"), Title: new("Other"), Status: new(pluginv1.DownloadStatus_DOWNLOAD_STATUS_COMPLETED),
			TotalSize: new(gb), OutputPath: new(dir),
		}.Build(),
		pluginv1.Download_builder{
			ClientId: new("qb"), Id: new("away"), Title: new("Away"), Status: new(pluginv1.DownloadStatus_DOWNLOAD_STATUS_COMPLETED),
			OutputPath: new("relative/Away"),
		}.Build(),
	)
	got, failed, err := e.rt.ListUntracked(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(failed) != 0 {
		t.Errorf("failed = %v, want = none", failed)
	}
	if len(got) != 2 {
		t.Fatalf("untracked = %+v, want = Away and Other", got)
	}
	if got[0].Title != "Away" || got[0].Path != "" {
		t.Errorf("got[0] = %s %q, want = Away without a path", got[0].Title, got[0].Path)
	}
	if got[1].Title != "Other" || got[1].DownloadID != "other" || got[1].Size != gb || got[1].Path != filepath.Clean(dir) || got[1].Client.GetName() != "qBittorrent" {
		t.Errorf("got[1] = %+v, want = Other at %s", got[1], dir)
	}
}
