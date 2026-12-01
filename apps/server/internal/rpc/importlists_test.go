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
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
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

// TestLocalizeListSource translates a list source's name, description
// and parameters, leaving the source it was given as it was.
func TestLocalizeListSource(t *testing.T) {
	src := pluginv1.ListSource_builder{
		Id: new("actress"), Name: new("Actress's works"), Description: new("The works of an actress"),
		Params: []*pluginv1.SettingField{pluginv1.SettingField_builder{
			Name: new("dept"), Label: new("Department"), HelpText: new("Only these"),
			Options: []*pluginv1.SettingFieldOption{pluginv1.SettingFieldOption_builder{ValueJson: new(`""`), Label: new("Any")}.Build()},
		}.Build()},
	}.Build()
	zh := map[string]string{"Actress's works": "女优的作品", "The works of an actress": "女优的作品，最新的在前", "Department": "部门", "Only these": "仅这些", "Any": "任意"}
	got := localizeListSource(src, func(s string) string { return zh[s] })
	f := got.GetParams()[0]
	if got.GetName() != "女优的作品" || got.GetDescription() != zh["The works of an actress"] || f.GetLabel() != "部门" || f.GetHelpText() != "仅这些" || f.GetOptions()[0].GetLabel() != "任意" {
		t.Errorf("localizeListSource = %v, want = every string translated", got)
	}
	if got.GetId() != "actress" || src.GetName() != "Actress's works" || src.GetParams()[0].GetLabel() != "Department" {
		t.Errorf("localizeListSource changed the ID or its input: got = %v, src = %v", got, src)
	}
}
