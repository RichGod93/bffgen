// Tests of the Go server middleware (internal/bff in generated Go projects).
// TestGoRuntime copies the runtime files and this file into a temporary module and runs them.
package bff

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"hash"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const testSecret = "testsecret"

func newAuth(t *testing.T, env ...string) *Auth {
	t.Helper()
	t.Setenv("ENVIRONMENT", "")
	t.Setenv("JWT_SECRET", testSecret)
	t.Setenv("JWT_ROLES_CLAIM", "")
	for i := 0; i+1 < len(env); i += 2 {
		t.Setenv(env[i], env[i+1])
	}
	auth, err := NewAuth()
	if err != nil {
		t.Fatal(err)
	}
	return auth
}

func b64(v any) string {
	data, _ := json.Marshal(v)
	return base64.RawURLEncoding.EncodeToString(data)
}

// signWith builds a token by hand, so tests can use other algorithms and tamper with it
func signWith(alg string, h func() hash.Hash, claims map[string]any) string {
	unsigned := b64(map[string]string{"alg": alg, "typ": "JWT"}) + "." + b64(claims)
	if h == nil {
		return unsigned + "."
	}
	mac := hmac.New(h, []byte(testSecret))
	mac.Write([]byte(unsigned))
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func claims(extra map[string]any) map[string]any {
	c := map[string]any{"sub": "u1", "exp": time.Now().Add(10 * time.Minute).Unix()}
	for k, v := range extra {
		c[k] = v
	}
	return c
}

func sign(extra map[string]any) string { return signWith("HS256", sha256.New, claims(extra)) }

type result struct {
	status    int
	code      string
	challenge string
	body      string
	userID    string
}

func call(t *testing.T, auth *Auth, roles []string, setup func(r *http.Request)) result {
	t.Helper()
	var userID string
	handler := auth.Require(roles...)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID = UserID(r.Context())
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/users/42", nil)
	if setup != nil {
		setup(req)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	var body map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return result{rec.Code, body["code"], rec.Header().Get("WWW-Authenticate"), rec.Body.String(), userID}
}

func bearer(token string) func(r *http.Request) {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
}

func TestAuthRejections(t *testing.T) {
	auth := newAuth(t)
	valid := sign(nil)
	parts := strings.Split(valid, ".")
	tampered := parts[0] + "." + b64(claims(map[string]any{"role": "admin"})) + "." + parts[2]

	cases := []struct {
		name      string
		setup     func(r *http.Request)
		code      string
		challenge string
	}{
		{"no token", nil, CodeUnauthenticated, "Bearer"},
		{"empty authorization", func(r *http.Request) { r.Header.Set("Authorization", "") }, CodeUnauthenticated, "Bearer"},
		{"other scheme", func(r *http.Request) { r.Header.Set("Authorization", "Basic dTpw") }, CodeUnauthenticated, "Bearer"},
		{"expired", bearer(sign(map[string]any{"exp": time.Now().Add(-time.Minute).Unix()})), CodeTokenExpired,
			`Bearer error="invalid_token", error_description="The token expired"`},
		{"not yet valid", bearer(sign(map[string]any{"nbf": time.Now().Add(10 * time.Minute).Unix()})), CodeInvalidToken, `Bearer error="invalid_token"`},
		{"tampered", bearer(tampered), CodeInvalidToken, `Bearer error="invalid_token"`},
		{"HS512 with the same secret", bearer(signWith("HS512", sha512.New, claims(nil))), CodeInvalidToken, `Bearer error="invalid_token"`},
		{"alg none", bearer(signWith("none", nil, claims(nil))), CodeInvalidToken, `Bearer error="invalid_token"`},
		{"malformed", bearer("not-a-token"), CodeInvalidToken, `Bearer error="invalid_token"`},
		{"other secret", bearer(func() string {
			s, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims(claims(nil))).SignedString([]byte("other"))
			return s
		}()), CodeInvalidToken, `Bearer error="invalid_token"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := call(t, auth, nil, c.setup)
			if res.status != http.StatusUnauthorized || res.code != c.code || res.challenge != c.challenge {
				t.Fatalf("got %d %q %q, want 401 %q %q (%s)", res.status, res.code, res.challenge, c.code, c.challenge, res.body)
			}
			if !strings.Contains(res.body, `"error":"Unauthorized"`) {
				t.Errorf("body %s", res.body)
			}
		})
	}
}

func TestAuthAccepts(t *testing.T) {
	auth := newAuth(t)
	token := sign(map[string]any{"userId": "user-7"})
	for name, setup := range map[string]func(r *http.Request){
		"bearer":            bearer(token),
		"lower-case scheme": func(r *http.Request) { r.Header.Set("Authorization", "bearer "+token) },
		"cookie":            func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "access_token", Value: token}) },
		"no exp":            bearer(signWith("HS256", sha256.New, map[string]any{"userId": "user-7"})),
	} {
		t.Run(name, func(t *testing.T) {
			res := call(t, auth, nil, setup)
			if res.status != http.StatusOK || res.userID != "user-7" {
				t.Fatalf("got %d user %q: %s", res.status, res.userID, res.body)
			}
		})
	}
	if res := call(t, auth, nil, bearer(sign(nil))); res.userID != "u1" {
		t.Errorf("UserID falls back to sub: got %q", res.userID)
	}
	signed, err := auth.Sign(jwt.MapClaims{"sub": "s"})
	if err != nil {
		t.Fatal(err)
	}
	if res := call(t, auth, nil, bearer(signed)); res.status != http.StatusOK {
		t.Errorf("token from Sign rejected: %d", res.status)
	}
}

func TestRoles(t *testing.T) {
	roles := []string{"admin", "support"}
	cases := []struct {
		name   string
		env    []string
		claims map[string]any
		status int
	}{
		{"roles array", nil, map[string]any{"roles": []string{"user", "support"}}, 200},
		{"role string", nil, map[string]any{"role": "admin"}, 200},
		{"space and comma separated", nil, map[string]any{"roles": "user, admin"}, 200},
		{"roles wins over role", nil, map[string]any{"roles": []string{"user"}, "role": "admin"}, 403},
		{"without the role", nil, map[string]any{"role": "user"}, 403},
		{"no roles claim", nil, nil, 403},
		{"empty strings ignored", nil, map[string]any{"roles": []any{"", 3, "x"}}, 403},
		{"custom claim", []string{"JWT_ROLES_CLAIM", "cognito:groups"}, map[string]any{"cognito:groups": []string{"admin"}}, 200},
		{"dotted path", []string{"JWT_ROLES_CLAIM", "realm_access.roles"}, map[string]any{"realm_access": map[string]any{"roles": []string{"support"}}}, 200},
		{"full name with dots first", []string{"JWT_ROLES_CLAIM", "https://example.com/roles"},
			map[string]any{"https://example.com/roles": "admin"}, 200},
		{"custom claim ignores roles", []string{"JWT_ROLES_CLAIM", "groups"}, map[string]any{"roles": []string{"admin"}}, 403},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			auth := newAuth(t, c.env...)
			res := call(t, auth, roles, bearer(sign(c.claims)))
			if res.status != c.status {
				t.Fatalf("got %d, want %d: %s", res.status, c.status, res.body)
			}
			if c.status == 403 {
				if res.code != CodeInsufficientRole || !strings.Contains(res.body, "Insufficient role") || strings.Contains(res.body, "support") {
					t.Errorf("403 body %s", res.body)
				}
			}
		})
	}
	auth := newAuth(t)
	if res := call(t, auth, roles, nil); res.status != 401 || res.code != CodeUnauthenticated {
		t.Errorf("roles without a token: got %d %q", res.status, res.code)
	}
}

func TestSecretRules(t *testing.T) {
	for name, secret := range map[string]string{
		"missing":     "",
		"placeholder": "change-this-secret-in-production-use-at-least-32-characters",
		"short":       "short-secret",
	} {
		t.Run("production "+name, func(t *testing.T) {
			t.Setenv("ENVIRONMENT", "production")
			t.Setenv("JWT_SECRET", secret)
			if _, err := NewAuth(); err == nil || !strings.Contains(err.Error(), "JWT_SECRET") {
				t.Fatalf("got %v, want an error about JWT_SECRET", err)
			}
		})
	}
	t.Run("production valid", func(t *testing.T) {
		t.Setenv("ENVIRONMENT", "production")
		t.Setenv("JWT_SECRET", strings.Repeat("k", MinProductionSecretLength))
		if _, err := NewAuth(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("development without a secret: random per process", func(t *testing.T) {
		t.Setenv("ENVIRONMENT", "")
		t.Setenv("JWT_SECRET", "")
		a, err := NewAuth()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := NewAuth()
		token, _ := a.Sign(jwt.MapClaims{"sub": "x"})
		if _, err := a.Verify(token); err != nil {
			t.Errorf("own token rejected: %v", err)
		}
		if _, err := b.Verify(token); err == nil {
			t.Error("two random secrets are equal")
		}
		if _, err := a.Verify(signWith("HS256", sha256.New, claims(nil))); err == nil {
			t.Error("token signed with testsecret accepted by a random secret")
		}
	})
}

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *clock) Add(d time.Duration) { c.mu.Lock(); c.now = c.now.Add(d); c.mu.Unlock() }

func limited(t *testing.T, opts RateLimitOptions) http.Handler {
	t.Helper()
	return RateLimit(opts)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
}

func hit(h http.Handler, remote string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/api/users", nil)
	req.RemoteAddr = remote
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRateLimit(t *testing.T) {
	t.Setenv("RATE_LIMIT", "")
	t.Setenv("RATE_LIMIT_WINDOW", "")
	c := &clock{now: time.Unix(1_000_000, 0)}
	h := limited(t, RateLimitOptions{Limit: 2, Window: time.Minute, Now: c.Now})

	first := hit(h, "192.0.2.1:1000")
	if first.Code != 200 || first.Header().Get("RateLimit-Policy") != "2;w=60" || first.Header().Get("RateLimit-Limit") != "2" ||
		first.Header().Get("RateLimit-Remaining") != "1" || first.Header().Get("RateLimit-Reset") != "60" {
		t.Fatalf("first: %d %v", first.Code, first.Header())
	}
	c.Add(20 * time.Second)
	if rec := hit(h, "192.0.2.1:1001"); rec.Code != 200 || rec.Header().Get("RateLimit-Remaining") != "0" {
		t.Fatalf("second: %d %v", rec.Code, rec.Header())
	}
	over := hit(h, "192.0.2.1:1002")
	var body map[string]string
	_ = json.Unmarshal(over.Body.Bytes(), &body)
	if over.Code != http.StatusTooManyRequests || over.Header().Get("Retry-After") != "40" || body["code"] != CodeRateLimited ||
		over.Header().Get("RateLimit-Remaining") != "0" {
		t.Fatalf("over the limit: %d %v %s", over.Code, over.Header(), over.Body)
	}
	if rec := hit(h, "192.0.2.2:1000"); rec.Code != 200 {
		t.Errorf("another client limited: %d", rec.Code)
	}
	c.Add(40 * time.Second)
	if rec := hit(h, "192.0.2.1:1003"); rec.Code != 200 || rec.Header().Get("RateLimit-Remaining") != "1" {
		t.Errorf("new window: %d %v", rec.Code, rec.Header())
	}
}

func TestRateLimitKeys(t *testing.T) {
	for remote, want := range map[string]string{
		"192.0.2.1:80":                 "192.0.2.1",
		"[::ffff:192.0.2.1]:80":        "192.0.2.1",
		"[2001:db8:aa:bb01::1]:80":     "2001:db8:aa:bb00::/56",
		"[2001:db8:aa:bbff::9]:80":     "2001:db8:aa:bb00::/56",
		"[fe80::1%eth0]:80":            "fe80::/56",
		"not-an-address":               "not-an-address",
		"[2001:db8:aa:cc00::1]:65535":  "2001:db8:aa:cc00::/56",
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = remote
		if got := ClientIP(req); got != want {
			t.Errorf("ClientIP(%q) = %q, want %q", remote, got, want)
		}
	}

	t.Setenv("RATE_LIMIT", "")
	h := limited(t, RateLimitOptions{Limit: 1})
	hit(h, "[2001:db8:aa:bb01::1]:80")
	if rec := hit(h, "[2001:db8:aa:bb02::1]:80"); rec.Code != http.StatusTooManyRequests {
		t.Errorf("same /56: got %d, want 429", rec.Code)
	}
}

func TestRateLimitSettings(t *testing.T) {
	t.Setenv("RATE_LIMIT", "1")
	t.Setenv("RATE_LIMIT_WINDOW", "5000")
	h := limited(t, RateLimitOptions{Limit: 50})
	first := hit(h, "192.0.2.1:1")
	if first.Header().Get("RateLimit-Policy") != "1;w=5" {
		t.Errorf("env override: %v", first.Header())
	}
	if rec := hit(h, "192.0.2.1:1"); rec.Code != http.StatusTooManyRequests {
		t.Errorf("RATE_LIMIT=1: second request got %d", rec.Code)
	}

	t.Setenv("RATE_LIMIT", "0")
	h = limited(t, RateLimitOptions{})
	for range 3 {
		if rec := hit(h, "192.0.2.1:1"); rec.Code != 200 || rec.Header().Get("RateLimit-Limit") != "" {
			t.Fatalf("RATE_LIMIT=0: %d %v", rec.Code, rec.Header())
		}
	}

	t.Setenv("RATE_LIMIT", "")
	t.Setenv("RATE_LIMIT_WINDOW", "")
	if rec := hit(limited(t, RateLimitOptions{}), "192.0.2.1:1"); rec.Header().Get("RateLimit-Policy") != "100;w=900" {
		t.Errorf("defaults: %v", rec.Header())
	}
}

func TestRateLimitConcurrent(t *testing.T) {
	t.Setenv("RATE_LIMIT", "")
	h := limited(t, RateLimitOptions{Limit: 50})
	var wg sync.WaitGroup
	var mu sync.Mutex
	codes := map[int]int{}
	for range 80 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := hit(h, "192.0.2.9:1")
			mu.Lock()
			codes[rec.Code]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if codes[200] != 50 || codes[429] != 30 {
		t.Errorf("got %v, want 50 x 200 and 30 x 429", codes)
	}
}

func TestRequestID(t *testing.T) {
	var seen, fromCtx string
	h := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Get("X-Request-ID")
		fromCtx = RequestIDFrom(r.Context())
	}))
	serve := func(id string, set bool) string {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if set {
			req.Header.Set("X-Request-ID", id)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Header().Get("X-Request-ID") != seen || fromCtx != seen {
			t.Errorf("response %q, request %q, context %q differ", rec.Header().Get("X-Request-ID"), seen, fromCtx)
		}
		return seen
	}
	if got := serve("trace-1.a:b-c_d", true); got != "trace-1.a:b-c_d" {
		t.Errorf("well-formed id replaced: %q", got)
	}
	uuid := func(s string) bool {
		return len(s) == 36 && s[14] == '4' && strings.Count(s, "-") == 4 && strings.ContainsAny(s[19:20], "89ab")
	}
	for _, bad := range []string{"bad id <script>", strings.Repeat("a", 129), ""} {
		if got := serve(bad, true); !uuid(got) {
			t.Errorf("%q: got %q, want a generated UUID", bad, got)
		}
	}
	a, b := serve("", false), serve("", false)
	if !uuid(a) || a == b {
		t.Errorf("generated ids %q %q", a, b)
	}
	if RequestIDFrom(httptest.NewRequest(http.MethodGet, "/", nil).Context()) != "" {
		t.Error("RequestIDFrom without the middleware")
	}
}
