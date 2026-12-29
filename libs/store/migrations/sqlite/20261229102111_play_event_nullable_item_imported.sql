-- Disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- Create "new_play_events" table
CREATE TABLE "new_play_events" ("id" uuid NOT NULL, "item_id" uuid NULL, "album_id" uuid NULL, "artist_name" text NOT NULL DEFAULT (''), "played_at" datetime NOT NULL, "duration_played" integer NOT NULL DEFAULT (0), "track_duration" integer NOT NULL DEFAULT (0), "completed" bool NOT NULL DEFAULT (false), "source" text NOT NULL DEFAULT ('library'), "scrobbled" bool NOT NULL DEFAULT (false), "imported" bool NOT NULL DEFAULT (false), "external_key" text NOT NULL DEFAULT (''), "plugin_id" text NOT NULL DEFAULT (''), "plugin_name" text NOT NULL DEFAULT (''), "external_id_key" text NOT NULL DEFAULT (''), "external_id" text NOT NULL DEFAULT (''), "title" text NOT NULL DEFAULT (''), "album_name" text NOT NULL DEFAULT (''), "cover_url" text NOT NULL DEFAULT (''), "artist_id" text NOT NULL DEFAULT (''), "album_ext_id" text NOT NULL DEFAULT (''), "user_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "play_events_users_play_events" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE);
-- Copy rows from old table "play_events" to new temporary table "new_play_events"
INSERT INTO "new_play_events" ("id", "item_id", "album_id", "artist_name", "played_at", "duration_played", "track_duration", "completed", "source", "scrobbled", "external_key", "plugin_id", "plugin_name", "external_id_key", "external_id", "title", "album_name", "cover_url", "artist_id", "album_ext_id", "user_id") SELECT "id", "item_id", "album_id", "artist_name", "played_at", "duration_played", "track_duration", "completed", "source", "scrobbled", "external_key", "plugin_id", "plugin_name", "external_id_key", "external_id", "title", "album_name", "cover_url", "artist_id", "album_ext_id", "user_id" FROM "play_events";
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
-- Enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
