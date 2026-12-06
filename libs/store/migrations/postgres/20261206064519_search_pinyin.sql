-- Modify "item_localizations" table
ALTER TABLE "item_localizations" ADD COLUMN "pinyin_key" text NOT NULL DEFAULT '', ADD COLUMN "initials_key" text NOT NULL DEFAULT '';
-- Modify "items" table
ALTER TABLE "items" ADD COLUMN "pinyin_key" text NOT NULL DEFAULT '', ADD COLUMN "initials_key" text NOT NULL DEFAULT '';
-- Modify "people" table
ALTER TABLE "people" ADD COLUMN "pinyin_key" text NOT NULL DEFAULT '', ADD COLUMN "initials_key" text NOT NULL DEFAULT '';
