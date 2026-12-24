// Tests of the aggregate runtime (internal/upstream/aggregate.go in generated Go projects).
package upstream

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// jsonBackend answers every request with status and a JSON body.
func jsonBackend(t *testing.T, status int, body string) *backend {
	return newBackend(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
}

// unreachable is an address where nothing listens.
func unreachable(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return "http://" + addr
}

func aggregate(sources []Source, params map[string]string, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	param := func(_ *http.Request, name string) string { return params[name] }
	Aggregate(sources, param).ServeHTTP(rec, req)
	return rec
}

func get(path string) *http.Request { return httptest.NewRequest(http.MethodGet, path, nil) }

type aggregateBody struct {
	Data    map[string]json.RawMessage `json:"data"`
	Sources map[string]string          `json:"sources"`
}

func decodeAggregate(t *testing.T, rec *httptest.ResponseRecorder) aggregateBody {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content-type %q", ct)
	}
	var body aggregateBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return body
}

func TestAggregateComplete(t *testing.T) {
	users := jsonBackend(t, 200, `{"id": "42",  "name": "Ada"}`)
	orders := jsonBackend(t, 200, `[1, 2]`)
	rec := aggregate([]Source{
		{As: "user", Upstream: New("users", fast(users.URL)), Path: "/users/{id}", Required: true},
		{As: "orders", Upstream: New("orders", fast(orders.URL)), Path: "/orders?userId={id}"},
	}, map[string]string{"id": "42"}, get("/api/dashboard/42?ignored=1"))

	want := `{"data":{"user":{"id":"42","name":"Ada"},"orders":[1,2]},"sources":{"user":"ok","orders":"ok"}}`
	if rec.Code != 200 || rec.Body.String() != want {
		t.Fatalf("got %d %s\nwant %s", rec.Code, rec.Body.String(), want)
	}
	if rec.Header().Get("Cache-Control") != "" {
		t.Fatalf("complete response has Cache-Control %q", rec.Header().Get("Cache-Control"))
	}
	if req, _ := users.last(t); req.URL.RequestURI() != "/users/42" || req.Method != http.MethodGet {
		t.Fatalf("users got %s %s (client query must not be forwarded)", req.Method, req.URL.RequestURI())
	}
	if req, _ := orders.last(t); req.URL.RequestURI() != "/orders?userId=42" {
		t.Fatalf("orders got %s", req.URL.RequestURI())
	}
}

func TestAggregateKeysInSourceOrder(t *testing.T) {
	b := jsonBackend(t, 200, `1`)
	u := New("b", fast(b.URL))
	rec := aggregate([]Source{{As: "zeta", Upstream: u, Path: "/"}, {As: "alpha", Upstream: u, Path: "/"}}, nil, get("/"))
	want := `{"data":{"zeta":1,"alpha":1},"sources":{"zeta":"ok","alpha":"ok"}}`
	if rec.Body.String() != want {
		t.Fatalf("got %s, want %s", rec.Body.String(), want)
	}
}

func TestAggregateHeaders(t *testing.T) {
	b := jsonBackend(t, 200, `{}`)
	req := get("/api/x")
	req.Header.Set("Authorization", "Bearer t")
	req.Header.Set("If-None-Match", `"abc"`)
	req.Header.Set("If-Modified-Since", "Mon, 01 Jan 2024 00:00:00 GMT")
	req.Header.Set("Accept", "text/html")
	req.Header.Set("Cookie", "a=b")
	req.Header.Set("X-Request-Id", "req-1")
	aggregate([]Source{{As: "a", Upstream: New("a", fast(b.URL)), Path: "/a"}}, nil, req)
	got, _ := b.last(t)
	if got.Header.Get("Authorization") != "Bearer t" || got.Header.Get("X-Request-Id") != "req-1" {
		t.Fatalf("forwarded headers missing: %v", got.Header)
	}
	if got.Header.Get("If-None-Match") != "" || got.Header.Get("If-Modified-Since") != "" || got.Header.Get("Cookie") != "" {
		t.Fatalf("conditional headers or cookie forwarded: %v", got.Header)
	}
	if got.Header.Get("Accept") != "application/json" {
		t.Fatalf("Accept %q, want application/json", got.Header.Get("Accept"))
	}
}

func TestAggregateParameterEscaping(t *testing.T) {
	b := jsonBackend(t, 200, `{}`)
	aggregate([]Source{{As: "a", Upstream: New("a", fast(b.URL)), Path: "/users/{id}?q={id}&x=1"}},
		map[string]string{"id": "a/b&c=d e"}, get("/"))
	got, _ := b.last(t)
	if got.URL.RawPath != "/users/a%2Fb&c=d%20e" && got.URL.EscapedPath() != "/users/a%2Fb&c=d%20e" {
		t.Fatalf("path %q", got.URL.EscapedPath())
	}
	if got.URL.RawQuery != "q=a%2Fb%26c%3Dd%20e&x=1" {
		t.Fatalf("query %q", got.URL.RawQuery)
	}
	if q := got.URL.Query(); q.Get("q") != "a/b&c=d e" || q.Get("c") != "" {
		t.Fatalf("query values %v", q)
	}
}

func TestAggregateMissingParameter(t *testing.T) {
	b := jsonBackend(t, 200, `{}`)
	rec := aggregate([]Source{{As: "a", Upstream: New("a", fast(b.URL)), Path: "/x?id={id}"}}, nil, get("/"))
	if rec.Code != http.StatusInternalServerError || b.calls.Load() != 0 {
		t.Fatalf("status %d, calls %d", rec.Code, b.calls.Load())
	}
}

func TestAggregateBodies(t *testing.T) {
	text := newBackend(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("a <b> & \"c\""))
	})
	empty := newBackend(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	problem := newBackend(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		_, _ = w.Write([]byte(`{"x": "<y>"}`))
	})
	rec := aggregate([]Source{
		{As: "text", Upstream: New("text", fast(text.URL)), Path: "/"},
		{As: "empty", Upstream: New("empty", fast(empty.URL)), Path: "/"},
		{As: "problem", Upstream: New("problem", fast(problem.URL)), Path: "/"},
	}, nil, get("/"))
	want := `{"data":{"text":"a <b> & \"c\"","empty":null,"problem":{"x":"<y>"}},"sources":{"text":"ok","empty":"ok","problem":"ok"}}`
	if rec.Body.String() != want {
		t.Fatalf("got %s\nwant %s", rec.Body.String(), want)
	}
}

func TestAggregatePartial(t *testing.T) {
	users := jsonBackend(t, 200, `{"id": 1}`)
	broken := newBackend(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(500)
		_, _ = w.Write([]byte("stack trace"))
	})
	missing := jsonBackend(t, 404, `{"error": "not found"}`)
	invalid := jsonBackend(t, 200, `{oops`)
	slow := newBackend(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	})
	slowOpts := fast(slow.URL)
	slowOpts.Timeout = 100 * time.Millisecond

	open := New("open", fast(users.URL))
	open.Breaker().openForTest()

	rec := aggregate([]Source{
		{As: "user", Upstream: New("users", fast(users.URL)), Path: "/", Required: true},
		{As: "broken", Upstream: New("broken", fast(broken.URL)), Path: "/"},
		{As: "missing", Upstream: New("missing", fast(missing.URL)), Path: "/"},
		{As: "invalid", Upstream: New("invalid", fast(invalid.URL)), Path: "/"},
		{As: "slow", Upstream: New("slow", slowOpts), Path: "/"},
		{As: "down", Upstream: New("down", fast(unreachable(t))), Path: "/"},
		{As: "open", Upstream: open, Path: "/"},
	}, nil, get("/"))
	body := decodeAggregate(t, rec)
	want := map[string]string{
		"user": "ok", "broken": CodeError, "missing": CodeClientError, "invalid": CodeError,
		"slow": CodeTimeout, "down": CodeUnavailable, "open": CodeCircuitOpen,
	}
	for key, code := range want {
		if body.Sources[key] != code {
			t.Errorf("sources.%s = %q, want %q", key, body.Sources[key], code)
		}
		if wantData := code != "ok"; wantData != (string(body.Data[key]) == "null") {
			t.Errorf("data.%s = %s", key, body.Data[key])
		}
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("partial response Cache-Control %q, want no-store", rec.Header().Get("Cache-Control"))
	}
	if strings.Contains(rec.Body.String(), "stack trace") || strings.Contains(rec.Body.String(), "not found") {
		t.Fatalf("backend error body leaked: %s", rec.Body.String())
	}
}

// openForTest opens the circuit, as FailureThreshold failures would.
func (b *Breaker) openForTest() {
	for range b.failureThreshold {
		b.record(false, true)
	}
}

func TestAggregateRequiredSourceFails(t *testing.T) {
	ok := jsonBackend(t, 200, `{}`)
	broken := jsonBackend(t, 503, `{"secret": "db.js"}`)
	missing := newBackend(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Etag", `"v1"`)
		w.Header().Set("X-Internal", "1")
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"error":"not found"}`))
	})

	// 5xx -> 502 UPSTREAM_ERROR, body hidden
	rec := aggregate([]Source{
		{As: "other", Upstream: New("other", fast(ok.URL)), Path: "/"},
		{As: "user", Upstream: New("users", fast(broken.URL)), Path: "/", Required: true},
	}, nil, get("/"))
	expectError(t, rec, http.StatusBadGateway, CodeError)
	if strings.Contains(rec.Body.String(), "db.js") {
		t.Fatalf("backend body leaked: %s", rec.Body.String())
	}

	// 4xx passed through with the forwarded headers only
	rec = aggregate([]Source{
		{As: "user", Upstream: New("users", fast(missing.URL)), Path: "/", Required: true},
		{As: "other", Upstream: New("other", fast(ok.URL)), Path: "/"},
	}, nil, get("/"))
	if rec.Code != 404 || rec.Body.String() != `{"error":"not found"}` || rec.Header().Get("Etag") != `"v1"` || rec.Header().Get("X-Internal") != "" {
		t.Fatalf("got %d %s %v", rec.Code, rec.Body.String(), rec.Header())
	}

	// open circuit -> 503 CIRCUIT_OPEN with Retry-After
	open := New("users", fast(ok.URL))
	open.Breaker().openForTest()
	rec = aggregate([]Source{{As: "user", Upstream: open, Path: "/", Required: true}, {As: "other", Upstream: New("other", fast(ok.URL)), Path: "/"}}, nil, get("/"))
	expectError(t, rec, http.StatusServiceUnavailable, CodeCircuitOpen)
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("no Retry-After")
	}

	// invalid JSON from a required source -> 502
	invalid := jsonBackend(t, 200, `{oops`)
	rec = aggregate([]Source{{As: "user", Upstream: New("users", fast(invalid.URL)), Path: "/", Required: true}}, nil, get("/"))
	expectError(t, rec, http.StatusBadGateway, CodeError)
}

func TestAggregateFirstDecidingSourceWins(t *testing.T) {
	broken := jsonBackend(t, 500, `{}`)
	down := unreachable(t)
	// every source fails, none required: the first one decides
	rec := aggregate([]Source{
		{As: "a", Upstream: New("users", fast(down)), Path: "/"},
		{As: "b", Upstream: New("other", fast(broken.URL)), Path: "/"},
	}, nil, get("/"))
	expectError(t, rec, http.StatusServiceUnavailable, CodeUnavailable)

	// two required sources fail: the first in source order decides, not the faster one
	slowBroken := newBackend(t, func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(100 * time.Millisecond)
		w.WriteHeader(500)
	})
	ok := jsonBackend(t, 200, `{}`)
	rec = aggregate([]Source{
		{As: "ok", Upstream: New("ok", fast(ok.URL)), Path: "/"},
		{As: "a", Upstream: New("users", fast(slowBroken.URL)), Path: "/", Required: true},
		{As: "b", Upstream: New("other", fast(down)), Path: "/", Required: true},
	}, nil, get("/"))
	expectError(t, rec, http.StatusBadGateway, CodeError)
}

func TestAggregateRunsInParallel(t *testing.T) {
	slow := newBackend(t, func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	})
	u := New("slow", fast(slow.URL))
	started := time.Now()
	rec := aggregate([]Source{{As: "a", Upstream: u, Path: "/a"}, {As: "b", Upstream: u, Path: "/b"}, {As: "c", Upstream: u, Path: "/c"}}, nil, get("/"))
	elapsed := time.Since(started)
	decodeAggregate(t, rec)
	if elapsed > 450*time.Millisecond {
		t.Fatalf("3 sources of 200 ms took %s; not parallel", elapsed)
	}
}

func TestAggregateHead(t *testing.T) {
	b := jsonBackend(t, 200, `{"a":1}`)
	srv := httptest.NewServer(Aggregate([]Source{{As: "a", Upstream: New("a", fast(b.URL)), Path: "/"}}, nil))
	defer srv.Close()
	resp, err := http.Head(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.ContentLength <= 0 {
		t.Fatalf("HEAD: %d, Content-Length %d", resp.StatusCode, resp.ContentLength)
	}
	if req, _ := b.last(t); req.Method != http.MethodGet {
		t.Fatalf("source called with %s, want GET", req.Method)
	}
}

func TestAggregateClientGone(t *testing.T) {
	b := newBackend(t, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	opts := fast(b.URL)
	opts.Timeout = 5 * time.Second
	opts.Breaker.FailureThreshold = 1
	u := New("users", opts)

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	rec := aggregate([]Source{{As: "a", Upstream: u, Path: "/", Required: true}}, nil, get("/").WithContext(ctx))
	if rec.Body.Len() != 0 || u.Breaker().State() != StateClosed {
		t.Fatalf("body %q, breaker %s", rec.Body.String(), u.Breaker().State())
	}
}
