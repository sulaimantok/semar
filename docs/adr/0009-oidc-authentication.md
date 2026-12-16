# ADR-0009: OIDC Authentication (Opt-in SSO)

- **Status:** Accepted
- **Date:** 2026-12-16

## Context
SEMAR Phase 1 ships local `argon2id` password authentication, server-side sessions (`semar_session`), role bindings, and a break-glass CLI (`semar-api reset-password <username>`). Enterprise and homelab operators need single sign-on against an external OpenID Connect (OIDC) Identity Provider (IdP) such as Keycloak or Microsoft Entra ID, without adding heavy runtime dependencies to `semar-api` and without breaking local/break-glass access when the IdP is unreachable or unconfigured.

## Decision
- **Opt-in by default:** `SEMAR_OIDC_ENABLED` defaults to `false`. Local `argon2id` login (`POST /api/v1/auth/login`) and break-glass (`semar-api reset-password <username>`) remain fully intact. Partial or ambiguous OIDC configuration fails closed at startup.
- **Authorization Code + PKCE (`S256`) confidential client:** `GET /api/v1/auth/oidc/login` initiates Authorization Code flow with 32-byte random `state`, `nonce`, and PKCE `code_verifier` (`S256`). Transaction state (`state`, `nonce`, `code_verifier`, sanitized `next`, expiry) is sealed with the server's `secret.Store` (`AES-256-GCM` + `secret.AAD("oidc_tx", "cookie", "v1")`) into an `HttpOnly`, `SameSite=Lax` cookie (`semar_oidc_tx`) scoped to `/api/v1/auth/oidc`. `GET /api/v1/auth/oidc/callback` exchanges the code via `POST` using `client_secret_basic` (RFC 6749 §2.3.1) by default, or `client_secret_post` only when discovery explicitly lists `client_secret_post` without `client_secret_basic`.
- **Lazy cached discovery:** OIDC discovery (`/.well-known/openid-configuration`) is fetched lazily on first SSO use and cached with double-checked locking (`sync.Mutex` + `fetchMu`, never holding locks across network I/O). IdP unavailability never blocks `semar-api` startup, local login, or break-glass recovery. Discovered `issuer` must match `SEMAR_OIDC_ISSUER_URL` exactly.
- **100% Go stdlib JWKS & ID-token verification (zero new external Go dependencies):** `internal/auth` verifies `RS256` and `ES256` signatures using Go's standard library (`crypto/rsa`, `crypto/ecdsa`, `crypto/elliptic`, `crypto/sha256`) with TTL-cached JWKS and rate-limited unknown-`kid` refreshes (`30s` default minimum interval).
  - Explicitly rejects `alg=none`, `HS*`, unsupported algorithms, non-empty `crit` headers, RSA keys `< 2048` bits, invalid EC P-256 curve points, and JWK `use` values other than `sig` (when set).
  - Verifies signature before trusting claims, then enforces `iss`, `aud` (including `azp` whenever `len(aud) > 1` or when `azp` is present), `exp` (clock skew `<= 60s`), `nbf`, `iat`, `nonce` (constant-time), and non-empty `sub` (`<= 255` bytes).
- **Strict URL & outbound HTTP hardening:** `auth.ValidateOIDCURL` requires `https://` (allowing `http://` only for loopback hosts during local testing), rejects embedded userinfo (`user:pass@`), fragments (`#`), and queries on issuer/redirect URLs. Outbound GETs (discovery/JWKS) allow at most 3 redirects, strictly same-host, with no `https -> http` downgrade. Outbound POSTs (token exchange) refuse all redirects. All response bodies are bounded with `io.LimitReader` (1 MiB for discovery/JWKS, 256 KiB for token responses).
- **Separate identity binding & no auto-linking:** Migration `00008_oidc_identities.sql` introduces `oidc_identities`, binding `(issuer, subject)` to a dedicated `users` row whose `password_hash` is set to the non-argon2id sentinel `auth.NoLocalPassword` (`"!oidc"`). Existing local usernames are never auto-linked on OIDC login. Local `POST /api/v1/auth/login` runs `timingDummyHash()` when `password_hash == auth.NoLocalPassword` to return a uniform `401`, and `semar-api reset-password` restricts updates to local accounts (`password_hash <> '!oidc'`).
- **Fail-closed group-to-role mapping:** Groups are extracted from `SEMAR_OIDC_GROUPS_CLAIM` (exact claim key first, then dot-path fallback such as `realm_access.roles`) and matched against `SEMAR_OIDC_ADMIN_GROUPS`, `SEMAR_OIDC_OPERATOR_GROUPS`, and `SEMAR_OIDC_VIEWER_GROUPS`. Zero matching groups yield an empty role slice and deny login (zero implicit admin or default viewer escalation). Every successful OIDC login resyncs the user's global role bindings (`project_id IS NULL AND provider_id IS NULL`) to match the current IdP groups while preserving any project/provider-scoped bindings.

## Consequences
- Zero additions to `go.mod` or `go.sum`, preserving minimal binary size and supply-chain surface.
- Local auth and break-glass remain operational even during complete IdP outages.
- `semar_oidc_tx` uses `SameSite=Lax` (required for top-level cross-site redirect back from the IdP) and is cleared immediately on callback; the resulting `semar_session` cookie retains `HttpOnly`, `SameSite=Strict`, and `Secure: SEMAR_COOKIE_SECURE`.
- Callback failures redirect to `/login?oidc_error=<code>` using a fixed safe enum (`access_denied`, `account_disabled`, `invalid_state`, `idp_error`, `callback_failed`) and never reflect raw IdP error text.

## Alternatives
- **Third-party Go OIDC library (`coreos/go-oidc`):** feature-rich, but introduces external dependencies into `go.mod`/`go.sum` when only Authorization Code + PKCE and `RS256`/`ES256` JWKS verification are needed.
- **Auto-linking by username or email:** convenient, but allows account takeover if an IdP lets users or admins reuse a local username (such as `admin`) or unverified email.

## Verification Scope & Limits
- Verified locally via in-process `httptest` IdP fixtures using both RSA 2048-bit (`RS256`) and ECDSA P-256 (`ES256`) keys, covering unit tests (`internal/auth`, `internal/config`), API end-to-end tests with in-memory stores and `secret.Keyring` (`internal/api`), and frontend component/unit tests (`web/`).
- Live integration testing against external production IdPs (such as Keycloak or Microsoft Entra ID) remains open and should be exercised in a staging environment before enabling `SEMAR_OIDC_ENABLED=true` in production.
