-- Create "title_rules" table
CREATE TABLE "title_rules" ("id" uuid NOT NULL, "line" character varying NOT NULL, "kind" character varying NOT NULL, "enabled" boolean NOT NULL DEFAULT true, "position" bigint NOT NULL DEFAULT 0, "comment" character varying NOT NULL DEFAULT '', "item_id" uuid NULL, PRIMARY KEY ("id"), CONSTRAINT "title_rules_items_title_rules" FOREIGN KEY ("item_id") REFERENCES "items" ("id") ON UPDATE NO ACTION ON DELETE CASCADE);
-- Create index "titlerule_item_id_position" to table: "title_rules"
CREATE INDEX "titlerule_item_id_position" ON "title_rules" ("item_id", "position");
