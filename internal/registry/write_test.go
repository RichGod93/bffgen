package registry

import (
	"strings"
	"testing"
	"time"
)

func TestPlanExact(t *testing.T) {
	cases := []struct {
		current, settled, next string
		major, ok              bool
	}{
		{"5.1.0", "5.3.2", "5.3.2", false, true},
		{"5.3.2", "5.3.2", "", false, false},
		{"5.4.0", "5.3.2", "", false, false}, // pinned newer than the settled release: no downgrade
		{"5.3.2", "6.0.1", "6.0.1", true, true},
		{"0.15.1", "0.15.4", "0.15.4", false, true},
		{"0.15.1", "0.16.0", "0.16.0", true, true}, // 0.x minor may break
		{"^5.0.0", "5.3.2", "", false, false},
	}
	for _, c := range cases {
		next, major, ok := PlanExact(c.current, c.settled)
		if next != c.next || major != c.major || ok != c.ok {
			t.Errorf("PlanExact(%q, %q) = %q, %v, %v; want %q, %v, %v", c.current, c.settled, next, major, ok, c.next, c.major, c.ok)
		}
	}
}

func TestPlanRange(t *testing.T) {
	cases := []struct {
		current, settled, next string
		major, ok              bool
	}{
		{">=0.150.0,<1.0.0", "0.155.2", ">=0.155.2,<1.0.0", false, true},
		{">=0.28.0,<0.29.0", "0.28.1", ">=0.28.1,<0.29.0", false, true}, // tight range stays tight
		{">=0.28.0,<0.29.0", "0.29.0", ">=0.29.0,<0.30.0", true, true},
		{">=2.12.0,<3.0.0", "3.1.0", ">=3.1.0,<4.0.0", true, true},
		{">=2.12.0,<3.0.0", "2.12.0", "", false, false},
		{">=3.10", "3.12.1", ">=3.12.1", false, true},
		{"==1.0.0", "1.2.0", "", false, false},
	}
	for _, c := range cases {
		next, major, ok := PlanRange(c.current, c.settled)
		if next != c.next || major != c.major || ok != c.ok {
			t.Errorf("PlanRange(%q, %q) = %q, %v, %v; want %q, %v, %v", c.current, c.settled, next, major, ok, c.next, c.major, c.ok)
		}
	}
}

const sampleManifest = `# header comment
metadata:
  version: "3.14.0"
  last_updated: "2026-01-01T00:00:00Z"

nodejs-express:
  # Core framework
  express: "5.3.0"
  "@eslint/js": "10.0.1"  # trailing comment

nodejs-fastify:
  "@eslint/js": "10.0.1"

python-fastapi:
  httpx: ">=0.28.0,<0.29.0"
`

func TestApplyChanges(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	out, err := ApplyChanges([]byte(sampleManifest), []Change{
		{Runtime: "nodejs-express", Key: "@eslint/js", Old: "10.0.1", New: "10.1.0"},
		{Runtime: "python-fastapi", Key: "httpx", Old: ">=0.28.0,<0.29.0", New: ">=0.28.1,<0.29.0"},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer(
		`  "@eslint/js": "10.0.1"  # trailing comment`, `  "@eslint/js": "10.1.0"  # trailing comment`,
		`httpx: ">=0.28.0,<0.29.0"`, `httpx: ">=0.28.1,<0.29.0"`,
		`last_updated: "2026-01-01T00:00:00Z"`, `last_updated: "2026-12-24T10:00:00Z"`,
	).Replace(sampleManifest)
	if string(out) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
	if !strings.Contains(string(out), "nodejs-fastify:\n  \"@eslint/js\": \"10.0.1\"") {
		t.Error("the same package in another section must not change")
	}
}

func TestApplyChangesRejectsStaleOrMissing(t *testing.T) {
	now := time.Now()
	if _, err := ApplyChanges([]byte(sampleManifest), []Change{{Runtime: "nodejs-express", Key: "express", Old: "5.2.0", New: "5.3.1"}}, now); err == nil {
		t.Error("an old value that does not match the file must fail")
	}
	if _, err := ApplyChanges([]byte(sampleManifest), []Change{{Runtime: "nodejs-express", Key: "cors", Old: "2.8.5", New: "2.8.6"}}, now); err == nil {
		t.Error("a package that is not in the section must fail")
	}
}

func TestApplyChangesOnRealManifest(t *testing.T) {
	data, err := manifestFS.ReadFile("versions.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m, err := LoadManifest()
	if err != nil {
		t.Fatal(err)
	}
	// every entry of every section can be found by the line rewriter
	var changes []Change
	for rt, versions := range m.Runtimes {
		for k, v := range versions {
			changes = append(changes, Change{Runtime: rt, Key: k, Old: v, New: v})
		}
	}
	out, err := ApplyChanges(data, changes, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(out), "\n") != strings.Count(string(data), "\n") {
		t.Error("line count changed")
	}
}
