-- Disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- Create "new_auth_sessions" table
CREATE TABLE "new_auth_sessions" ("id" uuid NOT NULL, "device_key" blob NOT NULL, "device_id" text NOT NULL, "device_name" text NOT NULL DEFAULT (''), "client" text NOT NULL DEFAULT (''), "client_version" text NOT NULL DEFAULT (''), "switcher_id" uuid NULL, "hide_adult" bool NOT NULL DEFAULT (false), "created_at" datetime NOT NULL, "last_seen_at" datetime NOT NULL, "user_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "auth_sessions_users_auth_sessions" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE);
-- Copy rows from old table "auth_sessions" to new temporary table "new_auth_sessions"
INSERT INTO "new_auth_sessions" ("id", "device_key", "device_id", "device_name", "client", "client_version", "switcher_id", "created_at", "last_seen_at", "user_id") SELECT "id", "device_key", "device_id", "device_name", "client", "client_version", "switcher_id", "created_at", "last_seen_at", "user_id" FROM "auth_sessions";
-- Drop "auth_sessions" table after copying rows
DROP TABLE "auth_sessions";
-- Rename temporary table "new_auth_sessions" to "auth_sessions"
ALTER TABLE "new_auth_sessions" RENAME TO "auth_sessions";
-- Create index "authsession_user_id_device_id" to table: "auth_sessions"
CREATE UNIQUE INDEX "authsession_user_id_device_id" ON "auth_sessions" ("user_id", "device_id");
-- Create index "authsession_device_id" to table: "auth_sessions"
CREATE INDEX "authsession_device_id" ON "auth_sessions" ("device_id");
-- Create "new_users" table
CREATE TABLE "new_users" ("id" uuid NOT NULL, "name" text NOT NULL, "name_key" text NOT NULL, "kind" text NOT NULL, "auth_provider" text NOT NULL DEFAULT (''), "account_id" text NULL, "restriction" text NOT NULL DEFAULT (''), "disabled" bool NOT NULL DEFAULT (false), "access" json NULL, "policy" json NOT NULL, "preferences" json NOT NULL, "home" json NULL, "created_at" datetime NOT NULL, "last_login_at" datetime NULL, "display_name" text NOT NULL DEFAULT (''), "adult_placement" text NOT NULL DEFAULT (''), PRIMARY KEY ("id"));
-- Copy rows from old table "users" to new temporary table "new_users"
INSERT INTO "new_users" ("id", "name", "name_key", "kind", "auth_provider", "account_id", "restriction", "disabled", "access", "policy", "preferences", "home", "created_at", "last_login_at", "display_name") SELECT "id", "name", "name_key", "kind", "auth_provider", "account_id", "restriction", "disabled", "access", "policy", "preferences", "home", "created_at", "last_login_at", "display_name" FROM "users";
-- Drop "users" table after copying rows
DROP TABLE "users";
-- Rename temporary table "new_users" to "users"
ALTER TABLE "new_users" RENAME TO "users";
-- Create index "users_name_key_key" to table: "users"
CREATE UNIQUE INDEX "users_name_key_key" ON "users" ("name_key");
-- Create index "users_account_id_key" to table: "users"
CREATE UNIQUE INDEX "users_account_id_key" ON "users" ("account_id");
-- Create index "user_kind" to table: "users"
CREATE UNIQUE INDEX "user_kind" ON "users" ("kind") WHERE kind = 'administrator';
-- Enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
