-- Modify "music_playlist_entries" table
ALTER TABLE "music_playlist_entries" ADD COLUMN "media_type" character varying NOT NULL DEFAULT 'audio', ADD COLUMN "mv_id" character varying NOT NULL DEFAULT '';
-- Modify "play_events" table
ALTER TABLE "play_events" ADD COLUMN "content_kind" character varying NOT NULL DEFAULT 'track';
-- Modify "play_queues" table
ALTER TABLE "play_queues" ADD COLUMN "playback_mode" character varying NOT NULL DEFAULT 'audio';
-- Drop index "tracksourcemapping_user_scope__2fce91352a0e637f0aa3cbd4a0d35849" from table: "track_source_mappings"
DROP INDEX "tracksourcemapping_user_scope__2fce91352a0e637f0aa3cbd4a0d35849";
-- Modify "track_source_mappings" table
ALTER TABLE "track_source_mappings" ADD COLUMN "media_type" character varying NOT NULL DEFAULT 'audio';
-- Create index "tracksourcemapping_user_scope__d6d15640516e2b35a6d1dd746251945f" to table: "track_source_mappings"
CREATE UNIQUE INDEX "tracksourcemapping_user_scope__d6d15640516e2b35a6d1dd746251945f" ON "track_source_mappings" ("user_scope", "canonical_key", "media_type", "plugin_id", "external_id");
