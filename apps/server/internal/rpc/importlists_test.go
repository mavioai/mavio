package rpc

import (
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/mavioai/mavio/apps/server/internal/acquisition"
	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1/acquisitionv1connect"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
)

// TestCreateImportListQueuesSync queues a sync of the import lists when
// one is created enabled, for a follow to add its titles at once.
func TestCreateImportListQueuesSync(t *testing.T) {
	ctx := t.Context()
	f := newAcquisitionFixture(t)
	url := testHandlers(t, func(opts connect.HandlerOption) (string, http.Handler) {
		return acquisitionv1connect.NewImportListServiceHandler(NewImportListService(f.rt), opts)
	})
	c := acquisitionv1connect.NewImportListServiceClient(http.DefaultClient, url, as("admin"))
	for _, enabled := range []bool{false, true} {
		_, err := c.CreateImportList(ctx, acquisitionv1.CreateImportListRequest_builder{ImportList: acquisitionv1.ImportList_builder{
			Kind: new(libraryv1.ItemKind_ITEM_KIND_MOVIE), Name: new("Follow"), PluginId: new("tmdb"), Source: new("person"),
			ParamsJson: map[string]string{"id": `"525"`}, LibraryId: new(f.lib.ID.String()), QualityProfileId: new(f.profile.String()),
			Monitor: new(acquisitionv1.ImportListMonitor_IMPORT_LIST_MONITOR_WANTED), Enabled: new(enabled),
		}.Build()}.Build())
		if err != nil {
			t.Fatalf("CreateImportList enabled=%v: %v", enabled, err)
		}
		job, err := f.db.Jobs().Lease(ctx, "test", []string{acquisition.JobImportLists}, time.Minute)
		if queued := err == nil && job.Kind == acquisition.JobImportLists; queued != enabled {
			t.Errorf("CreateImportList enabled=%v: sync queued = %v (%v), want = %v", enabled, queued, err, enabled)
		}
	}
}
