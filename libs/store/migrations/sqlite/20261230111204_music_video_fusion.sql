-- Disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- Create "new_play_queues" table
CREATE TABLE "new_play_queues" ("id" uuid NOT NULL, "device_id" text NOT NULL DEFAULT (''), "item_ids" json NULL, "entries" json NULL, "playback_mode" text NOT NULL DEFAULT ('audio'), "current_index" integer NOT NULL DEFAULT (0), "position" integer NOT NULL DEFAULT (0), "shuffle" bool NOT NULL DEFAULT (false), "repeat_mode" text NOT NULL DEFAULT (''), "updated_at" datetime NOT NULL, "user_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "play_queues_users_play_queues" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE);
-- Copy rows from old table "play_queues" to new temporary table "new_play_queues"
INSERT INTO "new_play_queues" ("id", "device_id", "item_ids", "entries", "current_index", "position", "shuffle", "repeat_mode", "updated_at", "user_id") SELECT "id", "device_id", "item_ids", "entries", "current_index", "position", "shuffle", "repeat_mode", "updated_at", "user_id" FROM "play_queues";
-- Drop "play_queues" table after copying rows
DROP TABLE "play_queues";
-- Rename temporary table "new_play_queues" to "play_queues"
ALTER TABLE "new_play_queues" RENAME TO "play_queues";
-- Create index "playqueue_user_id_device_id" to table: "play_queues"
CREATE UNIQUE INDEX "playqueue_user_id_device_id" ON "play_queues" ("user_id", "device_id");
-- Create index "playqueue_user_id_updated_at" to table: "play_queues"
CREATE INDEX "playqueue_user_id_updated_at" ON "play_queues" ("user_id", "updated_at");
-- Create "new_music_playlist_entries" table
CREATE TABLE "new_music_playlist_entries" ("id" uuid NOT NULL, "position" integer NOT NULL DEFAULT (0), "item_id" uuid NULL, "plugin_id" text NOT NULL DEFAULT (''), "plugin_name" text NOT NULL DEFAULT (''), "external_id_key" text NOT NULL DEFAULT (''), "external_id" text NOT NULL DEFAULT (''), "title" text NOT NULL DEFAULT (''), "artist" text NOT NULL DEFAULT (''), "artist_id" text NOT NULL DEFAULT (''), "album" text NOT NULL DEFAULT (''), "album_id" text NOT NULL DEFAULT (''), "cover_url" text NOT NULL DEFAULT (''), "duration_ms" integer NOT NULL DEFAULT (0), "media_type" text NOT NULL DEFAULT ('audio'), "mv_id" text NOT NULL DEFAULT (''), "added_at" datetime NOT NULL, "playlist_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "music_playlist_entries_items_mixed_entries" FOREIGN KEY ("playlist_id") REFERENCES "items" ("id") ON DELETE CASCADE);
-- Copy rows from old table "music_playlist_entries" to new temporary table "new_music_playlist_entries"
INSERT INTO "new_music_playlist_entries" ("id", "position", "item_id", "plugin_id", "plugin_name", "external_id_key", "external_id", "title", "artist", "artist_id", "album", "album_id", "cover_url", "duration_ms", "added_at", "playlist_id") SELECT "id", "position", "item_id", "plugin_id", "plugin_name", "external_id_key", "external_id", "title", "artist", "artist_id", "album", "album_id", "cover_url", "duration_ms", "added_at", "playlist_id" FROM "music_playlist_entries";
-- Drop "music_playlist_entries" table after copying rows
DROP TABLE "music_playlist_entries";
-- Rename temporary table "new_music_playlist_entries" to "music_playlist_entries"
ALTER TABLE "new_music_playlist_entries" RENAME TO "music_playlist_entries";
-- Create index "mixedplaylistentry_playlist_id_position" to table: "music_playlist_entries"
CREATE INDEX "mixedplaylistentry_playlist_id_position" ON "music_playlist_entries" ("playlist_id", "position");
-- Create "new_play_events" table
CREATE TABLE "new_play_events" ("id" uuid NOT NULL, "item_id" uuid NULL, "album_id" uuid NULL, "artist_name" text NOT NULL DEFAULT (''), "played_at" datetime NOT NULL, "duration_played" integer NOT NULL DEFAULT (0), "track_duration" integer NOT NULL DEFAULT (0), "completed" bool NOT NULL DEFAULT (false), "source" text NOT NULL DEFAULT ('library'), "content_kind" text NOT NULL DEFAULT ('track'), "scrobbled" bool NOT NULL DEFAULT (false), "imported" bool NOT NULL DEFAULT (false), "external_key" text NOT NULL DEFAULT (''), "plugin_id" text NOT NULL DEFAULT (''), "plugin_name" text NOT NULL DEFAULT (''), "external_id_key" text NOT NULL DEFAULT (''), "external_id" text NOT NULL DEFAULT (''), "title" text NOT NULL DEFAULT (''), "album_name" text NOT NULL DEFAULT (''), "cover_url" text NOT NULL DEFAULT (''), "artist_id" text NOT NULL DEFAULT (''), "album_ext_id" text NOT NULL DEFAULT (''), "user_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "play_events_users_play_events" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE);
-- Copy rows from old table "play_events" to new temporary table "new_play_events"
INSERT INTO "new_play_events" ("id", "item_id", "album_id", "artist_name", "played_at", "duration_played", "track_duration", "completed", "source", "scrobbled", "imported", "external_key", "plugin_id", "plugin_name", "external_id_key", "external_id", "title", "album_name", "cover_url", "artist_id", "album_ext_id", "user_id") SELECT "id", "item_id", "album_id", "artist_name", "played_at", "duration_played", "track_duration", "completed", "source", "scrobbled", "imported", "external_key", "plugin_id", "plugin_name", "external_id_key", "external_id", "title", "album_name", "cover_url", "artist_id", "album_ext_id", "user_id" FROM "play_events";
-- Drop "play_events" table after copying rows
DROP TABLE "play_events";
-- Rename temporary table "new_play_events" to "play_events"
ALTER TABLE "new_play_events" RENAME TO "play_events";
-- Create index "playevent_user_id_played_at" to table: "play_events"
CREATE INDEX "playevent_user_id_played_at" ON "play_events" ("user_id", "played_at");
-- Create index "playevent_user_id_item_id_played_at" to table: "play_events"
CREATE INDEX "playevent_user_id_item_id_played_at" ON "play_events" ("user_id", "item_id", "played_at");
-- Create index "playevent_user_id_external_key_played_at" to table: "play_events"
CREATE INDEX "playevent_user_id_external_key_played_at" ON "play_events" ("user_id", "external_key", "played_at");
-- Create index "playevent_completed_scrobbled_played_at" to table: "play_events"
CREATE INDEX "playevent_completed_scrobbled_played_at" ON "play_events" ("completed", "scrobbled", "played_at");
-- Create "new_track_source_mappings" table
CREATE TABLE "new_track_source_mappings" ("id" uuid NOT NULL, "user_scope" text NOT NULL DEFAULT (''), "canonical_key" text NOT NULL DEFAULT (''), "media_type" text NOT NULL DEFAULT ('audio'), "item_id" uuid NULL, "isrc" text NOT NULL DEFAULT (''), "musicbrainz_id" text NOT NULL DEFAULT (''), "plugin_id" text NOT NULL, "external_id_key" text NOT NULL DEFAULT (''), "external_id" text NOT NULL, "title" text NOT NULL DEFAULT (''), "artist" text NOT NULL DEFAULT (''), "album" text NOT NULL DEFAULT (''), "cover_url" text NOT NULL DEFAULT (''), "duration_ms" integer NOT NULL DEFAULT (0), "confidence" real NOT NULL DEFAULT (1), "pinned" bool NOT NULL DEFAULT (false), "updated_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Copy rows from old table "track_source_mappings" to new temporary table "new_track_source_mappings"
INSERT INTO "new_track_source_mappings" ("id", "user_scope", "canonical_key", "item_id", "isrc", "musicbrainz_id", "plugin_id", "external_id_key", "external_id", "title", "artist", "album", "cover_url", "duration_ms", "confidence", "pinned", "updated_at") SELECT "id", "user_scope", "canonical_key", "item_id", "isrc", "musicbrainz_id", "plugin_id", "external_id_key", "external_id", "title", "artist", "album", "cover_url", "duration_ms", "confidence", "pinned", "updated_at" FROM "track_source_mappings";
-- Drop "track_source_mappings" table after copying rows
DROP TABLE "track_source_mappings";
-- Rename temporary table "new_track_source_mappings" to "track_source_mappings"
ALTER TABLE "new_track_source_mappings" RENAME TO "track_source_mappings";
-- Create index "tracksourcemapping_user_scope_c_d6d15640516e2b35a6d1dd746251945f" to table: "track_source_mappings"
CREATE UNIQUE INDEX "tracksourcemapping_user_scope_c_d6d15640516e2b35a6d1dd746251945f" ON "track_source_mappings" ("user_scope", "canonical_key", "media_type", "plugin_id", "external_id");
-- Create index "tracksourcemapping_item_id" to table: "track_source_mappings"
CREATE INDEX "tracksourcemapping_item_id" ON "track_source_mappings" ("item_id");
-- Create index "tracksourcemapping_plugin_id_external_id" to table: "track_source_mappings"
CREATE INDEX "tracksourcemapping_plugin_id_external_id" ON "track_source_mappings" ("plugin_id", "external_id");
-- Create index "tracksourcemapping_isrc" to table: "track_source_mappings"
CREATE INDEX "tracksourcemapping_isrc" ON "track_source_mappings" ("isrc");
-- Enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
