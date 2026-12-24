package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RichGod93/bffgen/v3/internal/types"
	"github.com/RichGod93/bffgen/v3/internal/utils"
)

func intRef(n int) *int    { return &n }
func boolRef(b bool) *bool { return &b }

func goTestConfig() *types.BFFConfig {
	return &types.BFFConfig{
		Services: map[string]types.Service{
			"users": {
				BaseURL: "http://localhost:4001/api",
				Timeout: "2s",
				Retries: intRef(1),
				CircuitBreaker: &types.CircuitBreaker{
					FailureThreshold: intRef(3), ResetTimeout: 5000,
				},
				Endpoints: []types.Endpoint{
					{Path: "/users/:id", Method: "get", ExposeAs: "/api/users/:id"},
					{Path: "/users", Method: "POST", ExposeAs: "/api/users"},
					{Path: "/users/{userId}/orders/{orderId}", Method: "DELETE", ExposeAs: "/api/users/{userId}/orders/{orderId}"},
				},
			},
			"order-service": {
				BaseURL:        "https://orders.internal",
				CircuitBreaker: &types.CircuitBreaker{Enabled: boolRef(false)},
				Endpoints:      []types.Endpoint{{Path: "/orders", Method: "GET", ExposeAs: "/api/orders"}},
			},
			"unused": {BaseURL: "http://localhost:4009"},
		},
		Settings: types.Settings{Port: 9090, Timeout: "1500ms", Retries: intRef(0)},
	}
}

func TestGenerateServerContent_Routes(t *testing.T) {
	got, err := generateServerContent(goTestConfig(), "example.com/shop-bff")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"example.com/shop-bff/internal/upstream"`,
		`r.Use(middleware.GetHead)`,
		// backends in name order, settings resolved: service values, then settings, then defaults
		"orderServiceBackend := upstream.New(\"order-service\", upstream.Options{\n\t\tEnvKey:  \"ORDER_SERVICE\",\n\t\tBaseURL: \"https://orders.internal\",\n\t\tTimeout: 1500 * time.Millisecond,\n\t\tRetries: 0,\n\t\tBreaker: upstream.BreakerOptions{Enabled: false, FailureThreshold: 5, ResetTimeout: 30 * time.Second},",
		"usersBackend := upstream.New(\"users\", upstream.Options{\n\t\tEnvKey:  \"USERS\",\n\t\tBaseURL: \"http://localhost:4001/api\",\n\t\tTimeout: 2 * time.Second,\n\t\tRetries: 1,\n\t\tBreaker: upstream.BreakerOptions{Enabled: true, FailureThreshold: 3, ResetTimeout: 5 * time.Second},",
		// :id and {id} both registered in Chi's form; endpoints in config order
		"\tr.Get(\"/api/users/{id}\", usersBackend.Proxy(\"GET\", \"/users/{id}\", chi.URLParam))\n" +
			"\tr.Post(\"/api/users\", usersBackend.Proxy(\"POST\", \"/users\", chi.URLParam))\n" +
			"\tr.Delete(\"/api/users/{userId}/orders/{orderId}\", usersBackend.Proxy(\"DELETE\", \"/users/{userId}/orders/{orderId}\", chi.URLParam))\n",
		`port = "9090"`,
		`ReadHeaderTimeout: 10 * time.Second,`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("main.go is missing:\n%s\n--- got:\n%s", want, got)
		}
	}
	if strings.Contains(got, "unused") || strings.Contains(got, "httputil") || strings.Contains(got, ":id") {
		t.Errorf("unexpected content:\n%s", got)
	}
	if strings.Index(got, "orderServiceBackend :=") > strings.Index(got, "usersBackend :=") {
		t.Error("backends not in name order")
	}
}

func TestGenerateServerContent_Deterministic(t *testing.T) {
	first, err := generateServerContent(goTestConfig(), "m")
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		if again, _ := generateServerContent(goTestConfig(), "m"); again != first {
			t.Fatal("output differs between runs")
		}
	}
}

func TestGenerateServerContent_NoBackends(t *testing.T) {
	got, err := generateServerContent(&types.BFFConfig{}, "m")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "internal/upstream") || !strings.Contains(got, `port = "8080"`) {
		t.Errorf("empty config:\n%s", got)
	}
}

func TestGenerateServerContent_Defaults(t *testing.T) {
	config := &types.BFFConfig{Services: map[string]types.Service{
		"users": {BaseURL: "http://localhost:4001", Endpoints: []types.Endpoint{{Path: "/u", Method: "GET", ExposeAs: "/u"}}},
	}}
	got, err := generateServerContent(config, "m")
	if err != nil {
		t.Fatal(err)
	}
	want := "Timeout: 10 * time.Second,\n\t\tRetries: 2,\n\t\tBreaker: upstream.BreakerOptions{Enabled: true, FailureThreshold: 5, ResetTimeout: 30 * time.Second},"
	if !strings.Contains(got, want) {
		t.Errorf("defaults: want\n%s\n--- got:\n%s", want, got)
	}
}

func TestGoBackends_Errors(t *testing.T) {
	endpoint := func(method, path, exposeAs string) []types.Endpoint {
		return []types.Endpoint{{Method: method, Path: path, ExposeAs: exposeAs}}
	}
	tests := map[string]struct {
		services map[string]types.Service
		want     string
	}{
		"method":        {map[string]types.Service{"a": {BaseURL: "http://x", Endpoints: endpoint("FETCH", "/a", "/a")}}, "unsupported method"},
		"missing param": {map[string]types.Service{"a": {BaseURL: "http://x", Endpoints: endpoint("GET", "/a/:id", "/a")}}, "does not define"},
		"quote":         {map[string]types.Service{"a": {BaseURL: "http://x", Endpoints: endpoint("GET", "/a", `/a"b`)}}, "URL path characters"},
		"param name":    {map[string]types.Service{"a": {BaseURL: "http://x", Endpoints: endpoint("GET", "/a/:$id", "/a/:$id")}}, "letters, digits and _"},
		"base url":      {map[string]types.Service{"a": {BaseURL: "localhost:4000", Endpoints: endpoint("GET", "/a", "/a")}}, "http:// or https://"},
		"timeout":       {map[string]types.Service{"a": {BaseURL: "http://x", Timeout: "soon", Endpoints: endpoint("GET", "/a", "/a")}}, "timeout"},
		"duplicate": {map[string]types.Service{
			"a": {BaseURL: "http://x", Endpoints: endpoint("GET", "/a/:id", "/api/:id")},
			"b": {BaseURL: "http://y", Endpoints: endpoint("GET", "/b/:key", "/api/{key}")},
		}, "defined twice"},
		"variable": {map[string]types.Service{
			"user-service": {BaseURL: "http://x", Endpoints: endpoint("GET", "/a", "/a")},
			"user_service": {BaseURL: "http://y", Endpoints: endpoint("GET", "/b", "/b")},
		}, "both become the Go variable"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := goBackends(&types.BFFConfig{Services: tt.services})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %v, want %q", err, tt.want)
			}
		})
	}
}

func TestGoIdentifier(t *testing.T) {
	for in, want := range map[string]string{"users": "usersBackend", "user-service": "userServiceBackend", "2fa": "service2faBackend"} {
		if got := goIdentifier(in); got != want {
			t.Errorf("goIdentifier(%q) = %q, want %q", in, got, want)
		}
	}
}

const goGenerateConfig = `services:
  users:
    baseUrl: http://localhost:4001/api
    timeout: 2000
    endpoints:
      - name: getUser
        path: /users/:id
        method: GET
        exposeAs: /api/users/:id
      - name: deleteUser
        path: /users/:id
        method: DELETE
        exposeAs: /api/users/:id
        roles: [admin]
settings:
  port: 8080
  timeout: 30s
`

func TestGenerateGo_RuntimeAndMain(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for name, content := range map[string]string{
		"go.mod":          "module example.com/shop-bff\n\ngo 1.25.0\n",
		"bff.config.yaml": goGenerateConfig,
	} {
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := generateGo(); err != nil {
		t.Fatal(err)
	}
	for _, f := range goRuntimeFiles {
		data, err := os.ReadFile(f.path)
		if err != nil || runtimeVersionOf(data) != f.version {
			t.Fatalf("%s: %v, version %d", f.path, err, runtimeVersionOf(data))
		}
	}
	main, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"example.com/shop-bff/internal/upstream"`, `r.Delete("/api/users/{id}"`, "Timeout: 2 * time.Second"} {
		if !strings.Contains(string(main), want) {
			t.Errorf("main.go is missing %s", want)
		}
	}

	// generating again changes nothing; the check mode agrees
	if err := generateGo(); err != nil {
		t.Fatal(err)
	}
	again, _ := os.ReadFile("main.go")
	if string(again) != string(main) {
		t.Error("main.go changed on the second run")
	}
	checkMode = true
	err = generateGo()
	checkMode = false
	if err != nil {
		t.Fatalf("check after generate: %v", err)
	}

	// a runtime file of the user's (no marker) is never overwritten
	runtime := filepath.Join("internal", "upstream", "upstream.go")
	if err := os.WriteFile(runtime, []byte("package upstream // mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := generateGo(); err == nil || !strings.Contains(err.Error(), "your own file") {
		t.Fatalf("conflict: %v", err)
	}
	if data, _ := os.ReadFile(runtime); string(data) != "package upstream // mine\n" {
		t.Error("user's file was overwritten")
	}
}

func TestGenerateGo_NeedsGoMod(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("bff.config.yaml", []byte(goGenerateConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := generateGo(); err == nil || !strings.Contains(err.Error(), "go.mod") {
		t.Fatalf("want a go.mod error, got %v", err)
	}
	if _, err := os.Stat("main.go"); err == nil {
		t.Error("main.go written despite the error")
	}
}

func TestConvertGoConfig_RoundTrip(t *testing.T) {
	t.Chdir(t.TempDir())
	yaml := `services:
  users:
    baseUrl: http://localhost:4001/api
    timeout: 2s
    retries: 1
    circuitBreaker:
      enabled: false
      failureThreshold: 3
      resetTimeout: 5000
    endpoints:
      - name: deleteUser
        path: /users/:id
        method: DELETE
        exposeAs: /api/users/:id
        roles: [admin]
settings:
  port: 8080
  timeout: 30s
`
	if err := os.WriteFile("bff.config.yaml", []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := utils.ConvertYAMLToJSON(""); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove("bff.config.yaml"); err != nil {
		t.Fatal(err)
	}
	if err := utils.ConvertJSONToYAML(""); err != nil {
		t.Fatal(err)
	}
	config, err := utils.LoadConfig("bff.config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	users := config.Services["users"]
	cb := users.CircuitBreaker
	if users.Timeout != "2s" || users.Retries == nil || *users.Retries != 1 || cb == nil ||
		cb.Enabled == nil || *cb.Enabled || cb.FailureThreshold == nil || *cb.FailureThreshold != 3 || cb.ResetTimeout != 5000 {
		t.Fatalf("resilience settings lost: %+v %+v", users, cb)
	}
	ep := users.Endpoints[0]
	if !ep.RequiresAuth || len(ep.Roles) != 1 || ep.Roles[0] != "admin" {
		t.Fatalf("endpoint auth lost: %+v", ep)
	}
}
