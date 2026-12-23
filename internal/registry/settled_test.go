package registry

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

func daysAgo(d int) time.Time { return now.Add(-time.Duration(d) * 24 * time.Hour) }

func TestPickSettled(t *testing.T) {
	week := 7 * 24 * time.Hour
	tests := []struct {
		name     string
		releases []release
		latest   string
		minAge   time.Duration
		want     string
	}{
		{"latest old enough", []release{{"1.0.0", daysAgo(30), false}, {"1.1.0", daysAgo(10), false}}, "1.1.0", week, "1.1.0"},
		{"latest too new: previous one", []release{{"1.0.0", daysAgo(30), false}, {"1.1.0", daysAgo(2), false}}, "1.1.0", week, "1.0.0"},
		{"exactly the minimum age counts", []release{{"2.0.0", daysAgo(7), false}}, "2.0.0", week, "2.0.0"},
		{"pre-releases never", []release{{"1.0.0", daysAgo(30), false}, {"2.0.0-beta.1", daysAgo(20), false}, {"2.0.0rc1", daysAgo(20), false}}, "1.0.0", week, "1.0.0"},
		{"deprecated or yanked skipped", []release{{"1.0.0", daysAgo(30), false}, {"1.0.1", daysAgo(20), true}}, "1.0.1", week, "1.0.0"},
		{"not above latest (next major tagged separately)", []release{{"4.2.0", daysAgo(30), false}, {"5.0.0", daysAgo(20), false}}, "4.2.0", week, "4.2.0"},
		{"backport after a newer major: highest version wins", []release{{"5.1.0", daysAgo(40), false}, {"4.21.3", daysAgo(10), false}}, "5.1.0", week, "5.1.0"},
		{"numeric, not text, order", []release{{"1.9.0", daysAgo(30), false}, {"1.10.0", daysAgo(30), false}}, "1.10.0", week, "1.10.0"},
		{"min age 0 = newest stable", []release{{"1.0.0", daysAgo(30), false}, {"1.1.0", now, false}}, "1.1.0", 0, "1.1.0"},
		{"two-part versions (PyPI)", []release{{"2024.1", daysAgo(30), false}, {"2024.10", daysAgo(9), false}}, "2024.10", week, "2024.10"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := pickSettled(tt.releases, tt.latest, tt.minAge, now)
			if err != nil || got != tt.want {
				t.Fatalf("pickSettled = %q, %v; want %q", got, err, tt.want)
			}
		})
	}

	if _, err := pickSettled([]release{{"1.0.0", daysAgo(1), false}}, "1.0.0", week, now); err == nil {
		t.Fatal("no release old enough: want an error")
	}
}

func TestNPMGetSettledVersion(t *testing.T) {
	ts := func(d int) string {
		return time.Now().Add(-time.Duration(d) * 24 * time.Hour).UTC().Format(time.RFC3339)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/@scope/pkg" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"dist-tags":{"latest":"3.1.0"},
		  "time":{"created":%q,"3.0.0":%q,"3.0.1":%q,"3.1.0":%q},
		  "versions":{"3.0.0":{},"3.0.1":{"deprecated":"broken build"},"3.1.0":{}}}`, ts(90), ts(60), ts(20), ts(1))
	}))
	defer srv.Close()

	c := NewNPMClient()
	c.baseURL = srv.URL
	got, err := c.GetSettledVersion("@scope/pkg", DefaultMinAge)
	if err != nil || got != "3.0.0" {
		t.Fatalf("GetSettledVersion = %q, %v; want 3.0.0 (3.1.0 too new, 3.0.1 deprecated)", got, err)
	}
	if got, err = c.GetSettledVersion("@scope/pkg", 0); err != nil || got != "3.1.0" {
		t.Fatalf("min age 0: GetSettledVersion = %q, %v; want 3.1.0", got, err)
	}
}

func TestPyPIGetSettledVersionWithRange(t *testing.T) {
	ts := func(d int) string {
		return time.Now().Add(-time.Duration(d) * 24 * time.Hour).UTC().Format(time.RFC3339)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"info":{"name":"fastapi","version":"0.116.0"},"releases":{
		  "0.115.6":[{"upload_time_iso_8601":%q,"yanked":false}],
		  "0.115.7":[{"upload_time_iso_8601":%q,"yanked":true}],
		  "0.116.0rc1":[{"upload_time_iso_8601":%q,"yanked":false}],
		  "0.116.0":[{"upload_time_iso_8601":%q,"yanked":false}],
		  "0.117.0":[]}}`, ts(40), ts(30), ts(25), ts(3))
	}))
	defer srv.Close()

	c := NewPyPIClient()
	c.baseURL = srv.URL
	got, err := c.GetSettledVersionWithRange("fastapi", DefaultMinAge)
	if err != nil || got != ">=0.115.6,<1.0.0" {
		t.Fatalf("GetSettledVersionWithRange = %q, %v; want >=0.115.6,<1.0.0", got, err)
	}
}

func TestCacheScopedPackage(t *testing.T) {
	c := &VersionCache{cacheDir: t.TempDir(), ttl: time.Hour}
	if err := c.Set("nodejs-fastify", "@fastify/cors", "11.4.3"); err != nil {
		t.Fatalf("Set scoped package: %v", err)
	}
	if v, ok := c.Get("nodejs-fastify", "@fastify/cors"); !ok || v != "11.4.3" {
		t.Fatalf("Get scoped package = %q, %v; want 11.4.3, true", v, ok)
	}
}
