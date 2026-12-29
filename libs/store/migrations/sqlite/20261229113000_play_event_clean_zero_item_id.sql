-- Clean up legacy zero-UUID item_id values on online play events.
UPDATE "play_events" SET "item_id" = NULL WHERE "item_id" = '00000000-0000-0000-0000-000000000000';
