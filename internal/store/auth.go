package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sulaimantok/semar/internal/auth"
)

// ErrUserDisabled is returned when an existing disabled user signs in via OIDC.
var ErrUserDisabled = errors.New("store: user is disabled")

// OIDCIdentity identifies a user authenticated by an external OIDC provider.
type OIDCIdentity struct {
	Issuer            string
	Subject           string
	Email             string
	PreferredUsername string
	DisplayName       string
}

// User is a local SEMAR account. PasswordHash is never exposed by the API.
type User struct {
	ID           string
	Username     string
	PasswordHash string
	Disabled     bool
	CreatedAt    time.Time
}

// CreateUser inserts a user; a duplicate username fails with ErrConflict.
func (s *Store) CreateUser(ctx context.Context, username, passwordHash string) (User, error) {
	return createUser(ctx, s.pool, username, passwordHash)
}

type queryRower interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func createUser(ctx context.Context, q queryRower, username, passwordHash string) (User, error) {
	id, err := newUUID()
	if err != nil {
		return User{}, err
	}
	u := User{ID: id, Username: username, PasswordHash: passwordHash}
	err = q.QueryRow(ctx,
		`INSERT INTO users (id, username, password_hash) VALUES ($1, $2, $3) RETURNING created_at`,
		id, username, passwordHash).Scan(&u.CreatedAt)
	return u, mapErr(err)
}

// UserByUsername returns a user including its password hash.
func (s *Store) UserByUsername(ctx context.Context, username string) (User, error) {
	var u User
	err := s.pool.QueryRow(ctx,
		`SELECT id, username, password_hash, disabled, created_at FROM users WHERE username = $1`, username).
		Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Disabled, &u.CreatedAt)
	return u, mapErr(err)
}

// EnsureBootstrapAdmin creates username as a global admin if, and only if,
// no user exists yet. It reports whether the user was created. An advisory
// lock makes it safe when several replicas start at once.
func (s *Store) EnsureBootstrapAdmin(ctx context.Context, username, passwordHash string) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, mapErr(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('semar.bootstrap_admin'))`); err != nil {
		return false, mapErr(err)
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&exists); err != nil {
		return false, mapErr(err)
	}
	if exists {
		return false, nil
	}
	u, err := createUser(ctx, tx, username, passwordHash)
	if err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO role_bindings (subject_type, subject_id, role) VALUES ('user', $1, 'admin')`, u.ID); err != nil {
		return false, mapErr(err)
	}
	return true, mapErr(tx.Commit(ctx))
}

// CreateRoleBinding grants role to a user, optionally scoped to a project
// and/or provider.
func (s *Store) CreateRoleBinding(ctx context.Context, userID string, b auth.RoleBinding) error {
	if !b.Role.Valid() {
		return fmt.Errorf("%w: role %q", ErrInvalid, b.Role)
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO role_bindings (subject_type, subject_id, role, project_id, provider_id)
		VALUES ('user', $1, $2, $3, $4)`,
		userID, string(b.Role), nullIfEmpty(b.ProjectID), nullIfEmpty(b.ProviderID))
	return mapErr(err)
}

// CreateSession stores a session for userID under the token's hash.
func (s *Store) CreateSession(ctx context.Context, tokenHash []byte, userID string, expiresAt time.Time) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`, tokenHash, userID, expiresAt)
	return mapErr(err)
}

// PrincipalForSession resolves an unexpired session of an enabled user to a
// principal with its role bindings, or returns ErrNotFound.
func (s *Store) PrincipalForSession(ctx context.Context, tokenHash []byte) (*auth.Principal, error) {
	p := &auth.Principal{}
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.username FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.expires_at > now() AND NOT u.disabled`, tokenHash).
		Scan(&p.UserID, &p.Username)
	if err != nil {
		return nil, mapErr(err)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT role, coalesce(project_id, ''), coalesce(provider_id, '') FROM role_bindings
		WHERE subject_type = 'user' AND subject_id = $1 ORDER BY id`, p.UserID)
	if err != nil {
		return nil, mapErr(err)
	}
	p.Bindings, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (auth.RoleBinding, error) {
		var b auth.RoleBinding
		var role string
		err := r.Scan(&role, &b.ProjectID, &b.ProviderID)
		b.Role = auth.Role(role)
		return b, err
	})
	if err != nil {
		return nil, mapErr(err)
	}
	return p, nil
}

// DeleteSession removes a session and returns whose it was. Deleting an
// unknown session is not an error and returns "".
func (s *Store) DeleteSession(ctx context.Context, tokenHash []byte) (string, error) {
	var username string
	err := s.pool.QueryRow(ctx, `
		DELETE FROM sessions s USING users u
		WHERE s.token_hash = $1 AND u.id = s.user_id
		RETURNING u.username`, tokenHash).Scan(&username)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return username, mapErr(err)
}

// DeleteExpiredSessions removes expired sessions and returns how many.
func (s *Store) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= now()`)
	if err != nil {
		return 0, mapErr(err)
	}
	return tag.RowsAffected(), nil
}

// SetUserDisabled enables or disables a user.
func (s *Store) SetUserDisabled(ctx context.Context, userID string, disabled bool) error {
	tag, err := s.pool.Exec(ctx, `UPDATE users SET disabled = $2, updated_at = now() WHERE id = $1`, userID, disabled)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ResetPassword sets a user's password hash, re-enables the account and
// ends every session of the user, in one transaction (break-glass,
// docs/runbooks/break-glass.md). It returns the number of sessions ended.
func (s *Store) ResetPassword(ctx context.Context, username, passwordHash string) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, mapErr(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id string
	err = tx.QueryRow(ctx, `
		UPDATE users SET password_hash = $2, disabled = false, updated_at = now()
		WHERE username = $1 AND password_hash <> $3 RETURNING id`,
		username, passwordHash, auth.NoLocalPassword).Scan(&id)
	if err != nil {
		return 0, mapErr(err)
	}
	tag, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, id)
	if err != nil {
		return 0, mapErr(err)
	}
	return tag.RowsAffected(), mapErr(tx.Commit(ctx))
}

// UpsertOIDCUser provisions or updates the SEMAR user bound to (Issuer, Subject)
// without ever auto-linking an existing local username, and resyncs their
// global role bindings to roles.
func (s *Store) UpsertOIDCUser(ctx context.Context, identity OIDCIdentity, roles []auth.Role) (User, error) {
	if identity.Issuer == "" || identity.Subject == "" {
		return User{}, fmt.Errorf("%w: issuer and subject are required", ErrInvalid)
	}
	dedupedRoles, err := normalizeRoles(roles)
	if err != nil {
		return User{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return User{}, mapErr(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1), hashtext($2))`,
		identity.Issuer, identity.Subject); err != nil {
		return User{}, mapErr(err)
	}

	var u User
	err = tx.QueryRow(ctx, `
		SELECT u.id, u.username, u.password_hash, u.disabled, u.created_at
		FROM oidc_identities oi
		JOIN users u ON u.id = oi.user_id
		WHERE oi.issuer = $1 AND oi.subject = $2`,
		identity.Issuer, identity.Subject).
		Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Disabled, &u.CreatedAt)

	switch {
	case errors.Is(err, pgx.ErrNoRows):
		username, uerr := deriveOIDCUsername(identity)
		if uerr != nil {
			return User{}, uerr
		}
		u, err = createUser(ctx, tx, username, auth.NoLocalPassword)
		if err != nil {
			return User{}, err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO oidc_identities (issuer, subject, user_id, email, display_name)
			VALUES ($1, $2, $3, $4, $5)`,
			identity.Issuer, identity.Subject, u.ID, identity.Email, identity.DisplayName); err != nil {
			return User{}, mapErr(err)
		}
	case err != nil:
		return User{}, mapErr(err)
	case u.Disabled:
		return User{}, ErrUserDisabled
	default:
		if _, err := tx.Exec(ctx, `
			UPDATE oidc_identities SET email = $3, display_name = $4, updated_at = now()
			WHERE issuer = $1 AND subject = $2`,
			identity.Issuer, identity.Subject, identity.Email, identity.DisplayName); err != nil {
			return User{}, mapErr(err)
		}
	}

	// Resync global bindings while keeping any project- or provider-scoped grants.
	if _, err := tx.Exec(ctx, `
		DELETE FROM role_bindings
		WHERE subject_type = 'user' AND subject_id = $1 AND project_id IS NULL AND provider_id IS NULL`,
		u.ID); err != nil {
		return User{}, mapErr(err)
	}
	for _, r := range dedupedRoles {
		if _, err := tx.Exec(ctx, `
			INSERT INTO role_bindings (subject_type, subject_id, role)
			VALUES ('user', $1, $2)`,
			u.ID, string(r)); err != nil {
			return User{}, mapErr(err)
		}
	}

	return u, mapErr(tx.Commit(ctx))
}

func normalizeRoles(roles []auth.Role) ([]auth.Role, error) {
	if len(roles) == 0 {
		return nil, fmt.Errorf("%w: at least one role is required", ErrInvalid)
	}
	out := make([]auth.Role, 0, len(roles))
	for _, r := range roles {
		if !r.Valid() {
			return nil, fmt.Errorf("%w: role %q", ErrInvalid, r)
		}
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	slices.Sort(out)
	return out, nil
}

func deriveOIDCUsername(identity OIDCIdentity) (string, error) {
	raw := identity.PreferredUsername
	if raw == "" {
		if local, _, ok := strings.Cut(identity.Email, "@"); ok && local != "" {
			raw = local
		} else {
			raw = identity.Subject
		}
	}
	slug := sanitizeUsernameSlug(raw)
	var suffix [4]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", err
	}
	return "oidc-" + slug + "-" + hex.EncodeToString(suffix[:]), nil
}

func sanitizeUsernameSlug(raw string) string {
	const maxSlug = 32
	var b strings.Builder
	b.Grow(maxSlug)
	prevDash := false
	for _, r := range strings.ToLower(raw) {
		isAlphaNum := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		isAllowed := isAlphaNum || r == '.' || r == '_' || r == '-'
		if !isAllowed {
			r = '-'
		}
		if r == '-' {
			if prevDash || b.Len() == 0 {
				continue
			}
			prevDash = true
		} else {
			prevDash = false
		}
		if b.Len() >= maxSlug {
			break
		}
		b.WriteRune(r)
	}
	slug := strings.Trim(b.String(), "._-")
	if slug == "" {
		return "user"
	}
	return slug
}
