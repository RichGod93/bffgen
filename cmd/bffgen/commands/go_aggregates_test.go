package commands

import (
	"os"
	"strings"
	"testing"

	"github.com/RichGod93/bffgen/v3/internal/types"
	"github.com/RichGod93/bffgen/v3/internal/utils"
)

// goAggregateConfig is goTestConfig with aggregates; "unused" has no endpoints and is used only
// by an aggregate
func goAggregateConfig() *types.BFFConfig {
	config := goTestConfig()
	config.Aggregates = []types.Aggregate{
		{Name: "dashboard", ExposeAs: "/api/dashboard/{id}", RequiresAuth: true, Sources: []types.AggregateSource{
			{Backend: "users", Path: "/users/:id", As: "user", Required: true},
			{Backend: "order-service", Path: "/orders?userId={id}", As: "orders"},
			{Backend: "unused", Path: "/stock"},
		}},
		{ExposeAs: "/api/admin/summary", Roles: []string{"admin", "admin"}, Sources: []types.AggregateSource{
			{Backend: "users", Path: "/users", As: "users"},
		}},
	}
	return config
}

func TestGenerateServerContent_Aggregates(t *testing.T) {
	got, err := generateServerContent(goAggregateConfig(), "m")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		// a backend used only by aggregates gets its upstream
		"unusedBackend := upstream.New(\"unused\", upstream.Options{",
		// in config order, after the endpoint routes, inside the rate-limited group; paths in
		// Chi form, "as" defaulting to the backend name, roles deduplicated
		"\t\t// GET /api/dashboard/{id} (dashboard)\n" +
			"\t\tr.With(auth.Require()).Get(\"/api/dashboard/{id}\", upstream.Aggregate([]upstream.Source{\n" +
			"\t\t\t{As: \"user\", Upstream: usersBackend, Path: \"/users/{id}\", Required: true},\n" +
			"\t\t\t{As: \"orders\", Upstream: orderServiceBackend, Path: \"/orders?userId={id}\"},\n" +
			"\t\t\t{As: \"unused\", Upstream: unusedBackend, Path: \"/stock\"},\n" +
			"\t\t}, param))\n\n" +
			"\t\t// GET /api/admin/summary\n" +
			"\t\tr.With(auth.Require(\"admin\")).Get(\"/api/admin/summary\", upstream.Aggregate([]upstream.Source{\n" +
			"\t\t\t{As: \"users\", Upstream: usersBackend, Path: \"/users\"},\n" +
			"\t\t}, param))\n\t})\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("main.go is missing:\n%s\n--- got:\n%s", want, got)
		}
	}
	if strings.Index(got, "upstream.Aggregate") < strings.Index(got, ".Proxy(") {
		t.Error("aggregates must come after the endpoint routes")
	}
	for range 10 {
		if again, _ := generateServerContent(goAggregateConfig(), "m"); again != got {
			t.Fatal("output differs between runs")
		}
	}
}

func TestGenerateServerContent_AggregateOnly(t *testing.T) {
	// no endpoints at all: the aggregate alone brings in the runtime and auth
	config := &types.BFFConfig{
		Services: map[string]types.Service{"users": {BaseURL: "http://localhost:4001"}},
		Aggregates: []types.Aggregate{{ExposeAs: "/api/me", RequiresAuth: true, Sources: []types.AggregateSource{
			{Backend: "users", Path: "/me"},
		}}},
	}
	got, err := generateServerContent(config, "m")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"m/internal/upstream"`, "bff.NewAuth()", "usersBackend := upstream.New(", `r.With(auth.Require()).Get("/api/me"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q:\n%s", want, got)
		}
	}
}

func TestGoAggregates_Errors(t *testing.T) {
	src := func(backend, path, as string) types.AggregateSource {
		return types.AggregateSource{Backend: backend, Path: path, As: as}
	}
	for name, tc := range map[string]struct {
		aggregate types.Aggregate
		want      string
	}{
		"unknown backend":     {types.Aggregate{ExposeAs: "/a", Sources: []types.AggregateSource{src("nope", "/x", "")}}, `backend "nope" is not configured`},
		"no sources":          {types.Aggregate{ExposeAs: "/a"}, `"sources" must be a non-empty list`},
		"no exposeAs":         {types.Aggregate{Sources: []types.AggregateSource{src("users", "/x", "")}}, `"exposeAs" is required`},
		"as twice":            {types.Aggregate{ExposeAs: "/a", Sources: []types.AggregateSource{src("users", "/x", "k"), src("users", "/y", "k")}}, `"as" "k" is used twice`},
		"undefined parameter": {types.Aggregate{ExposeAs: "/a", Sources: []types.AggregateSource{src("users", "/x/:id", "")}}, "uses :id, which exposeAs /a does not define"},
		"not GET":             {types.Aggregate{ExposeAs: "/a", Method: "POST", Sources: []types.AggregateSource{src("users", "/x", "")}}, "aggregates are GET routes"},
		"clashes with a GET endpoint": {types.Aggregate{ExposeAs: "/api/users/{userId}", Sources: []types.AggregateSource{src("users", "/x", "")}},
			"GET /api/users/:userId is already defined by the users endpoint GET /api/users/:id"},
		"bad role":           {types.Aggregate{ExposeAs: "/a", Roles: []string{"a b"}, Sources: []types.AggregateSource{src("users", "/x", "")}}, `"roles" must contain non-empty role names`},
		"not a Go parameter": {types.Aggregate{ExposeAs: "/a/:a$b", Sources: []types.AggregateSource{src("users", "/x", "")}}, `path parameter "a$b" must be letters, digits and _`},
		"bad source path":    {types.Aggregate{ExposeAs: "/a", Sources: []types.AggregateSource{src("users", "x", "")}}, "must start with /"},
	} {
		t.Run(name, func(t *testing.T) {
			config := goTestConfig()
			config.Aggregates = []types.Aggregate{tc.aggregate}
			_, err := generateServerContent(config, "m")
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.HasPrefix(err.Error(), "aggregates: ") {
				t.Fatalf("error %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestConvertGoConfig_AggregatesRoundTrip(t *testing.T) {
	t.Chdir(t.TempDir())
	yaml := `services:
  users:
    baseUrl: http://localhost:4001/api
    endpoints:
      - { name: getUser, path: /users/:id, method: GET, exposeAs: /api/users/:id }
  orders:
    baseUrl: http://localhost:4002/api
aggregates:
  - name: dashboard
    exposeAs: /api/dashboard/{id}
    requiresAuth: true
    roles: [user]
    sources:
      - { backend: users, path: "/users/{id}", as: user, required: true }
      - { backend: orders, path: "/orders?userId=:id" }
settings:
  port: 8080
`
	if err := os.WriteFile("bff.config.yaml", []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := utils.LoadConfig("bff.config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := utils.ConvertYAMLToJSON(""); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("bffgen.config.json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"aggregates"`) || !strings.Contains(string(data), `"/orders?userId=:id"`) {
		t.Fatalf("bffgen.config.json without the aggregates:\n%s", data)
	}
	if err := os.Remove("bff.config.yaml"); err != nil {
		t.Fatal(err)
	}
	if err := utils.ConvertJSONToYAML(""); err != nil {
		t.Fatal(err)
	}
	after, err := utils.LoadConfig("bff.config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Aggregates) != 1 {
		t.Fatalf("aggregates after the round trip: %+v", after.Aggregates)
	}
	a, b := before.Aggregates[0], after.Aggregates[0]
	if a.Name != b.Name || a.ExposeAs != b.ExposeAs || a.RequiresAuth != b.RequiresAuth || strings.Join(a.Roles, ",") != strings.Join(b.Roles, ",") || len(b.Sources) != 2 {
		t.Fatalf("aggregate changed:\n%+v\n%+v", a, b)
	}
	for i := range a.Sources {
		if a.Sources[i] != b.Sources[i] {
			t.Fatalf("source %d changed: %+v -> %+v", i, a.Sources[i], b.Sources[i])
		}
	}
	// the converted config still generates
	if _, err := generateServerContent(after, "m"); err != nil {
		t.Fatal(err)
	}
}
