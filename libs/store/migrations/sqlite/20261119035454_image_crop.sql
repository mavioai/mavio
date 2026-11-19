-- Disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- Create "new_images" table
CREATE TABLE "new_images" ("id" uuid NOT NULL, "kind" text NOT NULL, "index" integer NOT NULL DEFAULT (0), "path" text NOT NULL DEFAULT (''), "remote_url" text NOT NULL DEFAULT (''), "crop" text NOT NULL DEFAULT (''), "width" integer NOT NULL DEFAULT (0), "height" integer NOT NULL DEFAULT (0), "blurhash" text NOT NULL DEFAULT (''), "thumbhash" blob NULL, "item_id" uuid NULL, "person_id" uuid NULL, "studio_id" uuid NULL, PRIMARY KEY ("id"), CONSTRAINT "images_items_images" FOREIGN KEY ("item_id") REFERENCES "items" ("id") ON DELETE CASCADE, CONSTRAINT "images_people_images" FOREIGN KEY ("person_id") REFERENCES "people" ("id") ON DELETE CASCADE, CONSTRAINT "images_studios_images" FOREIGN KEY ("studio_id") REFERENCES "studios" ("id") ON DELETE CASCADE);
-- Copy rows from old table "images" to new temporary table "new_images"
INSERT INTO "new_images" ("id", "kind", "index", "path", "remote_url", "width", "height", "blurhash", "thumbhash", "item_id", "person_id", "studio_id") SELECT "id", "kind", "index", "path", "remote_url", "width", "height", "blurhash", "thumbhash", "item_id", "person_id", "studio_id" FROM "images";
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
-- Enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
