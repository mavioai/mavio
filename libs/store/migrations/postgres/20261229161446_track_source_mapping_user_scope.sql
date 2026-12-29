-- Drop index "tracksourcemapping_canonical_key_plugin_id_external_id" from table: "track_source_mappings"
DROP INDEX "tracksourcemapping_canonical_key_plugin_id_external_id";
-- Modify "track_source_mappings" table
ALTER TABLE "track_source_mappings" ADD COLUMN "user_scope" character varying NOT NULL DEFAULT '';
-- Create index "tracksourcemapping_user_scope__2fce91352a0e637f0aa3cbd4a0d35849" to table: "track_source_mappings"
CREATE UNIQUE INDEX "tracksourcemapping_user_scope__2fce91352a0e637f0aa3cbd4a0d35849" ON "track_source_mappings" ("user_scope", "canonical_key", "plugin_id", "external_id");
