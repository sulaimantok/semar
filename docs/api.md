# API

The full contract is [`api/openapi.yaml`](../api/openapi.yaml). The server code and the web types are generated from it.

| Endpoint | Access |
|---|---|
| `GET /healthz`, `GET /readyz`, `GET /api/v1/version` | public |
| `GET /api/v1/auth/providers` | public; enabled auth methods and OIDC display name |
| `GET /api/v1/auth/oidc/login`, `GET /api/v1/auth/oidc/callback` | public; OIDC Authorization Code + PKCE login and callback (404 when disabled) |
| `POST /api/v1/auth/login`, `POST /api/v1/auth/logout` | public |
| `GET /api/v1/auth/me` | signed in |
| `GET /api/v1/sites`, `/projects`, `/projects/{id}/mappings`, `/providers`, `/providers/{id}` | signed in |
| `POST` sites, projects, mappings, providers; `PATCH`/`DELETE /providers/{id}` | admin |
| `POST /api/v1/providers/{id}/validate` | admin; connection check through the provider's driver |
| `GET/PUT/DELETE /api/v1/providers/{id}/credentials` | admin (secrets are write-only) |
| `GET /api/v1/resources?kind=vm\|hypervisor\|image\|network\|volume\|security_group` (optional `providerId`, `siteId`, `projectId`, `arch`) | signed in; scoped to the caller's role bindings (see below) |
| `GET /api/v1/resources/{providerId}/{kind}/{externalId}` | signed in; same scoping, 404 outside it; includes orphaned resources and the latest 50 changes |
| `GET /api/v1/capacity` (optional `providerId`, `siteId`, `projectId`) | signed in; same scoping as `/resources`; physical capacity for global bindings only |
| `POST /api/v1/resources/{providerId}/vm/{externalId}/console` | Admin or Operator binding covering the VM; single-use console token |
| `POST /api/v1/vms/{id}/power` | Admin or Operator binding covering the VM (`vm:power`); `start`, `stop`, `reboot` (`FakeDriver` enabled by default; OpenStack/Proxmox require `SEMAR_ENABLE_PROVIDER_POWER=true`, otherwise 501) |
| `GET /api/v1/console/ws` (WebSocket) | the token from above, sent as subprotocol `semar.token.<token>` |
| `GET /api/v1/providers/{id}/sync-status` | signed in; providers in the caller's scope; `lastError` for global admins and operators only |

"Signed in" means any user with a session. Scoped answers only include what the caller's role bindings cover; see [Visibility](authentication.md#visibility).

## Conventions

- Errors use RFC 9457 problem documents (`application/problem+json`).
- Every response carries an `X-Request-ID`. See [Operations](operations.md#correlation).
- State-changing requests need an `X-Requested-By` header. See [Authentication and Audit](authentication.md#sessions-and-csrf).
- Request bodies are limited to 1 MiB.
- Resource lists use a cursor and are read from the inventory cache, never from the provider.

## Call it from a shell

With the [Lite profile](lite-profile.md) running:

```bash
curl -c jar -H 'X-Requested-By: cli' -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"<bootstrap password>"}' http://127.0.0.1:8080/api/v1/auth/login
curl -b jar http://127.0.0.1:8080/api/v1/providers
```

`jar` holds a session cookie. Delete it when you are done.
