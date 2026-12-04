-- Create "title_rules" table
CREATE TABLE "title_rules" ("id" uuid NOT NULL, "line" text NOT NULL, "kind" text NOT NULL, "enabled" bool NOT NULL DEFAULT (true), "position" integer NOT NULL DEFAULT (0), "comment" text NOT NULL DEFAULT (''), "item_id" uuid NULL, PRIMARY KEY ("id"), CONSTRAINT "title_rules_items_title_rules" FOREIGN KEY ("item_id") REFERENCES "items" ("id") ON DELETE CASCADE);
-- Create index "titlerule_item_id_position" to table: "title_rules"
CREATE INDEX "titlerule_item_id_position" ON "title_rules" ("item_id", "position");
