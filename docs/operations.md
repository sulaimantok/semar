# Operations

There is no production deployment guide yet. The [runbooks](runbooks/README.md) cover database roles, key rotation, backup and restore, and lost passwords. The [security review](security/v0.1.0-review.md) lists accepted risks and open items.

## Metrics

With `SEMAR_METRICS_ADDR` set, each process serves Prometheus metrics on its own listener, so they can stay on an internal interface:

| Metric | Process | Labels |
|---|---|---|
| `semar_http_requests_total`, `semar_http_request_duration_seconds` | semar-api | `method`, `route` (the route pattern, never raw paths), `status` |
| `semar_inventory_syncs_total` | semar-worker | `provider`, `outcome` (`success`, `partial` when the provider refused some lists, `failure`, `skipped`, `stale`) |
| `semar_inventory_sync_duration_seconds`, `semar_inventory_last_success_timestamp_seconds`, `semar_inventory_vms` | semar-worker | `provider` |
| `semar_build_info`, `go_goroutines`, `go_memstats_heap_alloc_bytes`, `process_start_time_seconds` | both | |

## Correlation

Every API request has an `X-Request-ID` (accepted from the client when well formed, otherwise generated). It is returned in the response and in problem bodies, written to access logs and to every audit event, and sent to OpenStack as `X-OpenStack-Request-ID`. Syncs use the Temporal run ID the same way, so a sync can be followed from Temporal into the provider's logs.

## Audit streaming

With `SEMAR_AUDIT_WEBHOOK_URL` set, semar-api posts every audit event to that URL in order, at least once, in JSON batches signed with `SEMAR_AUDIT_WEBHOOK_SECRET`. Each event carries its hash and the previous event's hash, so the receiver can verify the chain and drop duplicates by ID. Only one replica streams at a time; the position is kept in the database.

## Restarts and upgrades

Back up the database before every upgrade ([backup and restore](runbooks/backup-restore.md)). Migrations can delete data: the one that came with [permanent provider removal](providers.md#removing-a-provider) deletes what was left of providers removed earlier. Going back to an older version does not bring anything back; only a restore does.

`semar-worker` never migrates the database. On start it waits until the migrations it needs are applied, and `semar-api` reports `not ready: schema` on `/readyz` while they are pending. The services can restart in any order during an upgrade.
