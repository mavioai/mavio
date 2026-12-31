-- Add column "exclusion_patterns" to table: "libraries"
ALTER TABLE "libraries" ADD COLUMN "exclusion_patterns" json NULL;
