# Runbook: backup and restore

A restorable SEMAR needs three things, backed up separately:

| What | Why | How |
|---|---|---|
| SEMAR's PostgreSQL database | Settings, users, audit log, sealed credentials, inventory cache | `pg_dump` or continuous archiving (WAL) |
| Keys: KEK(s) and payload key(s) | Without the KEK the sealed credentials are unrecoverable; without the payload keys Temporal histories are unreadable | Your secret store; never in the same backup as the database |
| Temporal's database | Schedules and in-flight workflow state | Temporal's own persistence backup; optional for the read-only Phase 1 |

The inventory cache can always be rebuilt from the providers, and sync schedules are recreated by the workers from the database. Losing Temporal's state in Phase 1 loses only in-flight syncs.

## When

Back up on a schedule, and always right before an upgrade or before removing a provider. Upgrades change the database and can delete data. For example, builds that delete a provider's records on removal also delete, during the upgrade, what older builds kept of removed providers. Starting the older version again does not undo that. The way back is to restore the backup and start the version that made it.

## Back up

```bash
pg_dump --format=custom --file=semar-$(date -u +%Y%m%dT%H%M%SZ).dump "$SEMAR_OWNER_DATABASE_URL"
```

Use the owner role (docs/runbooks/database-roles.md) so the dump includes ownership and grants. Encrypt the dump at rest and keep it apart from the keys.

Check that the file is readable with `pg_restore --list <file>`.

## Restore

1. Create the roles and an empty database as in the database roles runbook.
2. Restore as the owner:

   ```bash
   pg_restore --no-owner --role=semar_owner --dbname="$SEMAR_OWNER_DATABASE_URL" semar-<timestamp>.dump
   ```

3. Re-apply the grants for the app role and the audit log revoke from the database roles runbook, then run `semar-api migrate` (as the owner) in case the backup predates the running version. Skip `migrate` when you go back to the older version that made the backup.
4. Start semar-api and semar-worker with the **same KEK and payload keys** that were current when the backup was taken (plus any newer ones).
5. Verify:
   - `semar-api audit-verify` reports the chain as OK;
   - **Check connection** succeeds for a real provider (proves the KEK opens the credentials);
   - one sync per provider becomes healthy.

If **Check connection** answers `503 … cannot be decrypted with the configured SEMAR_KEK`, the services were started with a KEK that did not seal the credentials. Start them with the KEK(s) from the time of the backup; nothing in the database needs to change.

This procedure, from `pg_dump` as the owner through restore, grants, `semar-api migrate`, `audit-verify` and a successful connection check on the restored database, has been exercised end to end against PostgreSQL 16.

## Lite profile

The Lite profile has one database role and keeps PostgreSQL in a container, so the commands differ. Run them from the repository root. They back up SEMAR's database only. Keep a copy of `deploy/compose/.env` somewhere else, because it holds the keys.

Back up:

```bash
docker compose -f deploy/compose/compose.lite.yaml exec -T postgres \
  sh -c 'pg_dump -U "$POSTGRES_USER" --format=custom semar' > semar-$(date -u +%Y%m%dT%H%M%SZ).dump
```

Restore. This deletes what is in the database now, so back that up first if you may still need it:

```bash
docker compose -f deploy/compose/compose.lite.yaml stop semar-api semar-worker
docker compose -f deploy/compose/compose.lite.yaml exec -T postgres \
  sh -c 'dropdb -U "$POSTGRES_USER" --force semar && createdb -U "$POSTGRES_USER" semar'
docker compose -f deploy/compose/compose.lite.yaml exec -T postgres \
  sh -c 'pg_restore -U "$POSTGRES_USER" --exit-on-error --dbname=semar' < semar-<timestamp>.dump
```

To go back to an older version, check out that version now. Then start SEMAR with `make lite-up` and verify the audit log:

```bash
docker compose -f deploy/compose/compose.lite.yaml exec semar-api /usr/local/bin/semar-api audit-verify
```

## Test the restore

Restore into a scratch database on a schedule (at least before each release) and run the verification above. A backup that has not been restored is not a backup.
