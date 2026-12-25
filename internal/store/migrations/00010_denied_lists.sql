-- +goose Up
-- Inventory lists the provider refused in the last applied sync: resource
-- kinds, 'hypervisor_capacity' or 'hypervisor_arch'.
ALTER TABLE provider_sync_status ADD COLUMN denied_lists text[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE provider_sync_status DROP COLUMN denied_lists;
