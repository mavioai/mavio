-- Modify "libraries" table
ALTER TABLE "libraries" ADD COLUMN "exclusion_patterns" jsonb NULL;
