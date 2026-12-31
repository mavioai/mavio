-- Disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- Create "new_asset_exifs" table
CREATE TABLE "new_asset_exifs" ("item_id" uuid NOT NULL, "make" text NOT NULL DEFAULT (''), "model" text NOT NULL DEFAULT (''), "lens_model" text NOT NULL DEFAULT (''), "focal_length" real NULL, "f_number" real NULL, "exposure_time" text NOT NULL DEFAULT (''), "iso" integer NULL, "orientation" integer NOT NULL DEFAULT (0), "colorspace" text NOT NULL DEFAULT (''), "profile_description" text NOT NULL DEFAULT (''), "is_hdr" bool NOT NULL DEFAULT (false), "projection_type" text NOT NULL DEFAULT (''), "time_zone" text NOT NULL DEFAULT (''), "fps" real NULL, "bits_per_sample" integer NULL, "latitude" real NULL, "longitude" real NULL, "geohash" text NOT NULL DEFAULT (''), "country" text NOT NULL DEFAULT (''), "state" text NOT NULL DEFAULT (''), "city" text NOT NULL DEFAULT (''), "live_photo_cid" text NOT NULL DEFAULT (''), "auto_stack_id" text NOT NULL DEFAULT (''), "description" text NOT NULL DEFAULT (''), "rating" integer NULL, "tags" json NULL, "locked_fields" json NULL, "update_seq" integer NOT NULL DEFAULT (0), "updated_at" datetime NOT NULL, PRIMARY KEY ("item_id"));
-- Copy rows from old table "asset_exifs" to new temporary table "new_asset_exifs"
INSERT INTO "new_asset_exifs" ("item_id", "make", "model", "lens_model", "focal_length", "f_number", "exposure_time", "iso", "orientation", "colorspace", "is_hdr", "projection_type", "latitude", "longitude", "geohash", "country", "state", "city", "live_photo_cid", "auto_stack_id", "description", "rating", "tags", "locked_fields", "update_seq", "updated_at") SELECT "item_id", "make", "model", "lens_model", "focal_length", "f_number", "exposure_time", "iso", "orientation", "colorspace", "is_hdr", "projection_type", "latitude", "longitude", "geohash", "country", "state", "city", "live_photo_cid", "auto_stack_id", "description", "rating", "tags", "locked_fields", "update_seq", "updated_at" FROM "asset_exifs";
-- Drop "asset_exifs" table after copying rows
DROP TABLE "asset_exifs";
-- Rename temporary table "new_asset_exifs" to "asset_exifs"
ALTER TABLE "new_asset_exifs" RENAME TO "asset_exifs";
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
-- Create "new_photo_assets" table
CREATE TABLE "new_photo_assets" ("item_id" uuid NOT NULL, "library_id" uuid NOT NULL, "owner_id" uuid NOT NULL, "media_type" text NOT NULL DEFAULT ('image'), "original_file_name" text NOT NULL DEFAULT (''), "taken_at" datetime NOT NULL, "local_offset_minutes" integer NOT NULL DEFAULT (0), "local_taken_date" integer NOT NULL DEFAULT (0), "taken_month" integer NOT NULL DEFAULT (0), "width" integer NOT NULL DEFAULT (0), "height" integer NOT NULL DEFAULT (0), "aspect_ratio" real NOT NULL DEFAULT (1), "duration_ms" integer NOT NULL DEFAULT (0), "file_size" integer NOT NULL DEFAULT (0), "content_hash" blob NULL, "phash" integer NOT NULL DEFAULT (0), "thumbhash" blob NULL, "palette" json NULL, "visibility" text NOT NULL DEFAULT ('timeline'), "live_photo_video_id" uuid NULL, "motion_offset" integer NOT NULL DEFAULT (0), "motion_length" integer NOT NULL DEFAULT (0), "stack_id" uuid NULL, "duplicate_group_id" uuid NULL, "device_id" text NOT NULL DEFAULT (''), "device_asset_id" text NOT NULL DEFAULT (''), "is_edited" bool NOT NULL DEFAULT (false), "is_offline" bool NOT NULL DEFAULT (false), "dismissed_duplicate" bool NOT NULL DEFAULT (false), "trashed_at" datetime NULL, "update_seq" integer NOT NULL DEFAULT (0), "created_at" datetime NOT NULL, "updated_at" datetime NOT NULL, PRIMARY KEY ("item_id"));
-- Copy rows from old table "photo_assets" to new temporary table "new_photo_assets"
INSERT INTO "new_photo_assets" ("item_id", "library_id", "owner_id", "media_type", "original_file_name", "taken_at", "local_offset_minutes", "local_taken_date", "taken_month", "width", "height", "aspect_ratio", "duration_ms", "file_size", "content_hash", "phash", "thumbhash", "palette", "visibility", "live_photo_video_id", "motion_offset", "motion_length", "stack_id", "duplicate_group_id", "device_id", "device_asset_id", "is_edited", "trashed_at", "update_seq", "created_at", "updated_at") SELECT "item_id", "library_id", "owner_id", "media_type", "original_file_name", "taken_at", "local_offset_minutes", "local_taken_date", "taken_month", "width", "height", "aspect_ratio", "duration_ms", "file_size", "content_hash", "phash", "thumbhash", "palette", "visibility", "live_photo_video_id", "motion_offset", "motion_length", "stack_id", "duplicate_group_id", "device_id", "device_asset_id", "is_edited", "trashed_at", "update_seq", "created_at", "updated_at" FROM "photo_assets";
-- Drop "photo_assets" table after copying rows
DROP TABLE "photo_assets";
-- Rename temporary table "new_photo_assets" to "photo_assets"
ALTER TABLE "new_photo_assets" RENAME TO "photo_assets";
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
-- Create "photo_asset_metadata" table
CREATE TABLE "photo_asset_metadata" ("id" uuid NOT NULL, "item_id" uuid NOT NULL, "key" text NOT NULL, "value_json" text NOT NULL DEFAULT ('{}'), "update_seq" integer NOT NULL DEFAULT (0), "updated_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "photoassetmetadata_item_id_key" to table: "photo_asset_metadata"
CREATE UNIQUE INDEX "photoassetmetadata_item_id_key" ON "photo_asset_metadata" ("item_id", "key");
-- Create index "photoassetmetadata_update_seq" to table: "photo_asset_metadata"
CREATE INDEX "photoassetmetadata_update_seq" ON "photo_asset_metadata" ("update_seq");
-- Create "photo_cluster_groups" table
CREATE TABLE "photo_cluster_groups" ("id" uuid NOT NULL, "name" text NOT NULL, "owner_id" uuid NOT NULL, "created_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create "photo_cluster_group_members" table
CREATE TABLE "photo_cluster_group_members" ("id" uuid NOT NULL, "group_id" uuid NOT NULL, "user_id" uuid NOT NULL, "status" text NOT NULL DEFAULT ('active'), "created_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "photoclustergroupmember_group_id_user_id" to table: "photo_cluster_group_members"
CREATE UNIQUE INDEX "photoclustergroupmember_group_id_user_id" ON "photo_cluster_group_members" ("group_id", "user_id");
-- Create index "photoclustergroupmember_user_id" to table: "photo_cluster_group_members"
CREATE INDEX "photoclustergroupmember_user_id" ON "photo_cluster_group_members" ("user_id");
-- Create "photo_integrity_reports" table
CREATE TABLE "photo_integrity_reports" ("id" uuid NOT NULL, "kind" text NOT NULL, "library_id" uuid NOT NULL, "item_id" uuid NULL, "path" text NOT NULL, "expected_hash" text NOT NULL DEFAULT (''), "actual_hash" text NOT NULL DEFAULT (''), "file_size" integer NOT NULL DEFAULT (0), "resolved" bool NOT NULL DEFAULT (false), "created_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "photointegrityreport_kind_resolved" to table: "photo_integrity_reports"
CREATE INDEX "photointegrityreport_kind_resolved" ON "photo_integrity_reports" ("kind", "resolved");
-- Create "photo_person_shares" table
CREATE TABLE "photo_person_shares" ("id" uuid NOT NULL, "person_id" uuid NOT NULL, "shared_with_user_id" uuid NOT NULL, "created_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "photopersonshare_person_id_shared_with_user_id" to table: "photo_person_shares"
CREATE UNIQUE INDEX "photopersonshare_person_id_shared_with_user_id" ON "photo_person_shares" ("person_id", "shared_with_user_id");
-- Create index "photopersonshare_shared_with_user_id" to table: "photo_person_shares"
CREATE INDEX "photopersonshare_shared_with_user_id" ON "photo_person_shares" ("shared_with_user_id");
-- Create "photo_storage_moves" table
CREATE TABLE "photo_storage_moves" ("id" uuid NOT NULL, "item_id" uuid NOT NULL, "old_path" text NOT NULL, "new_path" text NOT NULL, "status" text NOT NULL DEFAULT ('done'), "created_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create "photo_tags" table
CREATE TABLE "photo_tags" ("id" uuid NOT NULL, "owner_id" uuid NOT NULL, "name" text NOT NULL, "value" text NOT NULL, "parent_id" uuid NULL, "color" text NOT NULL DEFAULT (''), "update_seq" integer NOT NULL DEFAULT (0), "created_at" datetime NOT NULL, "updated_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "phototag_owner_id_value" to table: "photo_tags"
CREATE UNIQUE INDEX "phototag_owner_id_value" ON "photo_tags" ("owner_id", "value");
-- Create index "phototag_parent_id" to table: "photo_tags"
CREATE INDEX "phototag_parent_id" ON "photo_tags" ("parent_id");
-- Create "photo_tag_assets" table
CREATE TABLE "photo_tag_assets" ("id" uuid NOT NULL, "tag_id" uuid NOT NULL, "item_id" uuid NOT NULL, "created_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "phototagasset_tag_id_item_id" to table: "photo_tag_assets"
CREATE UNIQUE INDEX "phototagasset_tag_id_item_id" ON "photo_tag_assets" ("tag_id", "item_id");
-- Create index "phototagasset_item_id" to table: "photo_tag_assets"
CREATE INDEX "phototagasset_item_id" ON "photo_tag_assets" ("item_id");
-- Create "photo_upload_sessions" table
CREATE TABLE "photo_upload_sessions" ("id" text NOT NULL, "user_id" uuid NOT NULL, "library_id" uuid NOT NULL, "temp_path" text NOT NULL, "filename" text NOT NULL, "content_type" text NOT NULL DEFAULT (''), "expected_sha256" text NOT NULL DEFAULT (''), "device_id" text NOT NULL DEFAULT (''), "device_asset_id" text NOT NULL DEFAULT (''), "taken_at" datetime NULL, "local_offset_minutes" integer NOT NULL DEFAULT (0), "live_photo_video_id" uuid NULL, "is_live_photo_motion" bool NOT NULL DEFAULT (false), "album_id" uuid NULL, "expected_length" integer NOT NULL DEFAULT (0), "offset" integer NOT NULL DEFAULT (0), "created_at" datetime NOT NULL, "updated_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "photouploadsession_user_id_expected_sha256" to table: "photo_upload_sessions"
CREATE INDEX "photouploadsession_user_id_expected_sha256" ON "photo_upload_sessions" ("user_id", "expected_sha256");
-- Create index "photouploadsession_user_id_device_asset_id" to table: "photo_upload_sessions"
CREATE INDEX "photouploadsession_user_id_device_asset_id" ON "photo_upload_sessions" ("user_id", "device_asset_id");
-- Create index "photouploadsession_updated_at" to table: "photo_upload_sessions"
CREATE INDEX "photouploadsession_updated_at" ON "photo_upload_sessions" ("updated_at");
-- Create "photo_user_settings" table
CREATE TABLE "photo_user_settings" ("user_id" uuid NOT NULL, "quota_bytes" integer NOT NULL DEFAULT (0), "storage_label" text NOT NULL DEFAULT (''), "memories_enabled" bool NOT NULL DEFAULT (true), "memory_slide_ms" integer NOT NULL DEFAULT (5000), "archive_split_mb" integer NOT NULL DEFAULT (4096), "include_motion_in_download" bool NOT NULL DEFAULT (true), "hover_play_live" bool NOT NULL DEFAULT (true), "show_original_in_lightbox" bool NOT NULL DEFAULT (false), "confirm_permanent_delete" bool NOT NULL DEFAULT (true), "people_min_faces" integer NOT NULL DEFAULT (3), "updated_at" datetime NOT NULL, PRIMARY KEY ("user_id"));
-- Create "photo_workflows" table
CREATE TABLE "photo_workflows" ("id" uuid NOT NULL, "owner_id" uuid NOT NULL, "name" text NOT NULL, "description" text NOT NULL DEFAULT (''), "enabled" bool NOT NULL DEFAULT (true), "trigger" text NOT NULL DEFAULT ('asset_create'), "filters_json" text NOT NULL DEFAULT ('{}'), "actions_json" text NOT NULL DEFAULT ('[]'), "created_at" datetime NOT NULL, "updated_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "photoworkflow_owner_id_enabled" to table: "photo_workflows"
CREATE INDEX "photoworkflow_owner_id_enabled" ON "photo_workflows" ("owner_id", "enabled");
-- Create "photo_workflow_logs" table
CREATE TABLE "photo_workflow_logs" ("id" uuid NOT NULL, "workflow_id" uuid NOT NULL, "item_id" uuid NOT NULL, "status" text NOT NULL DEFAULT ('ok'), "message" text NOT NULL DEFAULT (''), "created_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "photoworkflowlog_workflow_id_created_at" to table: "photo_workflow_logs"
CREATE INDEX "photoworkflowlog_workflow_id_created_at" ON "photo_workflow_logs" ("workflow_id", "created_at");
-- Enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
