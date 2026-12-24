package adminauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"kaspigoods/internal/domain"
)

// Errors of the package. ErrCredentials never tells whether the login exists or the account is disabled.
var (
	ErrCredentials = errors.New("invalid login or password")
	ErrNoSession   = errors.New("no active session")
	ErrNotFound    = errors.New("not found")
	ErrInvalid     = errors.New("invalid account data")
)

// ThrottledError is returned while too many recent attempts failed.
type ThrottledError struct{ RetryAfter time.Duration }

func (e ThrottledError) Error() string { return "too many failed login attempts, try again later" }

// Failed attempts allowed per window. The limit per login over all addresses is high on purpose: a low one would let
// anybody lock the administrator out.
const (
	attemptWindow     = 15 * time.Minute
	maxPerLoginAndIP  = 5
	maxPerIP          = 20
	maxPerLogin       = 50
	attemptsLockKey   = 0x6b67_6175 // advisory lock: attempts are counted one login at a time
	touchEvery        = time.Minute
	keepOldSessions   = 30 * 24 * time.Hour
	keepOldAttempts   = 24 * time.Hour
	maxUserAgentBytes = 300
)

// Store works with admin_users, admin_sessions, admin_login_attempts and admin_auth_events.
type Store struct {
	Pool *pgxpool.Pool
	TTL  time.Duration // absolute session lifetime (default 12h)
	Idle time.Duration // session ends after this time without requests (default 2h)
}

func (s *Store) ttl() time.Duration {
	if s.TTL <= 0 {
		return 12 * time.Hour
	}
	return s.TTL
}

func (s *Store) idle() time.Duration {
	if s.Idle <= 0 {
		return 2 * time.Hour
	}
	return s.Idle
}

// Origin describes where a request came from (for the log).
type Origin struct{ IP, UserAgent string }

func (o Origin) agent() string {
	return strings.ToValidUTF8(strings.ReplaceAll(o.UserAgent[:min(len(o.UserAgent), maxUserAgentBytes)], "\x00", ""), "")
}

// ipKey groups addresses for throttling: an IPv6 client usually owns a whole /64.
func (o Origin) ipKey() string {
	a, err := netip.ParseAddr(o.IP)
	if err != nil {
		return "unknown"
	}
	if a = a.Unmap(); a.Is6() {
		p, _ := a.WithZone("").Prefix(64)
		return p.String()
	}
	return a.String()
}

// Session is a started session. Token goes to the cookie only.
type Session struct {
	ID        int64
	Token     string
	ExpiresAt time.Time
	Principal domain.Principal
}

// CSRF derives the CSRF token of a session token. It is readable by the page and does not reveal the session token.
func CSRF(token string) string {
	h := sha256.Sum256([]byte("kaspigoods-csrf\x00" + token))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

func hashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// NormalizeLogin makes logins case-insensitive.
func NormalizeLogin(login string) string { return strings.ToLower(strings.TrimSpace(login)) }

type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

type event struct {
	name      string
	userID    int64 // 0: unknown login
	login     string
	sessionID int64
	from      Origin
	actor     string
	details   map[string]any
}

func logEvent(ctx context.Context, q querier, e event) error {
	if e.details == nil {
		e.details = map[string]any{}
	}
	_, err := q.Exec(ctx, `INSERT INTO admin_auth_events (event, user_id, login, session_id, ip, user_agent, actor, details)
		VALUES ($1, nullif($2::bigint, 0), nullif($3, ''), nullif($4::bigint, 0), nullif($5, ''), nullif($6, ''), $7, $8)`,
		e.name, e.userID, e.login, e.sessionID, e.from.IP, e.from.agent(), e.actor, e.details)
	return err
}

type account struct {
	id           int64
	login, name  string
	role         string
	hash         string
	active, real bool
}

// dummyHash is verified for unknown logins, so that the response time does not reveal which logins exist.
const dummyHash = "$argon2id$v=19$m=19456,t=2,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func (s *Store) account(ctx context.Context, login string) (account, error) {
	a := account{hash: dummyHash}
	err := s.Pool.QueryRow(ctx, `SELECT id, login, display_name, role, password_hash, is_active FROM admin_users WHERE login = $1`, login).
		Scan(&a.id, &a.login, &a.name, &a.role, &a.hash, &a.active)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, nil
	}
	a.real = err == nil
	return a, err
}

// reserveAttempt counts the attempt before the password is checked, so parallel guesses cannot pass the limit.
func (s *Store) reserveAttempt(ctx context.Context, login string, acc account, from Origin) error {
	var wait time.Duration
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, attemptsLockKey); err != nil {
			return err
		}
		var both, ip, all int
		var oldest time.Time
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE login_sha256 = $1 AND ip_key = $2), count(*) FILTER (WHERE ip_key = $2),
				count(*) FILTER (WHERE login_sha256 = $1), coalesce(min(created_at), now())
			FROM admin_login_attempts WHERE (login_sha256 = $1 OR ip_key = $2) AND created_at > now() - $3::interval`,
			hashToken(login), from.ipKey(), attemptWindow).Scan(&both, &ip, &all, &oldest); err != nil {
			return err
		}
		if both < maxPerLoginAndIP && ip < maxPerIP && all < maxPerLogin {
			_, err := tx.Exec(ctx, `INSERT INTO admin_login_attempts (login_sha256, ip_key) VALUES ($1, $2)`, hashToken(login), from.ipKey())
			return err
		}
		wait = max(time.Until(oldest.Add(attemptWindow)), time.Second)
		// one record per window: a flood of blocked attempts must not fill the log
		_, err := tx.Exec(ctx, `INSERT INTO admin_auth_events (event, user_id, login, ip, user_agent, actor)
			SELECT 'login_blocked', nullif($1::bigint, 0), nullif($2, ''), nullif($3, ''), nullif($4, ''), 'anonymous'
			WHERE NOT EXISTS (SELECT 1 FROM admin_auth_events WHERE event = 'login_blocked' AND ip IS NOT DISTINCT FROM nullif($3, '')
				AND user_id IS NOT DISTINCT FROM nullif($1::bigint, 0) AND occurred_at > now() - $5::interval)`,
			acc.id, acc.login, from.IP, from.agent(), attemptWindow)
		return err
	})
	if err == nil && wait > 0 {
		return ThrottledError{RetryAfter: wait}
	}
	return err
}

// check verifies the password of an account under the attempt limits.
func (s *Store) check(ctx context.Context, login, password string, from Origin, failure string) (account, error) {
	login = NormalizeLogin(login)
	acc, err := s.account(ctx, login)
	if err != nil {
		return acc, err
	}
	if err := s.reserveAttempt(ctx, login, acc, from); err != nil {
		return acc, err
	}
	ok := false
	outdated := false
	if len(password) <= maxPasswordBytes {
		if ok, outdated, err = VerifyPassword(ctx, acc.hash, password); err != nil {
			return acc, err
		}
	}
	if !ok || !acc.real || !acc.active {
		reason := "password"
		if !acc.real {
			reason = "unknown_login"
		} else if !acc.active {
			reason = "disabled"
		}
		return acc, errors.Join(ErrCredentials, logEvent(ctx, s.Pool, event{name: failure, userID: acc.id, login: acc.login, from: from,
			actor: "anonymous", details: map[string]any{"reason": reason}}))
	}
	if outdated {
		if h, err := HashPassword(ctx, password); err == nil {
			if tag, err := s.Pool.Exec(ctx, `UPDATE admin_users SET password_hash = $3 WHERE id = $1 AND password_hash = $2`, acc.id, acc.hash, h); err == nil && tag.RowsAffected() == 1 {
				acc.hash = h
			}
		}
	}
	_, err = s.Pool.Exec(ctx, `DELETE FROM admin_login_attempts WHERE (login_sha256 = $1 AND ip_key = $2) OR created_at < now() - $3::interval`,
		hashToken(login), from.ipKey(), keepOldAttempts)
	return acc, err
}

// start creates a session with a fresh random token. The password hash is compared again inside the transaction:
// a password change or a disabled account between the check and the insert must win.
func (s *Store) start(ctx context.Context, tx pgx.Tx, userID int64, hash string, from Origin) (Session, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return Session{}, err
	}
	x := Session{Token: base64.RawURLEncoding.EncodeToString(raw)}
	tag, err := tx.Exec(ctx, `UPDATE admin_users SET last_login_at = now() WHERE id = $1 AND is_active AND ($2 = '' OR password_hash = $2)`, userID, hash)
	if err != nil {
		return x, err
	}
	if tag.RowsAffected() == 0 {
		return x, ErrCredentials
	}
	err = tx.QueryRow(ctx, `INSERT INTO admin_sessions (user_id, token_sha256, expires_at, ip, user_agent)
		VALUES ($1, $2, now() + $3::interval, nullif($4, ''), nullif($5, '')) RETURNING id, expires_at`,
		userID, hashToken(x.Token), s.ttl(), from.IP, from.agent()).Scan(&x.ID, &x.ExpiresAt)
	return x, err
}

func revoke(ctx context.Context, tx pgx.Tx, reason, where string, args ...any) (int64, error) {
	tag, err := tx.Exec(ctx, `UPDATE admin_sessions SET revoked_at = now(), revoke_reason = '`+reason+`' WHERE revoked_at IS NULL AND `+where, args...)
	return tag.RowsAffected(), err
}

// Login checks the credentials and starts a new session. A session token presented with the request is never reused:
// it is revoked (protection against session fixation).
func (s *Store) Login(ctx context.Context, login, password, oldToken string, from Origin) (Session, error) {
	acc, err := s.check(ctx, login, password, from, "login_failed")
	if err != nil {
		return Session{}, err
	}
	var x Session
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if oldToken != "" {
			if _, err := revoke(ctx, tx, "relogin", `token_sha256 = $1`, hashToken(oldToken)); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM admin_sessions WHERE expires_at < now() - $1::interval`, keepOldSessions); err != nil {
			return err
		}
		if x, err = s.start(ctx, tx, acc.id, acc.hash, from); err != nil {
			return err
		}
		return logEvent(ctx, tx, event{name: "login_success", userID: acc.id, login: acc.login, sessionID: x.ID, from: from, actor: "user:" + acc.login})
	})
	if err != nil {
		return Session{}, err
	}
	return s.Authenticate(ctx, x.Token)
}

// Authenticate resolves a session token. Role, permissions and account status are read on every request, so changes
// apply at once.
func (s *Store) Authenticate(ctx context.Context, token string) (Session, error) {
	x := Session{Token: token}
	if len(token) != 43 {
		return x, ErrNoSession
	}
	var role string
	var perms []string
	var touch bool
	p := domain.Principal{AuthType: domain.AuthSession}
	err := s.Pool.QueryRow(ctx, `SELECT s.id, s.expires_at, s.last_seen_at < now() - $3::interval, u.id, u.login, u.display_name, u.role,
			ARRAY(SELECT DISTINCT unnest(role_permissions(u.role) || u.permissions) ORDER BY 1)
		FROM admin_sessions s JOIN admin_users u ON u.id = s.user_id
		WHERE s.token_sha256 = $1 AND s.revoked_at IS NULL AND s.expires_at > now() AND s.last_seen_at > now() - $2::interval AND u.is_active`,
		hashToken(token), s.idle(), touchEvery).Scan(&x.ID, &x.ExpiresAt, &touch, &p.UserID, &p.Name, &p.DisplayName, &role, &perms)
	if errors.Is(err, pgx.ErrNoRows) {
		return x, ErrNoSession
	}
	if err != nil {
		return x, err
	}
	if touch {
		if _, err := s.Pool.Exec(ctx, `UPDATE admin_sessions SET last_seen_at = now() WHERE id = $1`, x.ID); err != nil {
			return x, err
		}
	}
	p.SessionID, p.Role = x.ID, domain.Role(role)
	for _, v := range perms {
		p.Permissions = append(p.Permissions, domain.Permission(v))
	}
	x.Principal = p
	return x, nil
}

// Logout ends the current session.
func (s *Store) Logout(ctx context.Context, p domain.Principal, from Origin) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := revoke(ctx, tx, "logout", `id = $1`, p.SessionID); err != nil {
			return err
		}
		return logEvent(ctx, tx, event{name: "logout", userID: p.UserID, login: p.Name, sessionID: p.SessionID, from: from, actor: p.Actor()})
	})
}

// SessionInfo is an active session shown to its owner or to the operator of the CLI.
type SessionInfo struct {
	ID         int64     `json:"id"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	IP         *string   `json:"ip"`
	UserAgent  *string   `json:"user_agent"`
	Current    bool      `json:"current"`
}

// Sessions lists active sessions of an account.
func (s *Store) Sessions(ctx context.Context, userID, current int64) ([]SessionInfo, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id, created_at, last_seen_at, expires_at, ip, user_agent, id = $2 FROM admin_sessions
		WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > now() AND last_seen_at > now() - $3::interval ORDER BY last_seen_at DESC`,
		userID, current, s.idle())
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[SessionInfo])
	if out == nil {
		out = []SessionInfo{}
	}
	return out, err
}

// RevokeSessions ends sessions of an account: one (id > 0) or all except keep. actor is who asked for it. The result
// counts sessions that were still usable.
func (s *Store) RevokeSessions(ctx context.Context, userID, id, keep int64, actor string, from Origin) (n int64, err error) {
	reason := "user"
	if !strings.HasPrefix(actor, "user:") {
		reason = "operator"
	}
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `WITH r AS (UPDATE admin_sessions SET revoked_at = now(), revoke_reason = $4
			  WHERE revoked_at IS NULL AND user_id = $1 AND ($2::bigint = 0 OR id = $2) AND id <> $3
			  RETURNING expires_at > now() AND last_seen_at > now() - $5::interval AS live)
			SELECT count(*) FILTER (WHERE live) FROM r`, userID, id, keep, reason, s.idle()).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			if id > 0 {
				return ErrNotFound
			}
			return nil
		}
		_, err := tx.Exec(ctx, `INSERT INTO admin_auth_events (event, user_id, login, session_id, ip, actor, details)
			SELECT 'session_revoked', id, login, nullif($2::bigint, 0), nullif($3, ''), $4, jsonb_build_object('sessions', $5::bigint) FROM admin_users WHERE id = $1`,
			userID, id, from.IP, actor, n)
		return err
	})
	return n, err
}

// ChangePassword lets a signed-in administrator set a new password. Every session of the account ends, including the
// current one; a new session is returned.
func (s *Store) ChangePassword(ctx context.Context, p domain.Principal, current, next string, from Origin) (Session, error) {
	acc, err := s.check(ctx, p.Name, current, from, "password_failed")
	if err != nil {
		return Session{}, err
	}
	if current == next {
		return Session{}, fmt.Errorf("%w: the new password must differ from the current one", ErrWeakPassword)
	}
	var x Session
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setPassword(ctx, tx, acc.id, acc.login, next, p.Actor(), from); err != nil {
			return err
		}
		x, err = s.start(ctx, tx, acc.id, "", from)
		return err
	})
	if err != nil {
		return Session{}, err
	}
	return s.Authenticate(ctx, x.Token)
}

func setPassword(ctx context.Context, tx pgx.Tx, id int64, login, password, actor string, from Origin) error {
	if err := CheckPassword(login, password); err != nil {
		return err
	}
	h, err := HashPassword(ctx, password)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE admin_users SET password_hash = $2, password_changed_at = now() WHERE id = $1`, id, h); err != nil {
		return err
	}
	n, err := revoke(ctx, tx, "password", `user_id = $1`, id)
	if err != nil {
		return err
	}
	return logEvent(ctx, tx, event{name: "password_changed", userID: id, login: login, from: from, actor: actor, details: map[string]any{"sessions_revoked": n}})
}

// ---------- accounts (CLI) ----------

// User is an administrator account.
type User struct {
	ID          int64      `json:"id"`
	Login       string     `json:"login"`
	Name        string     `json:"name"`
	Role        string     `json:"role"`
	Permissions []string   `json:"permissions"` // beyond the role
	Active      bool       `json:"is_active"`
	LastLogin   *time.Time `json:"last_login_at"`
	Sessions    int        `json:"sessions"`
}

// CheckAccess validates a role and extra permissions of an account.
func CheckAccess(role string, perms []string) error {
	if !slices.Contains(domain.UserRoles, domain.Role(role)) {
		return fmt.Errorf("%w: role must be admin, operator or viewer", ErrInvalid)
	}
	for _, p := range perms {
		if !slices.Contains(domain.AllPermissions, domain.Permission(p)) {
			return fmt.Errorf("%w: unknown permission %q", ErrInvalid, p)
		}
	}
	return nil
}

// CreateUser adds an account.
func (s *Store) CreateUser(ctx context.Context, login, name, role string, perms []string, password, actor string) (id int64, err error) {
	login = NormalizeLogin(login)
	if err := CheckAccess(role, perms); err != nil {
		return 0, err
	}
	if err := CheckPassword(login, password); err != nil {
		return 0, err
	}
	if name = strings.TrimSpace(name); name == "" {
		name = login
	}
	if perms == nil {
		perms = []string{}
	}
	h, err := HashPassword(ctx, password)
	if err != nil {
		return 0, err
	}
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO admin_users (login, display_name, role, permissions, password_hash, created_by)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, login, name, role, perms, h, actor).Scan(&id); err != nil {
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.Code == "23505" {
				return fmt.Errorf("%w: login %q already exists", ErrInvalid, login)
			}
			if errors.As(err, &pg) && pg.Code == "23514" {
				return fmt.Errorf("%w: login must be 3-64 characters: a-z, 0-9, dot, dash, underscore, @", ErrInvalid)
			}
			return err
		}
		return logEvent(ctx, tx, event{name: "user_created", userID: id, login: login, actor: actor, details: map[string]any{"role": role, "permissions": perms}})
	})
	return id, err
}

// UserByLogin finds an account.
func (s *Store) UserByLogin(ctx context.Context, login string) (User, error) {
	us, err := s.users(ctx, NormalizeLogin(login))
	if err != nil {
		return User{}, err
	}
	if len(us) == 0 {
		return User{}, fmt.Errorf("%w: login %q", ErrNotFound, NormalizeLogin(login))
	}
	return us[0], nil
}

// Users lists accounts.
func (s *Store) Users(ctx context.Context) ([]User, error) { return s.users(ctx, "") }

func (s *Store) users(ctx context.Context, login string) ([]User, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id, login, display_name, role, permissions, is_active, last_login_at,
			(SELECT count(*)::int FROM admin_sessions s WHERE s.user_id = u.id AND s.revoked_at IS NULL AND s.expires_at > now() AND s.last_seen_at > now() - $2::interval)
		FROM admin_users u WHERE $1 = '' OR login = $1 ORDER BY id`, login, s.idle())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[User])
}

// SetPassword is a reset by the operator of the CLI. All sessions of the account end.
func (s *Store) SetPassword(ctx context.Context, login, password, actor string) error {
	u, err := s.UserByLogin(ctx, login)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setPassword(ctx, tx, u.ID, u.Login, password, actor, Origin{}); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM admin_login_attempts WHERE login_sha256 = $1`, hashToken(u.Login))
		return err
	})
}

// SetAccess changes the role and the extra permissions; it applies to open sessions at once.
func (s *Store) SetAccess(ctx context.Context, login, role string, perms []string, actor string) error {
	if err := CheckAccess(role, perms); err != nil {
		return err
	}
	if perms == nil {
		perms = []string{}
	}
	u, err := s.UserByLogin(ctx, login)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE admin_users SET role = $2, permissions = $3 WHERE id = $1`, u.ID, role, perms); err != nil {
			return err
		}
		return logEvent(ctx, tx, event{name: "user_updated", userID: u.ID, login: u.Login, actor: actor,
			details: map[string]any{"role": []string{u.Role, role}, "permissions": [][]string{u.Permissions, perms}}})
	})
}

// SetActive enables or disables an account; disabling ends its sessions.
func (s *Store) SetActive(ctx context.Context, login string, active bool, actor string) error {
	u, err := s.UserByLogin(ctx, login)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE admin_users SET is_active = $2 WHERE id = $1`, u.ID, active); err != nil {
			return err
		}
		name := "user_enabled"
		if !active {
			name = "user_disabled"
			if _, err := revoke(ctx, tx, "disabled", `user_id = $1`, u.ID); err != nil {
				return err
			}
		}
		return logEvent(ctx, tx, event{name: name, userID: u.ID, login: u.Login, actor: actor})
	})
}

// Unlock forgets failed attempts of a login.
func (s *Store) Unlock(ctx context.Context, login, actor string) error {
	u, err := s.UserByLogin(ctx, login)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM admin_login_attempts WHERE login_sha256 = $1`, hashToken(u.Login)); err != nil {
			return err
		}
		return logEvent(ctx, tx, event{name: "user_unlocked", userID: u.ID, login: u.Login, actor: actor})
	})
}

// Event is a record of the authentication log.
type Event struct {
	ID         int64          `json:"id"`
	OccurredAt time.Time      `json:"occurred_at"`
	Event      string         `json:"event"`
	Login      *string        `json:"login"`
	SessionID  *int64         `json:"session_id"`
	IP         *string        `json:"ip"`
	UserAgent  *string        `json:"user_agent"`
	Actor      string         `json:"actor"`
	Details    map[string]any `json:"details"`
}

// Events lists the log, newest first; login "" = all.
func (s *Store) Events(ctx context.Context, login string, limit, offset int) (items []Event, total int, err error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	login = NormalizeLogin(login)
	if err = s.Pool.QueryRow(ctx, `SELECT count(*) FROM admin_auth_events WHERE $1 = '' OR login = $1`, login).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT id, occurred_at, event, login, session_id, ip, user_agent, actor, details FROM admin_auth_events
		WHERE $1 = '' OR login = $1 ORDER BY id DESC LIMIT $2 OFFSET $3`, login, limit, max(offset, 0))
	if err != nil {
		return nil, 0, err
	}
	items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Event])
	if items == nil {
		items = []Event{}
	}
	return items, total, err
}
