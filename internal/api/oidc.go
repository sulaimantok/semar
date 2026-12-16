package api

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/sulaimantok/semar/internal/api/gen"
	"github.com/sulaimantok/semar/internal/auth"
	"github.com/sulaimantok/semar/internal/secret"
	"github.com/sulaimantok/semar/internal/store"
)

// OIDCUserStore provisions or updates external OIDC identities; *store.Store
// implements it.
type OIDCUserStore interface {
	UpsertOIDCUser(ctx context.Context, identity store.OIDCIdentity, roles []auth.Role) (store.User, error)
}

var _ OIDCUserStore = (*store.Store)(nil)

const (
	oidcTxCookiePath = "/api/v1/auth/oidc"
	oidcTxMaxAge     = 600
)

var oidcTxAAD = secret.AAD("oidc_tx", "cookie", "v1")

type oidcTxCookieKey struct{}

// withOIDCTxCookie forwards the sealed OIDC transaction cookie to handlers.
func withOIDCTxCookie(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(auth.OIDCTxCookie); err == nil && c.Value != "" {
			r = r.WithContext(context.WithValue(r.Context(), oidcTxCookieKey{}, c.Value))
		}
		next.ServeHTTP(w, r)
	})
}

type oidcRedirectResponse struct {
	location string
	cookies  []*http.Cookie
}

func (r oidcRedirectResponse) VisitOidcLoginResponse(w http.ResponseWriter) error {
	return r.write(w)
}

func (r oidcRedirectResponse) VisitOidcCallbackResponse(w http.ResponseWriter) error {
	return r.write(w)
}

func (r oidcRedirectResponse) write(w http.ResponseWriter) error {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	for _, c := range r.cookies {
		if c != nil {
			w.Header().Add("Set-Cookie", c.String())
		}
	}
	w.Header().Set("Location", r.location)
	w.WriteHeader(http.StatusFound)
	return nil
}

func (s *server) oidcReady() bool {
	return s.opts.OIDC != nil && s.opts.Secrets != nil && s.opts.OIDCUsers != nil && s.opts.Auth != nil
}

func (s *server) GetAuthProviders(context.Context, gen.GetAuthProvidersRequestObject) (gen.GetAuthProvidersResponseObject, error) {
	info := gen.OIDCProviderInfo{Enabled: false}
	if s.oidcReady() {
		info.Enabled = true
		info.DisplayName = s.opts.OIDC.DisplayName()
	}
	return gen.GetAuthProviders200JSONResponse{
		Local: true,
		Oidc:  info,
	}, nil
}

func (s *server) OidcLogin(ctx context.Context, req gen.OidcLoginRequestObject) (gen.OidcLoginResponseObject, error) {
	const instance = "/api/v1/auth/oidc/login"
	if !s.oidcReady() {
		return gen.OidcLogindefaultApplicationProblemPlusJSONResponse{
			StatusCode: http.StatusNotFound,
			Body:       newProblem(ctx, instance, http.StatusNotFound, "OIDC authentication is not enabled"),
		}, nil
	}

	next := safeRedirectPath(derefString(req.Params.Next))
	authURL, tx, err := s.opts.OIDC.StartAuth(ctx, next)
	if err != nil {
		s.opts.Logger.WarnContext(ctx, "oidc start auth failed", slog.Any("error", err))
		return gen.OidcLogindefaultApplicationProblemPlusJSONResponse{
			StatusCode: http.StatusBadGateway,
			Body:       newProblem(ctx, instance, http.StatusBadGateway, "OIDC provider unavailable"),
		}, nil
	}

	cookieVal, err := sealOIDCTx(s.opts.Secrets, tx)
	if err != nil {
		s.opts.Logger.ErrorContext(ctx, "seal oidc tx failed", slog.Any("error", err))
		return gen.OidcLogindefaultApplicationProblemPlusJSONResponse{
			StatusCode: http.StatusInternalServerError,
			Body:       newProblem(ctx, instance, http.StatusInternalServerError, ""),
		}, nil
	}

	return oidcRedirectResponse{
		location: authURL,
		cookies:  []*http.Cookie{s.oidcTxCookie(cookieVal, oidcTxMaxAge)},
	}, nil
}

func (s *server) OidcCallback(ctx context.Context, req gen.OidcCallbackRequestObject) (gen.OidcCallbackResponseObject, error) {
	const instance = "/api/v1/auth/oidc/callback"
	if !s.oidcReady() {
		return gen.OidcCallbackdefaultApplicationProblemPlusJSONResponse{
			StatusCode: http.StatusNotFound,
			Body:       newProblem(ctx, instance, http.StatusNotFound, "OIDC authentication is not enabled"),
		}, nil
	}

	failRedirect := func(code, actor string) oidcRedirectResponse {
		_ = s.audit(ctx, actor, "auth.oidc.login", actor, store.AuditFailure, map[string]string{"reason": code})
		return oidcRedirectResponse{
			location: "/login?oidc_error=" + code,
			cookies:  []*http.Cookie{s.clearedOIDCTxCookie()},
		}
	}

	rawCookie, _ := ctx.Value(oidcTxCookieKey{}).(string)
	if rawCookie == "" {
		return failRedirect("invalid_state", "anonymous"), nil
	}
	tx, err := openOIDCTx(s.opts.Secrets, rawCookie)
	if err != nil || tx.State == "" || tx.Nonce == "" || tx.CodeVerifier == "" || time.Now().Unix() > tx.ExpiresAt {
		return failRedirect("invalid_state", "anonymous"), nil
	}

	state := derefString(req.Params.State)
	if state == "" || subtle.ConstantTimeCompare([]byte(state), []byte(tx.State)) != 1 {
		return failRedirect("invalid_state", "anonymous"), nil
	}

	if idpErr := derefString(req.Params.Error); idpErr != "" {
		if idpErr == "access_denied" {
			return failRedirect("access_denied", "anonymous"), nil
		}
		return failRedirect("idp_error", "anonymous"), nil
	}

	code := derefString(req.Params.Code)
	if code == "" {
		return failRedirect("callback_failed", "anonymous"), nil
	}

	tok, err := s.opts.OIDC.ExchangeCode(ctx, code, tx.CodeVerifier)
	if err != nil {
		s.opts.Logger.WarnContext(ctx, "oidc token exchange failed", slog.Any("error", err))
		return failRedirect("callback_failed", "anonymous"), nil
	}

	claims, err := s.opts.OIDC.VerifyIDToken(ctx, tok.IDToken, tx.Nonce)
	if err != nil {
		s.opts.Logger.WarnContext(ctx, "oidc id_token verification failed", slog.Any("error", err))
		return failRedirect("callback_failed", "anonymous"), nil
	}

	roles := s.opts.OIDC.MapRoles(claims.Groups)
	if len(roles) == 0 {
		s.opts.Logger.WarnContext(ctx, "oidc user has no mapped role groups", slog.String("subject", claims.Subject))
		return failRedirect("access_denied", actorFromInput(claims.Subject)), nil
	}

	displayName := claims.Name
	if displayName == "" {
		displayName = claims.PreferredUsername
	}
	u, err := s.opts.OIDCUsers.UpsertOIDCUser(ctx, store.OIDCIdentity{
		Issuer:            claims.Issuer,
		Subject:           claims.Subject,
		Email:             claims.Email,
		PreferredUsername: claims.PreferredUsername,
		DisplayName:       displayName,
	}, roles)
	if errors.Is(err, store.ErrUserDisabled) {
		return failRedirect("account_disabled", actorFromInput(claims.Subject)), nil
	}
	if err != nil {
		s.opts.Logger.ErrorContext(ctx, "oidc user upsert failed", slog.Any("error", err))
		return failRedirect("callback_failed", actorFromInput(claims.Subject)), nil
	}

	token, hash, err := auth.NewSessionToken()
	if err != nil {
		return failRedirect("callback_failed", u.Username), nil
	}
	if _, err := s.opts.Auth.DeleteExpiredSessions(ctx); err != nil {
		s.opts.Logger.WarnContext(ctx, "expired session cleanup failed", slog.Any("error", err))
	}
	expires := time.Now().Add(s.opts.SessionTTL)
	if err := s.opts.Auth.CreateSession(ctx, hash, u.ID, expires); err != nil {
		s.opts.Logger.ErrorContext(ctx, "create oidc session failed", slog.Any("error", err))
		return failRedirect("callback_failed", u.Username), nil
	}

	_ = s.audit(ctx, u.Username, "auth.oidc.login", u.Username, store.AuditSuccess, nil)

	return oidcRedirectResponse{
		location: safeRedirectPath(tx.Next),
		cookies: []*http.Cookie{
			s.clearedOIDCTxCookie(),
			s.sessionCookie(token, expires),
		},
	}, nil
}

func (s *server) oidcTxCookie(value string, maxAge int) *http.Cookie {
	// SameSite=Lax is required so the browser includes the transaction cookie
	// on the top-level redirect back from the external OIDC IdP.
	return &http.Cookie{ //nolint:gosec // Secure follows SEMAR_COOKIE_SECURE for localhost HTTP dev
		Name:     auth.OIDCTxCookie,
		Value:    value,
		Path:     oidcTxCookiePath,
		HttpOnly: true,
		Secure:   s.opts.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	}
}

func (s *server) clearedOIDCTxCookie() *http.Cookie {
	c := s.oidcTxCookie("", -1) //nolint:gosec // see oidcTxCookie
	c.Expires = time.Unix(0, 0)
	return c
}

type sealedOIDCTxEnvelope struct {
	K string `json:"k"`
	W []byte `json:"w"`
	C []byte `json:"c"`
}

func sealOIDCTx(st secret.Store, tx auth.OIDCAuthTx) (string, error) {
	plain, err := json.Marshal(tx)
	if err != nil {
		return "", err
	}
	sealed, err := st.Seal(plain, oidcTxAAD)
	if err != nil {
		return "", err
	}
	env, err := json.Marshal(sealedOIDCTxEnvelope{
		K: sealed.KEKVersion,
		W: sealed.WrappedDEK,
		C: sealed.Ciphertext,
	})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(env), nil
}

func openOIDCTx(st secret.Store, raw string) (auth.OIDCAuthTx, error) {
	envBytes, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return auth.OIDCAuthTx{}, err
	}
	var env sealedOIDCTxEnvelope
	if err := json.Unmarshal(envBytes, &env); err != nil {
		return auth.OIDCAuthTx{}, err
	}
	plain, err := st.Open(secret.Sealed{
		KEKVersion: env.K,
		WrappedDEK: env.W,
		Ciphertext: env.C,
	}, oidcTxAAD)
	if err != nil {
		return auth.OIDCAuthTx{}, err
	}
	var tx auth.OIDCAuthTx
	if err := json.Unmarshal(plain, &tx); err != nil {
		return auth.OIDCAuthTx{}, err
	}
	return tx, nil
}

func safeRedirectPath(raw string) string {
	if raw == "" || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return "/"
	}
	if strings.Contains(raw, `\`) {
		return "/"
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < 0x20 || raw[i] == 0x7f {
			return "/"
		}
	}
	return raw
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
