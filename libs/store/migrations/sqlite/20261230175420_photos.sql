-- Disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- Create "new_libraries" table
CREATE TABLE "new_libraries" ("id" uuid NOT NULL, "name" text NOT NULL, "kind" text NOT NULL, "paths" json NOT NULL, "storage_classes" json NULL, "scan_interval" integer NOT NULL DEFAULT (0), "preferred_language" text NOT NULL DEFAULT (''), "metadata_country" text NOT NULL DEFAULT (''), "save_local_metadata" bool NOT NULL DEFAULT (false), "auto_collections" bool NOT NULL DEFAULT (false), "extract_trickplay" bool NOT NULL DEFAULT (false), "extract_chapter_images" bool NOT NULL DEFAULT (false), "analyze_loudness" bool NOT NULL DEFAULT (false), "download_lyrics" bool NOT NULL DEFAULT (false), "provider_order" json NULL, "virtual_episodes" json NULL, "hubs" json NULL, "scan_generation" integer NOT NULL DEFAULT (0), "managed_upload" bool NOT NULL DEFAULT (false), "owner_user_id" uuid NULL, "storage_template" text NOT NULL DEFAULT (''), "created_at" datetime NOT NULL, "updated_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Copy rows from old table "libraries" to new temporary table "new_libraries"
INSERT INTO "new_libraries" ("id", "name", "kind", "paths", "storage_classes", "scan_interval", "preferred_language", "metadata_country", "save_local_metadata", "auto_collections", "extract_trickplay", "extract_chapter_images", "analyze_loudness", "download_lyrics", "provider_order", "virtual_episodes", "hubs", "scan_generation", "created_at", "updated_at") SELECT "id", "name", "kind", "paths", "storage_classes", "scan_interval", "preferred_language", "metadata_country", "save_local_metadata", "auto_collections", "extract_trickplay", "extract_chapter_images", "analyze_loudness", "download_lyrics", "provider_order", "virtual_episodes", "hubs", "scan_generation", "created_at", "updated_at" FROM "libraries";
-- Drop "libraries" table after copying rows
DROP TABLE "libraries";
-- Rename temporary table "new_libraries" to "libraries"
ALTER TABLE "new_libraries" RENAME TO "libraries";
-- Create index "library_kind" to table: "libraries"
CREATE UNIQUE INDEX "library_kind" ON "libraries" ("kind") WHERE kind IN ('collections', 'playlists');
-- Create "asset_edits" table
CREATE TABLE "asset_edits" ("id" uuid NOT NULL, "item_id" uuid NOT NULL, "sequence" integer NOT NULL, "action" text NOT NULL, "crop_x" integer NOT NULL DEFAULT (0), "crop_y" integer NOT NULL DEFAULT (0), "crop_w" integer NOT NULL DEFAULT (0), "crop_h" integer NOT NULL DEFAULT (0), "angle" integer NOT NULL DEFAULT (0), "axis" text NOT NULL DEFAULT (''), "update_seq" integer NOT NULL DEFAULT (0), "updated_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "assetedit_item_id_sequence" to table: "asset_edits"
CREATE UNIQUE INDEX "assetedit_item_id_sequence" ON "asset_edits" ("item_id", "sequence");
-- Create "asset_exifs" table
CREATE TABLE "asset_exifs" ("item_id" uuid NOT NULL, "make" text NOT NULL DEFAULT (''), "model" text NOT NULL DEFAULT (''), "lens_model" text NOT NULL DEFAULT (''), "focal_length" real NULL, "f_number" real NULL, "exposure_time" text NOT NULL DEFAULT (''), "iso" integer NULL, "orientation" integer NOT NULL DEFAULT (0), "colorspace" text NOT NULL DEFAULT (''), "is_hdr" bool NOT NULL DEFAULT (false), "projection_type" text NOT NULL DEFAULT (''), "latitude" real NULL, "longitude" real NULL, "geohash" text NOT NULL DEFAULT (''), "country" text NOT NULL DEFAULT (''), "state" text NOT NULL DEFAULT (''), "city" text NOT NULL DEFAULT (''), "live_photo_cid" text NOT NULL DEFAULT (''), "auto_stack_id" text NOT NULL DEFAULT (''), "description" text NOT NULL DEFAULT (''), "rating" integer NULL, "tags" json NULL, "locked_fields" json NULL, "update_seq" integer NOT NULL DEFAULT (0), "updated_at" datetime NOT NULL, PRIMARY KEY ("item_id"));
-- Create index "assetexif_live_photo_cid" to table: "asset_exifs"
CREATE INDEX "assetexif_live_photo_cid" ON "asset_exifs" ("live_photo_cid");
-- Create index "assetexif_geohash" to table: "asset_exifs"
CREATE INDEX "assetexif_geohash" ON "asset_exifs" ("geohash");
-- Create index "assetexif_city" to table: "asset_exifs"
CREATE INDEX "assetexif_city" ON "asset_exifs" ("city");
-- Create index "assetexif_country" to table: "asset_exifs"
CREATE INDEX "assetexif_country" ON "asset_exifs" ("country");
-- Create index "assetexif_make_model" to table: "asset_exifs"
CREATE INDEX "assetexif_make_model" ON "asset_exifs" ("make", "model");
-- Create index "assetexif_auto_stack_id" to table: "asset_exifs"
CREATE INDEX "assetexif_auto_stack_id" ON "asset_exifs" ("auto_stack_id");
-- Create "asset_ocrs" table
CREATE TABLE "asset_ocrs" ("id" uuid NOT NULL, "item_id" uuid NOT NULL, "x1" real NOT NULL, "y1" real NOT NULL, "x2" real NOT NULL, "y2" real NOT NULL, "x3" real NOT NULL, "y3" real NOT NULL, "x4" real NOT NULL, "y4" real NOT NULL, "text" text NOT NULL, "search_key" text NOT NULL DEFAULT (''), "box_score" real NOT NULL DEFAULT (0), "text_score" real NOT NULL DEFAULT (0), "update_seq" integer NOT NULL DEFAULT (0), "updated_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "assetocr_item_id" to table: "asset_ocrs"
CREATE INDEX "assetocr_item_id" ON "asset_ocrs" ("item_id");
-- Create "photo_activities" table
CREATE TABLE "photo_activities" ("id" uuid NOT NULL, "album_id" uuid NOT NULL, "item_id" uuid NULL, "user_id" uuid NOT NULL, "kind" text NOT NULL, "comment" text NOT NULL DEFAULT (''), "created_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "photoactivity_album_id_item_id_created_at" to table: "photo_activities"
CREATE INDEX "photoactivity_album_id_item_id_created_at" ON "photo_activities" ("album_id", "item_id", "created_at");
-- Create "photo_albums" table
CREATE TABLE "photo_albums" ("id" uuid NOT NULL, "owner_id" uuid NOT NULL, "name" text NOT NULL, "description" text NOT NULL DEFAULT (''), "cover_item_id" uuid NULL, "sort_order" text NOT NULL DEFAULT ('taken_desc'), "pinned" bool NOT NULL DEFAULT (false), "activity_enabled" bool NOT NULL DEFAULT (true), "is_smart" bool NOT NULL DEFAULT (false), "smart_rule_json" text NOT NULL DEFAULT (''), "auto_home" bool NOT NULL DEFAULT (false), "start_date" datetime NULL, "end_date" datetime NULL, "asset_count" integer NOT NULL DEFAULT (0), "update_seq" integer NOT NULL DEFAULT (0), "created_at" datetime NOT NULL, "updated_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "photoalbum_owner_id_update_seq" to table: "photo_albums"
CREATE INDEX "photoalbum_owner_id_update_seq" ON "photo_albums" ("owner_id", "update_seq");
-- Create index "photoalbum_auto_home" to table: "photo_albums"
CREATE INDEX "photoalbum_auto_home" ON "photo_albums" ("auto_home");
-- Create "photo_album_assets" table
CREATE TABLE "photo_album_assets" ("id" uuid NOT NULL, "album_id" uuid NOT NULL, "item_id" uuid NOT NULL, "added_by_user_id" uuid NOT NULL, "position" integer NOT NULL DEFAULT (0), "added_at" datetime NOT NULL, "update_seq" integer NOT NULL DEFAULT (0), PRIMARY KEY ("id"));
-- Create index "photoalbumasset_album_id_item_id" to table: "photo_album_assets"
CREATE UNIQUE INDEX "photoalbumasset_album_id_item_id" ON "photo_album_assets" ("album_id", "item_id");
-- Create index "photoalbumasset_item_id" to table: "photo_album_assets"
CREATE INDEX "photoalbumasset_item_id" ON "photo_album_assets" ("item_id");
-- Create index "photoalbumasset_album_id_position" to table: "photo_album_assets"
CREATE INDEX "photoalbumasset_album_id_position" ON "photo_album_assets" ("album_id", "position");
-- Create "photo_album_members" table
CREATE TABLE "photo_album_members" ("id" uuid NOT NULL, "album_id" uuid NOT NULL, "user_id" uuid NOT NULL, "role" text NOT NULL DEFAULT ('viewer'), "created_at" datetime NOT NULL, "update_seq" integer NOT NULL DEFAULT (0), PRIMARY KEY ("id"));
-- Create index "photoalbummember_album_id_user_id" to table: "photo_album_members"
CREATE UNIQUE INDEX "photoalbummember_album_id_user_id" ON "photo_album_members" ("album_id", "user_id");
-- Create index "photoalbummember_user_id" to table: "photo_album_members"
CREATE INDEX "photoalbummember_user_id" ON "photo_album_members" ("user_id");
-- Create "photo_assets" table
CREATE TABLE "photo_assets" ("item_id" uuid NOT NULL, "library_id" uuid NOT NULL, "owner_id" uuid NOT NULL, "media_type" text NOT NULL DEFAULT ('image'), "original_file_name" text NOT NULL DEFAULT (''), "taken_at" datetime NOT NULL, "local_offset_minutes" integer NOT NULL DEFAULT (0), "local_taken_date" integer NOT NULL DEFAULT (0), "taken_month" integer NOT NULL DEFAULT (0), "width" integer NOT NULL DEFAULT (0), "height" integer NOT NULL DEFAULT (0), "aspect_ratio" real NOT NULL DEFAULT (1), "duration_ms" integer NOT NULL DEFAULT (0), "file_size" integer NOT NULL DEFAULT (0), "content_hash" blob NULL, "phash" integer NOT NULL DEFAULT (0), "thumbhash" blob NULL, "palette" json NULL, "visibility" text NOT NULL DEFAULT ('timeline'), "live_photo_video_id" uuid NULL, "motion_offset" integer NOT NULL DEFAULT (0), "motion_length" integer NOT NULL DEFAULT (0), "stack_id" uuid NULL, "duplicate_group_id" uuid NULL, "device_id" text NOT NULL DEFAULT (''), "device_asset_id" text NOT NULL DEFAULT (''), "is_edited" bool NOT NULL DEFAULT (false), "trashed_at" datetime NULL, "update_seq" integer NOT NULL DEFAULT (0), "created_at" datetime NOT NULL, "updated_at" datetime NOT NULL, PRIMARY KEY ("item_id"));
-- Create index "photoasset_owner_id_taken_month_local_taken_date" to table: "photo_assets"
CREATE INDEX "photoasset_owner_id_taken_month_local_taken_date" ON "photo_assets" ("owner_id", "taken_month", "local_taken_date");
-- Create index "photoasset_library_id_taken_month" to table: "photo_assets"
CREATE INDEX "photoasset_library_id_taken_month" ON "photo_assets" ("library_id", "taken_month");
-- Create index "photoasset_owner_id_update_seq" to table: "photo_assets"
CREATE INDEX "photoasset_owner_id_update_seq" ON "photo_assets" ("owner_id", "update_seq");
-- Create index "photoasset_stack_id" to table: "photo_assets"
CREATE INDEX "photoasset_stack_id" ON "photo_assets" ("stack_id");
-- Create index "photoasset_duplicate_group_id" to table: "photo_assets"
CREATE INDEX "photoasset_duplicate_group_id" ON "photo_assets" ("duplicate_group_id");
-- Create index "photoasset_trashed_at" to table: "photo_assets"
CREATE INDEX "photoasset_trashed_at" ON "photo_assets" ("trashed_at");
-- Create index "photoasset_live_photo_video_id" to table: "photo_assets"
CREATE INDEX "photoasset_live_photo_video_id" ON "photo_assets" ("live_photo_video_id");
-- Create "photo_embeddings" table
CREATE TABLE "photo_embeddings" ("id" uuid NOT NULL, "item_id" uuid NOT NULL, "model" text NOT NULL, "dim" integer NOT NULL, "scale" real NOT NULL, "quantized" blob NOT NULL, "updated_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "photoembedding_item_id_model" to table: "photo_embeddings"
CREATE UNIQUE INDEX "photoembedding_item_id_model" ON "photo_embeddings" ("item_id", "model");
-- Create index "photoembedding_model" to table: "photo_embeddings"
CREATE INDEX "photoembedding_model" ON "photo_embeddings" ("model");
-- Create "photo_faces" table
CREATE TABLE "photo_faces" ("id" uuid NOT NULL, "item_id" uuid NOT NULL, "person_id" uuid NULL, "x1" real NOT NULL, "y1" real NOT NULL, "x2" real NOT NULL, "y2" real NOT NULL, "source" text NOT NULL DEFAULT ('ml'), "score" real NOT NULL DEFAULT (0), "hidden" bool NOT NULL DEFAULT (false), "embedding" blob NULL, "update_seq" integer NOT NULL DEFAULT (0), "updated_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "photoface_item_id" to table: "photo_faces"
CREATE INDEX "photoface_item_id" ON "photo_faces" ("item_id");
-- Create index "photoface_person_id" to table: "photo_faces"
CREATE INDEX "photoface_person_id" ON "photo_faces" ("person_id");
-- Create index "photoface_update_seq" to table: "photo_faces"
CREATE INDEX "photoface_update_seq" ON "photo_faces" ("update_seq");
-- Create "photo_memories" table
CREATE TABLE "photo_memories" ("id" uuid NOT NULL, "owner_id" uuid NOT NULL, "kind" text NOT NULL, "title" text NOT NULL, "subtitle" text NOT NULL DEFAULT (''), "memory_date" datetime NOT NULL, "show_at" datetime NULL, "hide_at" datetime NULL, "seen" bool NOT NULL DEFAULT (false), "saved" bool NOT NULL DEFAULT (false), "item_ids" json NULL, "update_seq" integer NOT NULL DEFAULT (0), "created_at" datetime NOT NULL, "updated_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "photomemory_owner_id_show_at" to table: "photo_memories"
CREATE INDEX "photomemory_owner_id_show_at" ON "photo_memories" ("owner_id", "show_at");
-- Create index "photomemory_owner_id_update_seq" to table: "photo_memories"
CREATE INDEX "photomemory_owner_id_update_seq" ON "photo_memories" ("owner_id", "update_seq");
-- Create "photo_partners" table
CREATE TABLE "photo_partners" ("id" uuid NOT NULL, "shared_by_id" uuid NOT NULL, "shared_with_id" uuid NOT NULL, "in_timeline" bool NOT NULL DEFAULT (true), "created_at" datetime NOT NULL, "update_seq" integer NOT NULL DEFAULT (0), PRIMARY KEY ("id"));
-- Create index "photopartner_shared_by_id_shared_with_id" to table: "photo_partners"
CREATE UNIQUE INDEX "photopartner_shared_by_id_shared_with_id" ON "photo_partners" ("shared_by_id", "shared_with_id");
-- Create index "photopartner_shared_with_id" to table: "photo_partners"
CREATE INDEX "photopartner_shared_with_id" ON "photo_partners" ("shared_with_id");
-- Create "photo_people" table
CREATE TABLE "photo_people" ("id" uuid NOT NULL, "owner_id" uuid NOT NULL, "name" text NOT NULL DEFAULT (''), "birth_date" datetime NULL, "cover_face_id" uuid NULL, "linked_user_id" uuid NULL, "hidden" bool NOT NULL DEFAULT (false), "favorite" bool NOT NULL DEFAULT (false), "is_pet" bool NOT NULL DEFAULT (false), "update_seq" integer NOT NULL DEFAULT (0), "created_at" datetime NOT NULL, "updated_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "photoperson_owner_id_update_seq" to table: "photo_people"
CREATE INDEX "photoperson_owner_id_update_seq" ON "photo_people" ("owner_id", "update_seq");
-- Create "photo_shared_links" table
CREATE TABLE "photo_shared_links" ("id" uuid NOT NULL, "owner_id" uuid NOT NULL, "token_hash" text NOT NULL, "slug" text NULL, "kind" text NOT NULL, "album_id" uuid NULL, "item_ids" json NULL, "title" text NOT NULL DEFAULT (''), "description" text NOT NULL DEFAULT (''), "password_hash" text NOT NULL DEFAULT (''), "expires_at" datetime NULL, "allow_download" bool NOT NULL DEFAULT (true), "show_exif" bool NOT NULL DEFAULT (false), "allow_upload" bool NOT NULL DEFAULT (false), "upload_target_album_id" uuid NULL, "created_at" datetime NOT NULL, "updated_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "photo_shared_links_token_hash_key" to table: "photo_shared_links"
CREATE UNIQUE INDEX "photo_shared_links_token_hash_key" ON "photo_shared_links" ("token_hash");
-- Create index "photo_shared_links_slug_key" to table: "photo_shared_links"
CREATE UNIQUE INDEX "photo_shared_links_slug_key" ON "photo_shared_links" ("slug");
-- Create index "photosharedlink_owner_id" to table: "photo_shared_links"
CREATE INDEX "photosharedlink_owner_id" ON "photo_shared_links" ("owner_id");
-- Create "photo_stacks" table
CREATE TABLE "photo_stacks" ("id" uuid NOT NULL, "owner_id" uuid NOT NULL, "primary_item_id" uuid NOT NULL, "kind" text NOT NULL DEFAULT ('manual'), "update_seq" integer NOT NULL DEFAULT (0), "created_at" datetime NOT NULL, "updated_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "photo_stacks_primary_item_id_key" to table: "photo_stacks"
CREATE UNIQUE INDEX "photo_stacks_primary_item_id_key" ON "photo_stacks" ("primary_item_id");
-- Create index "photostack_owner_id_update_seq" to table: "photo_stacks"
CREATE INDEX "photostack_owner_id_update_seq" ON "photo_stacks" ("owner_id", "update_seq");
-- Create "photo_sync_cursors" table
CREATE TABLE "photo_sync_cursors" ("id" uuid NOT NULL, "session_id" uuid NOT NULL, "entity" text NOT NULL, "last_seq" integer NOT NULL DEFAULT (0), "updated_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "photosynccursor_session_id_entity" to table: "photo_sync_cursors"
CREATE UNIQUE INDEX "photosynccursor_session_id_entity" ON "photo_sync_cursors" ("session_id", "entity");
-- Create "photo_tombstones" table
CREATE TABLE "photo_tombstones" ("id" uuid NOT NULL, "seq" integer NOT NULL, "owner_id" uuid NOT NULL, "entity" text NOT NULL, "entity_id" text NOT NULL, "deleted_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "phototombstone_owner_id_entity_seq" to table: "photo_tombstones"
CREATE INDEX "phototombstone_owner_id_entity_seq" ON "photo_tombstones" ("owner_id", "entity", "seq");
-- Create index "phototombstone_deleted_at" to table: "photo_tombstones"
CREATE INDEX "phototombstone_deleted_at" ON "photo_tombstones" ("deleted_at");
-- Enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
