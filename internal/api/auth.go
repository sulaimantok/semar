package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/sulaimantok/semar/internal/api/gen"
	"github.com/sulaimantok/semar/internal/auth"
	"github.com/sulaimantok/semar/internal/store"
)

// AuthStore is the persistence authentication needs; *store.Store
// implements it.
type AuthStore interface {
	UserByUsername(ctx context.Context, username string) (store.User, error)
	CreateSession(ctx context.Context, tokenHash []byte, userID string, expiresAt time.Time) error
	PrincipalForSession(ctx context.Context, tokenHash []byte) (*auth.Principal, error)
	DeleteSession(ctx context.Context, tokenHash []byte) (username string, err error)
	DeleteExpiredSessions(ctx context.Context) (int64, error)
}

// AuditLog appends audit events; *store.Store implements it.
type AuditLog interface {
	AppendAudit(ctx context.Context, e store.AuditEvent) (store.AuditEvent, error)
}

var (
	_ AuthStore = (*store.Store)(nil)
	_ AuditLog  = (*store.Store)(nil)
)

// access is the minimum caller an operation requires.
type access int

const (
	accessPublic access = iota
	accessAuthenticated
	accessAdmin
)

// operationAccess lists every operation's policy, keyed by the generated
// operation name. Operations missing here are refused (fail closed); a test
// checks that every operation in the spec is listed.
var operationAccess = map[string]access{
	"GetHealthz":           accessPublic,
	"GetReadyz":            accessPublic,
	"GetVersion":           accessPublic,
	"GetAuthProviders":     accessPublic,
	"OidcLogin":            accessPublic,
	"OidcCallback":         accessPublic,
	"Login":                accessPublic,
	"Logout":               accessPublic,
	"GetMe":                accessAuthenticated,
	"ListSites":            accessAuthenticated,
	"ListProjects":         accessAuthenticated,
	"ListProjectMappings":  accessAuthenticated,
	"ListProviders":        accessAuthenticated,
	"GetProvider":          accessAuthenticated,
	"CreateSite":           accessAdmin,
	"CreateProject":        accessAdmin,
	"CreateProjectMapping": accessAdmin,
	"UpdateProjectMapping": accessAdmin,
	"DeleteProjectMapping": accessAdmin,
	"CreateProvider":       accessAdmin,
	"DeleteProvider":       accessAdmin,
	"UpdateProvider":       accessAdmin,
	"ValidateProvider":     accessAdmin,
	// Requires an Admin or Operator binding covering the VM (checked in
	// the handler, see consoleVisibility).
	"CreateConsoleSession": accessAuthenticated,
	// Requires an Admin or Operator binding with vm:power covering the VM.
	"PowerVM":          accessAuthenticated,
	"ListCredentials":  accessAdmin,
	"PutCredential":    accessAdmin,
	"DeleteCredential": accessAdmin,
	// Scoped per caller inside the handler (visibilityFor).
	"ListResources":         accessAuthenticated,
	"GetProviderSyncStatus": accessAuthenticated,
	"GetCapacity":           accessAuthenticated,
	"GetResource":           accessAuthenticated,
}

// authorize is a strict-server middleware enforcing operationAccess.
func (s *server) authorize(next gen.StrictHandlerFunc, operation string) gen.StrictHandlerFunc {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
		required, known := operationAccess[operation]
		if !known {
			s.opts.Logger.ErrorContext(ctx, "operation has no access policy; refusing", slog.String("operation", operation))
			writeProblem(w, r, http.StatusForbidden, "operation not permitted")
			return nil, nil
		}
		p := auth.PrincipalFrom(ctx)
		if required >= accessAuthenticated && p == nil {
			// A 401 would tell a signed-in user that their session has ended.
			if failed, _ := ctx.Value(sessionLookupFailedKey{}).(bool); failed {
				writeProblem(w, r, http.StatusServiceUnavailable, "could not check the session; try again")
				return nil, nil
			}
			writeProblem(w, r, http.StatusUnauthorized, "authentication required")
			return nil, nil
		}
		if required == accessAdmin && !p.IsGlobalAdmin() {
			writeProblem(w, r, http.StatusForbidden, "admin role required")
			return nil, nil
		}
		return next(ctx, w, r, request)
	}
}

// sessionHashKey holds the hash of the presented session token, whether or
// not it resolved to a principal; authorization must use the principal.
type sessionHashKey struct{}

type sessionLookupFailedKey struct{}

// withAuthentication resolves the session cookie to a principal. Invalid or
// expired sessions leave the request anonymous.
func withAuthentication(st AuthStore, log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(auth.SessionCookie)
		if err != nil || cookie.Value == "" {
			next.ServeHTTP(w, r)
			return
		}
		hash := auth.HashSessionToken(cookie.Value)
		ctx := context.WithValue(r.Context(), sessionHashKey{}, hash)
		if st == nil {
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}
		p, err := st.PrincipalForSession(ctx, hash)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				log.ErrorContext(r.Context(), "session lookup failed", slog.Any("error", err),
					slog.String("request_id", RequestIDFrom(r.Context())))
				ctx = context.WithValue(ctx, sessionLookupFailedKey{}, true)
			}
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(ctx, p)))
	})
}

// CSRFHeader must accompany every state-changing request. Browsers cannot
// add it to cross-site requests without a CORS preflight, which SEMAR never
// allows; together with SameSite=Strict cookies this blocks CSRF.
const CSRFHeader = "X-Requested-By"

// withCSRFProtection rejects unsafe requests without CSRFHeader or with a
// cross-origin Origin header. Origin is compared with trustedOrigins when
// set (behind a reverse proxy that rewrites Host), else with the request's
// Host.
func withCSRFProtection(trustedOrigins []string, next http.Handler) http.Handler {
	originOK := originChecker(trustedOrigins)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if r.Header.Get(CSRFHeader) == "" {
			writeProblem(w, r, http.StatusForbidden, "missing "+CSRFHeader+" header")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && !originOK(origin, r.Host) {
			writeProblem(w, r, http.StatusForbidden, "cross-origin request refused")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// originChecker reports whether a browser Origin may act on this API: one
// of trustedOrigins when set (behind a reverse proxy that rewrites Host),
// else the request's own Host. CSRF protection and console WebSockets use
// the same rule.
func originChecker(trustedOrigins []string) func(origin, host string) bool {
	trusted := make(map[string]bool, len(trustedOrigins))
	for _, o := range trustedOrigins {
		trusted[strings.ToLower(strings.TrimRight(o, "/"))] = true
	}
	return func(origin, host string) bool {
		if len(trusted) > 0 {
			return trusted[strings.ToLower(origin)]
		}
		u, err := url.Parse(origin)
		return err == nil && u.Host != "" && strings.EqualFold(u.Host, host)
	}
}

// dummyHash is verified against for unknown users so that login takes the
// same time whether or not the username exists.
var (
	dummyHashOnce sync.Once
	dummyHash     string
)

func timingDummyHash() string {
	dummyHashOnce.Do(func() {
		dummyHash, _ = auth.HashPassword("semar-timing-equaliser-password", auth.DefaultArgon2)
	})
	return dummyHash
}

const maxActorLen = 64

// actorFromInput bounds a client-supplied name before it is logged.
func actorFromInput(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) > maxActorLen {
		s = s[:maxActorLen]
	}
	if s == "" {
		return "anonymous"
	}
	return s
}

func (s *server) Login(ctx context.Context, req gen.LoginRequestObject) (gen.LoginResponseObject, error) {
	const instance = "/api/v1/auth/login"
	fail := func(status int, detail string) (gen.LoginResponseObject, error) {
		return gen.LogindefaultApplicationProblemPlusJSONResponse{StatusCode: status, Body: newProblem(ctx, instance, status, detail)}, nil
	}
	if s.opts.Auth == nil {
		return fail(http.StatusServiceUnavailable, "authentication not configured")
	}
	if req.Body == nil {
		return fail(http.StatusBadRequest, "username and password are required")
	}
	username := actorFromInput(req.Body.Username)

	// Limits are checked before any password hashing so that refused
	// attempts cost neither CPU nor memory. Refusals are logged, not
	// audited, to avoid turning a flood into database writes.
	if !s.logins.allowAttempt(clientIPFrom(ctx), username) {
		s.opts.Logger.WarnContext(ctx, "login rate limited",
			slog.String("user", username), slog.String("client_ip", clientIPFrom(ctx)))
		return fail(http.StatusTooManyRequests, "too many login attempts; try again later")
	}
	release, err := s.logins.acquireHashSlot(ctx)
	if err != nil {
		return fail(http.StatusServiceUnavailable, "login temporarily unavailable")
	}
	defer release()

	u, err := s.opts.Auth.UserByUsername(ctx, username)
	ok := false
	switch {
	case err == nil && !u.Disabled && u.PasswordHash == auth.NoLocalPassword:
		_, _ = auth.VerifyPassword(timingDummyHash(), req.Body.Password)
	case err == nil && !u.Disabled:
		ok, err = auth.VerifyPassword(u.PasswordHash, req.Body.Password)
		if err != nil {
			s.opts.Logger.ErrorContext(ctx, "stored password hash unreadable", slog.String("user", u.Username), slog.Any("error", err))
			ok = false
		}
	case err == nil || errors.Is(err, store.ErrNotFound):
		_, _ = auth.VerifyPassword(timingDummyHash(), req.Body.Password)
	default:
		s.opts.Logger.ErrorContext(ctx, "login lookup failed", slog.Any("error", err))
		return fail(http.StatusInternalServerError, "")
	}
	if !ok {
		s.logins.recordFailure(username)
		_ = s.audit(ctx, username, "auth.login", username, store.AuditFailure, nil)
		return fail(http.StatusUnauthorized, "invalid username or password")
	}
	s.logins.recordSuccess(username)

	token, hash, err := auth.NewSessionToken()
	if err != nil {
		return fail(http.StatusInternalServerError, "")
	}
	if _, err := s.opts.Auth.DeleteExpiredSessions(ctx); err != nil {
		s.opts.Logger.WarnContext(ctx, "expired session cleanup failed", slog.Any("error", err))
	}
	expires := time.Now().Add(s.opts.SessionTTL)
	if err := s.opts.Auth.CreateSession(ctx, hash, u.ID, expires); err != nil {
		s.opts.Logger.ErrorContext(ctx, "create session failed", slog.Any("error", err))
		return fail(http.StatusInternalServerError, "")
	}
	p, err := s.opts.Auth.PrincipalForSession(ctx, hash)
	if err != nil {
		s.opts.Logger.ErrorContext(ctx, "load new session failed", slog.Any("error", err))
		return fail(http.StatusInternalServerError, "")
	}
	_ = s.audit(ctx, u.Username, "auth.login", u.Username, store.AuditSuccess, nil)

	cookie := s.sessionCookie(token, expires).String()
	return gen.Login200JSONResponse{Body: toMe(p, hash), Headers: gen.Login200ResponseHeaders{SetCookie: &cookie}}, nil
}

func (s *server) Logout(ctx context.Context, req gen.LogoutRequestObject) (gen.LogoutResponseObject, error) {
	fail := func(status int, detail string) (gen.LogoutResponseObject, error) {
		return gen.LogoutdefaultApplicationProblemPlusJSONResponse{
			StatusCode: status, Body: newProblem(ctx, "/api/v1/auth/logout", status, detail),
		}, nil
	}
	if req.Body == nil || req.Body.SessionId == "" {
		return fail(http.StatusBadRequest, "sessionId is required")
	}
	// Revoke by the presented token, not the principal: its lookup may have failed.
	if hash, ok := ctx.Value(sessionHashKey{}).([]byte); ok {
		if s.opts.Auth == nil {
			return fail(http.StatusServiceUnavailable, "authentication not configured")
		}
		// The browser may have signed in again since the caller learned its
		// session. The check and the delete use the same request's cookie, so
		// no other session can slip in between.
		if req.Body.SessionId != auth.SessionID(hash) {
			return fail(http.StatusConflict, "the browser now has a different session, which was left active")
		}
		username, err := s.opts.Auth.DeleteSession(ctx, hash)
		if err != nil {
			s.opts.Logger.ErrorContext(ctx, "delete session failed", slog.Any("error", err))
			return fail(http.StatusInternalServerError, "sign-out failed; the session may still be active")
		}
		if username != "" {
			_ = s.audit(ctx, username, "auth.logout", username, store.AuditSuccess, nil)
		}
	}
	// No Set-Cookie: a late response would expire the cookie of a newer
	// sign-in in the same browser. The leftover token is already revoked.
	return gen.Logout204Response{}, nil
}

func (s *server) GetMe(ctx context.Context, _ gen.GetMeRequestObject) (gen.GetMeResponseObject, error) {
	hash, _ := ctx.Value(sessionHashKey{}).([]byte)
	return gen.GetMe200JSONResponse(toMe(auth.PrincipalFrom(ctx), hash)), nil
}

func (s *server) sessionCookie(value string, expires time.Time) *http.Cookie {
	// Secure follows SEMAR_COOKIE_SECURE (default true; off only for plain
	// HTTP on localhost). HttpOnly and SameSite=Strict are always set.
	return &http.Cookie{ //nolint:gosec // Secure is configurable on purpose, see above
		Name:     auth.SessionCookie,
		Value:    value,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   s.opts.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	}
}

func toMe(p *auth.Principal, sessionHash []byte) gen.Me {
	me := gen.Me{Roles: []gen.RoleBinding{}}
	if p == nil {
		return me
	}
	me.Username = p.Username
	me.SessionId = auth.SessionID(sessionHash)
	for _, b := range p.Bindings {
		rb := gen.RoleBinding{Role: gen.Role(b.Role)}
		if b.ProjectID != "" {
			project := b.ProjectID
			rb.ProjectId = &project
		}
		if b.ProviderID != "" {
			provider := b.ProviderID
			rb.ProviderId = &provider
		}
		me.Roles = append(me.Roles, rb)
	}
	return me
}

// audit appends one event. actor defaults to the request's principal.
func (s *server) audit(ctx context.Context, actor, action, target string, outcome store.AuditOutcome, details map[string]string) error {
	if s.opts.Audit == nil {
		return nil
	}
	if actor == "" {
		actor = "anonymous"
		if p := auth.PrincipalFrom(ctx); p != nil {
			actor = p.Username
		}
	}
	_, err := s.opts.Audit.AppendAudit(ctx, store.AuditEvent{
		Actor: actor, Action: action, Target: target, Outcome: outcome,
		RequestID: RequestIDFrom(ctx), Details: details,
	})
	if err != nil {
		s.opts.Logger.ErrorContext(ctx, "audit append failed",
			slog.String("action", action), slog.String("target", target), slog.Any("error", err))
	}
	return err
}

// audited records "requested" before fn runs — refusing to act if that
// cannot be recorded — and "success" or "failure" afterwards (roadmap §3.4).
func (s *server) audited(ctx context.Context, action, target string, fn func() error) error {
	if err := s.audit(ctx, "", action, target, store.AuditRequested, nil); err != nil {
		return errors.New("audit log unavailable; action not performed")
	}
	err := fn()
	if err != nil {
		_ = s.audit(ctx, "", action, target, store.AuditFailure, map[string]string{"error": errorClass(err)})
		return err
	}
	_ = s.audit(ctx, "", action, target, store.AuditSuccess, nil)
	return nil
}

// errorClass is a short, non-sensitive label for an error in audit details.
func errorClass(err error) string {
	var ae *apiError
	switch {
	case errors.As(err, &ae):
		return http.StatusText(ae.status)
	case errors.Is(err, store.ErrNotFound):
		return "not_found"
	case errors.Is(err, store.ErrConflict):
		return "conflict"
	case errors.Is(err, store.ErrInvalidReference):
		return "invalid_reference"
	case errors.Is(err, store.ErrInvalid):
		return "invalid"
	default:
		return "internal"
	}
}
