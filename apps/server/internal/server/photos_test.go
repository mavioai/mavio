package server_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/mavioai/mavio/apps/server/internal/server"
	authv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/auth/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/auth/v1/authv1connect"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1/libraryv1connect"
	photosv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/photos/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/photos/v1/photosv1connect"
	userv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1/userv1connect"
)

func makeTestJPEG(t *testing.T, w, h int, seed byte) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x*3 + int(seed)*17) % 256),
				G: uint8((y*5 + int(seed)*31) % 256),
				B: uint8(((x ^ y) + int(seed)*13) % 256),
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeMotionJPEG(t *testing.T, w, h int, seed byte, mp4Payload []byte) []byte {
	t.Helper()
	jpg := makeTestJPEG(t, w, h, seed)
	marker := []byte("MotionPhoto_Data")
	out := make([]byte, 0, len(jpg)+len(marker)+len(mp4Payload))
	out = append(out, jpg...)
	out = append(out, marker...)
	out = append(out, mp4Payload...)
	return out
}

func TestPhotosEndToEnd(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	runCtx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- server.Run(runCtx, server.Config{
			Version:      "v-photos-test",
			Database:     "sqlite:" + filepath.Join(t.TempDir(), "mavio.db"),
			TranscodeDir: t.TempDir(),
			CacheDir:     t.TempDir(),
			MetadataDir:  t.TempDir(),
			Logger:       slog.New(slog.DiscardHandler),
		}, ln)
	}()
	t.Cleanup(func() {
		stop()
		if err := <-done; err != nil {
			t.Errorf("server.Run: %v", err)
		}
	})

	baseURL := "http://" + ln.Addr().String()
	authClient := authv1connect.NewAuthServiceClient(rpcClient(http.DefaultClient, baseURL))

	// Wait until server is accepting requests and create Alice (admin) + Bob (member).
	var first *authv1.CreateFirstUserResponse
	for range 20 {
		first, err = authClient.CreateFirstUser(ctx, authv1.CreateFirstUserRequest_builder{
			Name: new("alice"), Password: new("alice-secret-123"), Device: device("alice-web"),
		}.Build())
		if err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("CreateFirstUser: %v", err)
	}
	aliceTok := first.GetAccessToken()
	aliceOpt := withToken(aliceTok)
	aliceUserID := first.GetUser().GetId()

	// Create Bob for Home/Partner/Album sharing tests.
	userClient := userv1connect.NewUserServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	bobCreated, err := userClient.CreateUser(ctx, userv1.CreateUserRequest_builder{
		Name: new("bob"), Password: new("bob-secret-123"),
	}.Build())
	if err != nil {
		t.Fatalf("CreateUser(bob): %v", err)
	}
	bobUserID := bobCreated.GetUser().GetId()
	bobLogin, err := authClient.Login(ctx, authv1.LoginRequest_builder{
		Name: new("bob"), Password: new("bob-secret-123"), Device: device("bob-phone"),
	}.Build())
	if err != nil {
		t.Fatalf("Login(bob): %v", err)
	}
	bobTok := bobLogin.GetAccessToken()
	bobOpt := withToken(bobTok)

	// 1. Create naturally separated Photos and HomeVideos managed upload libraries.
	libClient := libraryv1connect.NewLibraryServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	photosDir := t.TempDir()
	videosDir := t.TempDir()
	photoLib, err := libClient.CreateLibrary(ctx, libraryv1.CreateLibraryRequest_builder{
		Spec: libraryv1.LibrarySpec_builder{
			Name:            new("Family Photos"),
			Kind:            new(libraryv1.LibraryKind_LIBRARY_KIND_PHOTOS),
			Paths:           []string{photosDir},
			ManagedUpload:   new(true),
			OwnerUserId:     new(aliceUserID),
			StorageTemplate: new("{{y}}/{{MM}}/{{filename}}"),
		}.Build(),
	}.Build())
	if err != nil {
		t.Fatalf("CreateLibrary(Photos): %v", err)
	}
	videoLib, err := libClient.CreateLibrary(ctx, libraryv1.CreateLibraryRequest_builder{
		Spec: libraryv1.LibrarySpec_builder{
			Name:          new("Family Home Videos"),
			Kind:          new(libraryv1.LibraryKind_LIBRARY_KIND_HOME_VIDEOS),
			Paths:         []string{videosDir},
			ManagedUpload: new(true),
			OwnerUserId:   new(aliceUserID),
		}.Build(),
	}.Build())
	if err != nil {
		t.Fatalf("CreateLibrary(HomeVideos): %v", err)
	}
	if !photoLib.GetLibrary().GetManagedUpload() || videoLib.GetLibrary().GetKind() != libraryv1.LibraryKind_LIBRARY_KIND_HOME_VIDEOS {
		t.Fatalf("unexpected library metadata: photo=%+v video=%+v", photoLib.GetLibrary(), videoLib.GetLibrary())
	}

	// Build typed photo RPC clients for Alice, Bob, and Anonymous.
	aliceTimeline := photosv1connect.NewTimelineServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	aliceAssets := photosv1connect.NewPhotoAssetServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	aliceAlbums := photosv1connect.NewPhotoAlbumServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	alicePeople := photosv1connect.NewPhotoPersonServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	aliceShares := photosv1connect.NewPhotoShareServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	aliceSync := photosv1connect.NewPhotoSyncServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	aliceSearch := photosv1connect.NewPhotoSearchServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))

	bobTimeline := photosv1connect.NewTimelineServiceClient(rpcClient(http.DefaultClient, baseURL, bobOpt))
	bobAlbums := photosv1connect.NewPhotoAlbumServiceClient(rpcClient(http.DefaultClient, baseURL, bobOpt))
	anonShares := photosv1connect.NewPhotoShareServiceClient(rpcClient(http.DefaultClient, baseURL))

	// 2. IETF Resumable Chunked Upload (POST ?0 -> PATCH ?1) with Motion Photo payload.
	fakeMP4 := append([]byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2', 0, 0, 0, 0, 'm', 'p', '4', '2', 'i', 's', 'o', 'm'}, []byte("MOTIONVIDEOFRAME1234567890")...)
	photo1Bytes := makeMotionJPEG(t, 120, 80, 1, fakeMP4)
	photo1Hash := sha256.Sum256(photo1Bytes)
	photo1Hex := hex.EncodeToString(photo1Hash[:])

	// Pre-check reports "new".
	chk1, err := aliceAssets.CheckAssetsBulk(ctx, photosv1.CheckAssetsBulkRequest_builder{
		LibraryId: new(photoLib.GetLibrary().GetId()),
		Entries: []*photosv1.CheckAssetEntry{
			photosv1.CheckAssetEntry_builder{DeviceAssetId: new("dev-1"), Sha256Hex: new(photo1Hex)}.Build(),
		},
	}.Build())
	if err != nil || len(chk1.GetResults()) != 1 || chk1.GetResults()[0].GetStatus() != "new" {
		t.Fatalf("CheckAssetsBulk(new) = %v, %v", chk1, err)
	}

	split := len(photo1Bytes) / 2
	startReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/photos/upload", bytes.NewReader(photo1Bytes[:split]))
	startReq.Header.Set("Authorization", "Bearer "+aliceTok)
	startReq.Header.Set("X-Mavio-Filename", "kyoto_sunset.jpg")
	startReq.Header.Set("X-Mavio-Sha256", photo1Hex)
	startReq.Header.Set("X-Mavio-Taken-At", "2024-06-15T08:30:00Z")
	startReq.Header.Set("X-Mavio-Local-Offset", "540") // Asia/Tokyo (+09:00)
	startReq.Header.Set("Upload-Complete", "?0")
	startReq.Header.Set("Upload-Length", fmtInt(len(photo1Bytes)))
	startResp, err := http.DefaultClient.Do(startReq)
	if err != nil || startResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /photos/upload partial: status=%v err=%v", startResp, err)
	}
	uploadLoc := startResp.Header.Get("Location")
	startResp.Body.Close()
	if uploadLoc == "" {
		t.Fatal("missing Location header on partial resumable upload")
	}

	patchReq, _ := http.NewRequestWithContext(ctx, http.MethodPatch, baseURL+uploadLoc, bytes.NewReader(photo1Bytes[split:]))
	patchReq.Header.Set("Authorization", "Bearer "+aliceTok)
	patchReq.Header.Set("Upload-Offset", fmtInt(split))
	patchReq.Header.Set("Upload-Complete", "?1")
	patchResp, err := http.DefaultClient.Do(patchReq)
	if err != nil || patchResp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(patchResp.Body)
		t.Fatalf("PATCH %s: status=%d body=%s err=%v", uploadLoc, patchResp.StatusCode, string(body), err)
	}
	var up1 struct {
		ItemID string `json:"itemId"`
		Status string `json:"status"`
	}
	_ = json.NewDecoder(patchResp.Body).Decode(&up1)
	patchResp.Body.Close()
	if up1.ItemID == "" || up1.Status != "created" {
		t.Fatalf("unexpected upload response: %+v", up1)
	}

	// Instant dedup check returns "duplicate".
	chk2, err := aliceAssets.CheckAssetsBulk(ctx, photosv1.CheckAssetsBulkRequest_builder{
		LibraryId: new(photoLib.GetLibrary().GetId()),
		Entries: []*photosv1.CheckAssetEntry{
			photosv1.CheckAssetEntry_builder{DeviceAssetId: new("dev-1"), Sha256Hex: new(photo1Hex)}.Build(),
		},
	}.Build())
	if err != nil || chk2.GetResults()[0].GetStatus() != "duplicate" || chk2.GetResults()[0].GetItemId() != up1.ItemID {
		t.Fatalf("CheckAssetsBulk(duplicate) = %v, %v", chk2, err)
	}

	// Upload a second near-identical photo (same visual content, slightly different JPEG quality) for duplicate + stack tests.
	photo2Bytes := makeTestJPEG(t, 120, 80, 1) // same image as photo1 without motion tail!
	uploadSingle := func(filename string, raw []byte, takenAt string) string {
		t.Helper()
		h := sha256.Sum256(raw)
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/photos/upload", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+aliceTok)
		req.Header.Set("X-Mavio-Filename", filename)
		req.Header.Set("X-Mavio-Sha256", hex.EncodeToString(h[:]))
		req.Header.Set("X-Mavio-Taken-At", takenAt)
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != http.StatusCreated {
			t.Fatalf("uploadSingle(%s): status=%v err=%v", filename, resp, err)
		}
		defer resp.Body.Close()
		var out struct {
			ItemID string `json:"itemId"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return out.ItemID
	}
	item2ID := uploadSingle("kyoto_copy.jpg", photo2Bytes, "2024-06-15T08:31:00Z")
	// Upload a third distinct photo for today's date in a prior year (for On This Day memory!).
	now := time.Now().UTC()
	lastYear := time.Date(now.Year()-1, now.Month(), now.Day(), 10, 0, 0, 0, time.UTC).Format(time.RFC3339)
	photo3Bytes := makeTestJPEG(t, 100, 100, 77)
	item3ID := uploadSingle("anniversary.jpg", photo3Bytes, lastYear)

	// 3. Columnar Timeline + Signed Media & Zero-Copy Motion Photo Range Streaming.
	buckets, err := aliceTimeline.GetTimeBuckets(ctx, &photosv1.GetTimeBucketsRequest{})
	if err != nil || len(buckets.GetBuckets()) == 0 {
		t.Fatalf("GetTimeBuckets = %v, %v", buckets, err)
	}
	tb, err := aliceTimeline.GetTimeBucket(ctx, photosv1.GetTimeBucketRequest_builder{Month: new(int32(202406))}.Build())
	if err != nil || len(tb.GetItemIds()) != 2 {
		t.Fatalf("GetTimeBucket(202406) = %d items, err=%v", len(tb.GetItemIds()), err)
	}
	detail1, err := aliceAssets.GetAssetDetail(ctx, photosv1.GetAssetDetailRequest_builder{ItemId: new(up1.ItemID)}.Build())
	if err != nil {
		t.Fatalf("GetAssetDetail: %v", err)
	}
	if !detail1.GetAsset().GetIsMotionPhoto() || detail1.GetAsset().GetMotionUrl() == "" {
		t.Fatalf("expected motion photo with signed motion_url, got %+v", detail1.GetAsset())
	}
	// Fetch signed thumbnail and motion video without needing Authorization header!
	thumbResp, err := http.Get(baseURL + detail1.GetAsset().GetThumbUrl())
	if err != nil || thumbResp.StatusCode != http.StatusOK {
		t.Fatalf("GET signed thumb %s: status=%v err=%v", detail1.GetAsset().GetThumbUrl(), thumbResp, err)
	}
	thumbResp.Body.Close()
	motionResp, err := http.Get(baseURL + detail1.GetAsset().GetMotionUrl())
	if err != nil || motionResp.StatusCode != http.StatusOK {
		t.Fatalf("GET signed motion %s: status=%v err=%v", detail1.GetAsset().GetMotionUrl(), motionResp, err)
	}
	gotMotion, _ := io.ReadAll(motionResp.Body)
	motionResp.Body.Close()
	if !bytes.Equal(gotMotion, fakeMP4) {
		t.Fatalf("motion video bytes mismatch: got %d bytes, want %d bytes", len(gotMotion), len(fakeMP4))
	}

	// 4. Non-destructive Edits + invalid edit validation.
	if _, err := aliceAssets.SetAssetEdits(ctx, photosv1.SetAssetEditsRequest_builder{
		ItemId: new(up1.ItemID),
		Edits: []*photosv1.AssetEdit{
			photosv1.AssetEdit_builder{
				Action: new(photosv1.PhotoEditAction_PHOTO_EDIT_ACTION_CROP),
				CropX:  new(int32(10)), CropY: new(int32(10)), CropW: new(int32(60)), CropH: new(int32(40)),
			}.Build(),
			photosv1.AssetEdit_builder{
				Action: new(photosv1.PhotoEditAction_PHOTO_EDIT_ACTION_ROTATE),
				Angle:  new(int32(90)),
			}.Build(),
		},
	}.Build()); err != nil {
		t.Fatalf("SetAssetEdits: %v", err)
	}

	// 5. Update metadata (GPS -> offline geocode, tags, description, rating, favorite).
	if _, err := aliceAssets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:     []string{item2ID},
		SetCoords:   new(true),
		Latitude:    new(35.6762),
		Longitude:   new(139.6503), // Tokyo
		Description: new("Sunset in Tokyo"),
		Rating:      new(int32(5)),
		SetTags:     new(true),
		Tags:        []string{"travel", "japan"},
		SetFavorite: new(true),
		Favorite:    new(true),
	}.Build()); err != nil {
		t.Fatalf("UpdateAssets: %v", err)
	}
	clusters, err := aliceTimeline.GetMapClusters(ctx, photosv1.GetMapClustersRequest_builder{
		West: new(135.0), South: new(30.0), East: new(145.0), North: new(40.0), Zoom: new(int32(8)),
	}.Build())
	if err != nil || len(clusters.GetClusters()) != 1 {
		t.Fatalf("GetMapClusters = %v, %v", clusters, err)
	}

	// 6. Duplicate detection + resolution with metadata merge.
	dups, err := aliceAssets.ListDuplicates(ctx, photosv1.ListDuplicatesRequest_builder{Rescan: new(true)}.Build())
	if err != nil || len(dups.GetGroups()) != 1 {
		t.Fatalf("ListDuplicates = %d groups, err=%v", len(dups.GetGroups()), err)
	}
	if _, err := aliceAssets.ResolveDuplicates(ctx, photosv1.ResolveDuplicatesRequest_builder{
		Resolutions: []*photosv1.DuplicateResolution{
			photosv1.DuplicateResolution_builder{
				GroupId:      new(dups.GetGroups()[0].GetGroupId()),
				KeepItemIds:  []string{up1.ItemID},
				TrashItemIds: []string{item2ID},
			}.Build(),
		},
	}.Build()); err != nil {
		t.Fatalf("ResolveDuplicates: %v", err)
	}
	// Verify keeper inherited favorite & rating & tags from trashed duplicate!
	merged, err := aliceAssets.GetAssetDetail(ctx, photosv1.GetAssetDetailRequest_builder{ItemId: new(up1.ItemID)}.Build())
	if err != nil || !merged.GetAsset().GetFavorite() || merged.GetAsset().GetExif().GetRating() != 5 {
		t.Fatalf("expected merged favorite=true & rating=5 on keeper, got fav=%v rating=%d err=%v",
			merged.GetAsset().GetFavorite(), merged.GetAsset().GetExif().GetRating(), err)
	}
	// Restore item2 so we can test stacks + albums too.
	if _, err := aliceAssets.RestoreAssets(ctx, photosv1.RestoreAssetsRequest_builder{ItemIds: []string{item2ID}}.Build()); err != nil {
		t.Fatalf("RestoreAssets: %v", err)
	}

	// 7. Stacks.
	st, err := aliceAssets.CreateStack(ctx, photosv1.CreateStackRequest_builder{ItemIds: []string{up1.ItemID, item2ID}}.Build())
	if err != nil || st.GetStackId() == "" {
		t.Fatalf("CreateStack: %v", err)
	}
	if _, err := aliceAssets.Unstack(ctx, photosv1.UnstackRequest_builder{StackId: new(st.GetStackId())}.Build()); err != nil {
		t.Fatalf("Unstack: %v", err)
	}

	// 8. Collaborative Home Album + Activity (Bob can see & comment!).
	alResp, err := aliceAlbums.CreateAlbum(ctx, photosv1.CreateAlbumRequest_builder{
		Name:            new("Japan Trip 2024"),
		ItemIds:         []string{up1.ItemID, item2ID},
		AutoHome:        new(true),
		ActivityEnabled: new(true),
	}.Build())
	if err != nil {
		t.Fatalf("CreateAlbum: %v", err)
	}
	albumID := alResp.GetAlbum().GetId()
	bobAlbumList, err := bobAlbums.ListAlbums(ctx, &photosv1.ListAlbumsRequest{})
	if err != nil || len(bobAlbumList.GetAlbums()) != 1 || bobAlbumList.GetAlbums()[0].GetId() != albumID {
		t.Fatalf("Bob ListAlbums(auto_home) = %v, %v", bobAlbumList, err)
	}
	if _, err := bobAlbums.AddAlbumActivity(ctx, photosv1.AddAlbumActivityRequest_builder{
		AlbumId: new(albumID),
		ItemId:  new(up1.ItemID),
		Kind:    new(photosv1.PhotoActivityKind_PHOTO_ACTIVITY_KIND_COMMENT),
		Comment: new("Amazing sunset!"),
	}.Build()); err != nil {
		t.Fatalf("Bob AddAlbumActivity: %v", err)
	}

	// 9. Partner Timeline Sharing + Locked Folder isolation!
	if _, err := aliceShares.AddPartner(ctx, photosv1.AddPartnerRequest_builder{PartnerUserId: new(bobUserID)}.Build()); err != nil {
		t.Fatalf("AddPartner: %v", err)
	}
	// Move item3 to Locked folder.
	if _, err := aliceAssets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:    []string{item3ID},
		Visibility: new(photosv1.PhotoVisibility_PHOTO_VISIBILITY_LOCKED),
	}.Build()); err != nil {
		t.Fatalf("UpdateAssets(locked): %v", err)
	}
	// Accessing locked folder without token must be rejected!
	if _, err := aliceTimeline.GetTimeBuckets(ctx, photosv1.GetTimeBucketsRequest_builder{
		Visibility: new(photosv1.PhotoVisibility_PHOTO_VISIBILITY_LOCKED),
	}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("locked folder without token: got err=%v, want PermissionDenied", err)
	}
	// Unlock with Alice's password (fallback when no PIN set) and verify access.
	unlock, err := aliceAssets.UnlockLockedFolder(ctx, photosv1.UnlockLockedFolderRequest_builder{
		Pin: new("alice-secret-123"),
	}.Build())
	if err != nil || unlock.GetLockedToken() == "" {
		t.Fatalf("UnlockLockedFolder: %v", err)
	}
	lockedBuckets, err := aliceTimeline.GetTimeBuckets(ctx, photosv1.GetTimeBucketsRequest_builder{
		Visibility:  new(photosv1.PhotoVisibility_PHOTO_VISIBILITY_LOCKED),
		LockedToken: new(unlock.GetLockedToken()),
	}.Build())
	if err != nil || len(lockedBuckets.GetBuckets()) != 1 {
		t.Fatalf("locked GetTimeBuckets with token = %v, %v", lockedBuckets, err)
	}
	// Bob with with_partners=true sees Alice's 202406 timeline items (2), NOT her locked item3!
	bobBuckets, err := bobTimeline.GetTimeBuckets(ctx, photosv1.GetTimeBucketsRequest_builder{WithPartners: new(true)}.Build())
	if err != nil || len(bobBuckets.GetBuckets()) != 1 || bobBuckets.GetBuckets()[0].GetCount() != 2 {
		t.Fatalf("Bob partner timeline buckets = %v, %v", bobBuckets, err)
	}

	// Restore item3 to timeline for Memories test (requires valid LockedToken).
	if _, err := aliceAssets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:     []string{item3ID},
		Visibility:  new(photosv1.PhotoVisibility_PHOTO_VISIBILITY_TIMELINE),
		LockedToken: new(unlock.GetLockedToken()),
	}.Build()); err != nil {
		t.Fatalf("unvault item3 with locked token: %v", err)
	}
	memGen, err := aliceTimeline.GenerateMemories(ctx, &photosv1.GenerateMemoriesRequest{})
	if err != nil || memGen.GetCreated() < 1 {
		t.Fatalf("GenerateMemories = %v, %v", memGen, err)
	}

	// 10. Manual Face + Person Birthday Age Label.
	faceResp, err := alicePeople.CreateManualFace(ctx, photosv1.CreateManualFaceRequest_builder{
		ItemId:        new(up1.ItemID),
		NewPersonName: new("Emma"),
		X1:            new(float32(0.2)), Y1: new(float32(0.2)), X2: new(float32(0.5)), Y2: new(float32(0.6)),
	}.Build())
	if err != nil || faceResp.GetFace().GetPersonId() == "" {
		t.Fatalf("CreateManualFace: %v", err)
	}
	if _, err := alicePeople.UpdatePerson(ctx, photosv1.UpdatePersonRequest_builder{
		PersonId:     new(faceResp.GetFace().GetPersonId()),
		SetBirthDate: new(true),
		BirthDate:    timestamppb.New(time.Date(2020, 6, 1, 0, 0, 0, 0, time.UTC)),
	}.Build()); err != nil {
		t.Fatalf("UpdatePerson(birthday): %v", err)
	}
	detailWithFace, err := aliceAssets.GetAssetDetail(ctx, photosv1.GetAssetDetailRequest_builder{ItemId: new(up1.ItemID)}.Build())
	if err != nil || len(detailWithFace.GetAsset().GetFaces()) != 1 || detailWithFace.GetAsset().GetFaces()[0].GetAgeLabel() != "4y" {
		t.Fatalf("expected face age_label=4y, got %+v err=%v", detailWithFace.GetAsset().GetFaces(), err)
	}

	// 11. External SharedLink (password-gated, EXIF stripped by default, public media + guest upload).
	linkResp, err := aliceShares.CreateSharedLink(ctx, photosv1.CreateSharedLinkRequest_builder{
		Kind:          new(photosv1.SharedLinkKind_SHARED_LINK_KIND_ALBUM),
		AlbumId:       new(albumID),
		Slug:          new("japan-2024"),
		Title:         new("Japan Highlights"),
		Password:      new("family2024"),
		AllowDownload: new(true),
		ShowExif:      new(false),
		AllowUpload:   new(true),
	}.Build())
	if err != nil || linkResp.GetLink().GetToken() == "" {
		t.Fatalf("CreateSharedLink: %v", err)
	}
	// Anonymous verify without password reports password_required=true and 0 assets.
	v1, err := anonShares.VerifySharedLink(ctx, photosv1.VerifySharedLinkRequest_builder{Slug: new("japan-2024")}.Build())
	if err != nil || !v1.GetPasswordRequired() || len(v1.GetAssets()) != 0 {
		t.Fatalf("VerifySharedLink(no pw) = %v, %v", v1, err)
	}
	// Anonymous verify with password succeeds and strips EXIF!
	v2, err := anonShares.VerifySharedLink(ctx, photosv1.VerifySharedLinkRequest_builder{
		Slug: new("japan-2024"), Password: new("family2024"),
	}.Build())
	if err != nil || v2.GetPasswordRequired() || len(v2.GetAssets()) != 2 {
		t.Fatalf("VerifySharedLink(with pw) = %v, %v", v2, err)
	}
	if v2.GetAssets()[0].GetExif() != nil {
		t.Fatal("expected EXIF to be stripped on shared link with show_exif=false")
	}
	// Public original download serves stripped JPEG cleanly.
	pubResp, err := http.Get(baseURL + v2.GetAssets()[0].GetOriginalUrl())
	if err != nil || pubResp.StatusCode != http.StatusOK {
		t.Fatalf("GET public share media: status=%v err=%v", pubResp, err)
	}
	pubResp.Body.Close()

	// 12. VerifyBackedUpAssets (Free Up Space verification) + Streaming ZIP download.
	ver, err := aliceAssets.VerifyBackedUpAssets(ctx, photosv1.VerifyBackedUpAssetsRequest_builder{
		Entries: []*photosv1.VerifyBackupEntry{
			photosv1.VerifyBackupEntry_builder{ItemId: new(up1.ItemID), Sha256Hex: new(photo1Hex)}.Build(),
			photosv1.VerifyBackupEntry_builder{ItemId: new(up1.ItemID), Sha256Hex: new("0000")}.Build(),
		},
	}.Build())
	if err != nil || len(ver.GetVerifiedItemIds()) != 1 || ver.GetVerifiedItemIds()[0] != up1.ItemID {
		t.Fatalf("VerifyBackedUpAssets = %v, %v", ver, err)
	}
	zipReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/photos/download/archive",
		bytes.NewBufferString(`{"albumId":"`+albumID+`"}`))
	zipReq.Header.Set("Authorization", "Bearer "+aliceTok)
	zipReq.Header.Set("Content-Type", "application/json")
	zipResp, err := http.DefaultClient.Do(zipReq)
	if err != nil || zipResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /photos/download/archive: status=%v err=%v", zipResp, err)
	}
	zipBytes, _ := io.ReadAll(zipResp.Body)
	zipResp.Body.Close()
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil || len(zr.File) != 2 {
		t.Fatalf("invalid ZIP archive: files=%d err=%v", len(zr.File), err)
	}

	// 13. Folder view separates LibraryPhotos & LibraryHomeVideos + Search + Sync StreamDelta.
	folders, err := aliceSearch.ListPhotoFolders(ctx, &photosv1.ListPhotoFoldersRequest{})
	if err != nil || len(folders.GetFolders()) != 2 {
		t.Fatalf("ListPhotoFolders(root) = %d folders, err=%v", len(folders.GetFolders()), err)
	}
	stats, err := aliceAssets.GetStorageStats(ctx, &photosv1.GetStorageStatsRequest{})
	if err != nil || stats.GetTotalPhotos() != 3 {
		t.Fatalf("GetStorageStats = %+v, err=%v", stats, err)
	}
	deltaStream, err := aliceSync.StreamDelta(ctx, photosv1.StreamDeltaRequest_builder{Reset: new(true)}.Build())
	if err != nil {
		t.Fatalf("StreamDelta: %v", err)
	}
	var deltaCount int
	var maxAssetSeq int64
	for {
		ev, rerr := deltaStream.Receive()
		if rerr != nil {
			break
		}
		deltaCount++
		if ev.GetEntity() == "assets" && ev.GetSeq() > maxAssetSeq {
			maxAssetSeq = ev.GetSeq()
		}
	}
	deltaStream.Close()
	if deltaCount < 3 || maxAssetSeq <= 0 {
		t.Fatalf("expected >= 3 delta events with positive seq, got count=%d maxSeq=%d", deltaCount, maxAssetSeq)
	}
	if _, err := aliceSync.AckSyncCursors(ctx, photosv1.AckSyncCursorsRequest_builder{
		Cursors: []*photosv1.SyncCursor{
			photosv1.SyncCursor_builder{Entity: new("assets"), LastSeq: new(maxAssetSeq)}.Build(),
		},
	}.Build()); err != nil {
		t.Fatalf("AckSyncCursors: %v", err)
	}

	// =========================================================================
	// Negative Security & Audit Regression Assertions (P0-1..P0-8, P1-3, P1-6)
	// =========================================================================

	// P0-8: GetTimeBucket populates signed preview_urls (never raw /photos/media/).
	if len(tb.GetPreviewUrls()) != 2 || !strings.HasPrefix(tb.GetPreviewUrls()[0], "/signed/") {
		t.Fatalf("expected signed preview_urls on GetTimeBucket, got %v", tb.GetPreviewUrls())
	}

	// P1-3: Password-protected shared link URLs use ?grant= HMAC token, NEVER plaintext ?password=.
	if strings.Contains(v2.GetAssets()[0].GetOriginalUrl(), "password=") || !strings.Contains(v2.GetAssets()[0].GetOriginalUrl(), "grant=") {
		t.Fatalf("shared link URL leaked password or lacked HMAC grant: %s", v2.GetAssets()[0].GetOriginalUrl())
	}

	// P0-2: Bob downloading ZIP of Alice's AutoHome shared album (cross OwnerUserID library!) succeeds with 2 files + RFC 5987 header.
	bobZipReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/photos/download/archive",
		bytes.NewBufferString(`{"albumId":"`+albumID+`"}`))
	bobZipReq.Header.Set("Authorization", "Bearer "+bobTok)
	bobZipReq.Header.Set("Content-Type", "application/json")
	bobZipResp, err := http.DefaultClient.Do(bobZipReq)
	if err != nil || bobZipResp.StatusCode != http.StatusOK {
		t.Fatalf("Bob ZIP of AutoHome shared album: status=%v err=%v", bobZipResp, err)
	}
	if !strings.Contains(bobZipResp.Header.Get("Content-Disposition"), "filename*=UTF-8''") {
		t.Fatalf("missing RFC 5987 Content-Disposition: %q", bobZipResp.Header.Get("Content-Disposition"))
	}
	bobZipBytes, _ := io.ReadAll(bobZipResp.Body)
	bobZipResp.Body.Close()
	if bzr, zerr := zip.NewReader(bytes.NewReader(bobZipBytes), int64(len(bobZipBytes))); zerr != nil || len(bzr.File) != 2 {
		t.Fatalf("Bob shared album ZIP should have 2 files, got %d err=%v", len(bzr.File), zerr)
	}

	// Revoke partner share so Bob has NO general access to Alice's timeline, and lock item3.
	if _, err := aliceShares.RemovePartner(ctx, photosv1.RemovePartnerRequest_builder{PartnerUserId: new(bobUserID)}.Build()); err != nil {
		t.Fatalf("RemovePartner: %v", err)
	}
	if _, err := aliceAssets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:    []string{item3ID},
		Visibility: new(photosv1.PhotoVisibility_PHOTO_VISIBILITY_LOCKED),
	}.Build()); err != nil {
		t.Fatalf("re-lock item3: %v", err)
	}

	// P0-1: Direct Bearer GET /photos/media/{locked}/original MUST be rejected for Bob (403)
	// AND for Alice without X-Mavio-Locked-Token (403), and succeed for Alice WITH valid token (200).
	for _, tc := range []struct {
		name       string
		tok        string
		lockedTok  string
		wantStatus int
	}{
		{"bob_cannot_read_alice_locked", bobTok, "", http.StatusForbidden},
		{"alice_locked_without_pin_token", aliceTok, "", http.StatusForbidden},
		{"alice_locked_with_pin_token", aliceTok, unlock.GetLockedToken(), http.StatusOK},
	} {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/photos/media/"+item3ID+"/original", nil)
		req.Header.Set("Authorization", "Bearer "+tc.tok)
		if tc.lockedTok != "" {
			req.Header.Set("X-Mavio-Locked-Token", tc.lockedTok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		resp.Body.Close()
		if resp.StatusCode != tc.wantStatus {
			t.Fatalf("%s: status = %d, want %d", tc.name, resp.StatusCode, tc.wantStatus)
		}
	}

	// P0-2: Bob calling UpdatePartner(alice) without Alice sharing first MUST fail (NotFound), NEVER escalate!
	bobShares := photosv1connect.NewPhotoShareServiceClient(rpcClient(http.DefaultClient, baseURL, bobOpt))
	if _, err := bobShares.UpdatePartner(ctx, photosv1.UpdatePartnerRequest_builder{
		PartnerUserId: new(aliceUserID),
		InTimeline:    new(true),
	}.Build()); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("UpdatePartner privilege escalation: got err=%v, want NotFound", err)
	}

	// P0-2: Bob cannot launder Alice's locked item into Bob's album or public SharedLink!
	if _, err := bobAlbums.CreateAlbum(ctx, photosv1.CreateAlbumRequest_builder{
		Name:    new("Stolen"),
		ItemIds: []string{item3ID},
	}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("CreateAlbum laundering locked photo: got err=%v, want PermissionDenied", err)
	}
	if _, err := bobShares.CreateSharedLink(ctx, photosv1.CreateSharedLinkRequest_builder{
		Kind:    new(photosv1.SharedLinkKind_SHARED_LINK_KIND_SELECTION),
		ItemIds: []string{item3ID},
	}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("CreateSharedLink laundering locked photo: got err=%v, want PermissionDenied", err)
	}

	// P0-2: Bob cannot delete Alice's face or merge Alice's person into Bob's.
	bobPeople := photosv1connect.NewPhotoPersonServiceClient(rpcClient(http.DefaultClient, baseURL, bobOpt))
	if _, err := bobPeople.DeleteFace(ctx, photosv1.DeleteFaceRequest_builder{
		FaceId: new(faceResp.GetFace().GetId()),
	}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("Bob DeleteFace on Alice face: got err=%v, want PermissionDenied", err)
	}

	// P0-2: Bob (Viewer on AutoHome album) cannot delete Alice's comment!
	aliceComment, err := aliceAlbums.AddAlbumActivity(ctx, photosv1.AddAlbumActivityRequest_builder{
		AlbumId: new(albumID),
		Kind:    new(photosv1.PhotoActivityKind_PHOTO_ACTIVITY_KIND_COMMENT),
		Comment: new("Owner comment"),
	}.Build())
	if err != nil {
		t.Fatalf("Alice AddAlbumActivity: %v", err)
	}
	if _, err := bobAlbums.DeleteAlbumActivity(ctx, photosv1.DeleteAlbumActivityRequest_builder{
		AlbumId:    new(albumID),
		ActivityId: new(aliceComment.GetActivity().GetId()),
	}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("Bob deleting Alice's comment: got err=%v, want PermissionDenied", err)
	}

	// P1-6: SetAssetEdits 90deg rotate on 60x40 crop updated displayed dimensions to 40x60!
	if editedDetail, err := aliceAssets.GetAssetDetail(ctx, photosv1.GetAssetDetailRequest_builder{ItemId: new(up1.ItemID)}.Build()); err != nil ||
		editedDetail.GetAsset().GetWidth() != 40 || editedDetail.GetAsset().GetHeight() != 60 {
		t.Fatalf("expected edited display dims 40x60, got %dx%d err=%v",
			editedDetail.GetAsset().GetWidth(), editedDetail.GetAsset().GetHeight(), err)
	}

	// P1-3: CheckAssetsBulk returns status="partial" + upload_id + upload_offset for an active partial upload.
	partialBytes := makeTestJPEG(t, 64, 64, 99)
	partialHash := sha256.Sum256(partialBytes)
	partialHex := hex.EncodeToString(partialHash[:])
	pStart, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/photos/upload", bytes.NewReader(partialBytes[:30]))
	pStart.Header.Set("Authorization", "Bearer "+aliceTok)
	pStart.Header.Set("X-Mavio-Filename", "partial_resume.jpg")
	pStart.Header.Set("X-Mavio-Sha256", partialHex)
	pStart.Header.Set("X-Mavio-Device-Asset-Id", "dev-partial-1")
	pStart.Header.Set("Upload-Complete", "?0")
	pResp, err := http.DefaultClient.Do(pStart)
	if err != nil || pResp.StatusCode != http.StatusCreated {
		t.Fatalf("start partial upload: %v %v", pResp, err)
	}
	pResp.Body.Close()
	chkPartial, err := aliceAssets.CheckAssetsBulk(ctx, photosv1.CheckAssetsBulkRequest_builder{
		LibraryId: new(photoLib.GetLibrary().GetId()),
		Entries: []*photosv1.CheckAssetEntry{
			photosv1.CheckAssetEntry_builder{DeviceAssetId: new("dev-partial-1"), Sha256Hex: new(partialHex)}.Build(),
		},
	}.Build())
	if err != nil || chkPartial.GetResults()[0].GetStatus() != "partial" || chkPartial.GetResults()[0].GetUploadOffset() != 30 {
		t.Fatalf("CheckAssetsBulk(partial) = %+v, err=%v", chkPartial, err)
	}

	// R2-P0-1: ListPhotoFolders drilldown MUST exclude Locked Folder item3 without PIN.
	drill, err := aliceSearch.ListPhotoFolders(ctx, photosv1.ListPhotoFoldersRequest_builder{
		LibraryId: new(photoLib.GetLibrary().GetId()),
	}.Build())
	if err != nil {
		t.Fatalf("ListPhotoFolders(drill): %v", err)
	}
	for _, a := range drill.GetAssets() {
		if a.GetItemId() == item3ID {
			t.Fatalf("ListPhotoFolders leaked Locked Folder asset %s without PIN!", item3ID)
		}
	}

	// R2-P0-1: SearchSimilar rejects Locked Folder seed asset, succeeds on accessible timeline asset.
	if _, err := aliceSearch.SearchSimilar(ctx, photosv1.SearchSimilarRequest_builder{
		ItemId: new(item3ID),
	}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("SearchSimilar(locked seed) = %v, want PermissionDenied", err)
	}
	if _, err := aliceSearch.SearchSimilar(ctx, photosv1.SearchSimilarRequest_builder{
		ItemId: new(up1.ItemID),
	}.Build()); err != nil {
		t.Fatalf("SearchSimilar(timeline seed): %v", err)
	}

	// R2-P1-1: Repeated non-destructive edit (Rotate 90° then Rotate 90° + Crop on post-rotation canvas)
	// MUST validate against original oriented dims (120x80 -> 80x120) and NOT fail with 400 InvalidArgument!
	if _, err := aliceAssets.SetAssetEdits(ctx, photosv1.SetAssetEditsRequest_builder{
		ItemId: new(up1.ItemID),
		Edits: []*photosv1.AssetEdit{
			photosv1.AssetEdit_builder{Sequence: new(int32(0)), Action: new(photosv1.PhotoEditAction_PHOTO_EDIT_ACTION_ROTATE), Angle: new(int32(90))}.Build(),
		},
	}.Build()); err != nil {
		t.Fatalf("SetAssetEdits(step1 rotate 90): %v", err)
	}
	if rep2, err := aliceAssets.SetAssetEdits(ctx, photosv1.SetAssetEditsRequest_builder{
		ItemId: new(up1.ItemID),
		Edits: []*photosv1.AssetEdit{
			photosv1.AssetEdit_builder{Sequence: new(int32(0)), Action: new(photosv1.PhotoEditAction_PHOTO_EDIT_ACTION_ROTATE), Angle: new(int32(90))}.Build(),
			photosv1.AssetEdit_builder{Sequence: new(int32(1)), Action: new(photosv1.PhotoEditAction_PHOTO_EDIT_ACTION_CROP), CropX: new(int32(0)), CropY: new(int32(20)), CropW: new(int32(80)), CropH: new(int32(80))}.Build(),
		},
	}.Build()); err != nil || rep2.GetAsset().GetWidth() != 80 || rep2.GetAsset().GetHeight() != 80 ||
		rep2.GetAsset().GetOriginalWidth() != 120 || rep2.GetAsset().GetOriginalHeight() != 80 {
		t.Fatalf("SetAssetEdits(step2 rotate90+crop80x80) = %dx%d (orig=%dx%d), err=%v",
			rep2.GetAsset().GetWidth(), rep2.GetAsset().GetHeight(),
			rep2.GetAsset().GetOriginalWidth(), rep2.GetAsset().GetOriginalHeight(), err)
	}

	// R3-P1-2: LibraryService.UpdateLibrary preserves & updates ManagedUpload & StorageTemplate.
	updatedLib, err := libClient.UpdateLibrary(ctx, libraryv1.UpdateLibraryRequest_builder{
		Id: new(photoLib.GetLibrary().GetId()),
		Spec: libraryv1.LibrarySpec_builder{
			Name:            new("Family Photos"),
			Kind:            new(libraryv1.LibraryKind_LIBRARY_KIND_PHOTOS),
			Paths:           []string{photosDir},
			ManagedUpload:   new(true),
			StorageTemplate: new("flat"),
		}.Build(),
	}.Build())
	if err != nil || !updatedLib.GetLibrary().GetManagedUpload() || updatedLib.GetLibrary().GetStorageTemplate() != "flat" {
		t.Fatalf("UpdateLibrary(managed/template) = managed:%v tmpl:%q err=%v",
			updatedLib.GetLibrary().GetManagedUpload(), updatedLib.GetLibrary().GetStorageTemplate(), err)
	}

	// R3-P1-3: Admin Alice CANNOT read or ZIP-download Bob's unshared private album!
	bobPrivAlbum, err := bobAlbums.CreateAlbum(ctx, photosv1.CreateAlbumRequest_builder{
		Name:     new("Bob Private Album"),
		AutoHome: new(false),
	}.Build())
	if err != nil {
		t.Fatalf("Bob CreateAlbum(private): %v", err)
	}
	if _, err := aliceAlbums.GetAlbum(ctx, photosv1.GetAlbumRequest_builder{
		AlbumId: new(bobPrivAlbum.GetAlbum().GetId()),
	}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("Admin Alice GetAlbum on Bob private album: got err=%v, want PermissionDenied", err)
	}
	aliceZipBobReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/photos/download/archive",
		bytes.NewBufferString(`{"albumId":"`+bobPrivAlbum.GetAlbum().GetId()+`"}`))
	aliceZipBobReq.Header.Set("Authorization", "Bearer "+aliceTok)
	aliceZipBobReq.Header.Set("Content-Type", "application/json")
	aliceZipBobResp, err := http.DefaultClient.Do(aliceZipBobReq)
	if err != nil || aliceZipBobResp.StatusCode != http.StatusForbidden {
		t.Fatalf("Admin Alice ZIP on Bob private album: status=%v err=%v, want 403", aliceZipBobResp, err)
	}
	aliceZipBobResp.Body.Close()

	// P0-5: DeleteAssetsPermanently removes managed upload file from disk!
	beforeFiles, _ := filepath.Glob(filepath.Join(photosDir, "*", "*", "*"))
	if _, err := aliceAssets.DeleteAssetsPermanently(ctx, photosv1.DeleteAssetsPermanentlyRequest_builder{
		ItemIds: []string{item3ID},
	}.Build()); err != nil {
		t.Fatalf("DeleteAssetsPermanently(item3): %v", err)
	}
	afterFiles, _ := filepath.Glob(filepath.Join(photosDir, "*", "*", "*"))
	if len(beforeFiles) > 0 && len(afterFiles) >= len(beforeFiles) {
		t.Fatalf("managed file leaked on disk after DeleteAssetsPermanently: before=%d after=%d", len(beforeFiles), len(afterFiles))
	}
	_ = os.ErrNotExist
}

func fmtInt(v int) string {
	return fmt.Sprintf("%d", v)
}

// TestPhotosImmichParityEndToEnd verifies all v2 Immich-parity capabilities
// end-to-end: hierarchical tags + cascade rename, ShiftAssetsTakenAt,
// Locked Folder PIN lifecycle, quota enforcement (413), cropped face portrait
// endpoint + edit visibility culling, workflows + logs, storage template
// preview/migration + XMP sidecar move, integrity check + CSV export,
// resumable upload OPTIONS/HEAD/PATCH/sidecar, and custom metadata/heatmap/places.
func TestPhotosImmichParityEndToEnd(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	runCtx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- server.Run(runCtx, server.Config{
			Version:      "v-photos-parity",
			Database:     "sqlite:" + filepath.Join(t.TempDir(), "mavio.db"),
			TranscodeDir: t.TempDir(),
			CacheDir:     t.TempDir(),
			MetadataDir:  t.TempDir(),
			Logger:       slog.New(slog.DiscardHandler),
		}, ln)
	}()
	t.Cleanup(func() {
		stop()
		if err := <-done; err != nil {
			t.Errorf("server.Run: %v", err)
		}
	})

	baseURL := "http://" + ln.Addr().String()
	authClient := authv1connect.NewAuthServiceClient(rpcClient(http.DefaultClient, baseURL))

	var first *authv1.CreateFirstUserResponse
	for range 20 {
		first, err = authClient.CreateFirstUser(ctx, authv1.CreateFirstUserRequest_builder{
			Name: new("alice"), Password: new("alice-secret-123"), Device: device("alice-web"),
		}.Build())
		if err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("CreateFirstUser: %v", err)
	}
	aliceTok := first.GetAccessToken()
	aliceOpt := withToken(aliceTok)
	aliceUserID := first.GetUser().GetId()

	libClient := libraryv1connect.NewLibraryServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	photosDir := t.TempDir()
	photoLib, err := libClient.CreateLibrary(ctx, libraryv1.CreateLibraryRequest_builder{
		Spec: libraryv1.LibrarySpec_builder{
			Name:            new("Family Photos"),
			Kind:            new(libraryv1.LibraryKind_LIBRARY_KIND_PHOTOS),
			Paths:           []string{photosDir},
			ManagedUpload:   new(true),
			OwnerUserId:     new(aliceUserID),
			StorageTemplate: new("{{y}}/{{MM}}/{{filename}}"),
		}.Build(),
	}.Build())
	if err != nil {
		t.Fatalf("CreateLibrary: %v", err)
	}
	libID := photoLib.GetLibrary().GetId()

	assetsClient := photosv1connect.NewPhotoAssetServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	timelineClient := photosv1connect.NewTimelineServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	searchClient := photosv1connect.NewPhotoSearchServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	peopleClient := photosv1connect.NewPhotoPersonServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	tagsClient := photosv1connect.NewPhotoTagServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	workflowsClient := photosv1connect.NewPhotoWorkflowServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	adminClient := photosv1connect.NewPhotoAdminServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))

	// 1. Resumable upload protocol: OPTIONS -> POST partial -> HEAD offset -> PATCH finish -> PUT sidecar.
	optReq, _ := http.NewRequestWithContext(ctx, http.MethodOptions, baseURL+"/photos/upload", nil)
	optResp, err := http.DefaultClient.Do(optReq)
	if err != nil || optResp.StatusCode != http.StatusNoContent {
		t.Fatalf("OPTIONS /photos/upload: status=%v err=%v", optResp, err)
	}
	optResp.Body.Close()

	jpg := makeTestJPEG(t, 400, 300, 42)
	split := len(jpg) / 2
	req1, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/photos/upload", bytes.NewReader(jpg[:split]))
	req1.Header.Set("Authorization", "Bearer "+aliceTok)
	req1.Header.Set("X-Mavio-Library-Id", libID)
	req1.Header.Set("X-Mavio-Filename", "kyoto_temple.jpg")
	req1.Header.Set("Upload-Complete", "?0")
	req1.Header.Set("Upload-Length", fmtInt(len(jpg)))
	resp1, err := http.DefaultClient.Do(req1)
	if err != nil || resp1.StatusCode != http.StatusCreated {
		t.Fatalf("POST partial upload: status=%v err=%v", resp1, err)
	}
	var partial struct {
		UploadID string `json:"uploadId"`
		Offset   int64  `json:"offset"`
	}
	_ = json.NewDecoder(resp1.Body).Decode(&partial)
	resp1.Body.Close()
	if partial.UploadID == "" || partial.Offset != int64(split) {
		t.Fatalf("unexpected partial response: %+v", partial)
	}

	headReq, _ := http.NewRequestWithContext(ctx, http.MethodHead, baseURL+"/photos/upload/"+partial.UploadID, nil)
	headReq.Header.Set("Authorization", "Bearer "+aliceTok)
	headResp, err := http.DefaultClient.Do(headReq)
	if err != nil || headResp.StatusCode != http.StatusNoContent || headResp.Header.Get("Upload-Offset") != fmtInt(split) {
		t.Fatalf("HEAD /photos/upload/{id}: status=%v off=%q err=%v", headResp, headResp.Header.Get("Upload-Offset"), err)
	}
	headResp.Body.Close()

	// Upload optional XMP sidecar for the pending upload before finalizing!
	xmpBytes := []byte(`<?xml version="1.0" encoding="UTF-8"?><x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:description><rdf:Alt><rdf:li xml:lang="x-default">Golden Pavilion</rdf:li></rdf:Alt></dc:description></rdf:Description></rdf:RDF></x:xmpmeta>`)
	scReq, _ := http.NewRequestWithContext(ctx, http.MethodPut, baseURL+"/photos/upload/"+partial.UploadID+"/sidecar", bytes.NewReader(xmpBytes))
	scReq.Header.Set("Authorization", "Bearer "+aliceTok)
	scResp, err := http.DefaultClient.Do(scReq)
	if err != nil || scResp.StatusCode != http.StatusNoContent {
		t.Fatalf("PUT sidecar: status=%v err=%v", scResp, err)
	}
	scResp.Body.Close()

	patchReq, _ := http.NewRequestWithContext(ctx, http.MethodPatch, baseURL+"/photos/upload/"+partial.UploadID, bytes.NewReader(jpg[split:]))
	patchReq.Header.Set("Authorization", "Bearer "+aliceTok)
	patchReq.Header.Set("Upload-Offset", fmtInt(split))
	patchReq.Header.Set("Upload-Complete", "?1")
	patchResp, err := http.DefaultClient.Do(patchReq)
	if err != nil || patchResp.StatusCode != http.StatusCreated {
		var body []byte
		if patchResp != nil {
			body, _ = io.ReadAll(patchResp.Body)
			patchResp.Body.Close()
		}
		t.Fatalf("PATCH finalize upload: status=%v body=%q err=%v", patchResp, string(body), err)
	}
	var fin struct {
		ItemID string `json:"itemId"`
	}
	_ = json.NewDecoder(patchResp.Body).Decode(&fin)
	patchResp.Body.Close()
	if fin.ItemID == "" {
		t.Fatal("expected non-empty itemId from finalized resumable upload")
	}
	itemID := fin.ItemID

	// 2. Hierarchical Tags: Create -> TagAssets -> Search by tag_id -> Cascade Rename -> Untag -> Delete.
	tagRes, err := tagsClient.CreateTag(ctx, photosv1.CreateTagRequest_builder{
		Value: new("Trips/Japan/Kyoto"),
		Color: new("#3b82f6"),
	}.Build())
	if err != nil || tagRes.GetTag().GetValue() != "Trips/Japan/Kyoto" {
		t.Fatalf("CreateTag = %+v, err=%v", tagRes, err)
	}
	tagID := tagRes.GetTag().GetId()
	if _, err := tagsClient.TagAssets(ctx, photosv1.TagAssetsRequest_builder{
		TagId:   new(tagID),
		ItemIds: []string{itemID},
	}.Build()); err != nil {
		t.Fatalf("TagAssets: %v", err)
	}
	tagSearch, err := searchClient.SearchPhotos(ctx, photosv1.SearchPhotosRequest_builder{
		TagId: new(tagID),
	}.Build())
	if err != nil || len(tagSearch.GetAssets()) != 1 || tagSearch.GetAssets()[0].GetItemId() != itemID {
		t.Fatalf("SearchPhotos(tag_id) = %d items, err=%v", len(tagSearch.GetAssets()), err)
	}
	renTag, err := tagsClient.UpdateTag(ctx, photosv1.UpdateTagRequest_builder{
		TagId:    new(tagID),
		SetValue: new(true),
		Value:    new("Osaka"),
	}.Build())
	if err != nil || renTag.GetTag().GetValue() != "Trips/Japan/Osaka" {
		t.Fatalf("UpdateTag(leaf) = %+v, err=%v", renTag, err)
	}
	// Rename ancestor "Trips" -> "Vacation" and confirm cascade onto descendant "Vacation/Japan/Osaka".
	allTags, err := tagsClient.ListTags(ctx, &photosv1.ListTagsRequest{})
	if err != nil {
		t.Fatalf("ListTags: %v", err)
	}
	var rootTagID string
	for _, tg := range allTags.GetTags() {
		if tg.GetValue() == "Trips" {
			rootTagID = tg.GetId()
			break
		}
	}
	if rootTagID == "" {
		t.Fatalf("expected ancestor tag Trips in ListTags, got %d tags", len(allTags.GetTags()))
	}
	if _, err := tagsClient.UpdateTag(ctx, photosv1.UpdateTagRequest_builder{
		TagId:    new(rootTagID),
		SetValue: new(true),
		Value:    new("Vacation"),
	}.Build()); err != nil {
		t.Fatalf("UpdateTag(root cascade): %v", err)
	}
	afterCascade, err := tagsClient.ListTags(ctx, &photosv1.ListTagsRequest{})
	if err != nil {
		t.Fatalf("ListTags(after cascade): %v", err)
	}
	foundCascaded := false
	for _, tg := range afterCascade.GetTags() {
		if tg.GetId() == tagID && tg.GetValue() == "Vacation/Japan/Osaka" {
			foundCascaded = true
		}
	}
	if !foundCascaded {
		t.Fatal("expected descendant tag to cascade-rename to Vacation/Japan/Osaka")
	}

	// 3. ShiftAssetsTakenAt (delta + IANA timezone) + CalendarHeatmap + AssetMetadata + LargeAssets.
	if _, err := assetsClient.ShiftAssetsTakenAt(ctx, photosv1.ShiftAssetsTakenAtRequest_builder{
		ItemIds:      []string{itemID},
		DeltaMinutes: new(int32(60)),
		TimeZone:     new("Asia/Tokyo"),
	}.Build()); err != nil {
		t.Fatalf("ShiftAssetsTakenAt: %v", err)
	}
	detAfterShift, err := assetsClient.GetAssetDetail(ctx, photosv1.GetAssetDetailRequest_builder{ItemId: new(itemID)}.Build())
	if err != nil || detAfterShift.GetAsset().GetLocalOffsetMinutes() != 540 {
		t.Fatalf("GetAssetDetail after shift: offset=%d err=%v", detAfterShift.GetAsset().GetLocalOffsetMinutes(), err)
	}
	heat, err := timelineClient.GetCalendarHeatmap(ctx, &photosv1.GetCalendarHeatmapRequest{})
	if err != nil || len(heat.GetDays()) == 0 {
		t.Fatalf("GetCalendarHeatmap = %d days, err=%v", len(heat.GetDays()), err)
	}
	if _, err := assetsClient.SetAssetMetadata(ctx, photosv1.SetAssetMetadataRequest_builder{
		ItemId:    new(itemID),
		Key:       new("camera_note"),
		ValueJson: new(`{"film":"Portra 400"}`),
	}.Build()); err != nil {
		t.Fatalf("SetAssetMetadata: %v", err)
	}
	metaList, err := assetsClient.ListAssetMetadata(ctx, photosv1.ListAssetMetadataRequest_builder{ItemId: new(itemID)}.Build())
	if err != nil || len(metaList.GetEntries()) != 1 {
		t.Fatalf("ListAssetMetadata = %d entries, err=%v", len(metaList.GetEntries()), err)
	}
	largeRes, err := searchClient.ListLargeAssets(ctx, photosv1.ListLargeAssetsRequest_builder{Limit: new(int32(10))}.Build())
	if err != nil || len(largeRes.GetAssets()) != 1 {
		t.Fatalf("ListLargeAssets = %d, err=%v", len(largeRes.GetAssets()), err)
	}

	// 4. Cropped Face Thumbnail (/photos/media/faces/{id}/thumb) + Face visibility culling after crop!
	faceRes, err := peopleClient.CreateManualFace(ctx, photosv1.CreateManualFaceRequest_builder{
		ItemId: new(itemID),
		X1:     new(float32(0.05)),
		Y1:     new(float32(0.10)),
		X2:     new(float32(0.25)),
		Y2:     new(float32(0.40)),
	}.Build())
	if err != nil || faceRes.GetFace().GetId() == "" {
		t.Fatalf("CreateFace: %v", err)
	}
	faceID := faceRes.GetFace().GetId()
	faceThumbReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/photos/media/faces/"+faceID+"/thumb", nil)
	faceThumbReq.Header.Set("Authorization", "Bearer "+aliceTok)
	faceThumbResp, err := http.DefaultClient.Do(faceThumbReq)
	if err != nil || faceThumbResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /photos/media/faces/{id}/thumb: status=%v err=%v", faceThumbResp, err)
	}
	faceThumbBytes, _ := io.ReadAll(faceThumbResp.Body)
	faceThumbResp.Body.Close()
	if len(faceThumbBytes) < 32 {
		t.Fatalf("expected non-empty cropped face thumbnail, got %d bytes", len(faceThumbBytes))
	}
	// Crop right half of image -> left-side face (x in [0.05..0.25]) must be culled from GetAssetDetail!
	if _, err := assetsClient.SetAssetEdits(ctx, photosv1.SetAssetEditsRequest_builder{
		ItemId: new(itemID),
		Edits: []*photosv1.AssetEdit{
			photosv1.AssetEdit_builder{
				Sequence: new(int32(0)),
				Action:   new(photosv1.PhotoEditAction_PHOTO_EDIT_ACTION_CROP),
				CropX:    new(int32(200)),
				CropY:    new(int32(0)),
				CropW:    new(int32(200)),
				CropH:    new(int32(300)),
			}.Build(),
		},
	}.Build()); err != nil {
		t.Fatalf("SetAssetEdits(crop right half): %v", err)
	}
	detCropped, err := assetsClient.GetAssetDetail(ctx, photosv1.GetAssetDetailRequest_builder{ItemId: new(itemID)}.Build())
	if err != nil || len(detCropped.GetAsset().GetFaces()) != 0 {
		t.Fatalf("expected cropped-out face to be hidden, got %d faces, err=%v", len(detCropped.GetAsset().GetFaces()), err)
	}
	// Download edited ZIP (?edited=1) + GetDownloadInfo.
	dlInfo, err := assetsClient.GetDownloadInfo(ctx, photosv1.GetDownloadInfoRequest_builder{ItemIds: []string{itemID}}.Build())
	if err != nil || len(dlInfo.GetArchives()) != 1 {
		t.Fatalf("GetDownloadInfo = %+v, err=%v", dlInfo, err)
	}
	edZipReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/photos/download/archive?edited=1",
		bytes.NewBufferString(`{"itemIds":["`+itemID+`"]}`))
	edZipReq.Header.Set("Authorization", "Bearer "+aliceTok)
	edZipReq.Header.Set("Content-Type", "application/json")
	edZipResp, err := http.DefaultClient.Do(edZipReq)
	if err != nil || edZipResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /photos/download/archive?edited=1: status=%v err=%v", edZipResp, err)
	}
	edZipResp.Body.Close()

	// 5. Locked Folder PIN lifecycle (Set PIN -> password rejected -> PIN accepted -> Clear PIN).
	if _, err := assetsClient.SetLockedFolderPin(ctx, photosv1.SetLockedFolderPinRequest_builder{
		CurrentPassword: new("alice-secret-123"),
		NewPin:          new("987654"),
	}.Build()); err != nil {
		t.Fatalf("SetLockedFolderPin: %v", err)
	}
	if _, err := assetsClient.UnlockLockedFolder(ctx, photosv1.UnlockLockedFolderRequest_builder{
		Pin: new("alice-secret-123"),
	}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("UnlockLockedFolder with password after PIN set: got err=%v, want PermissionDenied", err)
	}
	if uRes, err := assetsClient.UnlockLockedFolder(ctx, photosv1.UnlockLockedFolderRequest_builder{
		Pin: new("987654"),
	}.Build()); err != nil || uRes.GetLockedToken() == "" {
		t.Fatalf("UnlockLockedFolder with PIN: res=%v err=%v", uRes, err)
	}
	if _, err := assetsClient.SetLockedFolderPin(ctx, photosv1.SetLockedFolderPinRequest_builder{
		CurrentPassword: new("alice-secret-123"),
		ClearPin:        new(true),
	}.Build()); err != nil {
		t.Fatalf("SetLockedFolderPin(clear): %v", err)
	}

	// 6. Workflows: Create -> RunWorkflow -> ListWorkflowLogs -> DeleteWorkflow.
	wfRes, err := workflowsClient.CreateWorkflow(ctx, photosv1.CreateWorkflowRequest_builder{
		Name:        new("Auto Favorite All"),
		Trigger:     new("manual"),
		Enabled:     new(true),
		FiltersJson: new(`{}`),
		ActionsJson: new(`[{"type":"favorite"}]`),
	}.Build())
	if err != nil || wfRes.GetWorkflow().GetId() == "" {
		t.Fatalf("CreateWorkflow: %v", err)
	}
	wfID := wfRes.GetWorkflow().GetId()
	runWf, err := workflowsClient.RunWorkflow(ctx, photosv1.RunWorkflowRequest_builder{
		WorkflowId: new(wfID),
		ItemIds:    []string{itemID},
	}.Build())
	if err != nil || runWf.GetMatched() != 1 {
		t.Fatalf("RunWorkflow = %+v, err=%v", runWf, err)
	}
	wfLogs, err := workflowsClient.ListWorkflowLogs(ctx, photosv1.ListWorkflowLogsRequest_builder{WorkflowId: new(wfID)}.Build())
	if err != nil || len(wfLogs.GetLogs()) == 0 || wfLogs.GetLogs()[0].GetStatus() != "ok" {
		t.Fatalf("ListWorkflowLogs = %+v, err=%v", wfLogs.GetLogs(), err)
	}
	if detFav, err := assetsClient.GetAssetDetail(ctx, photosv1.GetAssetDetailRequest_builder{ItemId: new(itemID)}.Build()); err != nil || !detFav.GetAsset().GetFavorite() {
		t.Fatalf("expected workflow favorite action to mark asset favorite, got fav=%v err=%v", detFav.GetAsset().GetFavorite(), err)
	}

	// 7. Admin Console: PreviewStorageTemplate, Storage Template Migration, Integrity Check + CSV, Quota 413!
	prevTmpl, err := adminClient.PreviewStorageTemplate(ctx, photosv1.PreviewStorageTemplateRequest_builder{
		Template:     new("{{storageLabel}}/{{y}}/{{filename}}"),
		StorageLabel: new("alice-phone"),
	}.Build())
	if err != nil || !strings.HasPrefix(prevTmpl.GetRenderedPath(), "alice-phone/") {
		t.Fatalf("PreviewStorageTemplate = %+v, err=%v", prevTmpl, err)
	}
	// Change template to flat and migrate file on disk.
	if _, err := libClient.UpdateLibrary(ctx, libraryv1.UpdateLibraryRequest_builder{
		Id: new(libID),
		Spec: libraryv1.LibrarySpec_builder{
			Name:            new("Family Photos"),
			Kind:            new(libraryv1.LibraryKind_LIBRARY_KIND_PHOTOS),
			Paths:           []string{photosDir},
			ManagedUpload:   new(true),
			StorageTemplate: new("flat"),
		}.Build(),
	}.Build()); err != nil {
		t.Fatalf("UpdateLibrary(flat): %v", err)
	}
	migRes, err := adminClient.RunStorageTemplateMigration(ctx, photosv1.RunStorageTemplateMigrationRequest_builder{
		LibraryId: new(libID),
		DryRun:    new(false),
	}.Build())
	if err != nil || migRes.GetMoved() != 1 {
		t.Fatalf("RunStorageTemplateMigration = %+v, err=%v", migRes, err)
	}

	// Drop an untracked stray file into photosDir, run Integrity Check, and fetch CSV export.
	if err := os.WriteFile(filepath.Join(photosDir, "stray_orphan.jpg"), makeTestJPEG(t, 64, 64, 9), 0o600); err != nil {
		t.Fatal(err)
	}
	intRes, err := adminClient.RunIntegrityCheck(ctx, photosv1.RunIntegrityCheckRequest_builder{
		LibraryId: new(libID),
	}.Build())
	if err != nil || intRes.GetUntrackedCount() < 1 {
		t.Fatalf("RunIntegrityCheck = %+v, err=%v", intRes, err)
	}
	csvReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/photos/admin/integrity/csv", nil)
	csvReq.Header.Set("Authorization", "Bearer "+aliceTok)
	csvResp, err := http.DefaultClient.Do(csvReq)
	if err != nil || csvResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /photos/admin/integrity/csv: status=%v err=%v", csvResp, err)
	}
	csvBody, _ := io.ReadAll(csvResp.Body)
	csvResp.Body.Close()
	if !strings.Contains(string(csvBody), "stray_orphan.jpg") {
		t.Fatalf("expected stray_orphan.jpg in integrity CSV, got: %s", string(csvBody))
	}

	// Set tiny quota (100 bytes) -> next upload MUST fail with 413 Request Entity Too Large!
	if _, err := adminClient.AdminUpdateUserPhotoQuota(ctx, photosv1.AdminUpdateUserPhotoQuotaRequest_builder{
		UserId:     new(aliceUserID),
		QuotaBytes: new(int64(100)),
	}.Build()); err != nil {
		t.Fatalf("AdminUpdateUserPhotoQuota: %v", err)
	}
	jpg2 := makeTestJPEG(t, 200, 200, 77)
	qReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/photos/upload", bytes.NewReader(jpg2))
	qReq.Header.Set("Authorization", "Bearer "+aliceTok)
	qReq.Header.Set("X-Mavio-Library-Id", libID)
	qReq.Header.Set("X-Mavio-Filename", "over_quota.jpg")
	qResp, err := http.DefaultClient.Do(qReq)
	if err != nil || qResp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("over-quota upload: status=%v err=%v, want 413", qResp, err)
	}
	qResp.Body.Close()
}

// TestPhotosAuditRegressions verifies security and correctness fixes from the
// Round 1 comprehensive audit (P0-01..P0-05, P1-01..P1-08).
func TestPhotosAuditRegressions(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	runCtx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- server.Run(runCtx, server.Config{
			Version:      "v-photos-audit",
			Database:     "sqlite:" + filepath.Join(t.TempDir(), "mavio.db"),
			TranscodeDir: t.TempDir(),
			CacheDir:     t.TempDir(),
			MetadataDir:  t.TempDir(),
			Logger:       slog.New(slog.DiscardHandler),
		}, ln)
	}()
	t.Cleanup(func() {
		stop()
		if err := <-done; err != nil {
			t.Errorf("server.Run: %v", err)
		}
	})

	baseURL := "http://" + ln.Addr().String()
	authClient := authv1connect.NewAuthServiceClient(rpcClient(http.DefaultClient, baseURL))

	var first *authv1.CreateFirstUserResponse
	for range 20 {
		first, err = authClient.CreateFirstUser(ctx, authv1.CreateFirstUserRequest_builder{
			Name: new("alice"), Password: new("alice-secret-123"), Device: device("alice-web"),
		}.Build())
		if err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("CreateFirstUser: %v", err)
	}
	aliceTok := first.GetAccessToken()
	aliceOpt := withToken(aliceTok)
	aliceID := first.GetUser().GetId()

	userClient := userv1connect.NewUserServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	bobCreated, err := userClient.CreateUser(ctx, userv1.CreateUserRequest_builder{
		Name: new("bob"), Password: new("bob-secret-123"),
	}.Build())
	if err != nil {
		t.Fatalf("CreateUser(bob): %v", err)
	}
	bobID := bobCreated.GetUser().GetId()
	bobLogin, err := authClient.Login(ctx, authv1.LoginRequest_builder{
		Name: new("bob"), Password: new("bob-secret-123"), Device: device("bob-web"),
	}.Build())
	if err != nil {
		t.Fatalf("Login(bob): %v", err)
	}
	bobTok := bobLogin.GetAccessToken()
	bobOpt := withToken(bobTok)

	libClient := libraryv1connect.NewLibraryServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	aliceDir := t.TempDir()
	aliceLib, err := libClient.CreateLibrary(ctx, libraryv1.CreateLibraryRequest_builder{
		Spec: libraryv1.LibrarySpec_builder{
			Name:          new("Alice Photos"),
			Kind:          new(libraryv1.LibraryKind_LIBRARY_KIND_PHOTOS),
			Paths:         []string{aliceDir},
			ManagedUpload: new(true),
			OwnerUserId:   new(aliceID),
		}.Build(),
	}.Build())
	if err != nil {
		t.Fatalf("CreateLibrary(alice): %v", err)
	}
	aliceLibID := aliceLib.GetLibrary().GetId()

	bobDir := t.TempDir()
	bobLib, err := libClient.CreateLibrary(ctx, libraryv1.CreateLibraryRequest_builder{
		Spec: libraryv1.LibrarySpec_builder{
			Name:          new("Bob Photos"),
			Kind:          new(libraryv1.LibraryKind_LIBRARY_KIND_PHOTOS),
			Paths:         []string{bobDir},
			ManagedUpload: new(true),
			OwnerUserId:   new(bobID),
		}.Build(),
	}.Build())
	if err != nil {
		t.Fatalf("CreateLibrary(bob): %v", err)
	}
	bobLibID := bobLib.GetLibrary().GetId()

	uploadPhoto := func(tok, libID, name string, data []byte) string {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/photos/upload", bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("X-Mavio-Library-Id", libID)
		req.Header.Set("X-Mavio-Filename", name)
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != http.StatusCreated {
			t.Fatalf("upload %s: status=%v err=%v", name, resp, err)
		}
		var out struct {
			ItemID string `json:"itemId"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		resp.Body.Close()
		if out.ItemID == "" {
			t.Fatalf("upload %s: empty itemId", name)
		}
		return out.ItemID
	}

	aliceAssets := photosv1connect.NewPhotoAssetServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	aliceTimeline := photosv1connect.NewTimelineServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	aliceSearch := photosv1connect.NewPhotoSearchServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	aliceAlbums := photosv1connect.NewPhotoAlbumServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	aliceShares := photosv1connect.NewPhotoShareServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	alicePeople := photosv1connect.NewPhotoPersonServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	aliceTags := photosv1connect.NewPhotoTagServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	aliceWorkflows := photosv1connect.NewPhotoWorkflowServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	aliceAdmin := photosv1connect.NewPhotoAdminServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))

	bobAlbums := photosv1connect.NewPhotoAlbumServiceClient(rpcClient(http.DefaultClient, baseURL, bobOpt))
	bobShares := photosv1connect.NewPhotoShareServiceClient(rpcClient(http.DefaultClient, baseURL, bobOpt))
	bobPeople := photosv1connect.NewPhotoPersonServiceClient(rpcClient(http.DefaultClient, baseURL, bobOpt))

	item1 := uploadPhoto(aliceTok, aliceLibID, "one.jpg", makeTestJPEG(t, 200, 150, 11))
	item2 := uploadPhoto(aliceTok, aliceLibID, "two.jpg", makeTestJPEG(t, 200, 150, 22))
	item3 := uploadPhoto(aliceTok, aliceLibID, "three.jpg", makeTestJPEG(t, 200, 150, 33))
	item4 := uploadPhoto(aliceTok, aliceLibID, "four.jpg", makeTestJPEG(t, 200, 150, 37))
	bobItem := uploadPhoto(bobTok, bobLibID, "bob.jpg", makeTestJPEG(t, 200, 150, 44))

	// P1-01: original_preview_url is populated and serves 200 OK.
	det1, err := aliceAssets.GetAssetDetail(ctx, photosv1.GetAssetDetailRequest_builder{ItemId: new(item1)}.Build())
	if err != nil || !strings.Contains(det1.GetAsset().GetOriginalPreviewUrl(), "/orig_preview") {
		t.Fatalf("OriginalPreviewUrl = %q, err=%v", det1.GetAsset().GetOriginalPreviewUrl(), err)
	}
	opResp, err := http.Get(baseURL + det1.GetAsset().GetOriginalPreviewUrl())
	if err != nil || opResp.StatusCode != http.StatusOK {
		t.Fatalf("GET original_preview_url: status=%v err=%v", opResp, err)
	}
	opResp.Body.Close()

	// P0-02: Locking an asset after creating a SharedLink MUST revoke public media access (403).
	linkRes, err := aliceShares.CreateSharedLink(ctx, photosv1.CreateSharedLinkRequest_builder{
		Kind:        new(photosv1.SharedLinkKind_SHARED_LINK_KIND_SELECTION),
		ItemIds:     []string{item1},
		AllowUpload: new(true),
	}.Build())
	if err != nil {
		t.Fatalf("CreateSharedLink: %v", err)
	}
	slug := linkRes.GetLink().GetSlug()
	pubOK, err := http.Get(baseURL + "/photos/public/" + slug + "/media/" + item1 + "/thumb")
	if err != nil || pubOK.StatusCode != http.StatusOK {
		t.Fatalf("public thumb before lock: status=%v err=%v", pubOK, err)
	}
	pubOK.Body.Close()

	// Move item1 to Locked Folder -> public share media MUST immediately return 403.
	if _, err := aliceAssets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:    []string{item1},
		Visibility: new(photosv1.PhotoVisibility_PHOTO_VISIBILITY_LOCKED),
	}.Build()); err != nil {
		t.Fatalf("lock item1: %v", err)
	}
	pubLocked, err := http.Get(baseURL + "/photos/public/" + slug + "/media/" + item1 + "/thumb")
	if err != nil || pubLocked.StatusCode != http.StatusForbidden {
		t.Fatalf("public thumb after lock: status=%v err=%v, want 403", pubLocked, err)
	}
	pubLocked.Body.Close()

	// P0-02: CopyAssetMeta MUST block copying albums/links onto a Locked target, and MUST copy stack cleanly.
	aAlb, err := aliceAlbums.CreateAlbum(ctx, photosv1.CreateAlbumRequest_builder{
		Name:    new("CopySrc"),
		ItemIds: []string{item2},
	}.Build())
	if err != nil {
		t.Fatalf("CreateAlbum(CopySrc): %v", err)
	}
	_ = aAlb
	if _, err := aliceAssets.CopyAssetMeta(ctx, photosv1.CopyAssetMetaRequest_builder{
		SourceItemId: new(item2),
		TargetItemId: new(item1), // locked!
		CopyAlbums:   new(true),
	}.Build()); err == nil {
		t.Fatal("CopyAssetMeta(copy_albums -> locked target): expected error, got nil")
	}
	// Stack item2 + item3, then CopyAssetMeta(copy_stack=true) onto item4.
	if _, err := aliceAssets.CreateStack(ctx, photosv1.CreateStackRequest_builder{
		ItemIds: []string{item2, item3},
	}.Build()); err != nil {
		t.Fatalf("CreateStack: %v", err)
	}
	if _, err := aliceAssets.CopyAssetMeta(ctx, photosv1.CopyAssetMetaRequest_builder{
		SourceItemId: new(item2),
		TargetItemId: new(item4),
		CopyStack:    new(true),
	}.Build()); err != nil {
		t.Fatalf("CopyAssetMeta(copy_stack): %v", err)
	}
	det4, err := aliceAssets.GetAssetDetail(ctx, photosv1.GetAssetDetailRequest_builder{ItemId: new(item4)}.Build())
	if err != nil || det4.GetAsset().GetStackId() == "" {
		t.Fatalf("expected item4 to inherit stack from item2, got stackId=%q err=%v", det4.GetAsset().GetStackId(), err)
	}

	// P0-01: Guest upload with forged Authorization header MUST still reject Upload-Complete: ?0 (400).
	gReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/photos/public/"+slug+"/upload", bytes.NewReader(makeTestJPEG(t, 64, 64, 5)))
	gReq.Header.Set("Authorization", "Bearer forged-token")
	gReq.Header.Set("X-Mavio-Filename", "guest_chunk.jpg")
	gReq.Header.Set("Upload-Complete", "?0")
	gResp, err := http.DefaultClient.Do(gReq)
	if err != nil || gResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("guest chunked upload: status=%v err=%v, want 400", gResp, err)
	}
	gResp.Body.Close()

	// P0-03: Workflow referencing Bob's private album MUST be rejected; RunWorkflow MUST skip Locked assets.
	bobPriv, err := bobAlbums.CreateAlbum(ctx, photosv1.CreateAlbumRequest_builder{
		Name:     new("Bob Secret"),
		AutoHome: new(false),
	}.Build())
	if err != nil {
		t.Fatalf("Bob CreateAlbum: %v", err)
	}
	if _, err := aliceWorkflows.CreateWorkflow(ctx, photosv1.CreateWorkflowRequest_builder{
		Name:        new("Steal Into Bob Album"),
		Trigger:     new("manual"),
		Enabled:     new(true),
		FiltersJson: new(`{}`),
		ActionsJson: new(`[{"type":"add_to_album","album_id":"` + bobPriv.GetAlbum().GetId() + `"}]`),
	}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("CreateWorkflow cross-tenant album: got err=%v, want PermissionDenied", err)
	}
	wfFav, err := aliceWorkflows.CreateWorkflow(ctx, photosv1.CreateWorkflowRequest_builder{
		Name:        new("Fav Unlocked Only"),
		Trigger:     new("manual"),
		Enabled:     new(true),
		FiltersJson: new(`{}`),
		ActionsJson: new(`[{"type":"set_favorite","value":"true"}]`),
	}.Build())
	if err != nil {
		t.Fatalf("CreateWorkflow(fav): %v", err)
	}
	runFav, err := aliceWorkflows.RunWorkflow(ctx, photosv1.RunWorkflowRequest_builder{
		WorkflowId: new(wfFav.GetWorkflow().GetId()),
		ItemIds:    []string{item1, item2}, // item1 is locked, item2 is timeline
	}.Build())
	if err != nil || runFav.GetMatched() != 1 {
		t.Fatalf("RunWorkflow(locked+timeline): matched=%d err=%v, want 1", runFav.GetMatched(), err)
	}

	// P0-04: Uninvited Bob CANNOT join Alice's ClusterGroup.
	grpRes, err := alicePeople.CreateClusterGroup(ctx, photosv1.CreateClusterGroupRequest_builder{
		Name: new("Family Faces"),
	}.Build())
	if err != nil {
		t.Fatalf("CreateClusterGroup: %v", err)
	}
	if _, err := bobPeople.JoinClusterGroup(ctx, photosv1.JoinClusterGroupRequest_builder{
		GroupId: new(grpRes.GetGroup().GetId()),
	}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("uninvited Bob JoinClusterGroup: got err=%v, want PermissionDenied", err)
	}

	// P1-07: Partner dedicated timeline works even when in_timeline=false.
	if _, err := bobShares.AddPartner(ctx, photosv1.AddPartnerRequest_builder{
		PartnerUserId: new(aliceID),
	}.Build()); err != nil {
		t.Fatalf("Bob AddPartner: %v", err)
	}
	if _, err := aliceShares.UpdatePartner(ctx, photosv1.UpdatePartnerRequest_builder{
		PartnerUserId: new(bobID),
		InTimeline:    new(false),
	}.Build()); err != nil {
		t.Fatalf("Alice UpdatePartner(in_timeline=false): %v", err)
	}
	pBuckets, err := aliceTimeline.GetTimeBuckets(ctx, photosv1.GetTimeBucketsRequest_builder{
		PartnerUserId: new(bobID),
	}.Build())
	if err != nil || len(pBuckets.GetBuckets()) == 0 {
		t.Fatalf("GetTimeBuckets(partner_user_id, in_timeline=false): buckets=%d err=%v", len(pBuckets.GetBuckets()), err)
	}
	pSearch, err := aliceSearch.SearchPhotos(ctx, photosv1.SearchPhotosRequest_builder{
		PartnerUserId: new(bobID),
	}.Build())
	if err != nil || len(pSearch.GetAssets()) != 1 || pSearch.GetAssets()[0].GetItemId() != bobItem {
		t.Fatalf("SearchPhotos(partner_user_id): assets=%d err=%v", len(pSearch.GetAssets()), err)
	}

	// P1-08: Hierarchical tag reparenting + cycle rejection.
	tWork, err := aliceTags.CreateTag(ctx, photosv1.CreateTagRequest_builder{Value: new("Work/Projects/Alpha")}.Build())
	if err != nil {
		t.Fatalf("CreateTag: %v", err)
	}
	reparented, err := aliceTags.UpdateTag(ctx, photosv1.UpdateTagRequest_builder{
		TagId:    new(tWork.GetTag().GetId()),
		SetValue: new(true),
		Value:    new("Archive/Alpha"),
	}.Build())
	if err != nil || reparented.GetTag().GetValue() != "Archive/Alpha" {
		t.Fatalf("UpdateTag(reparent) = %+v, err=%v", reparented, err)
	}
	allT, _ := aliceTags.ListTags(ctx, &photosv1.ListTagsRequest{})
	var archiveID string
	for _, tg := range allT.GetTags() {
		if tg.GetValue() == "Archive" {
			archiveID = tg.GetId()
			break
		}
	}
	if _, err := aliceTags.UpdateTag(ctx, photosv1.UpdateTagRequest_builder{
		TagId:    new(archiveID),
		SetValue: new(true),
		Value:    new("Archive/Alpha/Loop"),
	}.Build()); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("UpdateTag(cycle) = %v, want InvalidArgument", err)
	}

	// P1-05: CSV formula-injection escaping + ResolveIntegrityReport(delete_file) refuses non-untracked report.
	if err := os.WriteFile(filepath.Join(aliceDir, "=SUM(1,2).jpg"), makeTestJPEG(t, 64, 64, 8), 0o600); err != nil {
		t.Fatal(err)
	}
	// Remove a tracked file on disk to produce a missing_file report.
	_ = filepath.WalkDir(aliceDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.Contains(d.Name(), "three") {
			_ = os.Remove(p)
		}
		return nil
	})
	if _, err := aliceAdmin.RunIntegrityCheck(ctx, photosv1.RunIntegrityCheckRequest_builder{
		LibraryId: new(aliceLibID),
	}.Build()); err != nil {
		t.Fatalf("RunIntegrityCheck: %v", err)
	}
	csvReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/photos/admin/integrity/csv", nil)
	csvReq.Header.Set("Authorization", "Bearer "+aliceTok)
	csvResp, err := http.DefaultClient.Do(csvReq)
	if err != nil || csvResp.StatusCode != http.StatusOK {
		t.Fatalf("GET integrity csv: status=%v err=%v", csvResp, err)
	}
	csvBytes, _ := io.ReadAll(csvResp.Body)
	csvResp.Body.Close()
	if strings.Contains(string(csvBytes), ",=SUM(") {
		t.Fatalf("CSV did not sanitize leading '=' formula: %s", string(csvBytes))
	}
	reps, err := aliceAdmin.ListIntegrityReports(ctx, &photosv1.ListIntegrityReportsRequest{})
	if err != nil {
		t.Fatalf("ListIntegrityReports: %v", err)
	}
	checkedMissing := false
	for _, r := range reps.GetReports() {
		if r.GetKind() == "missing" {
			checkedMissing = true
			if _, err := aliceAdmin.ResolveIntegrityReport(ctx, photosv1.ResolveIntegrityReportRequest_builder{
				ReportId: new(r.GetId()),
				Action:   new("delete_file"),
			}.Build()); connect.CodeOf(err) != connect.CodeFailedPrecondition {
				t.Fatalf("ResolveIntegrityReport(delete_file on missing) = %v, want FailedPrecondition", err)
			}
		}
	}
	if !checkedMissing {
		t.Fatal("expected at least one missing integrity report to be checked")
	}

	// R2-P1-01: SharePerson authorization in SearchPhotos & GetTimeBuckets/GetTimeBucket:
	// - Unshared Alice person MUST be rejected (PermissionDenied) even when partner timeline is active.
	// - Explicitly shared Alice person MUST surface readable album photos (and NEVER Alice's private photos).
	bobSearch := photosv1connect.NewPhotoSearchServiceClient(rpcClient(http.DefaultClient, baseURL, bobOpt))
	bobTimeline := photosv1connect.NewTimelineServiceClient(rpcClient(http.DefaultClient, baseURL, bobOpt))
	aliceHomeAlb, err := aliceAlbums.CreateAlbum(ctx, photosv1.CreateAlbumRequest_builder{
		Name:     new("Family Shared Album"),
		AutoHome: new(true),
		ItemIds:  []string{item2},
	}.Build())
	if err != nil {
		t.Fatalf("CreateAlbum(Family Shared Album): %v", err)
	}
	aliceSharedFace, err := alicePeople.CreateManualFace(ctx, photosv1.CreateManualFaceRequest_builder{
		ItemId:        new(item2),
		NewPersonName: new("Shared Kid"),
		X1:            new(float32(0.1)), Y1: new(float32(0.1)), X2: new(float32(0.4)), Y2: new(float32(0.4)),
	}.Build())
	if err != nil {
		t.Fatalf("CreateManualFace(shared): %v", err)
	}
	sharedPersonID := aliceSharedFace.GetFace().GetPersonId()
	// Also tag Alice's unshared private photo item4 with the same person to ensure private photos NEVER leak!
	if _, err := alicePeople.CreateManualFace(ctx, photosv1.CreateManualFaceRequest_builder{
		ItemId:   new(item4),
		PersonId: new(sharedPersonID),
		X1:       new(float32(0.1)), Y1: new(float32(0.1)), X2: new(float32(0.4)), Y2: new(float32(0.4)),
	}.Build()); err != nil {
		t.Fatalf("CreateManualFace(private item4): %v", err)
	}
	// Before SharePerson: Bob MUST get PermissionDenied on SearchPhotos & GetTimeBuckets!
	if _, err := bobSearch.SearchPhotos(ctx, photosv1.SearchPhotosRequest_builder{
		PersonIds:    []string{sharedPersonID},
		WithPartners: new(true),
	}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("Bob SearchPhotos(unshared person): got err=%v, want PermissionDenied", err)
	}
	if _, err := bobTimeline.GetTimeBuckets(ctx, photosv1.GetTimeBucketsRequest_builder{
		PersonId:     new(sharedPersonID),
		WithPartners: new(true),
	}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("Bob GetTimeBuckets(unshared person): got err=%v, want PermissionDenied", err)
	}
	// After Alice shares person with Bob: Bob MUST see item2 (in AutoHome album) and MUST NOT see item4 (private)!
	if _, err := alicePeople.SharePerson(ctx, photosv1.SharePersonRequest_builder{
		PersonId: new(sharedPersonID),
		UserId:   new(bobID),
	}.Build()); err != nil {
		t.Fatalf("SharePerson: %v", err)
	}
	bobSharedSearch, err := bobSearch.SearchPhotos(ctx, photosv1.SearchPhotosRequest_builder{
		PersonIds: []string{sharedPersonID},
	}.Build())
	if err != nil || len(bobSharedSearch.GetAssets()) != 1 || bobSharedSearch.GetAssets()[0].GetItemId() != item2 {
		t.Fatalf("Bob SearchPhotos(shared person) = %d assets (err=%v), want exactly [item2]", len(bobSharedSearch.GetAssets()), err)
	}
	bobSharedBuckets, err := bobTimeline.GetTimeBuckets(ctx, photosv1.GetTimeBucketsRequest_builder{
		PersonId: new(sharedPersonID),
	}.Build())
	if err != nil || len(bobSharedBuckets.GetBuckets()) != 1 || bobSharedBuckets.GetBuckets()[0].GetCount() != 1 {
		t.Fatalf("Bob GetTimeBuckets(shared person) = %+v, err=%v, want 1 bucket with count 1", bobSharedBuckets.GetBuckets(), err)
	}

	// R2-P2-01: Hidden asset (permanently deleted external asset) MUST be excluded from GetAlbum, VerifySharedLink & album ZIP!
	if _, err := aliceAssets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:    []string{item2},
		Visibility: new(photosv1.PhotoVisibility_PHOTO_VISIBILITY_HIDDEN),
	}.Build()); err != nil {
		t.Fatalf("hide item2: %v", err)
	}
	albAfterHide, err := aliceAlbums.GetAlbum(ctx, photosv1.GetAlbumRequest_builder{
		AlbumId: new(aliceHomeAlb.GetAlbum().GetId()),
	}.Build())
	if err != nil || len(albAfterHide.GetAssets()) != 0 {
		t.Fatalf("GetAlbum after hiding item2 = %d assets, err=%v, want 0", len(albAfterHide.GetAssets()), err)
	}
	hideLink, err := aliceShares.CreateSharedLink(ctx, photosv1.CreateSharedLinkRequest_builder{
		Kind:    new(photosv1.SharedLinkKind_SHARED_LINK_KIND_ALBUM),
		AlbumId: new(aliceHomeAlb.GetAlbum().GetId()),
	}.Build())
	if err != nil {
		t.Fatalf("CreateSharedLink(hidden album): %v", err)
	}
	anonShares := photosv1connect.NewPhotoShareServiceClient(rpcClient(http.DefaultClient, baseURL))
	verHidden, err := anonShares.VerifySharedLink(ctx, photosv1.VerifySharedLinkRequest_builder{
		Slug: new(hideLink.GetLink().GetSlug()),
	}.Build())
	if err != nil || len(verHidden.GetAssets()) != 0 {
		t.Fatalf("VerifySharedLink after hiding item2 = %d assets, err=%v, want 0", len(verHidden.GetAssets()), err)
	}
	hideZipReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/photos/download/archive",
		bytes.NewBufferString(`{"albumId":"`+aliceHomeAlb.GetAlbum().GetId()+`"}`))
	hideZipReq.Header.Set("Authorization", "Bearer "+aliceTok)
	hideZipReq.Header.Set("Content-Type", "application/json")
	hideZipResp, err := http.DefaultClient.Do(hideZipReq)
	if err != nil || hideZipResp.StatusCode != http.StatusForbidden {
		t.Fatalf("ZIP archive on album with only Hidden asset: status=%v err=%v, want 403", hideZipResp, err)
	}
	hideZipResp.Body.Close()

	// P0-01: Forged tiny Upload-Length & over-quota PATCH chunk MUST be rejected with 413!
	bigJpg := makeTestJPEG(t, 260, 260, 91)
	// First check Alice's current usage so we set quota just above current usage + half of bigJpg.
	usageRes, err := aliceAssets.GetStorageStats(ctx, &photosv1.GetStorageStatsRequest{})
	if err != nil {
		t.Fatalf("GetStorageStats: %v", err)
	}
	aliceUsed := usageRes.GetPhotoBytes() + usageRes.GetVideoBytes()
	chunkA := len(bigJpg) / 2
	if _, err := aliceAdmin.AdminUpdateUserPhotoQuota(ctx, photosv1.AdminUpdateUserPhotoQuotaRequest_builder{
		UserId:     new(aliceID),
		QuotaBytes: new(aliceUsed + int64(chunkA) + 16),
	}.Build()); err != nil {
		t.Fatalf("AdminUpdateUserPhotoQuota: %v", err)
	}
	// Forged tiny Upload-Length: 10 with full body -> rejected (400 or 413).
	forgeReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/photos/upload", bytes.NewReader(bigJpg))
	forgeReq.Header.Set("Authorization", "Bearer "+aliceTok)
	forgeReq.Header.Set("X-Mavio-Library-Id", aliceLibID)
	forgeReq.Header.Set("X-Mavio-Filename", "forged.jpg")
	forgeReq.Header.Set("Upload-Length", "10")
	forgeResp, err := http.DefaultClient.Do(forgeReq)
	if err != nil || (forgeResp.StatusCode != http.StatusBadRequest && forgeResp.StatusCode != http.StatusRequestEntityTooLarge) {
		t.Fatalf("forged tiny Upload-Length: status=%v err=%v, want 400 or 413", forgeResp, err)
	}
	forgeResp.Body.Close()

	// Chunked upload: chunk 1 fits under quota, PATCH chunk 2 exceeds quota -> MUST return 413!
	c1Req, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/photos/upload", bytes.NewReader(bigJpg[:chunkA]))
	c1Req.Header.Set("Authorization", "Bearer "+aliceTok)
	c1Req.Header.Set("X-Mavio-Library-Id", aliceLibID)
	c1Req.Header.Set("X-Mavio-Filename", "chunk_quota.jpg")
	c1Req.Header.Set("Upload-Complete", "?0")
	c1Resp, err := http.DefaultClient.Do(c1Req)
	if err != nil || c1Resp.StatusCode != http.StatusCreated {
		t.Fatalf("chunk 1 start: status=%v err=%v", c1Resp, err)
	}
	var c1Out struct {
		UploadID string `json:"uploadId"`
	}
	_ = json.NewDecoder(c1Resp.Body).Decode(&c1Out)
	c1Resp.Body.Close()

	c2Req, _ := http.NewRequestWithContext(ctx, http.MethodPatch, baseURL+"/photos/upload/"+c1Out.UploadID, bytes.NewReader(bigJpg[chunkA:]))
	c2Req.Header.Set("Authorization", "Bearer "+aliceTok)
	c2Req.Header.Set("Upload-Offset", fmtInt(chunkA))
	c2Req.Header.Set("Upload-Complete", "?1")
	c2Resp, err := http.DefaultClient.Do(c2Req)
	if err != nil || c2Resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("over-quota PATCH chunk 2: status=%v err=%v, want 413", c2Resp, err)
	}
	c2Resp.Body.Close()
}

// TestPhotosG1ToG15EndToEnd verifies all 15 Immich-parity G-01..G-15 features
// end-to-end: adaptive HLS playlists, manual Live Photo link/unlink, map
// archived/shared/BBox filters, advanced People management (stats, bulk
// reassign/unmerge, bulk update/share/delete), SystemConfig, Queue pause/resume/
// empty + cleanup jobs, Library ExclusionPatterns + path validation, Search
// suggestions & stats, Workflow templates/duplicate/asset.metadata/asset.tagged
// triggers, Derived asset files list/download/delete, and RestoreAllTrash.
func TestPhotosG1ToG15EndToEnd(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	runCtx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- server.Run(runCtx, server.Config{
			Version:      "v-photos-g15",
			Database:     "sqlite:" + filepath.Join(t.TempDir(), "mavio.db"),
			TranscodeDir: t.TempDir(),
			CacheDir:     t.TempDir(),
			MetadataDir:  t.TempDir(),
			Logger:       slog.New(slog.DiscardHandler),
		}, ln)
	}()
	t.Cleanup(func() {
		stop()
		if err := <-done; err != nil {
			t.Errorf("server.Run: %v", err)
		}
	})

	baseURL := "http://" + ln.Addr().String()
	authClient := authv1connect.NewAuthServiceClient(rpcClient(http.DefaultClient, baseURL))

	var first *authv1.CreateFirstUserResponse
	for range 20 {
		first, err = authClient.CreateFirstUser(ctx, authv1.CreateFirstUserRequest_builder{
			Name: new("alice"), Password: new("alice-secret-123"), Device: device("alice-web"),
		}.Build())
		if err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("CreateFirstUser: %v", err)
	}
	aliceTok := first.GetAccessToken()
	aliceOpt := withToken(aliceTok)
	aliceID := first.GetUser().GetId()

	userClient := userv1connect.NewUserServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	bobCreated, err := userClient.CreateUser(ctx, userv1.CreateUserRequest_builder{
		Name: new("bob"), Password: new("bob-secret-123"),
	}.Build())
	if err != nil {
		t.Fatalf("CreateUser(bob): %v", err)
	}
	bobID := bobCreated.GetUser().GetId()

	libClient := libraryv1connect.NewLibraryServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	photosDir := t.TempDir()
	videosDir := t.TempDir()

	// G-10: Library ExclusionPatterns roundtrip + ValidatePhotoLibraryPaths.
	photoLib, err := libClient.CreateLibrary(ctx, libraryv1.CreateLibraryRequest_builder{
		Spec: libraryv1.LibrarySpec_builder{
			Name:              new("Photos"),
			Kind:              new(libraryv1.LibraryKind_LIBRARY_KIND_PHOTOS),
			Paths:             []string{photosDir},
			ManagedUpload:     new(true),
			OwnerUserId:       new(aliceID),
			ExclusionPatterns: []string{"@eaDir", "*.tmp"},
		}.Build(),
	}.Build())
	if err != nil {
		t.Fatalf("CreateLibrary(photos): %v", err)
	}
	if len(photoLib.GetLibrary().GetExclusionPatterns()) != 2 {
		t.Fatalf("ExclusionPatterns = %v, want 2 entries", photoLib.GetLibrary().GetExclusionPatterns())
	}
	videoLib, err := libClient.CreateLibrary(ctx, libraryv1.CreateLibraryRequest_builder{
		Spec: libraryv1.LibrarySpec_builder{
			Name:          new("Home Videos"),
			Kind:          new(libraryv1.LibraryKind_LIBRARY_KIND_HOME_VIDEOS),
			Paths:         []string{videosDir},
			ManagedUpload: new(true),
			OwnerUserId:   new(aliceID),
		}.Build(),
	}.Build())
	if err != nil {
		t.Fatalf("CreateLibrary(videos): %v", err)
	}
	photoLibID := photoLib.GetLibrary().GetId()
	videoLibID := videoLib.GetLibrary().GetId()

	assets := photosv1connect.NewPhotoAssetServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	albums := photosv1connect.NewPhotoAlbumServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	timeline := photosv1connect.NewTimelineServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	search := photosv1connect.NewPhotoSearchServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	people := photosv1connect.NewPhotoPersonServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	tags := photosv1connect.NewPhotoTagServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	workflows := photosv1connect.NewPhotoWorkflowServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	admin := photosv1connect.NewPhotoAdminServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))

	uploadFile := func(libID, name string, data []byte) string {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/photos/upload", bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+aliceTok)
		req.Header.Set("X-Mavio-Library-Id", libID)
		req.Header.Set("X-Mavio-Filename", name)
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != http.StatusCreated {
			var body []byte
			if resp != nil {
				body, _ = io.ReadAll(resp.Body)
				resp.Body.Close()
			}
			t.Fatalf("upload %s: status=%v body=%q err=%v", name, resp, string(body), err)
		}
		var out struct {
			ItemID string `json:"itemId"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		resp.Body.Close()
		return out.ItemID
	}

	p1 := uploadFile(photoLibID, "tokyo_1.jpg", makeTestJPEG(t, 240, 180, 11))
	p2 := uploadFile(photoLibID, "tokyo_2.jpg", makeTestJPEG(t, 240, 180, 22))
	// Minimal MP4 ftyp header for video asset upload.
	fakeMP4 := []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0, 0, 0x02, 0, 'i', 's', 'o', 'm', 'm', 'p', '4', '1'}
	v1 := uploadFile(videoLibID, "clip_1.mp4", fakeMP4)

	// G-01: Video StreamUrl uses adaptive HLS master playlist & returns valid #EXTM3U + variant playlist.
	vDet, err := assets.GetAssetDetail(ctx, photosv1.GetAssetDetailRequest_builder{ItemId: new(v1)}.Build())
	if err != nil || !strings.Contains(vDet.GetAsset().GetStreamUrl(), "/hls/master.m3u8") {
		t.Fatalf("video StreamUrl = %q, err=%v", vDet.GetAsset().GetStreamUrl(), err)
	}
	masterResp, err := http.Get(baseURL + vDet.GetAsset().GetStreamUrl())
	if err != nil || masterResp.StatusCode != http.StatusOK {
		t.Fatalf("GET HLS master.m3u8: status=%v err=%v", masterResp, err)
	}
	masterBody, _ := io.ReadAll(masterResp.Body)
	masterResp.Body.Close()
	if !strings.Contains(string(masterBody), "#EXTM3U") || !strings.Contains(string(masterBody), "index.m3u8") {
		t.Fatalf("unexpected HLS master playlist:\n%s", string(masterBody))
	}
	varURL := strings.Replace(vDet.GetAsset().GetStreamUrl(), "/hls/master.m3u8", "/hls/720p/index.m3u8", 1)
	varResp, err := http.Get(baseURL + varURL)
	if err != nil || varResp.StatusCode != http.StatusOK {
		t.Fatalf("GET HLS 720p/index.m3u8: status=%v err=%v", varResp, err)
	}
	varBody, _ := io.ReadAll(varResp.Body)
	varResp.Body.Close()
	if !strings.Contains(string(varBody), "#EXT-X-PLAYLIST-TYPE:VOD") {
		t.Fatalf("unexpected HLS variant playlist:\n%s", string(varBody))
	}

	// G-02: Manual Live Photo Link & Unlink.
	if _, err := assets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:             []string{p1},
		SetLivePhotoVideoId: new(true),
		LivePhotoVideoId:    new(v1),
	}.Build()); err != nil {
		t.Fatalf("link Live Photo: %v", err)
	}
	p1Det, err := assets.GetAssetDetail(ctx, photosv1.GetAssetDetailRequest_builder{ItemId: new(p1)}.Build())
	if err != nil || p1Det.GetAsset().GetLivePhotoVideoId() != v1 {
		t.Fatalf("linked LivePhotoVideoId = %q, want %q, err=%v", p1Det.GetAsset().GetLivePhotoVideoId(), v1, err)
	}
	v1Linked, err := assets.GetAssetDetail(ctx, photosv1.GetAssetDetailRequest_builder{ItemId: new(v1)}.Build())
	if err != nil || v1Linked.GetAsset().GetVisibility() != photosv1.PhotoVisibility_PHOTO_VISIBILITY_HIDDEN {
		t.Fatalf("linked video visibility = %v, want HIDDEN", v1Linked.GetAsset().GetVisibility())
	}
	// Unlink restores companion video back to TIMELINE.
	if _, err := assets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:             []string{p1},
		SetLivePhotoVideoId: new(true),
		LivePhotoVideoId:    new(""),
	}.Build()); err != nil {
		t.Fatalf("unlink Live Photo: %v", err)
	}
	v1Unlinked, err := assets.GetAssetDetail(ctx, photosv1.GetAssetDetailRequest_builder{ItemId: new(v1)}.Build())
	if err != nil || v1Unlinked.GetAsset().GetVisibility() != photosv1.PhotoVisibility_PHOTO_VISIBILITY_TIMELINE {
		t.Fatalf("unlinked video visibility = %v, want TIMELINE", v1Unlinked.GetAsset().GetVisibility())
	}

	// G-04: Map include_archived + SearchPhotos BBox + G-11 Suggestions & Stats.
	if _, err := assets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:    []string{p1},
		SetCoords:  new(true),
		Latitude:   new(35.6762),
		Longitude:  new(139.6503),
		Visibility: new(photosv1.PhotoVisibility_PHOTO_VISIBILITY_ARCHIVE),
		TimeZone:   new("Asia/Tokyo"),
	}.Build()); err != nil {
		t.Fatalf("UpdateAssets(coords+archive+tz): %v", err)
	}
	mapExcl, err := timeline.GetMapClusters(ctx, photosv1.GetMapClustersRequest_builder{Zoom: new(int32(6))}.Build())
	if err != nil || len(mapExcl.GetClusters()) != 0 {
		t.Fatalf("GetMapClusters(default) = %d, want 0 (archived excluded), err=%v", len(mapExcl.GetClusters()), err)
	}
	mapIncl, err := timeline.GetMapClusters(ctx, photosv1.GetMapClustersRequest_builder{
		Zoom:            new(int32(6)),
		IncludeArchived: new(true),
	}.Build())
	if err != nil || len(mapIncl.GetClusters()) != 1 {
		t.Fatalf("GetMapClusters(include_archived=true) = %d, want 1, err=%v", len(mapIncl.GetClusters()), err)
	}
	// Restore p1 to timeline for BBox & suggestions tests.
	if _, err := assets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:    []string{p1},
		Visibility: new(photosv1.PhotoVisibility_PHOTO_VISIBILITY_TIMELINE),
	}.Build()); err != nil {
		t.Fatalf("unarchive p1: %v", err)
	}
	bboxRes, err := search.SearchPhotos(ctx, photosv1.SearchPhotosRequest_builder{
		HasBbox: new(true),
		West:    new(139.0),
		South:   new(35.0),
		East:    new(140.5),
		North:   new(36.0),
	}.Build())
	if err != nil || len(bboxRes.GetAssets()) != 1 || bboxRes.GetAssets()[0].GetItemId() != p1 {
		t.Fatalf("SearchPhotos(bbox) = %d, err=%v", len(bboxRes.GetAssets()), err)
	}
	sugg, err := search.GetSearchSuggestions(ctx, photosv1.GetSearchSuggestionsRequest_builder{
		Field:  new("city"),
		Prefix: new("Tok"),
	}.Build())
	if err != nil || len(sugg.GetValues()) == 0 {
		t.Fatalf("GetSearchSuggestions(city, Tok) = %v, err=%v", sugg.GetValues(), err)
	}
	stRes, err := search.GetSearchStats(ctx, photosv1.GetSearchStatsRequest_builder{
		Filter: &photosv1.SearchPhotosRequest{},
	}.Build())
	if err != nil || stRes.GetPhotoCount() < 2 || stRes.GetVideoCount() < 1 {
		t.Fatalf("GetSearchStats = %+v, err=%v", stRes, err)
	}

	// G-06: Advanced People Management (GetPersonStats, ReassignFaces, BulkUpdatePeople, BulkSharePeople, DeletePerson/People).
	f1, err := people.CreateManualFace(ctx, photosv1.CreateManualFaceRequest_builder{
		ItemId: new(p1), NewPersonName: new("Kenji"), X1: new(float32(0.1)), Y1: new(float32(0.1)), X2: new(float32(0.4)), Y2: new(float32(0.4)),
	}.Build())
	if err != nil {
		t.Fatalf("CreateManualFace(1): %v", err)
	}
	kenjiID := f1.GetFace().GetPersonId()
	if _, err := people.CreateManualFace(ctx, photosv1.CreateManualFaceRequest_builder{
		ItemId: new(p2), PersonId: new(kenjiID), X1: new(float32(0.2)), Y1: new(float32(0.2)), X2: new(float32(0.5)), Y2: new(float32(0.5)),
	}.Build()); err != nil {
		t.Fatalf("CreateManualFace(2): %v", err)
	}
	pStats, err := people.GetPersonStats(ctx, photosv1.GetPersonStatsRequest_builder{PersonId: new(kenjiID)}.Build())
	if err != nil || pStats.GetPhotoCount() != 2 || pStats.GetTotalCount() != 2 {
		t.Fatalf("GetPersonStats = %+v, err=%v", pStats, err)
	}
	// Bulk unmerge/split p2 from Kenji into a new person "Yuki".
	reas, err := people.ReassignFaces(ctx, photosv1.ReassignFacesRequest_builder{
		SourcePersonId: new(kenjiID),
		ItemIds:        []string{p2},
		NewPersonName:  new("Yuki"),
	}.Build())
	if err != nil || reas.GetReassigned() != 1 || reas.GetPerson().GetId() == "" || reas.GetPerson().GetId() == kenjiID {
		t.Fatalf("ReassignFaces(split) = %+v, err=%v", reas, err)
	}
	yukiID := reas.GetPerson().GetId()
	if upd, err := people.BulkUpdatePeople(ctx, photosv1.BulkUpdatePeopleRequest_builder{
		PersonIds: []string{kenjiID, yukiID},
		SetHidden: new(true),
		Hidden:    new(true),
	}.Build()); err != nil || upd.GetUpdated() != 2 {
		t.Fatalf("BulkUpdatePeople = %+v, err=%v", upd, err)
	}
	if sh, err := people.BulkSharePeople(ctx, photosv1.BulkSharePeopleRequest_builder{
		PersonIds: []string{kenjiID, yukiID},
		UserIds:   []string{bobID},
	}.Build()); err != nil || sh.GetUpdated() != 2 {
		t.Fatalf("BulkSharePeople = %+v, err=%v", sh, err)
	}
	if _, err := people.DeletePerson(ctx, photosv1.DeletePersonRequest_builder{PersonId: new(yukiID)}.Build()); err != nil {
		t.Fatalf("DeletePerson: %v", err)
	}
	if del, err := people.DeletePeople(ctx, photosv1.DeletePeopleRequest_builder{PersonIds: []string{kenjiID}}.Build()); err != nil || del.GetDeleted() != 1 {
		t.Fatalf("DeletePeople = %+v, err=%v", del, err)
	}

	// G-08: PhotoSystemConfig Get + Update roundtrip.
	cfgGet, err := admin.GetPhotoSystemConfig(ctx, &photosv1.GetPhotoSystemConfigRequest{})
	if err != nil || cfgGet.GetConfig().GetTrashRetentionDays() != 30 {
		t.Fatalf("GetPhotoSystemConfig = %+v, err=%v", cfgGet, err)
	}
	cfgUpd, err := admin.UpdatePhotoSystemConfig(ctx, photosv1.UpdatePhotoSystemConfigRequest_builder{
		Config: photosv1.PhotoSystemConfig_builder{
			ThumbnailSize:      new(int32(400)),
			PreviewSize:        new(int32(1920)),
			ImageQuality:       new(int32(88)),
			VideoCodec:         new("h264"),
			VideoCrf:           new(int32(21)),
			VideoMaxResolution: new(int32(1080)),
			TrashRetentionDays: new(int32(45)),
			MapDarkTileUrl:     new("https://tiles.example.test/{z}/{x}/{y}.png"),
		}.Build(),
	}.Build())
	if err != nil || cfgUpd.GetConfig().GetTrashRetentionDays() != 45 || cfgUpd.GetConfig().GetThumbnailSize() != 400 {
		t.Fatalf("UpdatePhotoSystemConfig = %+v, err=%v", cfgUpd, err)
	}

	// G-09: Queue Pause/Resume/Concurrency/Empty + cleanup jobs.
	qList, err := admin.GetPhotoQueues(ctx, &photosv1.GetPhotoQueuesRequest{})
	if err != nil || len(qList.GetQueues()) < 5 {
		t.Fatalf("GetPhotoQueues = %d queues, err=%v", len(qList.GetQueues()), err)
	}
	if _, err := admin.UpdatePhotoQueue(ctx, photosv1.UpdatePhotoQueueRequest_builder{
		Name:        new("thumbnails"),
		SetPaused:   new(true),
		Paused:      new(true),
		Concurrency: new(int32(4)),
	}.Build()); err != nil {
		t.Fatalf("UpdatePhotoQueue(pause): %v", err)
	}
	if _, err := admin.RunPhotoJob(ctx, photosv1.RunPhotoJobRequest_builder{
		JobKind: new("thumbnails"),
	}.Build()); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("RunPhotoJob while paused: got err=%v, want InvalidArgument", err)
	}
	if _, err := admin.UpdatePhotoQueue(ctx, photosv1.UpdatePhotoQueueRequest_builder{
		Name:      new("thumbnails"),
		SetPaused: new(true),
		Paused:    new(false),
	}.Build()); err != nil {
		t.Fatalf("UpdatePhotoQueue(resume): %v", err)
	}
	if _, err := admin.EmptyPhotoQueue(ctx, photosv1.EmptyPhotoQueueRequest_builder{Name: new("thumbnails")}.Build()); err != nil {
		t.Fatalf("EmptyPhotoQueue: %v", err)
	}
	for _, job := range []string{"person_cleanup", "tag_cleanup", "memory_cleanup"} {
		if _, err := admin.RunPhotoJob(ctx, photosv1.RunPhotoJobRequest_builder{JobKind: new(job)}.Build()); err != nil {
			t.Fatalf("RunPhotoJob(%s): %v", job, err)
		}
	}

	// G-10: ValidatePhotoLibraryPaths.
	valRes, err := admin.ValidatePhotoLibraryPaths(ctx, photosv1.ValidatePhotoLibraryPathsRequest_builder{
		Paths:             []string{photosDir, filepath.Join(photosDir, "does-not-exist")},
		ExclusionPatterns: []string{"@eaDir", "["},
	}.Build())
	if err != nil || len(valRes.GetResults()) != 2 || !valRes.GetResults()[0].GetValid() || valRes.GetResults()[1].GetValid() || len(valRes.GetInvalidPatterns()) != 1 {
		t.Fatalf("ValidatePhotoLibraryPaths = %+v, err=%v", valRes, err)
	}

	// G-12: Workflow Templates, DuplicateWorkflow, asset.metadata & asset.tagged event triggers!
	tpls, err := workflows.ListWorkflowTemplates(ctx, &photosv1.ListWorkflowTemplatesRequest{})
	if err != nil || len(tpls.GetTemplates()) < 3 {
		t.Fatalf("ListWorkflowTemplates = %d, err=%v", len(tpls.GetTemplates()), err)
	}
	metaWf, err := workflows.CreateWorkflow(ctx, photosv1.CreateWorkflowRequest_builder{
		Name:        new("Meta Favorite"),
		Trigger:     new("asset.metadata"),
		Enabled:     new(true),
		FiltersJson: new(`{}`),
		ActionsJson: new(`[{"type":"favorite"}]`),
	}.Build())
	if err != nil {
		t.Fatalf("CreateWorkflow(asset.metadata): %v", err)
	}
	dupWf, err := workflows.DuplicateWorkflow(ctx, photosv1.DuplicateWorkflowRequest_builder{
		WorkflowId: new(metaWf.GetWorkflow().GetId()),
	}.Build())
	if err != nil || !strings.Contains(dupWf.GetWorkflow().GetName(), "Copy") {
		t.Fatalf("DuplicateWorkflow = %+v, err=%v", dupWf, err)
	}
	// Updating metadata on p2 fires asset.metadata trigger -> marks p2 favorite!
	if _, err := assets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:     []string{p2},
		Description: new("Triggered metadata edit"),
	}.Build()); err != nil {
		t.Fatalf("UpdateAssets(trigger metadata): %v", err)
	}
	p2Det, err := assets.GetAssetDetail(ctx, photosv1.GetAssetDetailRequest_builder{ItemId: new(p2)}.Build())
	if err != nil || !p2Det.GetAsset().GetFavorite() {
		t.Fatalf("expected asset.metadata workflow to favorite p2, got fav=%v err=%v", p2Det.GetAsset().GetFavorite(), err)
	}
	// Tagging workflow trigger: asset.tagged
	tg, err := tags.CreateTag(ctx, photosv1.CreateTagRequest_builder{Value: new("AutoArchiveTrigger")}.Build())
	if err != nil {
		t.Fatalf("CreateTag: %v", err)
	}
	if _, err := workflows.CreateWorkflow(ctx, photosv1.CreateWorkflowRequest_builder{
		Name:        new("Tag Archive"),
		Trigger:     new("asset.tagged"),
		Enabled:     new(true),
		FiltersJson: new(`{}`),
		ActionsJson: new(`[{"type":"archive"}]`),
	}.Build()); err != nil {
		t.Fatalf("CreateWorkflow(asset.tagged): %v", err)
	}
	if _, err := tags.TagAssets(ctx, photosv1.TagAssetsRequest_builder{
		TagId:   new(tg.GetTag().GetId()),
		ItemIds: []string{p2},
	}.Build()); err != nil {
		t.Fatalf("TagAssets: %v", err)
	}
	p2AfterTag, err := assets.GetAssetDetail(ctx, photosv1.GetAssetDetailRequest_builder{ItemId: new(p2)}.Build())
	if err != nil || p2AfterTag.GetAsset().GetVisibility() != photosv1.PhotoVisibility_PHOTO_VISIBILITY_ARCHIVE {
		t.Fatalf("expected asset.tagged workflow to archive p2, got vis=%v err=%v", p2AfterTag.GetAsset().GetVisibility(), err)
	}

	// G-15: ListAssetFiles, Download derived file, DeleteAssetFile, and RestoreAllTrash.
	filesRes, err := assets.ListAssetFiles(ctx, photosv1.ListAssetFilesRequest_builder{ItemId: new(p1)}.Build())
	if err != nil || len(filesRes.GetFiles()) == 0 {
		t.Fatalf("ListAssetFiles = %+v, err=%v", filesRes, err)
	}
	var thumbFileURL string
	for _, f := range filesRes.GetFiles() {
		if f.GetKind() == "thumb" {
			thumbFileURL = f.GetDownloadUrl()
		}
	}
	if thumbFileURL == "" {
		t.Fatalf("expected thumb derived file in %+v", filesRes.GetFiles())
	}
	fResp, err := http.Get(baseURL + thumbFileURL)
	if err != nil || fResp.StatusCode != http.StatusOK {
		t.Fatalf("GET derived thumb file: status=%v err=%v", fResp, err)
	}
	fResp.Body.Close()
	if _, err := assets.DeleteAssetFile(ctx, photosv1.DeleteAssetFileRequest_builder{
		ItemId: new(p1),
		Kind:   new("thumb"),
	}.Build()); err != nil {
		t.Fatalf("DeleteAssetFile(thumb): %v", err)
	}
	if _, err := assets.TrashAssets(ctx, photosv1.TrashAssetsRequest_builder{ItemIds: []string{p1, p2}}.Build()); err != nil {
		t.Fatalf("TrashAssets: %v", err)
	}
	restAll, err := assets.RestoreAllTrash(ctx, &photosv1.RestoreAllTrashRequest{})
	if err != nil || restAll.GetRestored() != 2 {
		t.Fatalf("RestoreAllTrash = %+v, err=%v, want 2", restAll, err)
	}

	// ========================================================================
	// Round 1 Audit Regression Assertions (P0-01, P0-02, P1-02, P2-01..P2-04)
	// ========================================================================

	// P0-01: Bob as Alice's partner MUST NOT see Alice's archived geotagged photos
	// on GetMapClusters or SearchPhotos even with with_partners=true & include_archived=true!
	bobLogin, err := authClient.Login(ctx, authv1.LoginRequest_builder{
		Name: new("bob"), Password: new("bob-secret-123"), Device: device("bob-web"),
	}.Build())
	if err != nil {
		t.Fatalf("Login(bob): %v", err)
	}
	bobOpt := withToken(bobLogin.GetAccessToken())
	aliceShares := photosv1connect.NewPhotoShareServiceClient(rpcClient(http.DefaultClient, baseURL, aliceOpt))
	bobTimeline := photosv1connect.NewTimelineServiceClient(rpcClient(http.DefaultClient, baseURL, bobOpt))
	bobSearch := photosv1connect.NewPhotoSearchServiceClient(rpcClient(http.DefaultClient, baseURL, bobOpt))
	bobShares := photosv1connect.NewPhotoShareServiceClient(rpcClient(http.DefaultClient, baseURL, bobOpt))
	if _, err := aliceShares.AddPartner(ctx, photosv1.AddPartnerRequest_builder{PartnerUserId: new(bobID)}.Build()); err != nil {
		t.Fatalf("AddPartner: %v", err)
	}
	if _, err := bobShares.UpdatePartner(ctx, photosv1.UpdatePartnerRequest_builder{
		PartnerUserId: new(aliceID),
		InTimeline:    new(true),
	}.Build()); err != nil {
		t.Fatalf("UpdatePartner: %v", err)
	}
	// Archive Alice's geotagged p1.
	if _, err := assets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:    []string{p1},
		Visibility: new(photosv1.PhotoVisibility_PHOTO_VISIBILITY_ARCHIVE),
	}.Build()); err != nil {
		t.Fatalf("archive p1: %v", err)
	}
	bobMap, err := bobTimeline.GetMapClusters(ctx, photosv1.GetMapClustersRequest_builder{
		Zoom:            new(int32(6)),
		WithPartners:    new(true),
		IncludeArchived: new(true),
	}.Build())
	if err != nil || len(bobMap.GetClusters()) != 0 {
		t.Fatalf("P0-01 VIOLATION: Bob saw %d map clusters of Alice's private archived photo (err=%v)", len(bobMap.GetClusters()), err)
	}
	bobBBox, err := bobSearch.SearchPhotos(ctx, photosv1.SearchPhotosRequest_builder{
		HasBbox:         new(true),
		West:            new(139.0),
		South:           new(35.0),
		East:            new(140.5),
		North:           new(36.0),
		WithPartners:    new(true),
		IncludeArchived: new(true),
	}.Build())
	if err != nil || len(bobBBox.GetAssets()) != 0 {
		t.Fatalf("P0-01 VIOLATION: Bob saw %d bbox search assets of Alice's archived photo (err=%v)", len(bobBBox.GetAssets()), err)
	}

	// P0-02 + R2-P0-01 + R2-P0-02: Locked Folder PIN enforcement across Live Photo link,
	// ListAssetFiles, DeleteAssetFile, UpdateAssets unvaulting, and companion visibility cascade.
	if _, err := assets.SetLockedFolderPin(ctx, photosv1.SetLockedFolderPinRequest_builder{
		CurrentPassword: new("alice-secret-123"),
		NewPin:          new("2468"),
	}.Build()); err != nil {
		t.Fatalf("SetLockedFolderPin: %v", err)
	}
	unlockRes, err := assets.UnlockLockedFolder(ctx, photosv1.UnlockLockedFolderRequest_builder{
		Pin: new("2468"),
	}.Build())
	if err != nil || unlockRes.GetLockedToken() == "" {
		t.Fatalf("UnlockLockedFolder: res=%+v err=%v", unlockRes, err)
	}
	vaultTok := unlockRes.GetLockedToken()

	if _, err := assets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:    []string{v1},
		Visibility: new(photosv1.PhotoVisibility_PHOTO_VISIBILITY_LOCKED),
	}.Build()); err != nil {
		t.Fatalf("lock v1: %v", err)
	}
	// R2-P0-01: ListAssetFiles & DeleteAssetFile on a Locked Vault asset without locked_token MUST fail!
	if _, err := assets.ListAssetFiles(ctx, photosv1.ListAssetFilesRequest_builder{
		ItemId: new(v1),
	}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("R2-P0-01 VIOLATION: ListAssetFiles(locked, no token) got err=%v, want PermissionDenied", err)
	}
	if _, err := assets.DeleteAssetFile(ctx, photosv1.DeleteAssetFileRequest_builder{
		ItemId: new(v1),
		Kind:   new("thumb"),
	}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("R2-P0-01 VIOLATION: DeleteAssetFile(locked, no token) got err=%v, want PermissionDenied", err)
	}
	lockedFiles, err := assets.ListAssetFiles(ctx, photosv1.ListAssetFilesRequest_builder{
		ItemId:      new(v1),
		LockedToken: new(vaultTok),
	}.Build())
	if err != nil {
		t.Fatalf("ListAssetFiles(locked, valid token): %v", err)
	}
	for _, f := range lockedFiles.GetFiles() {
		if strings.Contains(f.GetDownloadUrl(), "/signed/") {
			t.Fatalf("R2-P0-01 VIOLATION: locked asset derived file returned /signed/ URL: %q", f.GetDownloadUrl())
		}
	}
	// R2-P0-02: Unvaulting via UpdateAssets without locked_token MUST fail!
	if _, err := assets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:    []string{v1},
		Visibility: new(photosv1.PhotoVisibility_PHOTO_VISIBILITY_TIMELINE),
	}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("R2-P0-02 VIOLATION: unvaulting without locked_token got err=%v, want PermissionDenied", err)
	}
	if _, err := assets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:             []string{p2},
		SetLivePhotoVideoId: new(true),
		LivePhotoVideoId:    new(v1),
	}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("P0-02 VIOLATION: linking locked video without PIN got err=%v, want PermissionDenied", err)
	}
	// Restore v1 to Timeline WITH valid locked_token, link to p2, add p2 to an album, then lock p2 ->
	// companion v1 MUST cascade to LOCKED (403 without token) and p2 MUST be stripped from the album!
	if _, err := assets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:     []string{v1},
		Visibility:  new(photosv1.PhotoVisibility_PHOTO_VISIBILITY_TIMELINE),
		LockedToken: new(vaultTok),
	}.Build()); err != nil {
		t.Fatalf("unlock v1 with locked_token: %v", err)
	}
	if _, err := assets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:             []string{p2},
		SetLivePhotoVideoId: new(true),
		LivePhotoVideoId:    new(v1),
	}.Build()); err != nil {
		t.Fatalf("link v1 to p2: %v", err)
	}
	vaultAlb, err := albums.CreateAlbum(ctx, photosv1.CreateAlbumRequest_builder{
		Name:    new("VaultStripCheck"),
		ItemIds: []string{p2},
	}.Build())
	if err != nil {
		t.Fatalf("CreateAlbum(VaultStripCheck): %v", err)
	}
	if _, err := assets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:    []string{p2},
		Visibility: new(photosv1.PhotoVisibility_PHOTO_VISIBILITY_LOCKED),
	}.Build()); err != nil {
		t.Fatalf("lock live photo p2: %v", err)
	}
	// Companion video v1 MUST now require X-Mavio-Locked-Token (403 without it).
	compReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/photos/media/"+v1+"/original", nil)
	compReq.Header.Set("Authorization", "Bearer "+aliceTok)
	compResp, err := http.DefaultClient.Do(compReq)
	if err != nil || compResp.StatusCode != http.StatusForbidden {
		t.Fatalf("R2-P0-02 VIOLATION: locked Live Photo companion video accessible without PIN: status=%v err=%v, want 403", compResp, err)
	}
	compResp.Body.Close()
	// Album VaultStripCheck MUST have p2 stripped.
	albAfterLock, err := albums.GetAlbum(ctx, photosv1.GetAlbumRequest_builder{
		AlbumId: new(vaultAlb.GetAlbum().GetId()),
	}.Build())
	if err != nil || len(albAfterLock.GetAssets()) != 0 {
		t.Fatalf("R2-P0-02: album still has %d assets after locking p2 (err=%v), want 0", len(albAfterLock.GetAssets()), err)
	}
	// Unvault p2 back to TIMELINE with valid locked_token -> companion v1 MUST cascade back to HIDDEN!
	if _, err := assets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:     []string{p2},
		Visibility:  new(photosv1.PhotoVisibility_PHOTO_VISIBILITY_TIMELINE),
		LockedToken: new(vaultTok),
	}.Build()); err != nil {
		t.Fatalf("unvault live photo p2: %v", err)
	}
	v1AfterUnvault, err := assets.GetAssetDetail(ctx, photosv1.GetAssetDetailRequest_builder{ItemId: new(v1)}.Build())
	if err != nil || v1AfterUnvault.GetAsset().GetVisibility() != photosv1.PhotoVisibility_PHOTO_VISIBILITY_HIDDEN {
		t.Fatalf("R2-P0-02: companion v1 vis after unvault = %v (err=%v), want HIDDEN", v1AfterUnvault.GetAsset().GetVisibility(), err)
	}
	// Unlink v1 from p2, link to archived p1 -> unlinking p1 must restore v1 to ARCHIVE (not public Timeline!).
	if _, err := assets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:             []string{p2},
		SetLivePhotoVideoId: new(true),
		LivePhotoVideoId:    new(""),
	}.Build()); err != nil {
		t.Fatalf("unlink v1 from p2: %v", err)
	}
	if _, err := assets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:             []string{p1},
		SetLivePhotoVideoId: new(true),
		LivePhotoVideoId:    new(v1),
	}.Build()); err != nil {
		t.Fatalf("link v1 to archived p1: %v", err)
	}
	if _, err := assets.UpdateAssets(ctx, photosv1.UpdateAssetsRequest_builder{
		ItemIds:             []string{p1},
		SetLivePhotoVideoId: new(true),
		LivePhotoVideoId:    new(""),
	}.Build()); err != nil {
		t.Fatalf("unlink v1 from archived p1: %v", err)
	}
	v1AfterArchUnlink, err := assets.GetAssetDetail(ctx, photosv1.GetAssetDetailRequest_builder{ItemId: new(v1)}.Build())
	if err != nil || v1AfterArchUnlink.GetAsset().GetVisibility() != photosv1.PhotoVisibility_PHOTO_VISIBILITY_ARCHIVE {
		t.Fatalf("P0-02: unlinking from archived photo gave vis=%v, want ARCHIVE", v1AfterArchUnlink.GetAsset().GetVisibility())
	}

	// P1-02: VideoToneMapping="disabled" normalizes to "none" and FullsizeSize=0 persists as uncapped.
	cfgNorm, err := admin.UpdatePhotoSystemConfig(ctx, photosv1.UpdatePhotoSystemConfigRequest_builder{
		Config: photosv1.PhotoSystemConfig_builder{
			FullsizeSize:       new(int32(0)),
			VideoCodec:         new("hevc"),
			VideoMaxResolution: new(int32(2160)),
			VideoToneMapping:   new("disabled"),
		}.Build(),
	}.Build())
	if err != nil || cfgNorm.GetConfig().GetVideoToneMapping() != "none" || cfgNorm.GetConfig().GetFullsizeSize() != 0 || cfgNorm.GetConfig().GetVideoCodec() != "hevc" {
		t.Fatalf("P1-02 config normalization = %+v, err=%v", cfgNorm.GetConfig(), err)
	}

	// P2-01: RunIntegrityCheck ignores files matching ExclusionPatterns (@eaDir, *.tmp).
	if err := os.MkdirAll(filepath.Join(photosDir, "@eaDir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(photosDir, "@eaDir", "SYNOPHOTO_THUMB.jpg"), []byte("junk"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(photosDir, "scratch.tmp"), []byte("tmp"), 0o600); err != nil {
		t.Fatal(err)
	}
	intRes, err := admin.RunIntegrityCheck(ctx, photosv1.RunIntegrityCheckRequest_builder{
		Kind:      new("untracked"),
		LibraryId: new(photoLibID),
	}.Build())
	if err != nil || intRes.GetUntrackedCount() != 0 {
		t.Fatalf("P2-01: RunIntegrityCheck reported %d untracked files inside excluded @eaDir/*.tmp (err=%v)", intRes.GetUntrackedCount(), err)
	}

	// P2-02: UpdatePhotoQueue and EmptyPhotoQueue reject unknown queue names.
	if _, err := admin.UpdatePhotoQueue(ctx, photosv1.UpdatePhotoQueueRequest_builder{
		Name:      new("not_a_real_queue"),
		SetPaused: new(true),
		Paused:    new(true),
	}.Build()); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("P2-02: UpdatePhotoQueue(unknown) got err=%v, want InvalidArgument", err)
	}
	if _, err := admin.EmptyPhotoQueue(ctx, photosv1.EmptyPhotoQueueRequest_builder{
		Name: new("not_a_real_queue"),
	}.Build()); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("P2-02: EmptyPhotoQueue(unknown) got err=%v, want InvalidArgument", err)
	}

	// P2-03: Deleting a shared person removes dangling photo_person_shares rows (Bob can no longer query it).
	fShare, err := people.CreateManualFace(ctx, photosv1.CreateManualFaceRequest_builder{
		ItemId: new(p2), NewPersonName: new("TempShared"), X1: new(float32(0.1)), Y1: new(float32(0.1)), X2: new(float32(0.3)), Y2: new(float32(0.3)),
	}.Build())
	if err != nil {
		t.Fatalf("CreateManualFace(TempShared): %v", err)
	}
	tempPID := fShare.GetFace().GetPersonId()
	if _, err := people.BulkSharePeople(ctx, photosv1.BulkSharePeopleRequest_builder{
		PersonIds: []string{tempPID},
		UserIds:   []string{bobID},
	}.Build()); err != nil {
		t.Fatalf("BulkSharePeople(TempShared): %v", err)
	}
	if _, err := people.DeletePerson(ctx, photosv1.DeletePersonRequest_builder{PersonId: new(tempPID)}.Build()); err != nil {
		t.Fatalf("DeletePerson(TempShared): %v", err)
	}
	if _, err := bobSearch.SearchPhotos(ctx, photosv1.SearchPhotosRequest_builder{
		PersonIds: []string{tempPID},
	}.Build()); connect.CodeOf(err) != connect.CodeNotFound && connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("P2-03: deleted shared person still authorized for Bob: err=%v, want NotFound or PermissionDenied", err)
	}
}
