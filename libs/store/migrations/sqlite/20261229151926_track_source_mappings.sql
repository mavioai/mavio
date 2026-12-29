-- Create "track_source_mappings" table
CREATE TABLE "track_source_mappings" ("id" uuid NOT NULL, "canonical_key" text NOT NULL DEFAULT (''), "item_id" uuid NULL, "isrc" text NOT NULL DEFAULT (''), "musicbrainz_id" text NOT NULL DEFAULT (''), "plugin_id" text NOT NULL, "external_id_key" text NOT NULL DEFAULT (''), "external_id" text NOT NULL, "title" text NOT NULL DEFAULT (''), "artist" text NOT NULL DEFAULT (''), "album" text NOT NULL DEFAULT (''), "cover_url" text NOT NULL DEFAULT (''), "duration_ms" integer NOT NULL DEFAULT (0), "confidence" real NOT NULL DEFAULT (1), "pinned" bool NOT NULL DEFAULT (false), "updated_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "tracksourcemapping_canonical_key_plugin_id_external_id" to table: "track_source_mappings"
CREATE UNIQUE INDEX "tracksourcemapping_canonical_key_plugin_id_external_id" ON "track_source_mappings" ("canonical_key", "plugin_id", "external_id");
-- Create index "tracksourcemapping_item_id" to table: "track_source_mappings"
CREATE INDEX "tracksourcemapping_item_id" ON "track_source_mappings" ("item_id");
-- Create index "tracksourcemapping_plugin_id_external_id" to table: "track_source_mappings"
CREATE INDEX "tracksourcemapping_plugin_id_external_id" ON "track_source_mappings" ("plugin_id", "external_id");
-- Create index "tracksourcemapping_isrc" to table: "track_source_mappings"
CREATE INDEX "tracksourcemapping_isrc" ON "track_source_mappings" ("isrc");
