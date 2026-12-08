package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type memStore struct{ data []byte }

func (m *memStore) Load(v any) error {
	if m.data == nil {
		return nil
	}
	return json.Unmarshal(m.data, v)
}

func (m *memStore) Save(v any) error {
	b, err := json.Marshal(v)
	m.data = b
	return err
}

type movingClock struct{ t time.Time }

func (c *movingClock) Now() time.Time { return c.t }

var users = []User{{ID: "mom", Name: "Mamma", PIN: "1234"}, {ID: "dad", Name: "Papà", PIN: "98765"}, {ID: "nopin", Name: "X"}}

func newAuth(t *testing.T) (*Auth, *memStore, *movingClock) {
	t.Helper()
	store := &memStore{}
	clk := &movingClock{t: time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)}
	a, err := New(users, store, clk)
	if err != nil {
		t.Fatal(err)
	}
	return a, store, clk
}

func TestLoginLookupLogout(t *testing.T) {
	a, store, clk := newAuth(t)

	if _, err := a.Login("mom", "0000", "10.0.0.2"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("wrong pin: %v", err)
	}
	if _, err := a.Login("nopin", "", "10.0.0.2"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("user without pin: %v", err)
	}
	token, err := a.Login("dad", "98765", "10.0.0.2")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(store.data), token) {
		t.Error("token stored in clear")
	}
	if u, ok := a.Lookup(token); !ok || u.ID != "dad" {
		t.Fatalf("lookup = %+v %v", u, ok)
	}

	// Sessions survive a restart.
	a2, err := New(users, store, clk)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := a2.Lookup(token); !ok {
		t.Error("session lost on restart")
	}

	// Sessions of removed users end.
	a3, _ := New(users[:1], store, clk)
	if _, ok := a3.Lookup(token); ok {
		t.Error("session of a removed user still valid")
	}

	if err := a2.Logout(token); err != nil {
		t.Fatal(err)
	}
	if _, ok := a2.Lookup(token); ok {
		t.Error("session valid after logout")
	}
}

func TestSessionExpires(t *testing.T) {
	a, _, clk := newAuth(t)
	token, _ := a.Login("mom", "1234", "ip")
	clk.t = clk.t.Add(300 * 24 * time.Hour)
	if _, ok := a.Lookup(token); !ok {
		t.Fatal("used session expired") // also refreshes last-seen
	}
	clk.t = clk.t.Add(399 * 24 * time.Hour)
	if _, ok := a.Lookup(token); !ok {
		t.Fatal("session expired although used within 400 days")
	}
	clk.t = clk.t.Add(401 * 24 * time.Hour)
	if _, ok := a.Lookup(token); ok {
		t.Fatal("unused session still valid")
	}
}

func TestLockout(t *testing.T) {
	a, _, clk := newAuth(t)
	for i := 0; i < maxFailures; i++ {
		_, _ = a.Login("mom", "1111", "phone")
	}
	if _, err := a.Login("mom", "1234", "phone"); !errors.Is(err, ErrLocked) {
		t.Fatalf("expected lockout, got %v", err)
	}
	if _, err := a.Login("mom", "1234", "other"); err != nil {
		t.Fatalf("other device locked too: %v", err)
	}
	clk.t = clk.t.Add(firstLockout)
	if _, err := a.Login("mom", "1234", "phone"); err != nil {
		t.Fatalf("still locked after the pause: %v", err)
	}
}

func TestRequire(t *testing.T) {
	a, _, _ := newAuth(t)
	token, _ := a.Login("mom", "1234", "ip")
	h := a.Require("/app/login", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, _ := UserFrom(r.Context())
		_, _ = w.Write([]byte(u.Name))
	}))

	// Not signed in: redirected with next.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/app?x=1", nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/app/login?next=%2Fapp%3Fx%3D1" {
		t.Errorf("redirect = %d %q", rec.Code, rec.Header().Get("Location"))
	}

	// Signed in.
	req := httptest.NewRequest("GET", "/app", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: token})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Body.String() != "Mamma" {
		t.Errorf("body = %q", rec.Body.String())
	}

	// A form posted from another site is refused.
	req = httptest.NewRequest("POST", "/app/ticks", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: token})
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("cross-site post = %d", rec.Code)
	}
}

func TestSameOrigin(t *testing.T) {
	cases := []struct {
		site, origin string
		want         bool
	}{
		{"same-origin", "", true},
		{"cross-site", "", false},
		{"same-site", "", false},
		{"", "http://home-dashboard:8080", true},
		{"", "http://evil.example", false},
		{"", "", true},
	}
	for _, c := range cases {
		r := httptest.NewRequest("POST", "http://home-dashboard:8080/app/ticks", nil)
		if c.site != "" {
			r.Header.Set("Sec-Fetch-Site", c.site)
		}
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if got := SameOrigin(r); got != c.want {
			t.Errorf("site=%q origin=%q: %v", c.site, c.origin, got)
		}
	}
}

func TestSafeNext(t *testing.T) {
	for in, want := range map[string]string{
		"/app/x": "/app/x", "/": "/", "//evil.example": "/app", "https://evil.example": "/app", "": "/app", "/\\evil": "/app",
	} {
		if got := SafeNext(in, "/app"); got != want {
			t.Errorf("SafeNext(%q) = %q", in, got)
		}
	}
}
