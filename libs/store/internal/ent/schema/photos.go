package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/mavioai/mavio/libs/core"
)

// PhotoAsset holds the 1:1 photo/home-video domain extension of an Item.
type PhotoAsset struct{ ent.Schema }

// Annotations of PhotoAsset.
func (PhotoAsset) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_assets"}}
}

// Fields of PhotoAsset.
func (PhotoAsset) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", core.ID{}).Unique().Immutable().StorageKey("item_id"),
		field.UUID("library_id", core.ID{}),
		field.UUID("owner_id", core.ID{}),
		field.String("media_type").Default(string(core.PhotoMediaImage)),
		field.String("original_file_name").Default(""),
		field.Time("taken_at"),
		field.Int("local_offset_minutes").Default(0),
		field.Int("local_taken_date").Default(0),
		field.Int("taken_month").Default(0),
		field.Int("width").Default(0),
		field.Int("height").Default(0),
		field.Float("aspect_ratio").Default(1.0),
		field.Int("duration_ms").Default(0),
		field.Int64("file_size").Default(0),
		field.Bytes("content_hash").Optional(),
		field.Int64("phash").Default(0),
		field.Bytes("thumbhash").Optional(),
		field.JSON("palette", []string{}).Optional(),
		field.String("visibility").Default(string(core.PhotoVisibilityTimeline)),
		field.UUID("live_photo_video_id", core.ID{}).Optional().Nillable(),
		field.Int64("motion_offset").Default(0),
		field.Int64("motion_length").Default(0),
		field.UUID("stack_id", core.ID{}).Optional().Nillable(),
		field.UUID("duplicate_group_id", core.ID{}).Optional().Nillable(),
		field.String("device_id").Default(""),
		field.String("device_asset_id").Default(""),
		field.Bool("is_edited").Default(false),
		field.Bool("is_offline").Default(false),
		field.Bool("dismissed_duplicate").Default(false),
		field.Time("trashed_at").Optional().Nillable(),
		field.Int64("update_seq").Default(0),
		field.Time("created_at").Default(time.Now).Immutable(),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

// Indexes of PhotoAsset.
func (PhotoAsset) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("owner_id", "taken_month", "local_taken_date"),
		index.Fields("library_id", "taken_month"),
		index.Fields("owner_id", "update_seq"),
		index.Fields("stack_id"),
		index.Fields("duplicate_group_id"),
		index.Fields("trashed_at"),
		index.Fields("live_photo_video_id"),
	}
}

// AssetExif stores EXIF, GPS, reverse-geocoded location and user metadata.
type AssetExif struct{ ent.Schema }

// Annotations of AssetExif.
func (AssetExif) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "asset_exifs"}}
}

// Fields of AssetExif.
func (AssetExif) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", core.ID{}).Unique().Immutable().StorageKey("item_id"),
		field.String("make").Default(""),
		field.String("model").Default(""),
		field.String("lens_model").Default(""),
		field.Float("focal_length").Optional().Nillable(),
		field.Float("f_number").Optional().Nillable(),
		field.String("exposure_time").Default(""),
		field.Int("iso").Optional().Nillable(),
		field.Int("orientation").Default(0),
		field.String("colorspace").Default(""),
		field.String("profile_description").Default(""),
		field.Bool("is_hdr").Default(false),
		field.String("projection_type").Default(""),
		field.String("time_zone").Default(""),
		field.Float("fps").Optional().Nillable(),
		field.Int("bits_per_sample").Optional().Nillable(),
		field.Float("latitude").Optional().Nillable(),
		field.Float("longitude").Optional().Nillable(),
		field.String("geohash").Default(""),
		field.String("country").Default(""),
		field.String("state").Default(""),
		field.String("city").Default(""),
		field.String("live_photo_cid").Default(""),
		field.String("auto_stack_id").Default(""),
		field.Text("description").Default(""),
		field.Int("rating").Optional().Nillable(),
		field.JSON("tags", []string{}).Optional(),
		field.JSON("locked_fields", []string{}).Optional(),
		field.Int64("update_seq").Default(0),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

// Indexes of AssetExif.
func (AssetExif) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("live_photo_cid"),
		index.Fields("geohash"),
		index.Fields("city"),
		index.Fields("country"),
		index.Fields("make", "model"),
		index.Fields("auto_stack_id"),
	}
}

// AssetEdit stores ordered non-destructive edits per photo asset.
type AssetEdit struct{ ent.Schema }

// Annotations of AssetEdit.
func (AssetEdit) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "asset_edits"}}
}

// Fields of AssetEdit.
func (AssetEdit) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("item_id", core.ID{}),
		field.Int("sequence"),
		field.String("action"),
		field.Int("crop_x").Default(0),
		field.Int("crop_y").Default(0),
		field.Int("crop_w").Default(0),
		field.Int("crop_h").Default(0),
		field.Int("angle").Default(0),
		field.String("axis").Default(""),
		field.Int64("update_seq").Default(0),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

// Indexes of AssetEdit.
func (AssetEdit) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("item_id", "sequence").Unique(),
	}
}

// PhotoStack groups burst, RAW+JPEG or manually stacked assets.
type PhotoStack struct{ ent.Schema }

// Annotations of PhotoStack.
func (PhotoStack) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_stacks"}}
}

// Fields of PhotoStack.
func (PhotoStack) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("owner_id", core.ID{}),
		field.UUID("primary_item_id", core.ID{}).Unique(),
		field.String("kind").Default(string(core.PhotoStackManual)),
		field.Int64("update_seq").Default(0),
		field.Time("created_at").Default(time.Now).Immutable(),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

// Indexes of PhotoStack.
func (PhotoStack) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("owner_id", "update_seq"),
	}
}

// PhotoAlbum stores curated virtual albums decoupled from disk folders.
type PhotoAlbum struct{ ent.Schema }

// Annotations of PhotoAlbum.
func (PhotoAlbum) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_albums"}}
}

// Fields of PhotoAlbum.
func (PhotoAlbum) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("owner_id", core.ID{}),
		field.String("name").NotEmpty(),
		field.Text("description").Default(""),
		field.UUID("cover_item_id", core.ID{}).Optional().Nillable(),
		field.String("sort_order").Default(string(core.PhotoAlbumSortTakenDesc)),
		field.Bool("pinned").Default(false),
		field.Bool("activity_enabled").Default(true),
		field.Bool("is_smart").Default(false),
		field.Text("smart_rule_json").Default(""),
		field.Bool("auto_home").Default(false),
		field.Time("start_date").Optional().Nillable(),
		field.Time("end_date").Optional().Nillable(),
		field.Int("asset_count").Default(0),
		field.Int64("update_seq").Default(0),
		field.Time("created_at").Default(time.Now).Immutable(),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

// Indexes of PhotoAlbum.
func (PhotoAlbum) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("owner_id", "update_seq"),
		index.Fields("auto_home"),
	}
}

// PhotoAlbumAsset links a PhotoAsset into a PhotoAlbum.
type PhotoAlbumAsset struct{ ent.Schema }

// Annotations of PhotoAlbumAsset.
func (PhotoAlbumAsset) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_album_assets"}}
}

// Fields of PhotoAlbumAsset.
func (PhotoAlbumAsset) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("album_id", core.ID{}),
		field.UUID("item_id", core.ID{}),
		field.UUID("added_by_user_id", core.ID{}),
		field.Int("position").Default(0),
		field.Time("added_at").Default(time.Now).Immutable(),
		field.Int64("update_seq").Default(0),
	}
}

// Indexes of PhotoAlbumAsset.
func (PhotoAlbumAsset) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("album_id", "item_id").Unique(),
		index.Fields("item_id"),
		index.Fields("album_id", "position"),
	}
}

// PhotoAlbumMember grants a user access to a PhotoAlbum.
type PhotoAlbumMember struct{ ent.Schema }

// Annotations of PhotoAlbumMember.
func (PhotoAlbumMember) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_album_members"}}
}

// Fields of PhotoAlbumMember.
func (PhotoAlbumMember) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("album_id", core.ID{}),
		field.UUID("user_id", core.ID{}),
		field.String("role").Default(string(core.PhotoAlbumRoleViewer)),
		field.Time("created_at").Default(time.Now).Immutable(),
		field.Int64("update_seq").Default(0),
	}
}

// Indexes of PhotoAlbumMember.
func (PhotoAlbumMember) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("album_id", "user_id").Unique(),
		index.Fields("user_id"),
	}
}

// PhotoActivity records collaborative likes and comments in a PhotoAlbum.
type PhotoActivity struct{ ent.Schema }

// Annotations of PhotoActivity.
func (PhotoActivity) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_activities"}}
}

// Fields of PhotoActivity.
func (PhotoActivity) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("album_id", core.ID{}),
		field.UUID("item_id", core.ID{}).Optional().Nillable(),
		field.UUID("user_id", core.ID{}),
		field.String("kind"),
		field.Text("comment").Default(""),
		field.Time("created_at").Default(time.Now).Immutable(),
	}
}

// Indexes of PhotoActivity.
func (PhotoActivity) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("album_id", "item_id", "created_at"),
	}
}

// PhotoPartner grants one user read access to another user's photo timeline.
type PhotoPartner struct{ ent.Schema }

// Annotations of PhotoPartner.
func (PhotoPartner) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_partners"}}
}

// Fields of PhotoPartner.
func (PhotoPartner) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("shared_by_id", core.ID{}),
		field.UUID("shared_with_id", core.ID{}),
		field.Bool("in_timeline").Default(true),
		field.Time("created_at").Default(time.Now).Immutable(),
		field.Int64("update_seq").Default(0),
	}
}

// Indexes of PhotoPartner.
func (PhotoPartner) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("shared_by_id", "shared_with_id").Unique(),
		index.Fields("shared_with_id"),
	}
}

// PhotoSharedLink stores external public or password-protected share links.
type PhotoSharedLink struct{ ent.Schema }

// Annotations of PhotoSharedLink.
func (PhotoSharedLink) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_shared_links"}}
}

// Fields of PhotoSharedLink.
func (PhotoSharedLink) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("owner_id", core.ID{}),
		field.String("token_hash").Unique(),
		field.String("slug").Optional().Nillable().Unique(),
		field.String("kind"),
		field.UUID("album_id", core.ID{}).Optional().Nillable(),
		field.JSON("item_ids", []core.ID{}).Optional(),
		field.String("title").Default(""),
		field.Text("description").Default(""),
		field.String("password_hash").Default("").Sensitive(),
		field.Time("expires_at").Optional().Nillable(),
		field.Bool("allow_download").Default(true),
		field.Bool("show_exif").Default(false),
		field.Bool("allow_upload").Default(false),
		field.UUID("upload_target_album_id", core.ID{}).Optional().Nillable(),
		field.Time("created_at").Default(time.Now).Immutable(),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

// Indexes of PhotoSharedLink.
func (PhotoSharedLink) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("owner_id"),
	}
}

// PhotoPerson stores clustered people/pets in Photos, isolated from film/music Person.
type PhotoPerson struct{ ent.Schema }

// Annotations of PhotoPerson.
func (PhotoPerson) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_people"}}
}

// Fields of PhotoPerson.
func (PhotoPerson) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("owner_id", core.ID{}),
		field.String("name").Default(""),
		field.Time("birth_date").Optional().Nillable(),
		field.UUID("cover_face_id", core.ID{}).Optional().Nillable(),
		field.UUID("linked_user_id", core.ID{}).Optional().Nillable(),
		field.Bool("hidden").Default(false),
		field.Bool("favorite").Default(false),
		field.Bool("is_pet").Default(false),
		field.Int64("update_seq").Default(0),
		field.Time("created_at").Default(time.Now).Immutable(),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

// Indexes of PhotoPerson.
func (PhotoPerson) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("owner_id", "update_seq"),
	}
}

// PhotoFace stores normalized face bounding boxes and embeddings.
type PhotoFace struct{ ent.Schema }

// Annotations of PhotoFace.
func (PhotoFace) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_faces"}}
}

// Fields of PhotoFace.
func (PhotoFace) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("item_id", core.ID{}),
		field.UUID("person_id", core.ID{}).Optional().Nillable(),
		field.Float32("x1"),
		field.Float32("y1"),
		field.Float32("x2"),
		field.Float32("y2"),
		field.String("source").Default(string(core.PhotoFaceSourceML)),
		field.Float32("score").Default(0),
		field.Bool("hidden").Default(false),
		field.Bytes("embedding").Optional(),
		field.Int64("update_seq").Default(0),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

// Indexes of PhotoFace.
func (PhotoFace) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("item_id"),
		index.Fields("person_id"),
		index.Fields("update_seq"),
	}
}

// AssetOcr stores recognized OCR text regions on a PhotoAsset.
type AssetOcr struct{ ent.Schema }

// Annotations of AssetOcr.
func (AssetOcr) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "asset_ocrs"}}
}

// Fields of AssetOcr.
func (AssetOcr) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("item_id", core.ID{}),
		field.Float32("x1"),
		field.Float32("y1"),
		field.Float32("x2"),
		field.Float32("y2"),
		field.Float32("x3"),
		field.Float32("y3"),
		field.Float32("x4"),
		field.Float32("y4"),
		field.Text("text"),
		field.Text("search_key").Default(""),
		field.Float32("box_score").Default(0),
		field.Float32("text_score").Default(0),
		field.Int64("update_seq").Default(0),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

// Indexes of AssetOcr.
func (AssetOcr) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("item_id"),
	}
}

// PhotoEmbedding persists quantized semantic vectors portably across SQLite and PostgreSQL.
type PhotoEmbedding struct{ ent.Schema }

// Annotations of PhotoEmbedding.
func (PhotoEmbedding) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_embeddings"}}
}

// Fields of PhotoEmbedding.
func (PhotoEmbedding) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("item_id", core.ID{}),
		field.String("model"),
		field.Int("dim"),
		field.Float32("scale"),
		field.Bytes("quantized"),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

// Indexes of PhotoEmbedding.
func (PhotoEmbedding) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("item_id", "model").Unique(),
		index.Fields("model"),
	}
}

// PhotoMemory stores curated timeline stories (On This Day, Trips, Birthdays).
type PhotoMemory struct{ ent.Schema }

// Annotations of PhotoMemory.
func (PhotoMemory) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_memories"}}
}

// Fields of PhotoMemory.
func (PhotoMemory) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("owner_id", core.ID{}),
		field.String("kind"),
		field.String("title"),
		field.String("subtitle").Default(""),
		field.Time("memory_date"),
		field.Time("show_at").Optional().Nillable(),
		field.Time("hide_at").Optional().Nillable(),
		field.Bool("seen").Default(false),
		field.Bool("saved").Default(false),
		field.JSON("item_ids", []core.ID{}).Optional(),
		field.Int64("update_seq").Default(0),
		field.Time("created_at").Default(time.Now).Immutable(),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

// Indexes of PhotoMemory.
func (PhotoMemory) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("owner_id", "show_at"),
		index.Fields("owner_id", "update_seq"),
	}
}

// PhotoSyncCursor tracks per-session incremental sync cursors.
type PhotoSyncCursor struct{ ent.Schema }

// Annotations of PhotoSyncCursor.
func (PhotoSyncCursor) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_sync_cursors"}}
}

// Fields of PhotoSyncCursor.
func (PhotoSyncCursor) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("session_id", core.ID{}),
		field.String("entity"),
		field.Int64("last_seq").Default(0),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

// Indexes of PhotoSyncCursor.
func (PhotoSyncCursor) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("session_id", "entity").Unique(),
	}
}

// PhotoTombstone records deletions for incremental client delta sync.
type PhotoTombstone struct{ ent.Schema }

// Annotations of PhotoTombstone.
func (PhotoTombstone) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_tombstones"}}
}

// Fields of PhotoTombstone.
func (PhotoTombstone) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.Int64("seq"),
		field.UUID("owner_id", core.ID{}),
		field.String("entity"),
		field.String("entity_id"),
		field.Time("deleted_at").Default(time.Now).Immutable(),
	}
}

// Indexes of PhotoTombstone.
func (PhotoTombstone) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("owner_id", "entity", "seq"),
		index.Fields("deleted_at"),
	}
}

// PhotoTag stores hierarchical slash-delimited tags (e.g. "Travel/Japan/Tokyo").
type PhotoTag struct{ ent.Schema }

// Annotations of PhotoTag.
func (PhotoTag) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_tags"}}
}

// Fields of PhotoTag.
func (PhotoTag) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("owner_id", core.ID{}),
		field.String("name").NotEmpty(),
		field.String("value").NotEmpty(),
		field.UUID("parent_id", core.ID{}).Optional().Nillable(),
		field.String("color").Default(""),
		field.Int64("update_seq").Default(0),
		field.Time("created_at").Default(time.Now).Immutable(),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

// Indexes of PhotoTag.
func (PhotoTag) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("owner_id", "value").Unique(),
		index.Fields("parent_id"),
	}
}

// PhotoTagAsset links a PhotoTag to a PhotoAsset.
type PhotoTagAsset struct{ ent.Schema }

// Annotations of PhotoTagAsset.
func (PhotoTagAsset) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_tag_assets"}}
}

// Fields of PhotoTagAsset.
func (PhotoTagAsset) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("tag_id", core.ID{}),
		field.UUID("item_id", core.ID{}),
		field.Time("created_at").Default(time.Now).Immutable(),
	}
}

// Indexes of PhotoTagAsset.
func (PhotoTagAsset) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("tag_id", "item_id").Unique(),
		index.Fields("item_id"),
	}
}

// PhotoUploadSession persists resumable IETF uploads across server restarts.
type PhotoUploadSession struct{ ent.Schema }

// Annotations of PhotoUploadSession.
func (PhotoUploadSession) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_upload_sessions"}}
}

// Fields of PhotoUploadSession.
func (PhotoUploadSession) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Unique().Immutable(),
		field.UUID("user_id", core.ID{}),
		field.UUID("library_id", core.ID{}),
		field.String("temp_path"),
		field.String("filename"),
		field.String("content_type").Default(""),
		field.String("expected_sha256").Default(""),
		field.String("device_id").Default(""),
		field.String("device_asset_id").Default(""),
		field.Time("taken_at").Optional(),
		field.Int("local_offset_minutes").Default(0),
		field.UUID("live_photo_video_id", core.ID{}).Optional().Nillable(),
		field.Bool("is_live_photo_motion").Default(false),
		field.UUID("album_id", core.ID{}).Optional().Nillable(),
		field.Int64("expected_length").Default(0),
		field.Int64("offset").Default(0),
		field.Time("created_at").Default(time.Now).Immutable(),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

// Indexes of PhotoUploadSession.
func (PhotoUploadSession) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "expected_sha256"),
		index.Fields("user_id", "device_asset_id"),
		index.Fields("updated_at"),
	}
}

// PhotoUserSettings stores per-user Photos preferences, storage quota and label.
type PhotoUserSettings struct{ ent.Schema }

// Annotations of PhotoUserSettings.
func (PhotoUserSettings) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_user_settings"}}
}

// Fields of PhotoUserSettings.
func (PhotoUserSettings) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", core.ID{}).Unique().Immutable().StorageKey("user_id"),
		field.Int64("quota_bytes").Default(0),
		field.String("storage_label").Default(""),
		field.Bool("memories_enabled").Default(true),
		field.Int("memory_slide_ms").Default(5000),
		field.Int("archive_split_mb").Default(4096),
		field.Bool("include_motion_in_download").Default(true),
		field.Bool("hover_play_live").Default(true),
		field.Bool("show_original_in_lightbox").Default(false),
		field.Bool("confirm_permanent_delete").Default(true),
		field.Int("people_min_faces").Default(3),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

// PhotoAssetMetadata stores arbitrary per-asset JSON key-value metadata.
type PhotoAssetMetadata struct{ ent.Schema }

// Annotations of PhotoAssetMetadata.
func (PhotoAssetMetadata) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_asset_metadata"}}
}

// Fields of PhotoAssetMetadata.
func (PhotoAssetMetadata) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("item_id", core.ID{}),
		field.String("key").NotEmpty(),
		field.Text("value_json").Default("{}"),
		field.Int64("update_seq").Default(0),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

// Indexes of PhotoAssetMetadata.
func (PhotoAssetMetadata) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("item_id", "key").Unique(),
		index.Fields("update_seq"),
	}
}

// PhotoWorkflow stores user-configured rule-based photo automation workflows.
type PhotoWorkflow struct{ ent.Schema }

// Annotations of PhotoWorkflow.
func (PhotoWorkflow) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_workflows"}}
}

// Fields of PhotoWorkflow.
func (PhotoWorkflow) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("owner_id", core.ID{}),
		field.String("name").NotEmpty(),
		field.Text("description").Default(""),
		field.Bool("enabled").Default(true),
		field.String("trigger").Default("asset_create"),
		field.Text("filters_json").Default("{}"),
		field.Text("actions_json").Default("[]"),
		field.Time("created_at").Default(time.Now).Immutable(),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

// Indexes of PhotoWorkflow.
func (PhotoWorkflow) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("owner_id", "enabled"),
	}
}

// PhotoWorkflowLog records executions of PhotoWorkflows.
type PhotoWorkflowLog struct{ ent.Schema }

// Annotations of PhotoWorkflowLog.
func (PhotoWorkflowLog) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_workflow_logs"}}
}

// Fields of PhotoWorkflowLog.
func (PhotoWorkflowLog) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("workflow_id", core.ID{}),
		field.UUID("item_id", core.ID{}),
		field.String("status").Default("ok"),
		field.Text("message").Default(""),
		field.Time("created_at").Default(time.Now).Immutable(),
	}
}

// Indexes of PhotoWorkflowLog.
func (PhotoWorkflowLog) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("workflow_id", "created_at"),
	}
}

// PhotoIntegrityReport records untracked, missing or corrupted files on disk.
type PhotoIntegrityReport struct{ ent.Schema }

// Annotations of PhotoIntegrityReport.
func (PhotoIntegrityReport) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_integrity_reports"}}
}

// Fields of PhotoIntegrityReport.
func (PhotoIntegrityReport) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.String("kind"),
		field.UUID("library_id", core.ID{}),
		field.UUID("item_id", core.ID{}).Optional().Nillable(),
		field.Text("path"),
		field.String("expected_hash").Default(""),
		field.String("actual_hash").Default(""),
		field.Int64("file_size").Default(0),
		field.Bool("resolved").Default(false),
		field.Time("created_at").Default(time.Now).Immutable(),
	}
}

// Indexes of PhotoIntegrityReport.
func (PhotoIntegrityReport) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("kind", "resolved"),
	}
}

// PhotoStorageMove logs file moves executed by StorageTemplateMigration.
type PhotoStorageMove struct{ ent.Schema }

// Annotations of PhotoStorageMove.
func (PhotoStorageMove) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_storage_moves"}}
}

// Fields of PhotoStorageMove.
func (PhotoStorageMove) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("item_id", core.ID{}),
		field.Text("old_path"),
		field.Text("new_path"),
		field.String("status").Default("done"),
		field.Time("created_at").Default(time.Now).Immutable(),
	}
}

// PhotoPersonShare grants another user read access to a specific PhotoPerson.
type PhotoPersonShare struct{ ent.Schema }

// Annotations of PhotoPersonShare.
func (PhotoPersonShare) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_person_shares"}}
}

// Fields of PhotoPersonShare.
func (PhotoPersonShare) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("person_id", core.ID{}),
		field.UUID("shared_with_user_id", core.ID{}),
		field.Time("created_at").Default(time.Now).Immutable(),
	}
}

// Indexes of PhotoPersonShare.
func (PhotoPersonShare) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("person_id", "shared_with_user_id").Unique(),
		index.Fields("shared_with_user_id"),
	}
}

// PhotoClusterGroup groups family members sharing face clustering.
type PhotoClusterGroup struct{ ent.Schema }

// Annotations of PhotoClusterGroup.
func (PhotoClusterGroup) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_cluster_groups"}}
}

// Fields of PhotoClusterGroup.
func (PhotoClusterGroup) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.String("name").NotEmpty(),
		field.UUID("owner_id", core.ID{}),
		field.Time("created_at").Default(time.Now).Immutable(),
	}
}

// PhotoClusterGroupMember links a user to a PhotoClusterGroup.
type PhotoClusterGroupMember struct{ ent.Schema }

// Annotations of PhotoClusterGroupMember.
func (PhotoClusterGroupMember) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "photo_cluster_group_members"}}
}

// Fields of PhotoClusterGroupMember.
func (PhotoClusterGroupMember) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("group_id", core.ID{}),
		field.UUID("user_id", core.ID{}),
		field.String("status").Default("active"),
		field.Time("created_at").Default(time.Now).Immutable(),
	}
}

// Indexes of PhotoClusterGroupMember.
func (PhotoClusterGroupMember) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id", "user_id").Unique(),
		index.Fields("user_id"),
	}
}
