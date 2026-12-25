-- +goose Up
-- Inventory lists the provider refused in the last applied sync: resource
-- kinds, or 'hypervisor_capacity' when only the capacity was refused.
ALTER TABLE provider_sync_status ADD COLUMN denied_lists text[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE provider_sync_status DROP COLUMN denied_lists;
