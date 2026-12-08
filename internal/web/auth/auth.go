// Package auth signs people in to the web app with a personal PIN and
// remembers the phone with a session cookie.
//
// The home network is the outer wall (nothing is exposed to the internet);
// the PIN keeps guests on the Wi-Fi from changing lists. Sessions are random
// tokens; only their SHA-256 is stored, so the session file is useless to
// someone who copies it.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/Vizz85/home-dashboard/internal/platform/clock"
)

// CookieName is the session cookie.
const CookieName = "hd_session"

const (
	sessionLifetime = 400 * 24 * time.Hour // longest cookie lifetime browsers accept
	touchEvery      = 24 * time.Hour       // how often last-seen is written to disk
	maxFailures     = 5                    // wrong PINs before a pause
	firstLockout    = time.Minute
	maxLockout      = 15 * time.Minute
)

// Errors returned by Login.
var (
	ErrInvalid = errors.New("wrong user or PIN")
	ErrLocked  = errors.New("too many attempts, try again later")
)

// Store persists sessions. Implementations: adapter/filestore.
type Store interface {
	Load(v any) error
	Save(v any) error
}

// User can sign in.
type User struct {
	ID   string
	Name string
	PIN  string
}

type session struct {
	User     string    `json:"user"`
	Created  time.Time `json:"created"`
	LastSeen time.Time `json:"last_seen"`
}

type failures struct {
	count   int
	lockout time.Duration
	until   time.Time
}

// Auth checks PINs and sessions.
type Auth struct {
	users []User
	store Store
	clock clock.Clock

	mu       sync.Mutex
	sessions map[string]session // keyed by hex SHA-256 of the token
	failed   map[string]*failures
}

// New loads the stored sessions. Users without a valid PIN cannot sign in;
// sessions of users that no longer exist are dropped.
func New(users []User, store Store, c clock.Clock) (*Auth, error) {
	a := &Auth{users: users, store: store, clock: c, sessions: map[string]session{}, failed: map[string]*failures{}}
	if err := store.Load(&a.sessions); err != nil {
		return nil, err
	}
	if a.sessions == nil {
		a.sessions = map[string]session{}
	}
	now := c.Now()
	for k, s := range a.sessions {
		if _, ok := a.user(s.User); !ok || now.Sub(s.LastSeen) > sessionLifetime {
			delete(a.sessions, k)
		}
	}
	return a, nil
}

// Users returns the users in the configured order, for the sign-in page.
func (a *Auth) Users() []User { return a.users }

func (a *Auth) user(id string) (User, bool) {
	for _, u := range a.users {
		if u.ID == id {
			return u, true
		}
	}
	return User{}, false
}

// Login checks the PIN and returns a new session token. client identifies
// the device (its IP address) for the attempt limit.
func (a *Auth) Login(userID, pin, client string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.clock.Now()
	f := a.failed[client]
	if f != nil && now.Before(f.until) {
		return "", ErrLocked
	}
	u, ok := a.user(userID)
	if !ok || u.PIN == "" || !samePIN(u.PIN, pin) {
		if f == nil {
			f = &failures{}
			a.failed[client] = f
		}
		f.count++
		if f.count >= maxFailures {
			f.lockout = min(max(f.lockout*2, firstLockout), maxLockout)
			f.until = now.Add(f.lockout)
			f.count = 0
		}
		return "", ErrInvalid
	}
	delete(a.failed, client)

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	a.sessions[hash(token)] = session{User: u.ID, Created: now, LastSeen: now}
	if err := a.store.Save(a.sessions); err != nil {
		delete(a.sessions, hash(token))
		return "", err
	}
	return token, nil
}

// Logout ends the session of the token.
func (a *Auth) Logout(token string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.sessions[hash(token)]; !ok {
		return nil
	}
	delete(a.sessions, hash(token))
	return a.store.Save(a.sessions)
}

// Lookup returns the user of a session token.
func (a *Auth) Lookup(token string) (User, bool) {
	if token == "" {
		return User{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	k := hash(token)
	s, ok := a.sessions[k]
	if !ok {
		return User{}, false
	}
	u, ok := a.user(s.User)
	now := a.clock.Now()
	if !ok || now.Sub(s.LastSeen) > sessionLifetime {
		delete(a.sessions, k)
		_ = a.store.Save(a.sessions)
		return User{}, false
	}
	if now.Sub(s.LastSeen) > touchEvery {
		s.LastSeen = now
		a.sessions[k] = s
		_ = a.store.Save(a.sessions) // best effort: losing last-seen is harmless
	}
	return u, true
}

func samePIN(want, got string) bool {
	// Compare hashes so the time taken does not depend on the PIN length.
	w, g := sha256.Sum256([]byte(want)), sha256.Sum256([]byte(got))
	return subtle.ConstantTimeCompare(w[:], g[:]) == 1
}

func hash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// --- HTTP helpers ---

type ctxKey struct{}

// UserFrom returns the signed-in user put in the context by Require.
func UserFrom(ctx context.Context) (User, bool) {
	u, ok := ctx.Value(ctxKey{}).(User)
	return u, ok
}

// SetCookie stores the session token in the browser.
func SetCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: plain HTTP inside the home network; Secure would make browsers drop the cookie
		Name: CookieName, Value: token, Path: "/",
		MaxAge:   int(sessionLifetime / time.Second),
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
		// Not Secure: the app is served over plain HTTP inside the home network.
	})
}

// ClearCookie removes the session cookie.
func ClearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode}) //nolint:gosec // G124: see SetCookie
}

// Token returns the session token of the request, if any.
func Token(r *http.Request) string {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

// Require lets signed-in requests through and sends the others to
// loginPath, remembering where they wanted to go. Requests that change data
// must also come from our own pages (see SameOrigin).
func (a *Auth) Require(loginPath string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.Lookup(Token(r))
		if !ok {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				http.Error(w, "not signed in", http.StatusUnauthorized)
				return
			}
			http.Redirect(w, r, loginPath+"?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
			return
		}
		if !SameOrigin(r) {
			http.Error(w, "cross-origin request refused", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)))
	})
}

// SameOrigin rejects requests that change data and were sent by another
// site (cross-site request forgery). Safe methods always pass.
func SameOrigin(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return true
	case "":
		// Older browsers: fall back to the Origin header.
	default:
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // not a browser form or fetch from another site
	}
	o, err := url.Parse(origin)
	return err == nil && o.Host == r.Host
}

// ClientIP is the address used to limit PIN attempts.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// SafeNext returns next if it is a path on this server, otherwise fallback,
// so the sign-in page cannot be used to redirect to another site.
func SafeNext(next, fallback string) string {
	if len(next) > 1 && next[0] == '/' && next[1] != '/' && next[1] != '\\' {
		return next
	}
	if next == "/" {
		return next
	}
	return fallback
}
