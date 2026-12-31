package store_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/store"
)

func TestPhotoRepositories(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()

		alice := core.User{Name: "alice", Kind: core.UserAdmin}
		bob := core.User{Name: "bob", Kind: core.UserMember}
		if err := s.Users().Create(ctx, &alice); err != nil {
			t.Fatalf("create alice: %v", err)
		}
		if err := s.Users().Create(ctx, &bob); err != nil {
			t.Fatalf("create bob: %v", err)
		}

		lib := core.Library{
			Name:            "Family Photos",
			Kind:            core.LibraryPhotos,
			Paths:           []string{"/photos"},
			ManagedUpload:   true,
			OwnerUserID:     &alice.ID,
			StorageTemplate: "{{y}}/{{y}}-{{MM}}/{{filename}}",
		}
		if err := s.Libraries().Create(ctx, &lib); err != nil {
			t.Fatalf("create library: %v", err)
		}
		gotLib, err := s.Libraries().Get(ctx, lib.ID)
		if err != nil || !gotLib.ManagedUpload || gotLib.StorageTemplate != lib.StorageTemplate {
			t.Fatalf("library upload fields mismatch: got = %+v, err = %v", gotLib, err)
		}

		// Create 3 assets across two months (including Tokyo timezone offset +540m).
		id1, id2, id3 := core.NewID(), core.NewID(), core.NewID()
		latTokyo, lonTokyo := 35.6762, 139.6503
		h1 := sha256.Sum256([]byte("photo-1"))
		h2 := sha256.Sum256([]byte("photo-2"))
		h3 := sha256.Sum256([]byte("photo-3"))

		a1 := core.PhotoAsset{
			ItemID: id1, LibraryID: lib.ID, OwnerID: alice.ID,
			MediaType: core.PhotoMediaImage, OriginalFileName: "IMG_0001.HEIC",
			TakenAt: time.Date(2026, 7, 15, 17, 30, 0, 0, time.UTC), LocalOffsetMinutes: 540,
			Width: 4032, Height: 3024, FileSize: 3_500_000,
			ContentHash: h1[:], PHash: 0x8f0f0f0f0f0f0f0f, Thumbhash: []byte{1, 2, 3},
		}
		e1 := core.AssetExif{
			Make: "Apple", Model: "iPhone 16 Pro", LensModel: "Main 24mm",
			Latitude: &latTokyo, Longitude: &lonTokyo, Geohash: "xn76ur",
			Country: "Japan", City: "Tokyo", Description: "Shibuya night walk",
			LivePhotoCID: "CID-001", Tags: []string{"travel", "summer"},
		}
		a2 := core.PhotoAsset{
			ItemID: id2, LibraryID: lib.ID, OwnerID: alice.ID,
			MediaType: core.PhotoMediaImage, OriginalFileName: "IMG_0002.JPG",
			TakenAt: time.Date(2026, 7, 16, 10, 0, 0, 0, time.UTC), LocalOffsetMinutes: 540,
			Width: 4032, Height: 3024, FileSize: 1_200_000,
			ContentHash: h2[:], PHash: 0x0f0f0f0f0f0f0f0e,
		}
		a3 := core.PhotoAsset{
			ItemID: id3, LibraryID: lib.ID, OwnerID: alice.ID,
			MediaType: core.PhotoMediaVideo, OriginalFileName: "VID_0003.MOV",
			TakenAt: time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC), LocalOffsetMinutes: 480,
			Width: 3840, Height: 2160, DurationMs: 12500, FileSize: 42_000_000,
			ContentHash: h3[:],
		}
		if err := s.PhotoAssets().Upsert(ctx, &a1, &e1); err != nil {
			t.Fatalf("upsert a1: %v", err)
		}
		if err := s.PhotoAssets().Upsert(ctx, &a2, &core.AssetExif{City: "Tokyo", Country: "Japan"}); err != nil {
			t.Fatalf("upsert a2: %v", err)
		}
		if err := s.PhotoAssets().Upsert(ctx, &a3, &core.AssetExif{IsHDR: true}); err != nil {
			t.Fatalf("upsert a3: %v", err)
		}

		// Bulk hash check
		found, err := s.PhotoAssets().CheckHashes(ctx, alice.ID, &lib.ID, [][]byte{h1[:], []byte("missing")})
		if err != nil || found[hex.EncodeToString(h1[:])] != id1 || len(found) != 1 {
			t.Fatalf("CheckHashes = %v, err = %v", found, err)
		}

		// Columnar time buckets
		buckets, err := s.PhotoAssets().GetTimeBuckets(ctx, core.TimeBucketQuery{OwnerIDs: []core.ID{alice.ID}}, alice.ID)
		if err != nil || len(buckets) != 2 || buckets[0].Month != 202608 || buckets[0].Count != 1 || buckets[1].Month != 202607 || buckets[1].Count != 2 {
			t.Fatalf("GetTimeBuckets = %+v, err = %v", buckets, err)
		}
		july, err := s.PhotoAssets().GetTimeBucket(ctx, 202607, core.TimeBucketQuery{OwnerIDs: []core.ID{alice.ID}}, alice.ID)
		if err != nil || len(july.ItemIDs) != 2 || july.Cities[0] != "Tokyo" {
			t.Fatalf("GetTimeBucket(202607) = %+v, err = %v", july, err)
		}

		// Map clusters
		clusters, err := s.PhotoAssets().GetMapClusters(ctx, core.MapClusterQuery{
			OwnerIDs: []core.ID{alice.ID}, West: 130, East: 145, South: 30, North: 40, Precision: 4,
		}, alice.ID)
		if err != nil || len(clusters) != 1 || clusters[0].Count != 1 || clusters[0].City != "Tokyo" {
			t.Fatalf("GetMapClusters = %+v, err = %v", clusters, err)
		}

		// Non-destructive edits + stack
		if err := s.PhotoAssets().SetEdits(ctx, id1, []core.AssetEdit{{Sequence: 0, Action: core.PhotoEditRotate, Angle: 90}}); err != nil {
			t.Fatalf("SetEdits: %v", err)
		}
		edits, err := s.PhotoAssets().ListEdits(ctx, id1)
		if err != nil || len(edits) != 1 || edits[0].Angle != 90 {
			t.Fatalf("ListEdits = %+v, err = %v", edits, err)
		}
		st := core.PhotoStack{OwnerID: alice.ID, PrimaryItemID: id1, Kind: core.PhotoStackManual}
		if err := s.PhotoAssets().CreateStack(ctx, &st, []core.ID{id1, id2}); err != nil {
			t.Fatalf("CreateStack: %v", err)
		}
		// WithStacks hides non-primary stack members in timeline.
		bucketsStacked, err := s.PhotoAssets().GetTimeBuckets(ctx, core.TimeBucketQuery{OwnerIDs: []core.ID{alice.ID}, WithStacks: true}, alice.ID)
		if err != nil || len(bucketsStacked) != 2 || bucketsStacked[1].Count != 1 {
			t.Fatalf("GetTimeBuckets(WithStacks) = %+v, err = %v", bucketsStacked, err)
		}

		// Duplicates
		dupID := core.NewID()
		if err := s.PhotoAssets().SetDuplicateGroup(ctx, &dupID, []core.ID{id1, id2}); err != nil {
			t.Fatalf("SetDuplicateGroup: %v", err)
		}
		dups, err := s.PhotoAssets().ListDuplicates(ctx, alice.ID)
		if err != nil || len(dups) != 1 || dups[0].SuggestedKeep == nil || *dups[0].SuggestedKeep != id1 {
			t.Fatalf("ListDuplicates = %+v, err = %v", dups, err)
		}

		// OCR + search
		if err := s.PhotoAssets().ReplaceOcr(ctx, id1, []core.AssetOcr{{X1: 0.1, Y1: 0.1, X2: 0.5, Y2: 0.1, X3: 0.5, Y3: 0.2, X4: 0.1, Y4: 0.2, Text: "Shibuya Crossing 109"}}); err != nil {
			t.Fatalf("ReplaceOcr: %v", err)
		}
		searchPage, err := s.PhotoAssets().Search(ctx, core.PhotoSearchQuery{OwnerIDs: []core.ID{alice.ID}, Query: "crossing"}, alice.ID)
		if err != nil || searchPage.Total != 1 || searchPage.Items[0].Asset.ItemID != id1 {
			t.Fatalf("Search(OCR) = %+v, err = %v", searchPage, err)
		}

		// Albums, members & activities
		album := core.PhotoAlbum{OwnerID: alice.ID, Name: "Japan 2026", AutoHome: true, ActivityEnabled: true}
		if err := s.PhotoAlbums().Create(ctx, &album); err != nil {
			t.Fatalf("Create album: %v", err)
		}
		if n, err := s.PhotoAlbums().AddAssets(ctx, album.ID, alice.ID, []core.ID{id1, id2}); err != nil || n != 2 {
			t.Fatalf("AddAssets = (%d, %v)", n, err)
		}
		if err := s.PhotoAlbums().UpsertMembers(ctx, album.ID, []core.PhotoAlbumMember{{UserID: bob.ID, Role: core.PhotoAlbumRoleEditor}}); err != nil {
			t.Fatalf("UpsertMembers: %v", err)
		}
		bobAlbums, err := s.PhotoAlbums().ListForUser(ctx, bob.ID, nil)
		if err != nil || len(bobAlbums) != 1 || bobAlbums[0].AssetCount != 2 {
			t.Fatalf("ListForUser(bob) = %+v, err = %v", bobAlbums, err)
		}
		act := core.PhotoActivity{AlbumID: album.ID, ItemID: &id1, UserID: bob.ID, Kind: core.PhotoActivityComment, Comment: "Great shot!"}
		if err := s.PhotoAlbums().AddActivity(ctx, &act); err != nil {
			t.Fatalf("AddActivity: %v", err)
		}
		acts, err := s.PhotoAlbums().ListActivities(ctx, album.ID, &id1)
		if err != nil || len(acts) != 1 || acts[0].Comment != "Great shot!" {
			t.Fatalf("ListActivities = %+v, err = %v", acts, err)
		}

		// People & Faces + Merge
		p1 := core.PhotoPerson{OwnerID: alice.ID, Name: "Emma"}
		p2 := core.PhotoPerson{OwnerID: alice.ID, Name: ""}
		if err := s.PhotoPeople().Create(ctx, &p1); err != nil {
			t.Fatalf("create p1: %v", err)
		}
		if err := s.PhotoPeople().Create(ctx, &p2); err != nil {
			t.Fatalf("create p2: %v", err)
		}
		f1 := core.PhotoFace{ItemID: id1, PersonID: &p1.ID, X1: 0.2, Y1: 0.2, X2: 0.4, Y2: 0.5}
		f2 := core.PhotoFace{ItemID: id2, PersonID: &p2.ID, X1: 0.3, Y1: 0.3, X2: 0.5, Y2: 0.6}
		if err := s.PhotoPeople().UpsertFace(ctx, &f1); err != nil {
			t.Fatalf("upsert f1: %v", err)
		}
		if err := s.PhotoPeople().UpsertFace(ctx, &f2); err != nil {
			t.Fatalf("upsert f2: %v", err)
		}
		if err := s.PhotoPeople().Merge(ctx, p1.ID, []core.ID{p2.ID}); err != nil {
			t.Fatalf("merge people: %v", err)
		}
		gotP1, err := s.PhotoPeople().Get(ctx, p1.ID)
		if err != nil || gotP1.AssetCount != 2 {
			t.Fatalf("merged person = %+v, err = %v", gotP1, err)
		}

		// Partner sharing & SharedLink
		if err := s.PhotoShares().UpsertPartner(ctx, &core.PhotoPartner{SharedByID: alice.ID, SharedWithID: bob.ID, InTimeline: true}); err != nil {
			t.Fatalf("UpsertPartner: %v", err)
		}
		partners, err := s.PhotoShares().ListPartners(ctx, bob.ID)
		if err != nil || len(partners) != 1 || !partners[0].InTimeline {
			t.Fatalf("ListPartners = %+v, err = %v", partners, err)
		}
		link := core.SharedLink{OwnerID: alice.ID, TokenHash: "hash123", Slug: "japan-trip", Kind: core.SharedLinkAlbum, AlbumID: &album.ID, AllowDownload: true, ShowExif: false, AllowUpload: true}
		if err := s.PhotoShares().CreateSharedLink(ctx, &link); err != nil {
			t.Fatalf("CreateSharedLink: %v", err)
		}
		if gotLink, err := s.PhotoShares().GetSharedLinkBySlug(ctx, "japan-trip"); err != nil || !gotLink.AllowUpload || gotLink.ShowExif {
			t.Fatalf("GetSharedLinkBySlug = %+v, err = %v", gotLink, err)
		}

		// Memories & Delta Sync + Tombstone
		mem := core.PhotoMemory{OwnerID: alice.ID, Kind: core.PhotoMemoryTrip, Title: "Tokyo Summer", MemoryDate: a1.TakenAt, ItemIDs: []core.ID{id1, id2}}
		if err := s.PhotoMemories().Create(ctx, &mem); err != nil {
			t.Fatalf("Create memory: %v", err)
		}
		deltas, err := s.PhotoSync().ListDelta(ctx, alice.ID, nil, map[core.PhotoSyncEntity]int64{}, 100)
		if err != nil || len(deltas) == 0 {
			t.Fatalf("ListDelta = %d, err = %v", len(deltas), err)
		}
		if err := s.PhotoAssets().Delete(ctx, id3); err != nil {
			t.Fatalf("Delete id3: %v", err)
		}
		deltas2, err := s.PhotoSync().ListDelta(ctx, alice.ID, nil, map[core.PhotoSyncEntity]int64{core.PhotoSyncAssets: a3.UpdateSeq}, 100)
		foundTombstone := false
		for _, d := range deltas2 {
			if d.Deleted && d.Entity == core.PhotoSyncAssets && d.EntityID == id3.String() {
				foundTombstone = true
			}
		}
		if err != nil || !foundTombstone {
			t.Fatalf("expected tombstone for deleted asset id3, got %+v, err = %v", deltas2, err)
		}

		// P0-2: UpdatePartnerTimeline must NOT create a missing partner share.
		if _, err := s.PhotoShares().UpdatePartnerTimeline(ctx, bob.ID, alice.ID, true); !errors.Is(err, core.ErrNotFound) {
			t.Fatalf("UpdatePartnerTimeline(missing) = %v, want ErrNotFound", err)
		}

		// P0-3: Locked & trashed assets must never leak into partner or unencrypted timeline delta.
		lockedID := core.NewID()
		trashedID := core.NewID()
		now := time.Now().UTC()
		if err := s.PhotoAssets().Upsert(ctx, &core.PhotoAsset{
			ItemID: lockedID, LibraryID: lib.ID, OwnerID: alice.ID,
			MediaType: core.PhotoMediaImage, OriginalFileName: "secret.jpg",
			TakenAt: now, Visibility: core.PhotoVisibilityLocked,
		}, &core.AssetExif{City: "东京", Description: "私密照片"}); err != nil {
			t.Fatalf("upsert locked: %v", err)
		}
		if err := s.PhotoAssets().Upsert(ctx, &core.PhotoAsset{
			ItemID: trashedID, LibraryID: lib.ID, OwnerID: alice.ID,
			MediaType: core.PhotoMediaImage, OriginalFileName: "trash.jpg",
			TakenAt: now, Visibility: core.PhotoVisibilityTimeline, TrashedAt: &now,
		}, nil); err != nil {
			t.Fatalf("upsert trashed: %v", err)
		}
		partnerDeltas, err := s.PhotoSync().ListDelta(ctx, bob.ID, []core.ID{alice.ID}, map[core.PhotoSyncEntity]int64{}, 500)
		if err != nil {
			t.Fatalf("ListDelta(partner): %v", err)
		}
		for _, d := range partnerDeltas {
			if d.EntityID == lockedID.String() || d.EntityID == trashedID.String() {
				t.Fatalf("partner delta leaked restricted asset %s", d.EntityID)
			}
		}
		ownDeltas, err := s.PhotoSync().ListDelta(ctx, alice.ID, nil, map[core.PhotoSyncEntity]int64{}, 500)
		if err != nil {
			t.Fatalf("ListDelta(own): %v", err)
		}
		for _, d := range ownDeltas {
			if d.EntityID == lockedID.String() {
				t.Fatalf("own plain timeline delta leaked locked asset %s", d.EntityID)
			}
		}

		// P0-3: >520 tombstones must NOT stall delta sync.
		var delIDs []core.ID
		var lastSeq int64
		for i := range 520 {
			tid := core.NewID()
			a := core.PhotoAsset{
				ItemID: tid, LibraryID: lib.ID, OwnerID: alice.ID,
				MediaType: core.PhotoMediaImage, OriginalFileName: "bulk.jpg",
				TakenAt: now.Add(time.Duration(i) * time.Second),
			}
			if err := s.PhotoAssets().Upsert(ctx, &a, nil); err != nil {
				t.Fatalf("upsert bulk %d: %v", i, err)
			}
			delIDs = append(delIDs, tid)
		}
		if err := s.PhotoAssets().Delete(ctx, delIDs[:510]...); err != nil {
			t.Fatalf("delete first 510: %v", err)
		}
		page1, err := s.PhotoSync().ListDelta(ctx, alice.ID, nil, map[core.PhotoSyncEntity]int64{}, 500)
		if err != nil {
			t.Fatalf("delta page1: %v", err)
		}
		for _, ev := range page1 {
			if ev.Seq > lastSeq {
				lastSeq = ev.Seq
			}
		}
		if err := s.PhotoAssets().Delete(ctx, delIDs[510:]...); err != nil {
			t.Fatalf("delete final 10: %v", err)
		}
		page2, err := s.PhotoSync().ListDelta(ctx, alice.ID, nil, map[core.PhotoSyncEntity]int64{core.PhotoSyncAssets: lastSeq}, 500)
		if err != nil {
			t.Fatalf("delta page2: %v", err)
		}
		tombCount := 0
		for _, ev := range page2 {
			if ev.Deleted && ev.Entity == core.PhotoSyncAssets {
				tombCount++
			}
		}
		if tombCount < 10 {
			t.Fatalf("expected >=10 tombstones after cursor %d, got %d", lastSeq, tombCount)
		}

		// P1-2: Pinyin search matches Chinese city/description.
		cnID := core.NewID()
		if err := s.PhotoAssets().Upsert(ctx, &core.PhotoAsset{
			ItemID: cnID, LibraryID: lib.ID, OwnerID: alice.ID,
			MediaType: core.PhotoMediaImage, OriginalFileName: "cn.jpg",
			TakenAt: now,
		}, &core.AssetExif{City: "东京", Country: "日本", Description: "涩谷夜景"}); err != nil {
			t.Fatalf("upsert cn: %v", err)
		}
		pyPage, err := s.PhotoAssets().Search(ctx, core.PhotoSearchQuery{OwnerIDs: []core.ID{alice.ID}, Query: "dongjing"}, alice.ID)
		if err != nil || pyPage.Total != 1 || pyPage.Items[0].Asset.ItemID != cnID {
			t.Fatalf("Pinyin search(dongjing) = %+v, err = %v", pyPage, err)
		}

		// P0-1: Items().Query with UserID excludes locked/trashed photos and other users' OwnerUserID libraries.
		lockedItem := core.Item{ID: lockedID, LibraryID: lib.ID, Kind: core.KindPhoto, Name: "secret"}
		visItem := core.Item{ID: id1, LibraryID: lib.ID, Kind: core.KindPhoto, Name: "public"}
		if err := s.Items().Upsert(ctx, lockedItem, visItem); err != nil {
			t.Fatalf("upsert items: %v", err)
		}
		aliceItems, err := s.Items().Query(ctx, core.ItemQuery{LibraryIDs: []core.ID{lib.ID}, UserID: alice.ID})
		if err != nil || aliceItems.Total != 1 || aliceItems.Items[0].ID != id1 {
			t.Fatalf("Items().Query(alice) = %+v, err = %v (locked item leaked!)", aliceItems, err)
		}
		bobItems, err := s.Items().Query(ctx, core.ItemQuery{LibraryIDs: []core.ID{lib.ID}, UserID: bob.ID})
		if err != nil || bobItems.Total != 0 {
			t.Fatalf("Items().Query(bob on alice personal lib) = %+v, err = %v", bobItems, err)
		}

		// R2-P0-1: ListFacesForPerson & PhotoPeople.Get MUST exclude locked/trashed faces.
		secretPerson := core.PhotoPerson{OwnerID: alice.ID, Name: "VaultPerson"}
		if err := s.PhotoPeople().Create(ctx, &secretPerson); err != nil {
			t.Fatalf("Create secretPerson: %v", err)
		}
		lockedFace := core.PhotoFace{ItemID: lockedID, PersonID: &secretPerson.ID, X1: 0.1, Y1: 0.1, X2: 0.5, Y2: 0.5}
		if err := s.PhotoPeople().UpsertFace(ctx, &lockedFace); err != nil {
			t.Fatalf("UpsertFace(locked): %v", err)
		}
		if visibleFaces, err := s.PhotoPeople().ListFacesForPerson(ctx, secretPerson.ID); err != nil || len(visibleFaces) != 0 {
			t.Fatalf("ListFacesForPerson leaked locked face: %+v, err=%v", visibleFaces, err)
		}
		if gotP, err := s.PhotoPeople().Get(ctx, secretPerson.ID); err != nil || gotP.AssetCount != 0 {
			t.Fatalf("PhotoPeople.Get leaked locked face count: %+v, err=%v", gotP, err)
		}

		// R2-P2-2: StorageStats SQL GROUP BY includes Archive, Locked, Trashed & Hidden Live Photo companion bytes.
		hiddenVidID := core.NewID()
		if err := s.PhotoAssets().Upsert(ctx, &core.PhotoAsset{
			ItemID: hiddenVidID, LibraryID: lib.ID, OwnerID: alice.ID,
			MediaType: core.PhotoMediaVideo, OriginalFileName: "live.mov",
			TakenAt: now, FileSize: 98765, Visibility: core.PhotoVisibilityHidden,
		}, nil); err != nil {
			t.Fatalf("upsert hidden live video: %v", err)
		}
		stStats, err := s.PhotoAssets().StorageStats(ctx, []core.ID{alice.ID})
		if err != nil || stStats.VideoCount < 1 || stStats.VideoBytes < 98765 {
			t.Fatalf("StorageStats = %+v, err=%v (missing hidden Live Photo video bytes)", stStats, err)
		}

		// R2-P2-2: GetMapClusters antimeridian bbox (West=170°, East=-170°) & SQL-pushed GetSearchFilters.
		fijiLat, fijiLon := -16.8, 179.9
		fijiID := core.NewID()
		if err := s.PhotoAssets().Upsert(ctx, &core.PhotoAsset{
			ItemID: fijiID, LibraryID: lib.ID, OwnerID: alice.ID,
			MediaType: core.PhotoMediaImage, OriginalFileName: "fiji.jpg",
			TakenAt: now,
		}, &core.AssetExif{Latitude: &fijiLat, Longitude: &fijiLon, Geohash: "ru000000", Country: "Fiji", City: "Taveuni", Make: "Leica"}); err != nil {
			t.Fatalf("upsert fiji: %v", err)
		}
		amClusters, err := s.PhotoAssets().GetMapClusters(ctx, core.MapClusterQuery{
			OwnerIDs: []core.ID{alice.ID}, West: 170, East: -170, South: -20, North: -10, Precision: 4,
		}, alice.ID)
		if err != nil || len(amClusters) != 1 || amClusters[0].CoverItemID != fijiID {
			t.Fatalf("GetMapClusters(antimeridian) = %+v, err=%v", amClusters, err)
		}
		filters, err := s.PhotoAssets().GetSearchFilters(ctx, []core.ID{alice.ID}, nil)
		if err != nil || !slices.Contains(filters.Makes, "Leica") || !slices.Contains(filters.Cities, "Taveuni") {
			t.Fatalf("GetSearchFilters(SQL) = %+v, err=%v", filters, err)
		}

		// V2: Hierarchical Tags + descendant rename cascade + TagID search
		leaf, err := s.PhotoTags().UpsertByValue(ctx, alice.ID, "Travel/Japan/Tokyo", "#3b82f6")
		if err != nil || leaf.Value != "Travel/Japan/Tokyo" || leaf.ParentID == nil {
			t.Fatalf("UpsertByValue = %+v, err = %v", leaf, err)
		}
		allTags, err := s.PhotoTags().List(ctx, alice.ID)
		if err != nil || len(allTags) != 3 {
			t.Fatalf("List tags = %+v, err = %v", allTags, err)
		}
		if n, err := s.PhotoTags().TagAssets(ctx, leaf.ID, []core.ID{id1}); err != nil || n != 1 {
			t.Fatalf("TagAssets = (%d, %v)", n, err)
		}
		// Searching by root tag "Travel" includes descendant "Travel/Japan/Tokyo".
		rootTag := allTags[0] // "Travel" (sorted asc)
		tagPage, err := s.PhotoAssets().Search(ctx, core.PhotoSearchQuery{
			OwnerIDs: []core.ID{alice.ID}, TagID: &rootTag.ID,
		}, alice.ID)
		if err != nil || tagPage.Total != 1 || tagPage.Items[0].Asset.ItemID != id1 {
			t.Fatalf("Search(TagID root) = %+v, err = %v", tagPage, err)
		}
		// Rename "Travel" -> "Trips" cascades to "Trips/Japan/Tokyo".
		rootTag.Name = "Trips"
		if err := s.PhotoTags().Update(ctx, &rootTag); err != nil {
			t.Fatalf("Update root tag: %v", err)
		}
		gotLeaf, err := s.PhotoTags().Get(ctx, leaf.ID)
		if err != nil || gotLeaf.Value != "Trips/Japan/Tokyo" {
			t.Fatalf("descendant cascade rename failed: got = %+v, err = %v", gotLeaf, err)
		}

		// V2: Places & CalendarHeatmap
		places, err := s.PhotoAssets().ListPlaces(ctx, []core.ID{alice.ID}, nil)
		if err != nil || len(places) < 2 {
			t.Fatalf("ListPlaces = %+v, err = %v", places, err)
		}
		heatmap, err := s.PhotoAssets().CalendarHeatmap(ctx, alice.ID, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
		if err != nil || len(heatmap) == 0 {
			t.Fatalf("CalendarHeatmap = %+v, err = %v", heatmap, err)
		}

		// V2: Stack List + RemoveAssetFromStack dissolves 2-item stack
		stacks, err := s.PhotoAssets().ListStacks(ctx, alice.ID)
		if err != nil || len(stacks) != 1 || stacks[0].AssetCount != 2 {
			t.Fatalf("ListStacks = %+v, err = %v", stacks, err)
		}
		if err := s.PhotoAssets().RemoveAssetFromStack(ctx, st.ID, id2); err != nil {
			t.Fatalf("RemoveAssetFromStack: %v", err)
		}
		stacksAfter, err := s.PhotoAssets().ListStacks(ctx, alice.ID)
		if err != nil || len(stacksAfter) != 0 {
			t.Fatalf("expected singleton stack dissolved, got = %+v, err = %v", stacksAfter, err)
		}

		// V2: DismissDuplicateGroup removes group from ListDuplicates
		if err := s.PhotoAssets().DismissDuplicateGroup(ctx, alice.ID, dupID); err != nil {
			t.Fatalf("DismissDuplicateGroup: %v", err)
		}
		dupsAfter, err := s.PhotoAssets().ListDuplicates(ctx, alice.ID)
		if err != nil || len(dupsAfter) != 0 {
			t.Fatalf("ListDuplicates after dismiss = %+v, err = %v", dupsAfter, err)
		}

		// V2: Arbitrary KV metadata + Search OrderBy/NotInAlbum/WithoutLocation/MinFileSize
		if err := s.PhotoAssets().SetMetadata(ctx, &core.PhotoAssetMetadata{ItemID: id1, Key: "client.star", ValueJSON: `{"score":5}`}); err != nil {
			t.Fatalf("SetMetadata: %v", err)
		}
		mds, err := s.PhotoAssets().ListMetadata(ctx, id1)
		if err != nil || len(mds) != 1 || mds[0].Key != "client.star" {
			t.Fatalf("ListMetadata = %+v, err = %v", mds, err)
		}
		largePage, err := s.PhotoAssets().Search(ctx, core.PhotoSearchQuery{
			OwnerIDs: []core.ID{alice.ID}, MinFileSize: 2_000_000, OrderBy: "file_size",
		}, alice.ID)
		if err != nil || largePage.Total != 1 || largePage.Items[0].Asset.ItemID != id1 {
			t.Fatalf("Search(MinFileSize) = %+v, err = %v", largePage, err)
		}

		// V2: PhotoExtras (upload session, user settings, workflows, integrity, moves, person share, cluster group)
		upSess := core.PhotoUploadSession{
			ID: "up-1", UserID: alice.ID, LibraryID: lib.ID, TempPath: "/tmp/up1",
			Filename: "test.jpg", ExpectedSHA256: "abc123", ExpectedLength: 1024, Offset: 512,
		}
		if err := s.PhotoExtras().PutUploadSession(ctx, &upSess); err != nil {
			t.Fatalf("PutUploadSession: %v", err)
		}
		if gotUp, err := s.PhotoExtras().FindUploadSession(ctx, alice.ID, "abc123", ""); err != nil || gotUp == nil || gotUp.Offset != 512 {
			t.Fatalf("FindUploadSession = %+v, err = %v", gotUp, err)
		}
		us, err := s.PhotoExtras().GetUserSettings(ctx, alice.ID)
		if err != nil || !us.MemoriesEnabled || us.ArchiveSplitMB != 4096 {
			t.Fatalf("default GetUserSettings = %+v, err = %v", us, err)
		}
		us.QuotaBytes = 10_000_000_000
		us.StorageLabel = "alice-cam"
		if err := s.PhotoExtras().PutUserSettings(ctx, &us); err != nil {
			t.Fatalf("PutUserSettings: %v", err)
		}
		if gotUS, err := s.PhotoExtras().GetUserSettings(ctx, alice.ID); err != nil || gotUS.QuotaBytes != 10_000_000_000 || gotUS.StorageLabel != "alice-cam" {
			t.Fatalf("GetUserSettings after put = %+v, err = %v", gotUS, err)
		}
		wf := core.PhotoWorkflow{OwnerID: alice.ID, Name: "Auto-tag Sony", Enabled: true, Trigger: "asset_create", FiltersJSON: `{"make":"Sony"}`, ActionsJSON: `[{"type":"add_tag","value":"Sony"}]`}
		if err := s.PhotoExtras().CreateWorkflow(ctx, &wf); err != nil {
			t.Fatalf("CreateWorkflow: %v", err)
		}
		if err := s.PhotoExtras().AddWorkflowLog(ctx, &core.PhotoWorkflowLog{WorkflowID: wf.ID, ItemID: id1, Status: "ok", Message: "tagged"}); err != nil {
			t.Fatalf("AddWorkflowLog: %v", err)
		}
		if logs, err := s.PhotoExtras().ListWorkflowLogs(ctx, wf.ID, 10); err != nil || len(logs) != 1 {
			t.Fatalf("ListWorkflowLogs = %+v, err = %v", logs, err)
		}
		if err := s.PhotoExtras().ReplaceIntegrityReports(ctx, "untracked", []core.PhotoIntegrityReport{{Kind: "untracked", LibraryID: lib.ID, Path: "/photos/stray.jpg", FileSize: 123}}); err != nil {
			t.Fatalf("ReplaceIntegrityReports: %v", err)
		}
		if reps, total, err := s.PhotoExtras().ListIntegrityReports(ctx, "untracked", false, 10, 0); err != nil || total != 1 || len(reps) != 1 {
			t.Fatalf("ListIntegrityReports = (%d, %v, %v)", total, reps, err)
		}
		if err := s.PhotoExtras().RecordStorageMove(ctx, &core.PhotoStorageMove{ItemID: id1, OldPath: "/a", NewPath: "/b", Status: "done"}); err != nil {
			t.Fatalf("RecordStorageMove: %v", err)
		}
		if err := s.PhotoExtras().SharePerson(ctx, p1.ID, bob.ID); err != nil {
			t.Fatalf("SharePerson: %v", err)
		}
		if sharedPeople, err := s.PhotoExtras().ListSharedPeopleForUser(ctx, bob.ID); err != nil || !slices.Contains(sharedPeople, p1.ID) {
			t.Fatalf("ListSharedPeopleForUser = %+v, err = %v", sharedPeople, err)
		}
		cg := core.PhotoClusterGroup{Name: "Family", OwnerID: alice.ID}
		if err := s.PhotoExtras().CreateClusterGroup(ctx, &cg); err != nil {
			t.Fatalf("CreateClusterGroup: %v", err)
		}
		if err := s.PhotoExtras().UpsertClusterGroupMember(ctx, &core.PhotoClusterGroupMember{GroupID: cg.ID, UserID: bob.ID, Status: "active"}); err != nil {
			t.Fatalf("UpsertClusterGroupMember: %v", err)
		}
		if groups, mems, err := s.PhotoExtras().ListClusterGroups(ctx, bob.ID); err != nil || len(groups) != 1 || len(mems[cg.ID]) != 2 {
			t.Fatalf("ListClusterGroups = (%+v, %+v, %v)", groups, mems, err)
		}

		// V2: Full 14-entity ListDelta includes tags, metadata, faces, exif, ocr, edits, album_assets, partners.
		fullDeltas, err := s.PhotoSync().ListDelta(ctx, alice.ID, nil, map[core.PhotoSyncEntity]int64{}, 2000)
		if err != nil {
			t.Fatalf("ListDelta(full): %v", err)
		}
		seenEnt := make(map[core.PhotoSyncEntity]bool)
		for _, ev := range fullDeltas {
			seenEnt[ev.Entity] = true
		}
		for _, wantEnt := range []core.PhotoSyncEntity{
			core.PhotoSyncAssets, core.PhotoSyncExif, core.PhotoSyncEdits,
			core.PhotoSyncAlbums, core.PhotoSyncAlbumAssets, core.PhotoSyncAlbumMembers,
			core.PhotoSyncPartners, core.PhotoSyncPeople, core.PhotoSyncFaces,
			core.PhotoSyncMemories, core.PhotoSyncOcr, core.PhotoSyncTags, core.PhotoSyncMetadata,
		} {
			if !seenEnt[wantEnt] {
				t.Fatalf("ListDelta missing entity %q (seen=%v)", wantEnt, seenEnt)
			}
		}
	})
}
