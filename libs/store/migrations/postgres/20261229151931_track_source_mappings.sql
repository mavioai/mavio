-- Create "track_source_mappings" table
CREATE TABLE "track_source_mappings" ("id" uuid NOT NULL, "canonical_key" character varying NOT NULL DEFAULT '', "item_id" uuid NULL, "isrc" character varying NOT NULL DEFAULT '', "musicbrainz_id" character varying NOT NULL DEFAULT '', "plugin_id" character varying NOT NULL, "external_id_key" character varying NOT NULL DEFAULT '', "external_id" character varying NOT NULL, "title" character varying NOT NULL DEFAULT '', "artist" character varying NOT NULL DEFAULT '', "album" character varying NOT NULL DEFAULT '', "cover_url" character varying NOT NULL DEFAULT '', "duration_ms" bigint NOT NULL DEFAULT 0, "confidence" double precision NOT NULL DEFAULT 1, "pinned" boolean NOT NULL DEFAULT false, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "tracksourcemapping_canonical_key_plugin_id_external_id" to table: "track_source_mappings"
CREATE UNIQUE INDEX "tracksourcemapping_canonical_key_plugin_id_external_id" ON "track_source_mappings" ("canonical_key", "plugin_id", "external_id");
-- Create index "tracksourcemapping_isrc" to table: "track_source_mappings"
CREATE INDEX "tracksourcemapping_isrc" ON "track_source_mappings" ("isrc");
-- Create index "tracksourcemapping_item_id" to table: "track_source_mappings"
CREATE INDEX "tracksourcemapping_item_id" ON "track_source_mappings" ("item_id");
-- Create index "tracksourcemapping_plugin_id_external_id" to table: "track_source_mappings"
CREATE INDEX "tracksourcemapping_plugin_id_external_id" ON "track_source_mappings" ("plugin_id", "external_id");
