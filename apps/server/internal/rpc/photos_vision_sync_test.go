package rpc

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/apps/server/internal/photos"
	"github.com/mavioai/mavio/libs/core"
	photosv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/photos/v1"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
	"github.com/mavioai/mavio/libs/store"
)

type fakeVisionClient struct {
	pluginv1connect.VisionProviderServiceClient
	semanticModel string
	vectors       map[string]bool
	upsertCalls   int
	capsErr       error
}

func (f *fakeVisionClient) GetVisionCapabilities(_ context.Context, _ *pluginv1.GetVisionCapabilitiesRequest) (*pluginv1.GetVisionCapabilitiesResponse, error) {
	if f.capsErr != nil {
		return nil, f.capsErr
	}
	return pluginv1.GetVisionCapabilitiesResponse_builder{
		SemanticReady: new(true),
		SemanticModel: new(f.semanticModel),
	}.Build(), nil
}

func (f *fakeVisionClient) ConfigureVision(_ context.Context, req *pluginv1.ConfigureVisionRequest) (*pluginv1.ConfigureVisionResponse, error) {
	if m := req.GetClipModel(); m != "" {
		norm := core.NormalizePhotoClipModel(m)
		if norm != f.semanticModel {
			f.semanticModel = norm
			f.vectors = make(map[string]bool)
		}
	}
	return pluginv1.ConfigureVisionResponse_builder{
		Capabilities: pluginv1.GetVisionCapabilitiesResponse_builder{
			SemanticReady: new(true),
			SemanticModel: new(f.semanticModel),
		}.Build(),
	}.Build(), nil
}

func (f *fakeVisionClient) UpsertVectors(_ context.Context, req *pluginv1.UpsertVectorsRequest) (*pluginv1.UpsertVectorsResponse, error) {
	f.upsertCalls++
	for _, v := range req.GetVectors() {
		f.vectors[v.GetItemId()] = true
	}
	for _, id := range req.GetRemoveItemIds() {
		delete(f.vectors, id)
	}
	return pluginv1.UpsertVectorsResponse_builder{
		IndexedCount: new(int32(len(f.vectors))),
	}.Build(), nil
}

func TestUpdatePhotoSystemConfigClipModelRoundTripRehydration(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	db, err := store.Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "vision.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	admin := core.User{ID: core.NewID(), Name: "alice", Kind: core.UserAdmin}
	if err := db.Users().Create(ctx, &admin); err != nil {
		t.Fatalf("Users.Create: %v", err)
	}
	lib := core.Library{
		ID:            core.NewID(),
		Name:          "Photos",
		Kind:          core.LibraryPhotos,
		Paths:         []string{filepath.ToSlash(t.TempDir())},
		ManagedUpload: true,
		OwnerUserID:   &admin.ID,
	}
	if err := db.Libraries().Create(ctx, &lib); err != nil {
		t.Fatalf("Libraries.Create: %v", err)
	}

	seedPhotoWithEmbedding := func(name, canonicalModel string) core.ID {
		t.Helper()
		it := core.Item{
			ID:        core.NewID(),
			LibraryID: lib.ID,
			Kind:      core.KindPhoto,
			Name:      name,
			Path:      filepath.ToSlash(filepath.Join(t.TempDir(), name)),
		}
		if err := db.Items().Upsert(ctx, it); err != nil {
			t.Fatalf("Items.Upsert(%s): %v", name, err)
		}
		pa := core.PhotoAsset{
			ItemID:           it.ID,
			LibraryID:        lib.ID,
			OwnerID:          admin.ID,
			MediaType:        core.PhotoMediaImage,
			OriginalFileName: name,
			TakenAt:          time.Now().UTC(),
			TakenMonth:       202501,
			LocalTakenDate:   20250101,
			Visibility:       core.PhotoVisibilityTimeline,
		}
		if err := db.PhotoAssets().Upsert(ctx, &pa, nil); err != nil {
			t.Fatalf("PhotoAssets.Upsert(%s): %v", name, err)
		}
		if err := db.PhotoAssets().UpsertEmbedding(ctx, &core.PhotoEmbedding{
			ItemID:    it.ID,
			Model:     canonicalModel,
			Dim:       4,
			Scale:     0.01,
			Quantized: []byte{10, 20, 30, 40},
		}); err != nil {
			t.Fatalf("UpsertEmbedding(%s): %v", name, err)
		}
		return it.ID
	}

	siglipItem := seedPhotoWithEmbedding("siglip.jpg", "ViT-B-16-SigLIP2-256")
	nllbItem := seedPhotoWithEmbedding("nllb.jpg", "nllb-clip-base-siglip")

	fakeVision := &fakeVisionClient{
		semanticModel: "ViT-B-16-SigLIP2-256",
		vectors:       map[string]bool{siglipItem.String(): true},
	}
	svc := photos.New(photos.Options{
		Store:    db,
		CacheDir: t.TempDir(),
		Vision:   func() pluginv1connect.VisionProviderServiceClient { return fakeVision },
	})
	rpcSvc := NewPhotosService(db, svc)
	adminCtx := auth.WithPrincipal(ctx, auth.Principal{User: admin})

	// 1. Switch siglip2-base -> nllb-clip-base-siglip: clears stale index and rehydrates nllbItem.
	if _, err := rpcSvc.UpdatePhotoSystemConfig(adminCtx, photosv1.UpdatePhotoSystemConfigRequest_builder{
		Config: photosv1.PhotoSystemConfig_builder{
			MlClipModel: new("nllb-clip-base-siglip"),
		}.Build(),
	}.Build()); err != nil {
		t.Fatalf("UpdatePhotoSystemConfig(nllb): %v", err)
	}
	if len(fakeVision.vectors) != 1 || !fakeVision.vectors[nllbItem.String()] {
		t.Fatalf("after switch to nllb, vectors = %v, want only %s", fakeVision.vectors, nllbItem)
	}
	upsertsAfterNLLB := fakeVision.upsertCalls

	// 2. Save unrelated config while staying on nllb-clip-base-siglip: must NOT redundantly re-upsert!
	if _, err := rpcSvc.UpdatePhotoSystemConfig(adminCtx, photosv1.UpdatePhotoSystemConfigRequest_builder{
		Config: photosv1.PhotoSystemConfig_builder{
			MlClipModel:  new("nllb-clip-base-siglip"),
			ImageQuality: new(int32(88)),
		}.Build(),
	}.Build()); err != nil {
		t.Fatalf("UpdatePhotoSystemConfig(unrelated): %v", err)
	}
	if fakeVision.upsertCalls != upsertsAfterNLLB {
		t.Fatalf("R3-P1-01: unrelated config save triggered redundant UpsertVectors (%d -> %d)", upsertsAfterNLLB, fakeVision.upsertCalls)
	}

	// 3. Switch BACK nllb-clip-base-siglip -> default alias "siglip2-base":
	// MUST detect model change against persisted prevCfg and re-hydrate ViT-B-16-SigLIP2-256!
	if _, err := rpcSvc.UpdatePhotoSystemConfig(adminCtx, photosv1.UpdatePhotoSystemConfigRequest_builder{
		Config: photosv1.PhotoSystemConfig_builder{
			MlClipModel: new("siglip2-base"),
		}.Build(),
	}.Build()); err != nil {
		t.Fatalf("UpdatePhotoSystemConfig(back to siglip2-base): %v", err)
	}
	if len(fakeVision.vectors) != 1 || !fakeVision.vectors[siglipItem.String()] {
		t.Fatalf("R3-P1-01 VIOLATION: switching back to siglip2-base left vectors = %v, want only %s", fakeVision.vectors, siglipItem)
	}

	// 4. Fallback canonical normalization: even if GetVisionCapabilities transiently fails,
	// SyncAssetVectors normalizes persisted "siglip2-base" -> "ViT-B-16-SigLIP2-256".
	fakeVision.vectors = make(map[string]bool)
	fakeVision.capsErr = errors.New("transient capability timeout")
	svc.SyncAssetVectors(ctx, []core.ID{siglipItem})
	if len(fakeVision.vectors) != 1 || !fakeVision.vectors[siglipItem.String()] {
		t.Fatalf("R3-P1-01 VIOLATION: activeClipModel fallback did not normalize siglip2-base, vectors = %v", fakeVision.vectors)
	}
}
