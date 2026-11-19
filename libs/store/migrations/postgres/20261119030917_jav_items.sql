-- Modify "items" table
ALTER TABLE "items" ADD COLUMN "code" character varying NOT NULL DEFAULT '', ADD COLUMN "code_key" character varying NOT NULL DEFAULT '', ADD COLUMN "jav_system" character varying NOT NULL DEFAULT '', ADD COLUMN "adult" boolean NOT NULL DEFAULT false;
-- Create index "item_library_id_code_key" to table: "items"
CREATE UNIQUE INDEX "item_library_id_code_key" ON "items" ("library_id", "code_key") WHERE ((code_key)::text <> ''::text);
