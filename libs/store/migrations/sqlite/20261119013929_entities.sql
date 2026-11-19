-- Disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- Create "new_blocked_titles" table
CREATE TABLE "new_blocked_titles" ("id" uuid NOT NULL, "kind" text NOT NULL, "provider" text NOT NULL, "external_id" text NOT NULL, "title" text NOT NULL DEFAULT (''), "tags" json NULL, "created_at" datetime NOT NULL, "user_id" uuid NULL, PRIMARY KEY ("id"), CONSTRAINT "blocked_titles_users_blocked_titles" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE SET NULL);
-- Copy rows from old table "blocked_titles" to new temporary table "new_blocked_titles"
INSERT INTO "new_blocked_titles" ("id", "kind", "provider", "external_id", "title", "tags", "created_at", "user_id") SELECT "id", "kind", 'tmdb', CAST("tmdb_id" AS TEXT), "title", "tags", "created_at", "user_id" FROM "blocked_titles";
-- Drop "blocked_titles" table after copying rows
DROP TABLE "blocked_titles";
-- Rename temporary table "new_blocked_titles" to "blocked_titles"
ALTER TABLE "new_blocked_titles" RENAME TO "blocked_titles";
-- Create index "blockedtitle_kind_provider_external_id" to table: "blocked_titles"
CREATE UNIQUE INDEX "blockedtitle_kind_provider_external_id" ON "blocked_titles" ("kind", "provider", "external_id");
-- Create index "blockedtitle_created_at" to table: "blocked_titles"
CREATE INDEX "blockedtitle_created_at" ON "blocked_titles" ("created_at");
-- Create "new_images" table
CREATE TABLE "new_images" ("id" uuid NOT NULL, "kind" text NOT NULL, "index" integer NOT NULL DEFAULT (0), "path" text NOT NULL DEFAULT (''), "remote_url" text NOT NULL DEFAULT (''), "width" integer NOT NULL DEFAULT (0), "height" integer NOT NULL DEFAULT (0), "blurhash" text NOT NULL DEFAULT (''), "thumbhash" blob NULL, "item_id" uuid NULL, "person_id" uuid NULL, "studio_id" uuid NULL, PRIMARY KEY ("id"), CONSTRAINT "images_items_images" FOREIGN KEY ("item_id") REFERENCES "items" ("id") ON DELETE CASCADE, CONSTRAINT "images_people_images" FOREIGN KEY ("person_id") REFERENCES "people" ("id") ON DELETE CASCADE, CONSTRAINT "images_studios_images" FOREIGN KEY ("studio_id") REFERENCES "studios" ("id") ON DELETE CASCADE);
-- Copy rows from old table "images" to new temporary table "new_images"
INSERT INTO "new_images" ("id", "kind", "index", "path", "remote_url", "width", "height", "blurhash", "thumbhash", "item_id", "person_id") SELECT "id", "kind", "index", "path", "remote_url", "width", "height", "blurhash", "thumbhash", "item_id", "person_id" FROM "images";
-- Drop "images" table after copying rows
DROP TABLE "images";
-- Rename temporary table "new_images" to "images"
ALTER TABLE "new_images" RENAME TO "images";
-- Create index "image_item_id_kind_index" to table: "images"
CREATE INDEX "image_item_id_kind_index" ON "images" ("item_id", "kind", "index");
-- Create index "image_person_id_kind_index" to table: "images"
CREATE INDEX "image_person_id_kind_index" ON "images" ("person_id", "kind", "index");
-- Create index "image_studio_id_kind_index" to table: "images"
CREATE INDEX "image_studio_id_kind_index" ON "images" ("studio_id", "kind", "index");
-- Create "new_media_sources" table
CREATE TABLE "new_media_sources" ("id" uuid NOT NULL, "ord" integer NOT NULL, "path" text NOT NULL, "parts" json NULL, "disc" text NOT NULL DEFAULT (''), "name" text NOT NULL DEFAULT (''), "edition" text NOT NULL DEFAULT (''), "hard_sub_language" text NOT NULL DEFAULT (''), "uncensored" text NOT NULL DEFAULT (''), "container" text NOT NULL DEFAULT (''), "size" integer NOT NULL DEFAULT (0), "modified" datetime NULL, "duration" integer NOT NULL DEFAULT (0), "bitrate" integer NOT NULL DEFAULT (0), "streams" json NULL, "chapters" json NULL, "keyframes" json NULL, "probed_at" datetime NULL, "file_hash" text NOT NULL DEFAULT (''), "item_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "media_sources_items_media_sources" FOREIGN KEY ("item_id") REFERENCES "items" ("id") ON DELETE CASCADE);
-- Copy rows from old table "media_sources" to new temporary table "new_media_sources"
INSERT INTO "new_media_sources" ("id", "ord", "path", "parts", "disc", "name", "container", "size", "modified", "duration", "bitrate", "streams", "chapters", "keyframes", "probed_at", "file_hash", "item_id") SELECT "id", "ord", "path", "parts", "disc", "name", "container", "size", "modified", "duration", "bitrate", "streams", "chapters", "keyframes", "probed_at", "file_hash", "item_id" FROM "media_sources";
-- Drop "media_sources" table after copying rows
DROP TABLE "media_sources";
-- Rename temporary table "new_media_sources" to "media_sources"
ALTER TABLE "new_media_sources" RENAME TO "media_sources";
-- Create index "mediasource_item_id_ord" to table: "media_sources"
CREATE UNIQUE INDEX "mediasource_item_id_ord" ON "media_sources" ("item_id", "ord");
-- Create "new_people" table
CREATE TABLE "new_people" ("id" uuid NOT NULL, "name" text NOT NULL, "name_key" text NOT NULL, "sort_name" text NOT NULL DEFAULT (''), "search_key" text NOT NULL DEFAULT (''), "sort_key" text NOT NULL DEFAULT (''), "overview" text NOT NULL DEFAULT (''), "birth_date" datetime NULL, "death_date" datetime NULL, "birth_place" text NOT NULL DEFAULT (''), "gender" text NOT NULL DEFAULT (''), "external_ids" json NULL, "details_fetched_at" datetime NULL, PRIMARY KEY ("id"));
-- Copy rows from old table "people" to new temporary table "new_people"
INSERT INTO "new_people" ("id", "name", "name_key", "sort_name", "search_key", "sort_key", "overview", "birth_date", "death_date", "birth_place", "external_ids", "details_fetched_at") SELECT "id", "name", "name_key", "sort_name", "search_key", "sort_key", "overview", "birth_date", "death_date", "birth_place", "external_ids", "details_fetched_at" FROM "people";
-- Drop "people" table after copying rows
DROP TABLE "people";
-- Rename temporary table "new_people" to "people"
ALTER TABLE "new_people" RENAME TO "people";
-- Create index "person_name_key" to table: "people"
CREATE INDEX "person_name_key" ON "people" ("name_key");
-- Add column "added_by" to table: "wanted"
ALTER TABLE "wanted" ADD COLUMN "added_by" uuid NULL;
-- Create "genres" table
CREATE TABLE "genres" ("id" text NOT NULL, "names" json NOT NULL, PRIMARY KEY ("id"));
-- Create "genre_aliases" table
CREATE TABLE "genre_aliases" ("id" integer NOT NULL PRIMARY KEY AUTOINCREMENT, "alias" text NOT NULL, "alias_key" text NOT NULL, "name" bool NOT NULL DEFAULT (false), "ord" integer NOT NULL DEFAULT (0), "genre_id" text NOT NULL, CONSTRAINT "genre_aliases_genres_aliases" FOREIGN KEY ("genre_id") REFERENCES "genres" ("id") ON DELETE CASCADE);
-- Create index "genrealias_alias_key" to table: "genre_aliases"
CREATE INDEX "genrealias_alias_key" ON "genre_aliases" ("alias_key");
-- Create index "genrealias_genre_id_ord" to table: "genre_aliases"
CREATE INDEX "genrealias_genre_id_ord" ON "genre_aliases" ("genre_id", "ord");
-- Create "import_lists" table
CREATE TABLE "import_lists" ("id" uuid NOT NULL, "kind" text NOT NULL, "name" text NOT NULL, "plugin" text NOT NULL, "list" text NOT NULL, "params" json NULL, "subject" uuid NULL, "quality_profile_id" uuid NULL, "tags" json NULL, "monitor" text NOT NULL, "search_on_add" bool NOT NULL DEFAULT (false), "after" datetime NULL, "filters" json NULL, "enabled" bool NOT NULL DEFAULT (true), "last_synced_at" datetime NULL, "last_error" text NOT NULL DEFAULT (''), "created_at" datetime NOT NULL, "library_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "import_lists_libraries_import_lists" FOREIGN KEY ("library_id") REFERENCES "libraries" ("id") ON DELETE CASCADE);
-- Create index "importlist_subject" to table: "import_lists"
CREATE INDEX "importlist_subject" ON "import_lists" ("subject");
-- Create index "importlist_name" to table: "import_lists"
CREATE INDEX "importlist_name" ON "import_lists" ("name");
-- Create "metadata_candidates" table
CREATE TABLE "metadata_candidates" ("id" uuid NOT NULL, "field" text NOT NULL, "value" text NOT NULL, "sources" json NULL, "matches" json NULL, "status" text NOT NULL, "reason" text NOT NULL DEFAULT (''), "created_at" datetime NOT NULL, "item_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "metadata_candidates_items_candidates" FOREIGN KEY ("item_id") REFERENCES "items" ("id") ON DELETE CASCADE);
-- Create index "metadatacandidate_item_id_status" to table: "metadata_candidates"
CREATE INDEX "metadatacandidate_item_id_status" ON "metadata_candidates" ("item_id", "status");
-- Create index "metadatacandidate_status_created_at" to table: "metadata_candidates"
CREATE INDEX "metadatacandidate_status_created_at" ON "metadata_candidates" ("status", "created_at");
-- Create "person_aliases" table
CREATE TABLE "person_aliases" ("id" integer NOT NULL PRIMARY KEY AUTOINCREMENT, "name" text NOT NULL, "name_key" text NOT NULL, "language" text NOT NULL DEFAULT (''), "ord" integer NOT NULL, "person_id" uuid NOT NULL, CONSTRAINT "person_aliases_people_aliases" FOREIGN KEY ("person_id") REFERENCES "people" ("id") ON DELETE CASCADE);
-- Create index "personalias_name_key" to table: "person_aliases"
CREATE INDEX "personalias_name_key" ON "person_aliases" ("name_key");
-- Create index "personalias_person_id_ord" to table: "person_aliases"
CREATE INDEX "personalias_person_id_ord" ON "person_aliases" ("person_id", "ord");
-- Create "studios" table
CREATE TABLE "studios" ("id" uuid NOT NULL, "kind" text NOT NULL, "name" text NOT NULL, "original_name" text NOT NULL DEFAULT (''), "sort_key" text NOT NULL DEFAULT (''), "aliases" json NULL, "external_ids" json NULL, "created_at" datetime NOT NULL, PRIMARY KEY ("id"));
-- Create index "studio_kind_sort_key" to table: "studios"
CREATE INDEX "studio_kind_sort_key" ON "studios" ("kind", "sort_key");
-- Create index "studio_sort_key" to table: "studios"
CREATE INDEX "studio_sort_key" ON "studios" ("sort_key");
-- Create "studio_names" table
CREATE TABLE "studio_names" ("id" integer NOT NULL PRIMARY KEY AUTOINCREMENT, "name_key" text NOT NULL, "alias" bool NOT NULL, "studio_id" uuid NOT NULL, CONSTRAINT "studio_names_studios_names" FOREIGN KEY ("studio_id") REFERENCES "studios" ("id") ON DELETE CASCADE);
-- Create index "studioname_name_key_alias" to table: "studio_names"
CREATE INDEX "studioname_name_key_alias" ON "studio_names" ("name_key", "alias");
-- Create index "studioname_studio_id" to table: "studio_names"
CREATE INDEX "studioname_studio_id" ON "studio_names" ("studio_id");
-- Enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
