// Package apiauth issues and verifies admin API tokens (api_clients).
//
// A token looks like "kg_<8 hex>_<43 chars base64url>". Only its SHA-256 and the "kg_<8 hex>" prefix are stored;
// the token itself is shown once at creation. OIDC subjects (auth_type = 'oidc') are reserved for a later stage.
package apiauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kaspigoods/internal/domain"
)

// ErrUnauthorized means the token is missing, unknown, inactive or expired.
var ErrUnauthorized = errors.New("invalid or expired API token")

// Generate returns a new random token and its stored prefix.
func Generate() (token, prefix string, err error) {
	p := make([]byte, 4)
	s := make([]byte, 32)
	if _, err = rand.Read(p); err != nil {
		return
	}
	if _, err = rand.Read(s); err != nil {
		return
	}
	prefix = "kg_" + hex.EncodeToString(p)
	token = prefix + "_" + base64.RawURLEncoding.EncodeToString(s)
	return
}

// Hash returns the SHA-256 of the token.
func Hash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// CreateClient stores a new api_token client and returns its id and the token (shown once).
func CreateClient(ctx context.Context, pool *pgxpool.Pool, name string, role domain.Role, extra []domain.Permission,
	createdBy string, expires *time.Time) (int64, string, error) {
	token, prefix, err := Generate()
	if err != nil {
		return 0, "", err
	}
	perms := make([]string, len(extra))
	for i, p := range extra {
		perms[i] = string(p)
	}
	var id int64
	err = pool.QueryRow(ctx, `INSERT INTO api_clients (name, role, permissions, auth_type, token_sha256, token_prefix, created_by, expires_at)
		VALUES ($1, $2, $3, 'api_token', $4, $5, $6, $7) RETURNING id`,
		name, string(role), perms, Hash(token), prefix, createdBy, expires).Scan(&id)
	return id, token, err
}

// Authenticator verifies bearer tokens.
type Authenticator struct {
	Pool *pgxpool.Pool
	// Bootstrap is ADMIN_BOOTSTRAP_TOKEN from the environment: an admin token for creating the first clients.
	Bootstrap string
}

// Authenticate resolves a bearer token to a principal.
func (a Authenticator) Authenticate(ctx context.Context, token string) (domain.Principal, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return domain.Principal{}, ErrUnauthorized
	}
	if a.Bootstrap != "" && len(a.Bootstrap) >= 32 &&
		subtle.ConstantTimeCompare([]byte(token), []byte(a.Bootstrap)) == 1 {
		return domain.Principal{Name: "bootstrap", Role: domain.RoleAdmin, Permissions: domain.AllPermissions, AuthType: "bootstrap"}, nil
	}
	var p domain.Principal
	var role string
	var perms []string
	err := a.Pool.QueryRow(ctx, `UPDATE api_clients SET last_used_at = now()
		WHERE token_sha256 = $1 AND auth_type = 'api_token' AND is_active AND (expires_at IS NULL OR expires_at > now())
		RETURNING id, name, role, api_client_effective_permissions(id), auth_type`, Hash(token)).
		Scan(&p.ClientID, &p.Name, &role, &perms, &p.AuthType)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, ErrUnauthorized
	}
	if err != nil {
		return p, err
	}
	p.Role = domain.Role(role)
	for _, s := range perms {
		p.Permissions = append(p.Permissions, domain.Permission(s))
	}
	return p, nil
}
