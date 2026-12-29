-- Disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- Create "new_track_source_mappings" table
CREATE TABLE "new_track_source_mappings" ("id" uuid NOT NULL, "user_scope" text NOT NULL DEFAULT (''), "canonical_key" text NOT NULL DEFAULT (''), "item_id" uuid NULL, "isrc" text NOT NULL DEFAULT (''), "musicbrainz_id" text NOT NULL DEFAULT (''), "plugin_id" text NOT NULL, "external_id_key" text NOT NULL DEFAULT (''), "external_id" text NOT NULL, "title" text NOT NULL DEFAULT (''), "artist" text NOT NULL DEFAULT (''), "album" text NOT NULL DEFAULT (''), "cover_url" text NOT NULL DEFAULT (''), "duration_ms" integer NOT NULL DEFAULT (0), "confidence" real NOT NULL DEFAULT (1), "pinned" bool NOT NULL DEFAULT (false), "updated_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Copy rows from old table "track_source_mappings" to new temporary table "new_track_source_mappings"
INSERT INTO "new_track_source_mappings" ("id", "canonical_key", "item_id", "isrc", "musicbrainz_id", "plugin_id", "external_id_key", "external_id", "title", "artist", "album", "cover_url", "duration_ms", "confidence", "pinned", "updated_at") SELECT "id", "canonical_key", "item_id", "isrc", "musicbrainz_id", "plugin_id", "external_id_key", "external_id", "title", "artist", "album", "cover_url", "duration_ms", "confidence", "pinned", "updated_at" FROM "track_source_mappings";
-- Drop "track_source_mappings" table after copying rows
DROP TABLE "track_source_mappings";
-- Rename temporary table "new_track_source_mappings" to "track_source_mappings"
ALTER TABLE "new_track_source_mappings" RENAME TO "track_source_mappings";
-- Create index "tracksourcemapping_user_scope_c_2fce91352a0e637f0aa3cbd4a0d35849" to table: "track_source_mappings"
CREATE UNIQUE INDEX "tracksourcemapping_user_scope_c_2fce91352a0e637f0aa3cbd4a0d35849" ON "track_source_mappings" ("user_scope", "canonical_key", "plugin_id", "external_id");
-- Create index "tracksourcemapping_item_id" to table: "track_source_mappings"
CREATE INDEX "tracksourcemapping_item_id" ON "track_source_mappings" ("item_id");
-- Create index "tracksourcemapping_plugin_id_external_id" to table: "track_source_mappings"
CREATE INDEX "tracksourcemapping_plugin_id_external_id" ON "track_source_mappings" ("plugin_id", "external_id");
-- Create index "tracksourcemapping_isrc" to table: "track_source_mappings"
CREATE INDEX "tracksourcemapping_isrc" ON "track_source_mappings" ("isrc");
-- Enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
