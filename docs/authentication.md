# Authentication and Audit

## Sessions and CSRF

Sign in with `POST /api/v1/auth/login`. The API sets an HttpOnly, SameSite=Strict session cookie. State-changing requests must carry an `X-Requested-By` header, and a browser `Origin` must match the request's host. Behind a reverse proxy that rewrites `Host`, it must match one of `SEMAR_TRUSTED_ORIGINS` instead.

Every operation in the API spec has an access policy: public, authenticated, or admin. An operation without one is refused.

Sign-in attempts are limited per address and per username. See the [break-glass runbook](runbooks/break-glass.md#too-many-attempts).

### Sign-out

`POST /api/v1/auth/logout` ends the session on the server, so its token stops working at once. The request names the session it is for: `{"sessionId": "..."}`, taken from the sign-in response or `GET /api/v1/auth/me`. The ID is a one-way hash, not a credential, and the session token stays out of reach of scripts.

| Answer | Meaning |
|---|---|
| 204 | No session is left for the cookie, or the request had no cookie |
| 400 | `sessionId` is missing or empty. Nothing was ended |
| 403 | The `X-Requested-By` header is missing, or the `Origin` is not allowed. Nothing was ended |
| 409 | The cookie belongs to another session than `sessionId`. Nothing was ended |
| 500 | The database did not confirm the change. The session may still be active, and the request is safe to repeat |
| 503 | Sign-in is not set up on this API. Nothing was ended |

A 409 happens when someone has signed in again in another tab, even as the same user. The newer session stays active. The earlier one also stays valid until it expires if it was never ended.

No answer clears the cookie, not even a 204. A late response could otherwise remove the cookie of someone who has signed in since. The browser keeps the dead cookie until the next sign-in or its expiry.

While the database cannot be reached, requests that need a session answer 503 instead of 401, so the UI does not present a working session as ended.

In the web UI:

- If sign-out fails, the user menu says that the session may still be active and offers **Try again**.
- On a 409, the page removes everything the earlier user could see, then shows the newer session with a notice.
- Other tabs of the same browser hear about a sign-in or sign-out at once and check their session again. In a browser without `BroadcastChannel`, they notice the next time they check it.

## Roles

| Role | Can do |
|---|---|
| Admin | Everything, including settings and credentials when the binding is global |
| Operator | See resources, open consoles, and run power actions |
| Viewer | See resources only |

A role binding is global or limited to a project, a provider, or both. The first `admin` user is a global admin, and OIDC sign-in gives global roles. There is no UI or API to create users or limited bindings yet.

### Visibility

The API applies these rules in the database query:

| Binding | Sees |
|---|---|
| Global admin or operator | Every resource, including those not mapped to a project |
| Global viewer | Every resource that belongs to a project |
| Limited to a project or provider | Only resources in that scope that belong to a project |

Hypervisors belong to no project, so only global bindings see them. Totals in `GET /api/v1/capacity` follow the same rules and never include a resource the caller could not list. Orphaned resources are not counted. A resource outside the caller's scope answers 404, the same as one that does not exist.

An authorization matrix test runs every operation as every kind of caller. It fails when a new operation is added without a row.

## OIDC sign-in

Off by default. It has been tested against a mock identity provider only, not a real one. Turn it on with `SEMAR_OIDC_ENABLED=true` and the [other OIDC settings](configuration.md#semar-api).

<img src="diagrams/oidc-login.svg" alt="OIDC sign-in in eight steps: the browser asks semar-api to sign in with SSO and gets a redirect plus a sealed cookie holding state, nonce, and the PKCE verifier. The user signs in at the identity provider and returns with a code. semar-api exchanges the code, fetches the signing keys, and verifies the ID token's signature, issuer, audience, expiry, and nonce. It refuses users with no mapped group or a disabled account. Otherwise it saves the user by issuer and subject, starts a session, and sets the session cookie.">

- It uses the Authorization Code flow with PKCE (`S256`) and accepts ID tokens signed with `RS256` or `ES256`. Provider metadata is fetched on first use and cached.
- Users are identified by issuer and subject. They are never linked to a local account with the same name.
- `SEMAR_OIDC_ADMIN_GROUPS`, `SEMAR_OIDC_OPERATOR_GROUPS`, and `SEMAR_OIDC_VIEWER_GROUPS` map groups to roles. A user in none of them is refused.
- Local sign-in keeps working when the identity provider is down.

[ADR-0009](adr/0009-oidc-authentication.md) explains the design.

## Lost password

`semar-api reset-password <username>` sets a new password for a local account. It reads the password from stdin, enables the account again, ends its sessions, and writes an audit entry. See the [break-glass runbook](runbooks/break-glass.md).

## Audit log

Sign-ins, sign-outs, settings changes, consoles, and power actions are written to an append-only log. Each entry includes a hash of the one before it, so a changed entry breaks the chain. Check it with:

```bash
semar-api audit-verify      # uses SEMAR_DATABASE_URL; exits non-zero if the chain is broken
```

In the Lite profile, run it in the container:

```bash
docker compose -f deploy/compose/compose.lite.yaml exec semar-api semar-api audit-verify
```

The append-only rule relies on database triggers, which a superuser or the owner of the tables could disable. In production, run `semar-api` and `semar-worker` as a database role that is neither, and apply migrations separately as the owner with `semar-api migrate`. See [Database roles](runbooks/database-roles.md).

To keep a copy outside the database, see [Audit streaming](operations.md#audit-streaming).

## Stored credentials

Provider credentials are write-only. `PUT /api/v1/providers/{id}/credentials` encrypts the secret, and no endpoint returns it. To change the key that protects them, set a new `SEMAR_KEK_ID` and `SEMAR_KEK`, move the old key to `SEMAR_KEK_PREVIOUS`, restart, then run:

```bash
semar-api kek-rewrap        # rewraps every credential with the current KEK; then drop the old key
```

The [key rotation runbook](runbooks/key-rotation.md) has the full steps.
