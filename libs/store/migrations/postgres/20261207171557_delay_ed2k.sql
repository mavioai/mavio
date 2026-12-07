-- Modify "delay_profiles" table
ALTER TABLE "delay_profiles" ADD COLUMN "enable_ed2k" boolean NOT NULL DEFAULT true, ADD COLUMN "ed2k_delay" bigint NOT NULL DEFAULT 0;
