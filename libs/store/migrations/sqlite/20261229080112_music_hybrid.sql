-- Disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- Create "new_play_events" table
CREATE TABLE "new_play_events" ("id" uuid NOT NULL, "item_id" uuid NOT NULL, "album_id" uuid NULL, "artist_name" text NOT NULL DEFAULT (''), "played_at" datetime NOT NULL, "duration_played" integer NOT NULL DEFAULT (0), "track_duration" integer NOT NULL DEFAULT (0), "completed" bool NOT NULL DEFAULT (false), "source" text NOT NULL DEFAULT ('library'), "scrobbled" bool NOT NULL DEFAULT (false), "external_key" text NOT NULL DEFAULT (''), "plugin_id" text NOT NULL DEFAULT (''), "plugin_name" text NOT NULL DEFAULT (''), "external_id_key" text NOT NULL DEFAULT (''), "external_id" text NOT NULL DEFAULT (''), "title" text NOT NULL DEFAULT (''), "album_name" text NOT NULL DEFAULT (''), "cover_url" text NOT NULL DEFAULT (''), "artist_id" text NOT NULL DEFAULT (''), "album_ext_id" text NOT NULL DEFAULT (''), "user_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "play_events_users_play_events" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE);
-- Copy rows from old table "play_events" to new temporary table "new_play_events"
INSERT INTO "new_play_events" ("id", "item_id", "album_id", "artist_name", "played_at", "duration_played", "track_duration", "completed", "source", "scrobbled", "user_id") SELECT "id", "item_id", "album_id", "artist_name", "played_at", "duration_played", "track_duration", "completed", "source", "scrobbled", "user_id" FROM "play_events";
-- Drop "play_events" table after copying rows
DROP TABLE "play_events";
-- Rename temporary table "new_play_events" to "play_events"
ALTER TABLE "new_play_events" RENAME TO "play_events";
-- Create index "playevent_user_id_played_at" to table: "play_events"
CREATE INDEX "playevent_user_id_played_at" ON "play_events" ("user_id", "played_at");
-- Create index "playevent_user_id_item_id_played_at" to table: "play_events"
CREATE INDEX "playevent_user_id_item_id_played_at" ON "play_events" ("user_id", "item_id", "played_at");
-- Create "music_playlist_entries" table
CREATE TABLE "music_playlist_entries" ("id" uuid NOT NULL, "position" integer NOT NULL DEFAULT (0), "item_id" uuid NULL, "plugin_id" text NOT NULL DEFAULT (''), "plugin_name" text NOT NULL DEFAULT (''), "external_id_key" text NOT NULL DEFAULT (''), "external_id" text NOT NULL DEFAULT (''), "title" text NOT NULL DEFAULT (''), "artist" text NOT NULL DEFAULT (''), "artist_id" text NOT NULL DEFAULT (''), "album" text NOT NULL DEFAULT (''), "album_id" text NOT NULL DEFAULT (''), "cover_url" text NOT NULL DEFAULT (''), "duration_ms" integer NOT NULL DEFAULT (0), "added_at" datetime NOT NULL, "playlist_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "music_playlist_entries_items_mixed_entries" FOREIGN KEY ("playlist_id") REFERENCES "items" ("id") ON DELETE CASCADE);
-- Create index "mixedplaylistentry_playlist_id_position" to table: "music_playlist_entries"
CREATE INDEX "mixedplaylistentry_playlist_id_position" ON "music_playlist_entries" ("playlist_id", "position");
-- Enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
