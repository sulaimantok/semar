# Login page

- **Route:** `/login` (outside the app shell); `?next=/path` returns there after sign-in (same-app paths only)
- **Permissions:** public; signed-in users are redirected to `next`
- **Data:** `useAuthProviders()` → `GET /api/v1/auth/providers`; `useLogin()` → `POST /api/v1/auth/login`; `useMe()` → `GET /api/v1/auth/me`; opt-in SSO via `/api/v1/auth/oidc/login`
- **Errors:** 401 → invalid credentials, 429 → rate limited (same message for unknown users); `?oidc_error=` mapped via fixed static messages only
