-- Create "library_rules" table
CREATE TABLE "library_rules" ("id" uuid NOT NULL, "name" text NOT NULL, "kind" text NOT NULL, "enabled" bool NOT NULL DEFAULT (true), "position" integer NOT NULL DEFAULT (0), "languages" json NULL, "countries" json NULL, "genres" json NULL, "year_from" integer NOT NULL DEFAULT (0), "year_to" integer NOT NULL DEFAULT (0), "quality_profile_id" uuid NULL, "library_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "library_rules_libraries_library_rules" FOREIGN KEY ("library_id") REFERENCES "libraries" ("id") ON DELETE CASCADE);
-- Create index "libraryrule_kind_position" to table: "library_rules"
CREATE INDEX "libraryrule_kind_position" ON "library_rules" ("kind", "position");
