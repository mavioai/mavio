-- Modify "auth_sessions" table
ALTER TABLE "auth_sessions" ADD COLUMN "hide_adult" boolean NOT NULL DEFAULT false;
-- Create index "authsession_device_id" to table: "auth_sessions"
CREATE INDEX "authsession_device_id" ON "auth_sessions" ("device_id");
-- Modify "users" table
ALTER TABLE "users" ADD COLUMN "adult_placement" character varying NOT NULL DEFAULT '';
