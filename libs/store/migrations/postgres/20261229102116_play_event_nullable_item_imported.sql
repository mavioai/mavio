-- Modify "play_events" table
ALTER TABLE "play_events" ALTER COLUMN "item_id" DROP NOT NULL, ADD COLUMN "imported" boolean NOT NULL DEFAULT false;
-- Create index "playevent_completed_scrobbled_played_at" to table: "play_events"
CREATE INDEX "playevent_completed_scrobbled_played_at" ON "play_events" ("completed", "scrobbled", "played_at");
-- Create index "playevent_user_id_external_key_played_at" to table: "play_events"
CREATE INDEX "playevent_user_id_external_key_played_at" ON "play_events" ("user_id", "external_key", "played_at");
