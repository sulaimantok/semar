-- Removing a provider deletes its row and, through foreign keys, everything
-- recorded about it: credentials, mappings, role bindings, resources and
-- their history, sync status and console tokens. The audit log has no
-- foreign key and keeps every event.

-- +goose Up
-- Providers removed by earlier versions only had deleted_at set.
DELETE FROM providers WHERE deleted_at IS NOT NULL;

-- Keeps a semar-api of the previous release, still running during an
-- upgrade, from hiding a provider instead of deleting it.
ALTER TABLE providers ADD CONSTRAINT providers_not_soft_deleted CHECK (deleted_at IS NULL);

DELETE FROM resource_changes c WHERE NOT EXISTS (SELECT 1 FROM providers p WHERE p.id = c.provider_id);
ALTER TABLE resource_changes ADD CONSTRAINT resource_changes_provider_id_fkey
    FOREIGN KEY (provider_id) REFERENCES providers (id) ON DELETE CASCADE;

DELETE FROM console_tokens c WHERE NOT EXISTS (SELECT 1 FROM providers p WHERE p.id = c.provider_id);
ALTER TABLE console_tokens ADD CONSTRAINT console_tokens_provider_id_fkey
    FOREIGN KEY (provider_id) REFERENCES providers (id) ON DELETE CASCADE;

-- +goose Down
ALTER TABLE console_tokens DROP CONSTRAINT console_tokens_provider_id_fkey;
ALTER TABLE resource_changes DROP CONSTRAINT resource_changes_provider_id_fkey;
ALTER TABLE providers DROP CONSTRAINT providers_not_soft_deleted;
