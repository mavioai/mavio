-- Modify "asset_exifs" table
ALTER TABLE "asset_exifs" ADD COLUMN "profile_description" character varying NOT NULL DEFAULT '', ADD COLUMN "time_zone" character varying NOT NULL DEFAULT '', ADD COLUMN "fps" double precision NULL, ADD COLUMN "bits_per_sample" bigint NULL;
-- Modify "photo_assets" table
ALTER TABLE "photo_assets" ADD COLUMN "is_offline" boolean NOT NULL DEFAULT false, ADD COLUMN "dismissed_duplicate" boolean NOT NULL DEFAULT false;
-- Create "photo_asset_metadata" table
CREATE TABLE "photo_asset_metadata" ("id" uuid NOT NULL, "item_id" uuid NOT NULL, "key" character varying NOT NULL, "value_json" text NOT NULL DEFAULT '{}', "update_seq" bigint NOT NULL DEFAULT 0, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "photoassetmetadata_item_id_key" to table: "photo_asset_metadata"
CREATE UNIQUE INDEX "photoassetmetadata_item_id_key" ON "photo_asset_metadata" ("item_id", "key");
-- Create index "photoassetmetadata_update_seq" to table: "photo_asset_metadata"
CREATE INDEX "photoassetmetadata_update_seq" ON "photo_asset_metadata" ("update_seq");
-- Create "photo_cluster_groups" table
CREATE TABLE "photo_cluster_groups" ("id" uuid NOT NULL, "name" character varying NOT NULL, "owner_id" uuid NOT NULL, "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create "photo_cluster_group_members" table
CREATE TABLE "photo_cluster_group_members" ("id" uuid NOT NULL, "group_id" uuid NOT NULL, "user_id" uuid NOT NULL, "status" character varying NOT NULL DEFAULT 'active', "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "photoclustergroupmember_group_id_user_id" to table: "photo_cluster_group_members"
CREATE UNIQUE INDEX "photoclustergroupmember_group_id_user_id" ON "photo_cluster_group_members" ("group_id", "user_id");
-- Create index "photoclustergroupmember_user_id" to table: "photo_cluster_group_members"
CREATE INDEX "photoclustergroupmember_user_id" ON "photo_cluster_group_members" ("user_id");
-- Create "photo_integrity_reports" table
CREATE TABLE "photo_integrity_reports" ("id" uuid NOT NULL, "kind" character varying NOT NULL, "library_id" uuid NOT NULL, "item_id" uuid NULL, "path" text NOT NULL, "expected_hash" character varying NOT NULL DEFAULT '', "actual_hash" character varying NOT NULL DEFAULT '', "file_size" bigint NOT NULL DEFAULT 0, "resolved" boolean NOT NULL DEFAULT false, "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "photointegrityreport_kind_resolved" to table: "photo_integrity_reports"
CREATE INDEX "photointegrityreport_kind_resolved" ON "photo_integrity_reports" ("kind", "resolved");
-- Create "photo_person_shares" table
CREATE TABLE "photo_person_shares" ("id" uuid NOT NULL, "person_id" uuid NOT NULL, "shared_with_user_id" uuid NOT NULL, "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "photopersonshare_person_id_shared_with_user_id" to table: "photo_person_shares"
CREATE UNIQUE INDEX "photopersonshare_person_id_shared_with_user_id" ON "photo_person_shares" ("person_id", "shared_with_user_id");
-- Create index "photopersonshare_shared_with_user_id" to table: "photo_person_shares"
CREATE INDEX "photopersonshare_shared_with_user_id" ON "photo_person_shares" ("shared_with_user_id");
-- Create "photo_storage_moves" table
CREATE TABLE "photo_storage_moves" ("id" uuid NOT NULL, "item_id" uuid NOT NULL, "old_path" text NOT NULL, "new_path" text NOT NULL, "status" character varying NOT NULL DEFAULT 'done', "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create "photo_tags" table
CREATE TABLE "photo_tags" ("id" uuid NOT NULL, "owner_id" uuid NOT NULL, "name" character varying NOT NULL, "value" character varying NOT NULL, "parent_id" uuid NULL, "color" character varying NOT NULL DEFAULT '', "update_seq" bigint NOT NULL DEFAULT 0, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "phototag_owner_id_value" to table: "photo_tags"
CREATE UNIQUE INDEX "phototag_owner_id_value" ON "photo_tags" ("owner_id", "value");
-- Create index "phototag_parent_id" to table: "photo_tags"
CREATE INDEX "phototag_parent_id" ON "photo_tags" ("parent_id");
-- Create "photo_tag_assets" table
CREATE TABLE "photo_tag_assets" ("id" uuid NOT NULL, "tag_id" uuid NOT NULL, "item_id" uuid NOT NULL, "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "phototagasset_item_id" to table: "photo_tag_assets"
CREATE INDEX "phototagasset_item_id" ON "photo_tag_assets" ("item_id");
-- Create index "phototagasset_tag_id_item_id" to table: "photo_tag_assets"
CREATE UNIQUE INDEX "phototagasset_tag_id_item_id" ON "photo_tag_assets" ("tag_id", "item_id");
-- Create "photo_upload_sessions" table
CREATE TABLE "photo_upload_sessions" ("id" character varying NOT NULL, "user_id" uuid NOT NULL, "library_id" uuid NOT NULL, "temp_path" character varying NOT NULL, "filename" character varying NOT NULL, "content_type" character varying NOT NULL DEFAULT '', "expected_sha256" character varying NOT NULL DEFAULT '', "device_id" character varying NOT NULL DEFAULT '', "device_asset_id" character varying NOT NULL DEFAULT '', "taken_at" timestamptz NULL, "local_offset_minutes" bigint NOT NULL DEFAULT 0, "live_photo_video_id" uuid NULL, "is_live_photo_motion" boolean NOT NULL DEFAULT false, "album_id" uuid NULL, "expected_length" bigint NOT NULL DEFAULT 0, "offset" bigint NOT NULL DEFAULT 0, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "photouploadsession_updated_at" to table: "photo_upload_sessions"
CREATE INDEX "photouploadsession_updated_at" ON "photo_upload_sessions" ("updated_at");
-- Create index "photouploadsession_user_id_device_asset_id" to table: "photo_upload_sessions"
CREATE INDEX "photouploadsession_user_id_device_asset_id" ON "photo_upload_sessions" ("user_id", "device_asset_id");
-- Create index "photouploadsession_user_id_expected_sha256" to table: "photo_upload_sessions"
CREATE INDEX "photouploadsession_user_id_expected_sha256" ON "photo_upload_sessions" ("user_id", "expected_sha256");
-- Create "photo_user_settings" table
CREATE TABLE "photo_user_settings" ("user_id" uuid NOT NULL, "quota_bytes" bigint NOT NULL DEFAULT 0, "storage_label" character varying NOT NULL DEFAULT '', "memories_enabled" boolean NOT NULL DEFAULT true, "memory_slide_ms" bigint NOT NULL DEFAULT 5000, "archive_split_mb" bigint NOT NULL DEFAULT 4096, "include_motion_in_download" boolean NOT NULL DEFAULT true, "hover_play_live" boolean NOT NULL DEFAULT true, "show_original_in_lightbox" boolean NOT NULL DEFAULT false, "confirm_permanent_delete" boolean NOT NULL DEFAULT true, "people_min_faces" bigint NOT NULL DEFAULT 3, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("user_id"));
-- Create "photo_workflows" table
CREATE TABLE "photo_workflows" ("id" uuid NOT NULL, "owner_id" uuid NOT NULL, "name" character varying NOT NULL, "description" text NOT NULL DEFAULT '', "enabled" boolean NOT NULL DEFAULT true, "trigger" character varying NOT NULL DEFAULT 'asset_create', "filters_json" text NOT NULL DEFAULT '{}', "actions_json" text NOT NULL DEFAULT '[]', "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "photoworkflow_owner_id_enabled" to table: "photo_workflows"
CREATE INDEX "photoworkflow_owner_id_enabled" ON "photo_workflows" ("owner_id", "enabled");
-- Create "photo_workflow_logs" table
CREATE TABLE "photo_workflow_logs" ("id" uuid NOT NULL, "workflow_id" uuid NOT NULL, "item_id" uuid NOT NULL, "status" character varying NOT NULL DEFAULT 'ok', "message" text NOT NULL DEFAULT '', "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "photoworkflowlog_workflow_id_created_at" to table: "photo_workflow_logs"
CREATE INDEX "photoworkflowlog_workflow_id_created_at" ON "photo_workflow_logs" ("workflow_id", "created_at");
