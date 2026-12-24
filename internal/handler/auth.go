package handler

import (
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"kaspigoods/internal/adminauth"
	"kaspigoods/internal/apiauth"
	"kaspigoods/internal/domain"
)

const (
	principalKey = "kaspigoods.principal"
	sessionKey   = "kaspigoods.session"
	csrfHeader   = "X-CSRF-Token"
)

// Auth authenticates callers of the protected API in one of two ways:
//   - "Authorization: Bearer <token>" — integrations and automation (api_clients);
//   - session cookie — administrators signed in with a login and a password. Requests that change data must also
//     carry the CSRF token in X-CSRF-Token.
type Auth struct {
	Tokens apiauth.Authenticator
	Users  *adminauth.Store
	Log    *slog.Logger
	Secure bool
}

// cookieName: the __Host- prefix makes browsers refuse the cookie unless it is Secure, host-only and has Path=/.
func (h Auth) cookieName() string {
	if h.Secure {
		return "__Host-kg_admin"
	}
	return "kg_admin"
}

func (h Auth) setCookie(c *gin.Context, value string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{Name: h.cookieName(), Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: h.Secure, SameSite: http.SameSiteStrictMode})
}

func (h Auth) origin(c *gin.Context) adminauth.Origin {
	return adminauth.Origin{IP: c.ClientIP(), UserAgent: c.Request.UserAgent()}
}

// crossSite reports a browser request started by another site.
func crossSite(c *gin.Context) bool {
	switch c.GetHeader("Sec-Fetch-Site") {
	case "", "same-origin", "none":
		return false
	}
	return true
}

func unauthorized(c *gin.Context, msg string) {
	c.Header("WWW-Authenticate", `Bearer realm="kaspigoods"`)
	c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized", "message": msg})
}

// Authenticated resolves the caller; the request is rejected when there is none.
func (h Auth) Authenticated(c *gin.Context) {
	if _, ok := c.Get(principalKey); ok {
		return
	}
	if v := c.GetHeader("Authorization"); v != "" { // an explicit token never falls back to the cookie
		token, ok := strings.CutPrefix(v, "Bearer ")
		if !ok {
			unauthorized(c, "Bearer token required")
			return
		}
		p, err := h.Tokens.Authenticate(c, token)
		if errors.Is(err, apiauth.ErrUnauthorized) {
			unauthorized(c, err.Error())
			return
		}
		if err != nil {
			writeErr(c, h.Log, err)
			return
		}
		c.Set(principalKey, p)
		return
	}
	token, _ := c.Cookie(h.cookieName())
	if token == "" {
		unauthorized(c, "sign in or send a Bearer token")
		return
	}
	s, err := h.Users.Authenticate(c, token)
	if errors.Is(err, adminauth.ErrNoSession) {
		h.setCookie(c, "", -1)
		unauthorized(c, "the session has ended, sign in again")
		return
	}
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	switch c.Request.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
	default:
		if crossSite(c) || subtle.ConstantTimeCompare([]byte(c.GetHeader(csrfHeader)), []byte(adminauth.CSRF(token))) != 1 {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "csrf_failed", "message": "missing or invalid " + csrfHeader})
			return
		}
	}
	c.Set(principalKey, s.Principal)
	c.Set(sessionKey, s)
}

// Require authenticates the caller and checks one permission.
func (h Auth) Require(perm domain.Permission) gin.HandlerFunc {
	return func(c *gin.Context) {
		if h.Authenticated(c); c.IsAborted() {
			return
		}
		if !principal(c).Can(perm) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "forbidden", "missing_permission": perm})
		}
	}
}

func (h Auth) fail(c *gin.Context, err error) {
	var th adminauth.ThrottledError
	switch {
	case errors.As(err, &th):
		c.Header("Retry-After", strconv.Itoa(int(th.RetryAfter/time.Second)+1))
		c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "too_many_attempts", "message": th.Error()})
	case errors.Is(err, adminauth.ErrCredentials):
		if err.Error() != adminauth.ErrCredentials.Error() { // the log record failed
			h.Log.Error("auth event not stored", "error", err)
		}
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid_credentials", "message": adminauth.ErrCredentials.Error()})
	case errors.Is(err, adminauth.ErrWeakPassword):
		c.AbortWithStatusJSON(http.StatusUnprocessableEntity, gin.H{"error": "weak_password", "message": err.Error()})
	case errors.Is(err, adminauth.ErrNotFound):
		c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "not_found"})
	default:
		writeErr(c, h.Log, err)
	}
}

// signedIn sets the cookie and answers with the account. The session token itself is never in a response body.
func (h Auth) signedIn(c *gin.Context, s adminauth.Session) {
	h.setCookie(c, s.Token, int(time.Until(s.ExpiresAt)/time.Second))
	c.JSON(http.StatusOK, me(s.Principal, &s))
}

func me(p domain.Principal, s *adminauth.Session) gin.H {
	name := p.DisplayName
	if name == "" {
		name = p.Name
	}
	out := gin.H{"login": p.Name, "name": name, "role": p.Role, "permissions": p.Permissions, "auth_type": p.AuthType}
	if s != nil {
		out["csrf_token"], out["expires_at"] = adminauth.CSRF(s.Token), s.ExpiresAt
	}
	return out
}

// Login: POST /auth/login {"login": "...", "password": "..."}
func (h Auth) Login(c *gin.Context) {
	if crossSite(c) || c.ContentType() != "application/json" { // login CSRF: a form of another site cannot send JSON
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "csrf_failed", "message": "a same-origin application/json request is required"})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10)
	var b struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&b); err != nil || b.Login == "" || b.Password == "" {
		badRequest(c, "login and password are required")
		return
	}
	old, _ := c.Cookie(h.cookieName())
	s, err := h.Users.Login(c, b.Login, b.Password, old, h.origin(c))
	if err != nil {
		h.fail(c, err)
		return
	}
	h.signedIn(c, s)
}

// Logout: POST /auth/logout. Without an active session it only clears the cookie.
func (h Auth) Logout(c *gin.Context) {
	token, _ := c.Cookie(h.cookieName())
	if token != "" {
		if _, err := h.Users.Authenticate(c, token); err == nil {
			c.Request.Header.Del("Authorization")
			if h.Authenticated(c); c.IsAborted() { // CSRF
				return
			}
			if err := h.Users.Logout(c, principal(c), h.origin(c)); err != nil {
				writeErr(c, h.Log, err)
				return
			}
		} else if !errors.Is(err, adminauth.ErrNoSession) {
			writeErr(c, h.Log, err)
			return
		}
		h.setCookie(c, "", -1)
	}
	c.JSON(http.StatusOK, gin.H{"status": "signed_out"})
}

// Me: GET /auth/me — the caller; for a session also the CSRF token for changing requests.
func (h Auth) Me(c *gin.Context) {
	if v, ok := c.Get(sessionKey); ok {
		s := v.(adminauth.Session)
		c.JSON(http.StatusOK, me(s.Principal, &s))
		return
	}
	c.JSON(http.StatusOK, me(principal(c), nil))
}

// session answers 409 for token clients: they have no password and no sessions.
func (h Auth) session(c *gin.Context) (domain.Principal, bool) {
	p := principal(c)
	if p.AuthType != domain.AuthSession {
		c.AbortWithStatusJSON(http.StatusConflict, gin.H{"error": "session_required", "message": "only for accounts signed in with a password"})
		return p, false
	}
	return p, true
}

// ChangePassword: POST /auth/password {"current_password": "...", "new_password": "..."}. All other sessions end.
func (h Auth) ChangePassword(c *gin.Context) {
	p, ok := h.session(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10)
	var b struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if err := c.ShouldBindJSON(&b); err != nil || b.Current == "" || b.New == "" {
		badRequest(c, "current_password and new_password are required")
		return
	}
	s, err := h.Users.ChangePassword(c, p, b.Current, b.New, h.origin(c))
	if errors.Is(err, adminauth.ErrCredentials) { // not 401: the session itself is valid
		c.AbortWithStatusJSON(http.StatusUnprocessableEntity, gin.H{"error": "wrong_password", "message": "the current password is wrong"})
		return
	}
	if err != nil {
		h.fail(c, err)
		return
	}
	h.signedIn(c, s)
}

// Sessions: GET /auth/sessions — active sessions of the caller.
func (h Auth) Sessions(c *gin.Context) {
	p, ok := h.session(c)
	if !ok {
		return
	}
	items, err := h.Users.Sessions(c, p.UserID, p.SessionID)
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

// RevokeSessions: DELETE /auth/sessions/:id — one session of the caller; DELETE /auth/sessions — all but the current one.
func (h Auth) RevokeSessions(c *gin.Context) {
	p, ok := h.session(c)
	if !ok {
		return
	}
	var id, keep int64 = 0, p.SessionID
	if c.Param("id") != "" {
		if id, ok = pathID(c); !ok {
			return
		}
		keep = 0
	}
	n, err := h.Users.RevokeSessions(c, p.UserID, id, keep, p.Actor(), h.origin(c))
	if err != nil {
		h.fail(c, err)
		return
	}
	if id == p.SessionID {
		h.setCookie(c, "", -1)
	}
	c.JSON(http.StatusOK, gin.H{"revoked": n})
}

// Events: GET /admin/auth-events?login=&limit=&offset= — the authentication log.
func (h Auth) Events(c *gin.Context) {
	items, total, err := h.Users.Events(c, c.Query("login"), intQuery(c, "limit", 50), intQuery(c, "offset", 0))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}
