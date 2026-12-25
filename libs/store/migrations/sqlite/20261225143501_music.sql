-- Disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- Create "new_media_sources" table
CREATE TABLE "new_media_sources" ("id" uuid NOT NULL, "ord" integer NOT NULL, "path" text NOT NULL, "parts" json NULL, "disc" text NOT NULL DEFAULT (''), "name" text NOT NULL DEFAULT (''), "edition" text NOT NULL DEFAULT (''), "hard_sub_language" text NOT NULL DEFAULT (''), "uncensored" text NOT NULL DEFAULT (''), "container" text NOT NULL DEFAULT (''), "size" integer NOT NULL DEFAULT (0), "modified" datetime NULL, "duration" integer NOT NULL DEFAULT (0), "cue_start" integer NOT NULL DEFAULT (0), "cue_end" integer NOT NULL DEFAULT (0), "bitrate" integer NOT NULL DEFAULT (0), "streams" json NULL, "chapters" json NULL, "keyframes" json NULL, "probed_at" datetime NULL, "file_hash" text NOT NULL DEFAULT (''), "item_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "media_sources_items_media_sources" FOREIGN KEY ("item_id") REFERENCES "items" ("id") ON DELETE CASCADE);
-- Copy rows from old table "media_sources" to new temporary table "new_media_sources"
INSERT INTO "new_media_sources" ("id", "ord", "path", "parts", "disc", "name", "edition", "hard_sub_language", "uncensored", "container", "size", "modified", "duration", "bitrate", "streams", "chapters", "keyframes", "probed_at", "file_hash", "item_id") SELECT "id", "ord", "path", "parts", "disc", "name", "edition", "hard_sub_language", "uncensored", "container", "size", "modified", "duration", "bitrate", "streams", "chapters", "keyframes", "probed_at", "file_hash", "item_id" FROM "media_sources";
-- Drop "media_sources" table after copying rows
DROP TABLE "media_sources";
-- Rename temporary table "new_media_sources" to "media_sources"
ALTER TABLE "new_media_sources" RENAME TO "media_sources";
-- Create index "mediasource_item_id_ord" to table: "media_sources"
CREATE UNIQUE INDEX "mediasource_item_id_ord" ON "media_sources" ("item_id", "ord");
-- Create "new_users" table
CREATE TABLE "new_users" ("id" uuid NOT NULL, "name" text NOT NULL, "name_key" text NOT NULL, "kind" text NOT NULL, "auth_provider" text NOT NULL DEFAULT (''), "account_id" text NULL, "restriction" text NOT NULL DEFAULT (''), "disabled" bool NOT NULL DEFAULT (false), "access" json NULL, "policy" json NOT NULL, "preferences" json NOT NULL, "home" json NULL, "created_at" datetime NOT NULL, "last_login_at" datetime NULL, "display_name" text NOT NULL DEFAULT (''), "adult_placement" text NOT NULL DEFAULT (''), "music_library_scope" text NOT NULL DEFAULT (''), PRIMARY KEY ("id"));
-- Copy rows from old table "users" to new temporary table "new_users"
INSERT INTO "new_users" ("id", "name", "name_key", "kind", "auth_provider", "account_id", "restriction", "disabled", "access", "policy", "preferences", "home", "created_at", "last_login_at", "display_name", "adult_placement") SELECT "id", "name", "name_key", "kind", "auth_provider", "account_id", "restriction", "disabled", "access", "policy", "preferences", "home", "created_at", "last_login_at", "display_name", "adult_placement" FROM "users";
-- Drop "users" table after copying rows
DROP TABLE "users";
-- Rename temporary table "new_users" to "users"
ALTER TABLE "new_users" RENAME TO "users";
-- Create index "users_name_key_key" to table: "users"
CREATE UNIQUE INDEX "users_name_key_key" ON "users" ("name_key");
-- Create index "users_account_id_key" to table: "users"
CREATE UNIQUE INDEX "users_account_id_key" ON "users" ("account_id");
-- Create index "user_kind" to table: "users"
CREATE UNIQUE INDEX "user_kind" ON "users" ("kind") WHERE kind = 'administrator';
-- Create "new_items" table
CREATE TABLE "new_items" ("id" uuid NOT NULL, "kind" text NOT NULL, "name" text NOT NULL, "sort_name" text NOT NULL, "sort_key" text NOT NULL, "original_title" text NOT NULL DEFAULT (''), "search_key" text NOT NULL DEFAULT (''), "original_key" text NOT NULL DEFAULT (''), "pinyin_key" text NOT NULL DEFAULT (''), "initials_key" text NOT NULL DEFAULT (''), "overview" text NOT NULL DEFAULT (''), "tagline" text NOT NULL DEFAULT (''), "path" text NOT NULL DEFAULT (''), "index_number" integer NULL, "parent_index_number" integer NULL, "index_number_end" integer NULL, "production_year" integer NOT NULL DEFAULT (0), "premiere_date" datetime NULL, "end_date" datetime NULL, "runtime" integer NOT NULL DEFAULT (0), "official_rating" text NOT NULL DEFAULT (''), "custom_rating" text NOT NULL DEFAULT (''), "parental_rating" integer NULL, "inherited_rating" integer NULL, "tag_keys" text NOT NULL DEFAULT (''), "inherited_tags" text NOT NULL DEFAULT (''), "community_rating" real NOT NULL DEFAULT (0), "critic_rating" real NOT NULL DEFAULT (0), "external_ids" json NULL, "production_locations" json NULL, "remote_trailers" json NULL, "collection_name" text NOT NULL DEFAULT (''), "aspect_ratio" text NOT NULL DEFAULT (''), "video_3d_format" text NOT NULL DEFAULT (''), "album" text NOT NULL DEFAULT (''), "release_type" text NOT NULL DEFAULT (''), "release_edition" text NOT NULL DEFAULT (''), "catalog_number" text NOT NULL DEFAULT (''), "disc_subtitle" text NOT NULL DEFAULT (''), "isrc" text NOT NULL DEFAULT (''), "audio_fingerprint" text NOT NULL DEFAULT (''), "popularity" real NOT NULL DEFAULT (0), "temporary" bool NOT NULL DEFAULT (false), "palette" json NULL, "playlist_mode" text NOT NULL DEFAULT (''), "smart_rules" json NULL, "flow_id" uuid NULL, "series_status" text NOT NULL DEFAULT (''), "air_days" json NULL, "air_time" text NOT NULL DEFAULT (''), "display_order" text NOT NULL DEFAULT (''), "airs_before_season_number" integer NULL, "airs_after_season_number" integer NULL, "airs_before_episode_number" integer NULL, "metadata_language" text NOT NULL DEFAULT (''), "metadata_country" text NOT NULL DEFAULT (''), "locked" bool NOT NULL DEFAULT (false), "locked_fields" json NULL, "loudness" real NULL, "extra" text NOT NULL DEFAULT (''), "date_added" datetime NOT NULL, "file_modified" datetime NULL, "metadata_refreshed_at" datetime NULL, "scan_generation" integer NOT NULL DEFAULT (0), "missing_since" datetime NULL, "virtual" bool NOT NULL DEFAULT (false), "monitored" bool NOT NULL DEFAULT (false), "series_type" text NOT NULL DEFAULT (''), "absolute_number" integer NULL, "original_language" text NOT NULL DEFAULT (''), "digital_release_date" datetime NULL, "physical_release_date" datetime NULL, "alternative_titles" json NULL, "translated_titles" json NULL, "secondary_year" integer NOT NULL DEFAULT (0), "code" text NOT NULL DEFAULT (''), "code_key" text NOT NULL DEFAULT (''), "jav_system" text NOT NULL DEFAULT (''), "adult" bool NOT NULL DEFAULT (false), "parent_id" uuid NULL, "owner_id" uuid NULL, "library_id" uuid NOT NULL, "user_id" uuid NULL, PRIMARY KEY ("id"), CONSTRAINT "items_items_children" FOREIGN KEY ("parent_id") REFERENCES "items" ("id") ON DELETE CASCADE, CONSTRAINT "items_items_extras" FOREIGN KEY ("owner_id") REFERENCES "items" ("id") ON DELETE CASCADE, CONSTRAINT "items_libraries_items" FOREIGN KEY ("library_id") REFERENCES "libraries" ("id") ON DELETE CASCADE, CONSTRAINT "items_users_playlists" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE);
-- Copy rows from old table "items" to new temporary table "new_items"
INSERT INTO "new_items" ("id", "kind", "name", "sort_name", "sort_key", "original_title", "search_key", "original_key", "pinyin_key", "initials_key", "overview", "tagline", "path", "index_number", "parent_index_number", "index_number_end", "production_year", "premiere_date", "end_date", "runtime", "official_rating", "custom_rating", "parental_rating", "inherited_rating", "tag_keys", "inherited_tags", "community_rating", "critic_rating", "external_ids", "production_locations", "remote_trailers", "collection_name", "aspect_ratio", "video_3d_format", "album", "series_status", "air_days", "air_time", "display_order", "airs_before_season_number", "airs_after_season_number", "airs_before_episode_number", "metadata_language", "metadata_country", "locked", "locked_fields", "loudness", "extra", "date_added", "file_modified", "metadata_refreshed_at", "scan_generation", "missing_since", "virtual", "monitored", "series_type", "absolute_number", "original_language", "digital_release_date", "physical_release_date", "alternative_titles", "translated_titles", "secondary_year", "code", "code_key", "jav_system", "adult", "parent_id", "owner_id", "library_id", "user_id") SELECT "id", "kind", "name", "sort_name", "sort_key", "original_title", "search_key", "original_key", "pinyin_key", "initials_key", "overview", "tagline", "path", "index_number", "parent_index_number", "index_number_end", "production_year", "premiere_date", "end_date", "runtime", "official_rating", "custom_rating", "parental_rating", "inherited_rating", "tag_keys", "inherited_tags", "community_rating", "critic_rating", "external_ids", "production_locations", "remote_trailers", "collection_name", "aspect_ratio", "video_3d_format", "album", "series_status", "air_days", "air_time", "display_order", "airs_before_season_number", "airs_after_season_number", "airs_before_episode_number", "metadata_language", "metadata_country", "locked", "locked_fields", "loudness", "extra", "date_added", "file_modified", "metadata_refreshed_at", "scan_generation", "missing_since", "virtual", "monitored", "series_type", "absolute_number", "original_language", "digital_release_date", "physical_release_date", "alternative_titles", "translated_titles", "secondary_year", "code", "code_key", "jav_system", "adult", "parent_id", "owner_id", "library_id", "user_id" FROM "items";
-- Drop "items" table after copying rows
DROP TABLE "items";
-- Rename temporary table "new_items" to "items"
ALTER TABLE "new_items" RENAME TO "items";
-- Create index "item_library_id_path" to table: "items"
CREATE UNIQUE INDEX "item_library_id_path" ON "items" ("library_id", "path") WHERE path <> '';
-- Create index "item_parent_id_sort_key" to table: "items"
CREATE INDEX "item_parent_id_sort_key" ON "items" ("parent_id", "sort_key");
-- Create index "item_library_id_kind_sort_key" to table: "items"
CREATE INDEX "item_library_id_kind_sort_key" ON "items" ("library_id", "kind", "sort_key");
-- Create index "item_owner_id" to table: "items"
CREATE INDEX "item_owner_id" ON "items" ("owner_id");
-- Create index "item_date_added" to table: "items"
CREATE INDEX "item_date_added" ON "items" ("date_added");
-- Create index "item_library_id_scan_generation" to table: "items"
CREATE INDEX "item_library_id_scan_generation" ON "items" ("library_id", "scan_generation");
-- Create index "item_library_id_code_key" to table: "items"
CREATE UNIQUE INDEX "item_library_id_code_key" ON "items" ("library_id", "code_key") WHERE code_key <> '';
-- Create "audio_analyses" table
CREATE TABLE "audio_analyses" ("id" integer NOT NULL PRIMARY KEY AUTOINCREMENT, "loudness_lufs" real NOT NULL DEFAULT (-18), "true_peak_dbtp" real NOT NULL DEFAULT (-1), "fade_in" integer NOT NULL DEFAULT (0), "fade_out" integer NOT NULL DEFAULT (0), "bpm" real NOT NULL DEFAULT (0), "bpm_confidence" real NOT NULL DEFAULT (0), "musical_key" text NOT NULL DEFAULT (''), "key_confidence" real NOT NULL DEFAULT (0), "energy" real NOT NULL DEFAULT (0), "danceability" real NOT NULL DEFAULT (0), "valence" real NOT NULL DEFAULT (0), "acousticness" real NOT NULL DEFAULT (0), "waveform_peaks" blob NULL, "fingerprint" text NOT NULL DEFAULT (''), "embedding" json NULL, "embedding_model" text NOT NULL DEFAULT (''), "analyzed_at" datetime NOT NULL, "item_id" uuid NOT NULL, CONSTRAINT "audio_analyses_items_audio_analysis" FOREIGN KEY ("item_id") REFERENCES "items" ("id") ON DELETE CASCADE);
-- Create index "audio_analyses_item_id_key" to table: "audio_analyses"
CREATE UNIQUE INDEX "audio_analyses_item_id_key" ON "audio_analyses" ("item_id");
-- Create "flow_configs" table
CREATE TABLE "flow_configs" ("id" uuid NOT NULL, "library_id" uuid NULL, "name" text NOT NULL, "seed_kind" text NOT NULL, "seed_value" text NOT NULL DEFAULT (''), "target_count" integer NOT NULL DEFAULT (25), "rotate_every_hours" integer NOT NULL DEFAULT (24), "download_budget_mb" integer NOT NULL DEFAULT (500), "playlist_id" uuid NULL, "enabled" bool NOT NULL DEFAULT (true), "last_rotated_at" datetime NULL, "next_rotate_at" datetime NULL, "created_at" datetime NOT NULL, "updated_at" datetime NOT NULL, "user_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "flow_configs_users_flows" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE);
-- Create index "flowconfig_user_id_created_at" to table: "flow_configs"
CREATE INDEX "flowconfig_user_id_created_at" ON "flow_configs" ("user_id", "created_at");
-- Create index "flowconfig_enabled_next_rotate_at" to table: "flow_configs"
CREATE INDEX "flowconfig_enabled_next_rotate_at" ON "flow_configs" ("enabled", "next_rotate_at");
-- Create "music_taste_profiles" table
CREATE TABLE "music_taste_profiles" ("id" integer NOT NULL PRIMARY KEY AUTOINCREMENT, "top_genres" json NULL, "groups" json NULL, "computed_at" datetime NOT NULL, "user_id" uuid NOT NULL, CONSTRAINT "music_taste_profiles_users_music_taste" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE);
-- Create index "music_taste_profiles_user_id_key" to table: "music_taste_profiles"
CREATE UNIQUE INDEX "music_taste_profiles_user_id_key" ON "music_taste_profiles" ("user_id");
-- Create "play_events" table
CREATE TABLE "play_events" ("id" uuid NOT NULL, "item_id" uuid NOT NULL, "album_id" uuid NULL, "artist_name" text NOT NULL DEFAULT (''), "played_at" datetime NOT NULL, "duration_played" integer NOT NULL DEFAULT (0), "track_duration" integer NOT NULL DEFAULT (0), "completed" bool NOT NULL DEFAULT (false), "source" text NOT NULL DEFAULT ('library'), "scrobbled" bool NOT NULL DEFAULT (false), "user_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "play_events_users_play_events" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE);
-- Create index "playevent_user_id_played_at" to table: "play_events"
CREATE INDEX "playevent_user_id_played_at" ON "play_events" ("user_id", "played_at");
-- Create index "playevent_user_id_item_id_played_at" to table: "play_events"
CREATE INDEX "playevent_user_id_item_id_played_at" ON "play_events" ("user_id", "item_id", "played_at");
-- Create "play_queues" table
CREATE TABLE "play_queues" ("id" uuid NOT NULL, "device_id" text NOT NULL DEFAULT (''), "item_ids" json NULL, "current_index" integer NOT NULL DEFAULT (0), "position" integer NOT NULL DEFAULT (0), "shuffle" bool NOT NULL DEFAULT (false), "repeat_mode" text NOT NULL DEFAULT (''), "updated_at" datetime NOT NULL, "user_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "play_queues_users_play_queues" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE);
-- Create index "playqueue_user_id_device_id" to table: "play_queues"
CREATE UNIQUE INDEX "playqueue_user_id_device_id" ON "play_queues" ("user_id", "device_id");
-- Create index "playqueue_user_id_updated_at" to table: "play_queues"
CREATE INDEX "playqueue_user_id_updated_at" ON "play_queues" ("user_id", "updated_at");
-- Create "user_library_entries" table
CREATE TABLE "user_library_entries" ("id" uuid NOT NULL, "kind" text NOT NULL, "pinned" bool NOT NULL DEFAULT (false), "added_at" datetime NOT NULL, "item_id" uuid NOT NULL, "user_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "user_library_entries_items_user_library_entries" FOREIGN KEY ("item_id") REFERENCES "items" ("id") ON DELETE CASCADE, CONSTRAINT "user_library_entries_users_music_library_entries" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE);
-- Create index "userlibraryentry_user_id_item_id" to table: "user_library_entries"
CREATE UNIQUE INDEX "userlibraryentry_user_id_item_id" ON "user_library_entries" ("user_id", "item_id");
-- Create index "userlibraryentry_user_id_kind_added_at" to table: "user_library_entries"
CREATE INDEX "userlibraryentry_user_id_kind_added_at" ON "user_library_entries" ("user_id", "kind", "added_at");
-- Enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
