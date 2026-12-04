-- Create "library_rules" table
CREATE TABLE "library_rules" ("id" uuid NOT NULL, "name" character varying NOT NULL, "kind" character varying NOT NULL, "enabled" boolean NOT NULL DEFAULT true, "position" bigint NOT NULL DEFAULT 0, "languages" jsonb NULL, "countries" jsonb NULL, "genres" jsonb NULL, "year_from" bigint NOT NULL DEFAULT 0, "year_to" bigint NOT NULL DEFAULT 0, "quality_profile_id" uuid NULL, "library_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "library_rules_libraries_library_rules" FOREIGN KEY ("library_id") REFERENCES "libraries" ("id") ON UPDATE NO ACTION ON DELETE CASCADE);
-- Create index "libraryrule_kind_position" to table: "library_rules"
CREATE INDEX "libraryrule_kind_position" ON "library_rules" ("kind", "position");
