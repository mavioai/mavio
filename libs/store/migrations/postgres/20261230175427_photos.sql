-- Modify "libraries" table
ALTER TABLE "libraries" ADD COLUMN "managed_upload" boolean NOT NULL DEFAULT false, ADD COLUMN "owner_user_id" uuid NULL, ADD COLUMN "storage_template" character varying NOT NULL DEFAULT '';
-- Create "asset_edits" table
CREATE TABLE "asset_edits" ("id" uuid NOT NULL, "item_id" uuid NOT NULL, "sequence" bigint NOT NULL, "action" character varying NOT NULL, "crop_x" bigint NOT NULL DEFAULT 0, "crop_y" bigint NOT NULL DEFAULT 0, "crop_w" bigint NOT NULL DEFAULT 0, "crop_h" bigint NOT NULL DEFAULT 0, "angle" bigint NOT NULL DEFAULT 0, "axis" character varying NOT NULL DEFAULT '', "update_seq" bigint NOT NULL DEFAULT 0, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "assetedit_item_id_sequence" to table: "asset_edits"
CREATE UNIQUE INDEX "assetedit_item_id_sequence" ON "asset_edits" ("item_id", "sequence");
-- Create "asset_exifs" table
CREATE TABLE "asset_exifs" ("item_id" uuid NOT NULL, "make" character varying NOT NULL DEFAULT '', "model" character varying NOT NULL DEFAULT '', "lens_model" character varying NOT NULL DEFAULT '', "focal_length" double precision NULL, "f_number" double precision NULL, "exposure_time" character varying NOT NULL DEFAULT '', "iso" bigint NULL, "orientation" bigint NOT NULL DEFAULT 0, "colorspace" character varying NOT NULL DEFAULT '', "is_hdr" boolean NOT NULL DEFAULT false, "projection_type" character varying NOT NULL DEFAULT '', "latitude" double precision NULL, "longitude" double precision NULL, "geohash" character varying NOT NULL DEFAULT '', "country" character varying NOT NULL DEFAULT '', "state" character varying NOT NULL DEFAULT '', "city" character varying NOT NULL DEFAULT '', "live_photo_cid" character varying NOT NULL DEFAULT '', "auto_stack_id" character varying NOT NULL DEFAULT '', "description" text NOT NULL DEFAULT '', "rating" bigint NULL, "tags" jsonb NULL, "locked_fields" jsonb NULL, "update_seq" bigint NOT NULL DEFAULT 0, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("item_id"));
-- Create index "assetexif_auto_stack_id" to table: "asset_exifs"
CREATE INDEX "assetexif_auto_stack_id" ON "asset_exifs" ("auto_stack_id");
-- Create index "assetexif_city" to table: "asset_exifs"
CREATE INDEX "assetexif_city" ON "asset_exifs" ("city");
-- Create index "assetexif_country" to table: "asset_exifs"
CREATE INDEX "assetexif_country" ON "asset_exifs" ("country");
-- Create index "assetexif_geohash" to table: "asset_exifs"
CREATE INDEX "assetexif_geohash" ON "asset_exifs" ("geohash");
-- Create index "assetexif_live_photo_cid" to table: "asset_exifs"
CREATE INDEX "assetexif_live_photo_cid" ON "asset_exifs" ("live_photo_cid");
-- Create index "assetexif_make_model" to table: "asset_exifs"
CREATE INDEX "assetexif_make_model" ON "asset_exifs" ("make", "model");
-- Create "asset_ocrs" table
CREATE TABLE "asset_ocrs" ("id" uuid NOT NULL, "item_id" uuid NOT NULL, "x1" real NOT NULL, "y1" real NOT NULL, "x2" real NOT NULL, "y2" real NOT NULL, "x3" real NOT NULL, "y3" real NOT NULL, "x4" real NOT NULL, "y4" real NOT NULL, "text" text NOT NULL, "search_key" text NOT NULL DEFAULT '', "box_score" real NOT NULL DEFAULT 0, "text_score" real NOT NULL DEFAULT 0, "update_seq" bigint NOT NULL DEFAULT 0, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "assetocr_item_id" to table: "asset_ocrs"
CREATE INDEX "assetocr_item_id" ON "asset_ocrs" ("item_id");
-- Create "photo_activities" table
CREATE TABLE "photo_activities" ("id" uuid NOT NULL, "album_id" uuid NOT NULL, "item_id" uuid NULL, "user_id" uuid NOT NULL, "kind" character varying NOT NULL, "comment" text NOT NULL DEFAULT '', "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "photoactivity_album_id_item_id_created_at" to table: "photo_activities"
CREATE INDEX "photoactivity_album_id_item_id_created_at" ON "photo_activities" ("album_id", "item_id", "created_at");
-- Create "photo_albums" table
CREATE TABLE "photo_albums" ("id" uuid NOT NULL, "owner_id" uuid NOT NULL, "name" character varying NOT NULL, "description" text NOT NULL DEFAULT '', "cover_item_id" uuid NULL, "sort_order" character varying NOT NULL DEFAULT 'taken_desc', "pinned" boolean NOT NULL DEFAULT false, "activity_enabled" boolean NOT NULL DEFAULT true, "is_smart" boolean NOT NULL DEFAULT false, "smart_rule_json" text NOT NULL DEFAULT '', "auto_home" boolean NOT NULL DEFAULT false, "start_date" timestamptz NULL, "end_date" timestamptz NULL, "asset_count" bigint NOT NULL DEFAULT 0, "update_seq" bigint NOT NULL DEFAULT 0, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "photoalbum_auto_home" to table: "photo_albums"
CREATE INDEX "photoalbum_auto_home" ON "photo_albums" ("auto_home");
-- Create index "photoalbum_owner_id_update_seq" to table: "photo_albums"
CREATE INDEX "photoalbum_owner_id_update_seq" ON "photo_albums" ("owner_id", "update_seq");
-- Create "photo_album_assets" table
CREATE TABLE "photo_album_assets" ("id" uuid NOT NULL, "album_id" uuid NOT NULL, "item_id" uuid NOT NULL, "added_by_user_id" uuid NOT NULL, "position" bigint NOT NULL DEFAULT 0, "added_at" timestamptz NOT NULL, "update_seq" bigint NOT NULL DEFAULT 0, PRIMARY KEY ("id"));
-- Create index "photoalbumasset_album_id_item_id" to table: "photo_album_assets"
CREATE UNIQUE INDEX "photoalbumasset_album_id_item_id" ON "photo_album_assets" ("album_id", "item_id");
-- Create index "photoalbumasset_album_id_position" to table: "photo_album_assets"
CREATE INDEX "photoalbumasset_album_id_position" ON "photo_album_assets" ("album_id", "position");
-- Create index "photoalbumasset_item_id" to table: "photo_album_assets"
CREATE INDEX "photoalbumasset_item_id" ON "photo_album_assets" ("item_id");
-- Create "photo_album_members" table
CREATE TABLE "photo_album_members" ("id" uuid NOT NULL, "album_id" uuid NOT NULL, "user_id" uuid NOT NULL, "role" character varying NOT NULL DEFAULT 'viewer', "created_at" timestamptz NOT NULL, "update_seq" bigint NOT NULL DEFAULT 0, PRIMARY KEY ("id"));
-- Create index "photoalbummember_album_id_user_id" to table: "photo_album_members"
CREATE UNIQUE INDEX "photoalbummember_album_id_user_id" ON "photo_album_members" ("album_id", "user_id");
-- Create index "photoalbummember_user_id" to table: "photo_album_members"
CREATE INDEX "photoalbummember_user_id" ON "photo_album_members" ("user_id");
-- Create "photo_assets" table
CREATE TABLE "photo_assets" ("item_id" uuid NOT NULL, "library_id" uuid NOT NULL, "owner_id" uuid NOT NULL, "media_type" character varying NOT NULL DEFAULT 'image', "original_file_name" character varying NOT NULL DEFAULT '', "taken_at" timestamptz NOT NULL, "local_offset_minutes" bigint NOT NULL DEFAULT 0, "local_taken_date" bigint NOT NULL DEFAULT 0, "taken_month" bigint NOT NULL DEFAULT 0, "width" bigint NOT NULL DEFAULT 0, "height" bigint NOT NULL DEFAULT 0, "aspect_ratio" double precision NOT NULL DEFAULT 1, "duration_ms" bigint NOT NULL DEFAULT 0, "file_size" bigint NOT NULL DEFAULT 0, "content_hash" bytea NULL, "phash" bigint NOT NULL DEFAULT 0, "thumbhash" bytea NULL, "palette" jsonb NULL, "visibility" character varying NOT NULL DEFAULT 'timeline', "live_photo_video_id" uuid NULL, "motion_offset" bigint NOT NULL DEFAULT 0, "motion_length" bigint NOT NULL DEFAULT 0, "stack_id" uuid NULL, "duplicate_group_id" uuid NULL, "device_id" character varying NOT NULL DEFAULT '', "device_asset_id" character varying NOT NULL DEFAULT '', "is_edited" boolean NOT NULL DEFAULT false, "trashed_at" timestamptz NULL, "update_seq" bigint NOT NULL DEFAULT 0, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("item_id"));
-- Create index "photoasset_duplicate_group_id" to table: "photo_assets"
CREATE INDEX "photoasset_duplicate_group_id" ON "photo_assets" ("duplicate_group_id");
-- Create index "photoasset_library_id_taken_month" to table: "photo_assets"
CREATE INDEX "photoasset_library_id_taken_month" ON "photo_assets" ("library_id", "taken_month");
-- Create index "photoasset_live_photo_video_id" to table: "photo_assets"
CREATE INDEX "photoasset_live_photo_video_id" ON "photo_assets" ("live_photo_video_id");
-- Create index "photoasset_owner_id_taken_month_local_taken_date" to table: "photo_assets"
CREATE INDEX "photoasset_owner_id_taken_month_local_taken_date" ON "photo_assets" ("owner_id", "taken_month", "local_taken_date");
-- Create index "photoasset_owner_id_update_seq" to table: "photo_assets"
CREATE INDEX "photoasset_owner_id_update_seq" ON "photo_assets" ("owner_id", "update_seq");
-- Create index "photoasset_stack_id" to table: "photo_assets"
CREATE INDEX "photoasset_stack_id" ON "photo_assets" ("stack_id");
-- Create index "photoasset_trashed_at" to table: "photo_assets"
CREATE INDEX "photoasset_trashed_at" ON "photo_assets" ("trashed_at");
-- Create "photo_embeddings" table
CREATE TABLE "photo_embeddings" ("id" uuid NOT NULL, "item_id" uuid NOT NULL, "model" character varying NOT NULL, "dim" bigint NOT NULL, "scale" real NOT NULL, "quantized" bytea NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "photoembedding_item_id_model" to table: "photo_embeddings"
CREATE UNIQUE INDEX "photoembedding_item_id_model" ON "photo_embeddings" ("item_id", "model");
-- Create index "photoembedding_model" to table: "photo_embeddings"
CREATE INDEX "photoembedding_model" ON "photo_embeddings" ("model");
-- Create "photo_faces" table
CREATE TABLE "photo_faces" ("id" uuid NOT NULL, "item_id" uuid NOT NULL, "person_id" uuid NULL, "x1" real NOT NULL, "y1" real NOT NULL, "x2" real NOT NULL, "y2" real NOT NULL, "source" character varying NOT NULL DEFAULT 'ml', "score" real NOT NULL DEFAULT 0, "hidden" boolean NOT NULL DEFAULT false, "embedding" bytea NULL, "update_seq" bigint NOT NULL DEFAULT 0, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "photoface_item_id" to table: "photo_faces"
CREATE INDEX "photoface_item_id" ON "photo_faces" ("item_id");
-- Create index "photoface_person_id" to table: "photo_faces"
CREATE INDEX "photoface_person_id" ON "photo_faces" ("person_id");
-- Create index "photoface_update_seq" to table: "photo_faces"
CREATE INDEX "photoface_update_seq" ON "photo_faces" ("update_seq");
-- Create "photo_memories" table
CREATE TABLE "photo_memories" ("id" uuid NOT NULL, "owner_id" uuid NOT NULL, "kind" character varying NOT NULL, "title" character varying NOT NULL, "subtitle" character varying NOT NULL DEFAULT '', "memory_date" timestamptz NOT NULL, "show_at" timestamptz NULL, "hide_at" timestamptz NULL, "seen" boolean NOT NULL DEFAULT false, "saved" boolean NOT NULL DEFAULT false, "item_ids" jsonb NULL, "update_seq" bigint NOT NULL DEFAULT 0, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "photomemory_owner_id_show_at" to table: "photo_memories"
CREATE INDEX "photomemory_owner_id_show_at" ON "photo_memories" ("owner_id", "show_at");
-- Create index "photomemory_owner_id_update_seq" to table: "photo_memories"
CREATE INDEX "photomemory_owner_id_update_seq" ON "photo_memories" ("owner_id", "update_seq");
-- Create "photo_partners" table
CREATE TABLE "photo_partners" ("id" uuid NOT NULL, "shared_by_id" uuid NOT NULL, "shared_with_id" uuid NOT NULL, "in_timeline" boolean NOT NULL DEFAULT true, "created_at" timestamptz NOT NULL, "update_seq" bigint NOT NULL DEFAULT 0, PRIMARY KEY ("id"));
-- Create index "photopartner_shared_by_id_shared_with_id" to table: "photo_partners"
CREATE UNIQUE INDEX "photopartner_shared_by_id_shared_with_id" ON "photo_partners" ("shared_by_id", "shared_with_id");
-- Create index "photopartner_shared_with_id" to table: "photo_partners"
CREATE INDEX "photopartner_shared_with_id" ON "photo_partners" ("shared_with_id");
-- Create "photo_people" table
CREATE TABLE "photo_people" ("id" uuid NOT NULL, "owner_id" uuid NOT NULL, "name" character varying NOT NULL DEFAULT '', "birth_date" timestamptz NULL, "cover_face_id" uuid NULL, "linked_user_id" uuid NULL, "hidden" boolean NOT NULL DEFAULT false, "favorite" boolean NOT NULL DEFAULT false, "is_pet" boolean NOT NULL DEFAULT false, "update_seq" bigint NOT NULL DEFAULT 0, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "photoperson_owner_id_update_seq" to table: "photo_people"
CREATE INDEX "photoperson_owner_id_update_seq" ON "photo_people" ("owner_id", "update_seq");
-- Create "photo_shared_links" table
CREATE TABLE "photo_shared_links" ("id" uuid NOT NULL, "owner_id" uuid NOT NULL, "token_hash" character varying NOT NULL, "slug" character varying NULL, "kind" character varying NOT NULL, "album_id" uuid NULL, "item_ids" jsonb NULL, "title" character varying NOT NULL DEFAULT '', "description" text NOT NULL DEFAULT '', "password_hash" character varying NOT NULL DEFAULT '', "expires_at" timestamptz NULL, "allow_download" boolean NOT NULL DEFAULT true, "show_exif" boolean NOT NULL DEFAULT false, "allow_upload" boolean NOT NULL DEFAULT false, "upload_target_album_id" uuid NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "photo_shared_links_slug_key" to table: "photo_shared_links"
CREATE UNIQUE INDEX "photo_shared_links_slug_key" ON "photo_shared_links" ("slug");
-- Create index "photo_shared_links_token_hash_key" to table: "photo_shared_links"
CREATE UNIQUE INDEX "photo_shared_links_token_hash_key" ON "photo_shared_links" ("token_hash");
-- Create index "photosharedlink_owner_id" to table: "photo_shared_links"
CREATE INDEX "photosharedlink_owner_id" ON "photo_shared_links" ("owner_id");
-- Create "photo_stacks" table
CREATE TABLE "photo_stacks" ("id" uuid NOT NULL, "owner_id" uuid NOT NULL, "primary_item_id" uuid NOT NULL, "kind" character varying NOT NULL DEFAULT 'manual', "update_seq" bigint NOT NULL DEFAULT 0, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "photo_stacks_primary_item_id_key" to table: "photo_stacks"
CREATE UNIQUE INDEX "photo_stacks_primary_item_id_key" ON "photo_stacks" ("primary_item_id");
-- Create index "photostack_owner_id_update_seq" to table: "photo_stacks"
CREATE INDEX "photostack_owner_id_update_seq" ON "photo_stacks" ("owner_id", "update_seq");
-- Create "photo_sync_cursors" table
CREATE TABLE "photo_sync_cursors" ("id" uuid NOT NULL, "session_id" uuid NOT NULL, "entity" character varying NOT NULL, "last_seq" bigint NOT NULL DEFAULT 0, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "photosynccursor_session_id_entity" to table: "photo_sync_cursors"
CREATE UNIQUE INDEX "photosynccursor_session_id_entity" ON "photo_sync_cursors" ("session_id", "entity");
-- Create "photo_tombstones" table
CREATE TABLE "photo_tombstones" ("id" uuid NOT NULL, "seq" bigint NOT NULL, "owner_id" uuid NOT NULL, "entity" character varying NOT NULL, "entity_id" character varying NOT NULL, "deleted_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "phototombstone_deleted_at" to table: "photo_tombstones"
CREATE INDEX "phototombstone_deleted_at" ON "photo_tombstones" ("deleted_at");
-- Create index "phototombstone_owner_id_entity_seq" to table: "photo_tombstones"
CREATE INDEX "phototombstone_owner_id_entity_seq" ON "photo_tombstones" ("owner_id", "entity", "seq");
