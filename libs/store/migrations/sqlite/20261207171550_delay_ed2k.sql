-- Disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- Create "new_delay_profiles" table
CREATE TABLE "new_delay_profiles" ("id" uuid NOT NULL, "is_default" bool NOT NULL DEFAULT (false), "ord" integer NOT NULL DEFAULT (0), "enable_usenet" bool NOT NULL DEFAULT (false), "enable_torrent" bool NOT NULL DEFAULT (false), "preferred_protocol" text NOT NULL, "usenet_delay" integer NOT NULL DEFAULT (0), "torrent_delay" integer NOT NULL DEFAULT (0), "bypass_if_highest_quality" bool NOT NULL DEFAULT (false), "bypass_if_above_custom_format_score" bool NOT NULL DEFAULT (false), "minimum_custom_format_score" integer NOT NULL DEFAULT (0), "tags" json NULL, "enable_ed2k" bool NOT NULL DEFAULT (true), "ed2k_delay" integer NOT NULL DEFAULT (0), PRIMARY KEY ("id"));
-- Copy rows from old table "delay_profiles" to new temporary table "new_delay_profiles"
INSERT INTO "new_delay_profiles" ("id", "is_default", "ord", "enable_usenet", "enable_torrent", "preferred_protocol", "usenet_delay", "torrent_delay", "bypass_if_highest_quality", "bypass_if_above_custom_format_score", "minimum_custom_format_score", "tags") SELECT "id", "is_default", "ord", "enable_usenet", "enable_torrent", "preferred_protocol", "usenet_delay", "torrent_delay", "bypass_if_highest_quality", "bypass_if_above_custom_format_score", "minimum_custom_format_score", "tags" FROM "delay_profiles";
-- Drop "delay_profiles" table after copying rows
DROP TABLE "delay_profiles";
-- Rename temporary table "new_delay_profiles" to "delay_profiles"
ALTER TABLE "new_delay_profiles" RENAME TO "delay_profiles";
-- Create index "delayprofile_is_default" to table: "delay_profiles"
CREATE UNIQUE INDEX "delayprofile_is_default" ON "delay_profiles" ("is_default") WHERE is_default;
-- Create index "delayprofile_ord" to table: "delay_profiles"
CREATE INDEX "delayprofile_ord" ON "delay_profiles" ("ord");
-- Enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
