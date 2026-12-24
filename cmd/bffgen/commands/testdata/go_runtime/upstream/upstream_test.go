// Tests of the Go upstream runtime (internal/upstream in generated Go projects).
// TestGoRuntime copies the runtime files and this file into a temporary module and runs them.
package upstream

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// backend records the requests it gets and answers with handler.
type backend struct {
	*httptest.Server
	mu       sync.Mutex
	requests []*http.Request
	bodies   []string
	calls    atomic.Int32
}

func newBackend(t *testing.T, handler http.HandlerFunc) *backend {
	t.Helper()
	b := &backend{}
	b.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		b.mu.Lock()
		b.requests = append(b.requests, r)
		b.bodies = append(b.bodies, string(data))
		b.mu.Unlock()
		b.calls.Add(1)
		handler(w, r)
	}))
	t.Cleanup(b.Close)
	return b
}

func (b *backend) last(t *testing.T) (*http.Request, string) {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.requests) == 0 {
		t.Fatal("backend got no request")
	}
	return b.requests[len(b.requests)-1], b.bodies[len(b.bodies)-1]
}

func fast(baseURL string) Options {
	return Options{
		BaseURL:    baseURL,
		Timeout:    500 * time.Millisecond,
		Retries:    0,
		RetryDelay: time.Millisecond,
		Breaker:    BreakerOptions{Enabled: true, FailureThreshold: 3, ResetTimeout: time.Minute},
	}
}

// serve sends one request through a Chi-like router: params come from the map.
func serve(u *Upstream, method, path string, params map[string]string, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	param := func(_ *http.Request, name string) string { return params[name] }
	u.Proxy(method, path, param).ServeHTTP(rec, req)
	return rec
}

type errorBody struct {
	Error   string `json:"error"`
	Message string `json:"message"`
	Code    string `json:"code"`
	Service string `json:"service"`
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) errorBody {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content-type %q, want JSON", ct)
	}
	var body errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("error body %q: %v", rec.Body.String(), err)
	}
	return body
}

func expectError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) errorBody {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status %d, want %d (body %s)", rec.Code, status, rec.Body.String())
	}
	body := decodeError(t, rec)
	if body.Code != code || body.Service != "users" || body.Error != http.StatusText(status) || body.Message == "" {
		t.Fatalf("error body %+v, want code %s for users", body, code)
	}
	return body
}

func TestBuildPath(t *testing.T) {
	values := map[string]string{"id": "a b/c", "postId": "7"}
	got, err := BuildPath("/users/{id}/posts/{postId}", func(name string) string { return values[name] })
	if err != nil || got != "/users/a%20b%2Fc/posts/7" {
		t.Fatalf("BuildPath = %q, %v", got, err)
	}
	if _, err := BuildPath("/users/{id}", func(string) string { return "" }); err == nil {
		t.Fatal("missing parameter: want an error")
	}
	if got, err := BuildPath("/static", nil); err != nil || got != "/static" {
		t.Fatalf("no parameters: %q, %v", got, err)
	}
}

func TestProxyPathQueryAndHeaders(t *testing.T) {
	b := newBackend(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Cache-Control", "max-age=60")
		w.Header().Set("Set-Cookie", "session=backend")
		w.Header().Set("X-Internal", "secret")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"id":42}`)
	})
	u := New("users", fast(b.URL+"/api/"))

	req := httptest.NewRequest(http.MethodGet, "/api/users/42?b=2&a=1&a=3", nil)
	req.Header.Set("Authorization", "Bearer t")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("If-None-Match", `"v0"`)
	req.Header.Set("Cookie", "session=client")
	req.Header.Set("X-Forwarded-For", "10.0.0.1")
	req.Header.Set("Connection", "keep-alive, X-Secret")
	rec := serve(u, "get", "/users/{id}", map[string]string{"id": "42"}, req)

	if rec.Code != http.StatusOK || rec.Body.String() != `{"id":42}` {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
	got, _ := b.last(t)
	if got.Method != http.MethodGet || got.URL.Path != "/api/users/42" || got.URL.RawQuery != "b=2&a=1&a=3" {
		t.Fatalf("backend got %s %s?%s", got.Method, got.URL.Path, got.URL.RawQuery)
	}
	for name, want := range map[string]string{
		"Authorization": "Bearer t", "Accept": "application/json", "If-None-Match": `"v0"`,
		"Cookie": "", "X-Forwarded-For": "", "X-Secret": "",
	} {
		if v := got.Header.Get(name); v != want {
			t.Errorf("backend header %s = %q, want %q", name, v, want)
		}
	}
	for name, want := range map[string]string{
		"Content-Type": "application/json", "Etag": `"v1"`, "Cache-Control": "max-age=60",
		"Content-Length": "9", "Set-Cookie": "", "X-Internal": "",
	} {
		if v := rec.Header().Get(name); v != want {
			t.Errorf("response header %s = %q, want %q", name, v, want)
		}
	}
}

func TestRequestIDAndTraceHeaders(t *testing.T) {
	b := newBackend(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	u := New("users", fast(b.URL))
	traceparent := "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	cases := []struct{ sent, want string }{
		{"trace-1", "trace-1"},
		{"bad id <script>", ""},
		{"", ""},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		if c.sent != "" {
			req.Header.Set("X-Request-ID", c.sent)
		}
		req.Header.Set("Traceparent", traceparent)
		req.Header.Set("Tracestate", "vendor=1")
		serve(u, "GET", "/x", nil, req)
		got, _ := b.last(t)
		if v := got.Header.Get("X-Request-ID"); v != c.want {
			t.Errorf("sent X-Request-ID %q: backend got %q, want %q", c.sent, v, c.want)
		}
		if got.Header.Get("Traceparent") != traceparent || got.Header.Get("Tracestate") != "vendor=1" {
			t.Errorf("trace headers not forwarded: %v", got.Header)
		}
	}
}

func TestPathParam(t *testing.T) {
	// what a router matching on the raw path returns for /users/a%2Fb, and on the decoded path otherwise
	raw := func(*http.Request, string) string { return "a%2Fb" }
	decoded := func(*http.Request, string) string { return "a%b" }

	req := httptest.NewRequest(http.MethodGet, "/users/a%2Fb", nil)
	if req.URL.RawPath == "" {
		t.Fatal("test request has no RawPath")
	}
	if got := PathParam(raw)(req, "id"); got != "a/b" {
		t.Errorf("RawPath set: %q, want a/b", got)
	}
	req = httptest.NewRequest(http.MethodGet, "/users/a%25b", nil)
	if got := PathParam(decoded)(req, "id"); got != "a%b" {
		t.Errorf("no RawPath: %q, want the value unchanged", got)
	}
}

func TestProxyBodies(t *testing.T) {
	b := newBackend(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, "created "+r.Method)
	})
	u := New("users", fast(b.URL))

	// a body is forwarded with its content type
	req := httptest.NewRequest(http.MethodPost, "/api/users", strings.NewReader(`{"name":"Ada"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := serve(u, "POST", "/users", nil, req)
	got, body := b.last(t)
	if rec.Code != http.StatusCreated || rec.Body.String() != "created POST" {
		t.Fatalf("POST: got %d %q", rec.Code, rec.Body.String())
	}
	if body != `{"name":"Ada"}` || got.Header.Get("Content-Type") != "application/json" || got.ContentLength != 14 {
		t.Fatalf("POST: backend got body %q, content-type %q, length %d", body, got.Header.Get("Content-Type"), got.ContentLength)
	}

	// no body on GET, even when the client sends one
	req = httptest.NewRequest(http.MethodGet, "/api/users", strings.NewReader("ignored"))
	req.Header.Set("Content-Type", "text/plain")
	serve(u, "GET", "/users", nil, req)
	got, body = b.last(t)
	if body != "" || got.Header.Get("Content-Type") != "" {
		t.Fatalf("GET: backend got body %q, content-type %q", body, got.Header.Get("Content-Type"))
	}

	// HEAD stays HEAD, and the answer has no body
	rec = serve(u, "GET", "/users", nil, httptest.NewRequest(http.MethodHead, "/api/users", nil))
	got, _ = b.last(t)
	if got.Method != http.MethodHead || rec.Body.Len() != 0 {
		t.Fatalf("HEAD: backend got %s, response body %q", got.Method, rec.Body.String())
	}

	// DELETE without a body sends none
	serve(u, "DELETE", "/users/{id}", map[string]string{"id": "1"}, httptest.NewRequest(http.MethodDelete, "/api/users/1", nil))
	got, body = b.last(t)
	if got.Method != http.MethodDelete || body != "" || got.Header.Get("Content-Type") != "" {
		t.Fatalf("DELETE: backend got %s, body %q", got.Method, body)
	}
}

func TestProxyBodyTooLarge(t *testing.T) {
	b := newBackend(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	u := New("users", fast(b.URL))
	saved := MaxRequestBody
	MaxRequestBody = 8
	t.Cleanup(func() { MaxRequestBody = saved })

	rec := serve(u, "POST", "/users", nil, httptest.NewRequest(http.MethodPost, "/api/users", strings.NewReader("0123456789")))
	if rec.Code != http.StatusRequestEntityTooLarge || b.calls.Load() != 0 {
		t.Fatalf("got %d, backend calls %d", rec.Code, b.calls.Load())
	}
}

func TestClientErrorsPassThrough(t *testing.T) {
	b := newBackend(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":"no such user"}`)
	})
	opts := fast(b.URL)
	opts.Retries = 2
	opts.Breaker.FailureThreshold = 1
	u := New("users", opts)

	for range 3 {
		rec := serve(u, "GET", "/users/{id}", map[string]string{"id": "9"}, httptest.NewRequest(http.MethodGet, "/api/users/9", nil))
		if rec.Code != http.StatusNotFound || rec.Body.String() != `{"error":"no such user"}` {
			t.Fatalf("got %d %q", rec.Code, rec.Body.String())
		}
	}
	// 4xx is neither retried nor a breaker failure
	if b.calls.Load() != 3 || u.Breaker().State() != StateClosed {
		t.Fatalf("backend calls %d, breaker %s", b.calls.Load(), u.Breaker().State())
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	b := newBackend(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "/elsewhere")
		w.WriteHeader(http.StatusFound)
	})
	u := New("users", fast(b.URL))
	rec := serve(u, "GET", "/users", nil, httptest.NewRequest(http.MethodGet, "/api/users", nil))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/elsewhere" || b.calls.Load() != 1 {
		t.Fatalf("got %d, location %q, backend calls %d", rec.Code, rec.Header().Get("Location"), b.calls.Load())
	}
}

func TestGzipIsDecoded(t *testing.T) {
	b := newBackend(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "uncompressed")
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Encoding", "gzip")
		zw := gzip.NewWriter(w)
		_, _ = io.WriteString(zw, "hello, decoded")
		_ = zw.Close()
	})
	u := New("users", fast(b.URL))
	req := httptest.NewRequest(http.MethodGet, "/api/users", nil)
	req.Header.Set("Accept-Encoding", "br") // the client's encoding is not forwarded
	rec := serve(u, "GET", "/users", nil, req)
	if rec.Body.String() != "hello, decoded" || rec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("got %q, content-encoding %q", rec.Body.String(), rec.Header().Get("Content-Encoding"))
	}
}

func TestUpstream5xx(t *testing.T) {
	b := newBackend(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, "stack trace with secrets")
	})
	opts := fast(b.URL)
	opts.Retries = 2
	u := New("users", opts)

	rec := serve(u, "GET", "/users", nil, httptest.NewRequest(http.MethodGet, "/api/users", nil))
	body := expectError(t, rec, http.StatusBadGateway, CodeError)
	if strings.Contains(rec.Body.String(), "secrets") || !strings.Contains(body.Message, "500") {
		t.Fatalf("5xx body leaked or status missing: %s", rec.Body.String())
	}
	if got := b.calls.Load(); got != 3 {
		t.Fatalf("GET: backend calls %d, want 3 (1 + 2 retries)", got)
	}

	// non-idempotent methods are not retried
	b.calls.Store(0)
	rec = serve(u, "POST", "/users", nil, httptest.NewRequest(http.MethodPost, "/api/users", strings.NewReader("{}")))
	expectError(t, rec, http.StatusBadGateway, CodeError)
	if got := b.calls.Load(); got != 1 {
		t.Fatalf("POST: backend calls %d, want 1", got)
	}
}

func TestRetryRecovers(t *testing.T) {
	var n atomic.Int32
	b := newBackend(t, func(w http.ResponseWriter, _ *http.Request) {
		if n.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, "ok")
	})
	opts := fast(b.URL)
	opts.Retries = 1
	u := New("users", opts)
	rec := serve(u, "GET", "/users", nil, httptest.NewRequest(http.MethodGet, "/api/users", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" || b.calls.Load() != 2 {
		t.Fatalf("got %d %q after %d calls", rec.Code, rec.Body.String(), b.calls.Load())
	}
}

func TestTimeout(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	b := newBackend(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow-body" {
			// headers in time, body too late: the timeout covers the body
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "partial")
			w.(http.Flusher).Flush()
		}
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	opts := fast(b.URL)
	opts.Timeout = 100 * time.Millisecond
	opts.Retries = 1
	u := New("users", opts)

	for _, path := range []string{"/slow", "/slow-body"} {
		start := time.Now()
		rec := serve(u, "GET", path, nil, httptest.NewRequest(http.MethodGet, "/api"+path, nil))
		body := expectError(t, rec, http.StatusGatewayTimeout, CodeTimeout)
		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Fatalf("%s: took %v", path, elapsed)
		}
		if !strings.Contains(body.Message, "100 ms") {
			t.Fatalf("%s: message %q", path, body.Message)
		}
	}
	if got := b.calls.Load(); got != 4 {
		t.Fatalf("backend calls %d, want 4 (each GET retried once)", got)
	}
}

func TestUnavailable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close() // nothing listens there now

	u := New("users", fast("http://"+addr))
	rec := serve(u, "GET", "/users", nil, httptest.NewRequest(http.MethodGet, "/api/users", nil))
	expectError(t, rec, http.StatusServiceUnavailable, CodeUnavailable)
	if rec.Header().Get("Retry-After") != "" {
		t.Fatal("Retry-After on UPSTREAM_UNAVAILABLE")
	}
}

func TestCircuitBreaker(t *testing.T) {
	var healthy atomic.Bool
	b := newBackend(t, func(w http.ResponseWriter, _ *http.Request) {
		if healthy.Load() {
			_, _ = io.WriteString(w, "ok")
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	})
	opts := fast(b.URL)
	opts.Breaker = BreakerOptions{Enabled: true, FailureThreshold: 2, ResetTimeout: 10 * time.Second}
	u := New("users", opts)
	now := time.Now()
	u.Breaker().now = func() time.Time { return now }
	get := func() *httptest.ResponseRecorder {
		return serve(u, "GET", "/users", nil, httptest.NewRequest(http.MethodGet, "/api/users", nil))
	}

	expectError(t, get(), http.StatusBadGateway, CodeError)
	expectError(t, get(), http.StatusBadGateway, CodeError)
	if u.Breaker().State() != StateOpen {
		t.Fatalf("after 2 failures: %s, want open", u.Breaker().State())
	}

	// open: rejected without calling the backend, with Retry-After in whole seconds
	calls := b.calls.Load()
	now = now.Add(2500 * time.Millisecond)
	rec := get()
	expectError(t, rec, http.StatusServiceUnavailable, CodeCircuitOpen)
	if rec.Header().Get("Retry-After") != "8" || b.calls.Load() != calls {
		t.Fatalf("Retry-After %q, backend calls %d -> %d", rec.Header().Get("Retry-After"), calls, b.calls.Load())
	}

	// half-open trial fails: open again for the full reset timeout
	now = now.Add(8 * time.Second)
	expectError(t, get(), http.StatusBadGateway, CodeError)
	if u.Breaker().State() != StateOpen || b.calls.Load() != calls+1 {
		t.Fatalf("after failed trial: %s, backend calls %d", u.Breaker().State(), b.calls.Load())
	}
	rec = get()
	if rec.Header().Get("Retry-After") != "10" {
		t.Fatalf("Retry-After %q after the failed trial, want 10", rec.Header().Get("Retry-After"))
	}

	// half-open trial succeeds: closed
	healthy.Store(true)
	now = now.Add(10 * time.Second)
	if rec := get(); rec.Code != http.StatusOK {
		t.Fatalf("trial: got %d", rec.Code)
	}
	if u.Breaker().State() != StateClosed {
		t.Fatalf("after successful trial: %s", u.Breaker().State())
	}
}

func TestBreakerSingleTrial(t *testing.T) {
	b := NewBreaker("users", 1, time.Second)
	now := time.Now()
	b.now = func() time.Time { return now }
	_ = b.Execute(func() error { return &Error{Code: CodeError} })
	now = now.Add(time.Second)

	started := make(chan struct{})
	finish := make(chan struct{})
	done := make(chan error)
	go func() {
		done <- b.Execute(func() error {
			close(started)
			<-finish
			return nil
		})
	}()
	<-started
	// while the trial runs, other calls are refused
	var refused *Error
	err := b.Execute(func() error { t.Error("second call ran during the trial"); return nil })
	if !asError(err, &refused) || refused.Code != CodeCircuitOpen {
		t.Fatalf("during trial: %v", err)
	}
	close(finish)
	if err := <-done; err != nil || b.State() != StateClosed {
		t.Fatalf("trial: %v, state %s", err, b.State())
	}
}

func TestBreakerIgnoresCancelledCalls(t *testing.T) {
	b := NewBreaker("users", 1, time.Second)
	for range 3 {
		_ = b.Execute(func() error { return context.Canceled })
	}
	if b.State() != StateClosed {
		t.Fatalf("state %s after cancelled calls", b.State())
	}
}

func TestBreakerDefaultsAndConcurrency(t *testing.T) {
	b := NewBreaker("users", 0, 0)
	if b.failureThreshold != DefaultFailureThreshold || b.resetTimeout != DefaultResetTimeout {
		t.Fatalf("defaults %d %v", b.failureThreshold, b.resetTimeout)
	}
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = b.Execute(func() error {
				if i%2 == 0 {
					return &Error{Code: CodeError}
				}
				return nil
			})
			_ = b.State()
		}()
	}
	wg.Wait()
}

func TestClientGoneIsNotAFailure(t *testing.T) {
	b := newBackend(t, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	opts := fast(b.URL)
	opts.Timeout = 5 * time.Second
	opts.Breaker.FailureThreshold = 1
	u := New("users", opts)

	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, "/api/users", nil).WithContext(ctx)
	time.AfterFunc(50*time.Millisecond, cancel)
	rec := serve(u, "GET", "/users", nil, req)
	if rec.Body.Len() != 0 || u.Breaker().State() != StateClosed {
		t.Fatalf("body %q, breaker %s", rec.Body.String(), u.Breaker().State())
	}
}

func TestBreakerDisabled(t *testing.T) {
	b := newBackend(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	opts := fast(b.URL)
	opts.Breaker.Enabled = false
	u := New("users", opts)
	if u.Breaker() != nil {
		t.Fatal("breaker present when disabled")
	}
	for range 5 {
		expectError(t, serve(u, "GET", "/users", nil, httptest.NewRequest(http.MethodGet, "/api/users", nil)), http.StatusBadGateway, CodeError)
	}
	if b.calls.Load() != 5 {
		t.Fatalf("backend calls %d, want 5", b.calls.Load())
	}
}

func TestEnvironmentOverrides(t *testing.T) {
	b := newBackend(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	t.Setenv("USER_SERVICE_URL", b.URL+"/v2/")
	t.Setenv("USER_SERVICE_TIMEOUT", "1500")
	t.Setenv("USER_SERVICE_RETRIES", "3")
	t.Setenv("USER_SERVICE_CIRCUIT_FAILURE_THRESHOLD", "7")
	t.Setenv("USER_SERVICE_CIRCUIT_RESET_TIMEOUT", "2500")
	t.Setenv("OTHER_RETRIES", "nonsense")

	opts := fast("http://config.invalid")
	opts.EnvKey = "USER_SERVICE"
	u := New("user-service", opts)
	if u.BaseURL() != b.URL+"/v2" || u.timeout != 1500*time.Millisecond || u.retries != 3 {
		t.Fatalf("got url %s, timeout %v, retries %d", u.BaseURL(), u.timeout, u.retries)
	}
	if u.Breaker().failureThreshold != 7 || u.Breaker().resetTimeout != 2500*time.Millisecond {
		t.Fatalf("breaker %d %v", u.Breaker().failureThreshold, u.Breaker().resetTimeout)
	}

	// invalid values fall back to the options; zero timeout means the default
	other := New("other", Options{EnvKey: "OTHER", BaseURL: "http://x", Retries: 2})
	if other.retries != 2 || other.timeout != DefaultTimeout || other.retryDelay != DefaultRetryDelay {
		t.Fatalf("other: retries %d, timeout %v, delay %v", other.retries, other.timeout, other.retryDelay)
	}
}

func TestSend(t *testing.T) {
	b := newBackend(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "pong") })
	u := New("users", fast(b.URL))
	resp, err := u.Send(context.Background(), http.MethodGet, "/ping?x=1", http.Header{"Accept": {"text/plain"}}, nil)
	if err != nil || resp.Status != http.StatusOK || string(resp.Body) != "pong" {
		t.Fatalf("Send: %+v, %v", resp, err)
	}
	got, _ := b.last(t)
	if got.URL.RawQuery != "x=1" || got.Header.Get("Accept") != "text/plain" {
		t.Fatalf("backend got %s with accept %q", got.URL, got.Header.Get("Accept"))
	}
}

func asError(err error, target **Error) bool {
	return errors.As(err, target)
}
