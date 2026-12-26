-- Create "plugin_account_credentials" table
CREATE TABLE "plugin_account_credentials" ("id" uuid NOT NULL, "plugin_id" character varying NOT NULL, "provider" character varying NOT NULL, "scope" character varying NOT NULL, "user_id" character varying NOT NULL DEFAULT '', "sealed_credential" text NOT NULL DEFAULT '', "profile_json" text NOT NULL DEFAULT '', "status" character varying NOT NULL DEFAULT 'connected', "status_message" text NOT NULL DEFAULT '', "allow_shared_fallback" boolean NOT NULL DEFAULT false, "renewable" boolean NOT NULL DEFAULT false, "expires_at" timestamptz NULL, "checked_at" timestamptz NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "pluginaccount_plugin_id" to table: "plugin_account_credentials"
CREATE INDEX "pluginaccount_plugin_id" ON "plugin_account_credentials" ("plugin_id");
-- Create index "pluginaccount_plugin_id_provider_scope" to table: "plugin_account_credentials"
CREATE UNIQUE INDEX "pluginaccount_plugin_id_provider_scope" ON "plugin_account_credentials" ("plugin_id", "provider", "scope");
-- Create index "pluginaccount_user_id" to table: "plugin_account_credentials"
CREATE INDEX "pluginaccount_user_id" ON "plugin_account_credentials" ("user_id");
