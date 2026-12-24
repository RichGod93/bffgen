// File: generate_go.go
// Purpose: Go-specific code generation for Chi, Echo, and Fiber frameworks
// Contains all logic for generating Go BFF projects

package commands

import (
	"fmt"
	"go/format"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/RichGod93/bffgen/v3/internal/scaffolding"
	"github.com/RichGod93/bffgen/v3/internal/templates"
	"github.com/RichGod93/bffgen/v3/internal/types"
	"github.com/RichGod93/bffgen/v3/internal/utils"
)

// generateGo generates code for Go projects
func generateGo() error {
	LogVerboseCommand("Starting code generation from bff.config.yaml")

	// Load generation state
	state, err := utils.LoadState()
	if err != nil {
		return fmt.Errorf("failed to load generation state: %w", err)
	}

	// Create generator with regeneration-safe capabilities
	generator := scaffolding.NewGenerator()
	generator.SetCheckMode(checkMode)
	generator.SetDryRun(dryRun)
	generator.SetVerbose(verbose)
	generator.SetBackupDir(utils.GetBackupDir())

	if checkMode {
		fmt.Println("🔍 Check mode: Analyzing what would be changed")
	} else if dryRun {
		fmt.Println("🔍 Dry run: Showing what would be changed")
	} else {
		fmt.Println("🔧 Generating Go code from bff.config.yaml")
	}
	fmt.Println()

	// Check if config file exists
	if _, err := os.Stat("bff.config.yaml"); os.IsNotExist(err) {
		fmt.Println("❌ bff.config.yaml not found in current directory")
		fmt.Println("💡 Run 'bffgen init <project-name>' first or navigate to a BFF project directory")
		return fmt.Errorf("config file not found")
	}

	// Load configuration
	config, err := utils.LoadConfig("bff.config.yaml")
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	if len(config.Services) == 0 {
		LogWarning("No services configured in bff.config.yaml")
		fmt.Println("💡 Add services using 'bffgen add-route' or 'bffgen add-template'")
		return nil
	}

	LogVerboseCommand("Found %d services to generate", len(config.Services))

	// Track routes and check for duplicates
	newRoutes := 0
	skippedRoutes := 0
	for serviceName, service := range config.Services {
		for _, endpoint := range service.Endpoints {
			routeKey := fmt.Sprintf("%s:%s:%s", serviceName, endpoint.Method, endpoint.ExposeAs)

			// Check if route already generated (unless force mode)
			if !forceMode && state.IsRouteGenerated(serviceName, endpoint.Method, endpoint.ExposeAs) {
				LogVerboseCommand("Skipping already generated route: %s", routeKey)
				skippedRoutes++
				continue
			}

			// Track the route
			state.TrackRoute(serviceName, endpoint.Method, endpoint.Path, endpoint.ExposeAs)
			newRoutes++
		}
	}

	if !forceMode && skippedRoutes > 0 {
		fmt.Printf("ℹ️  Skipped %d already generated routes (use --force to regenerate)\n", skippedRoutes)
	}

	// Render and check everything before writing anything
	modulePath := ""
	if backends, err := goBackends(config); err != nil {
		return err
	} else if len(backends) > 0 {
		if modulePath, err = goModulePath("go.mod"); err != nil {
			return err
		}
	}
	content, err := generateServerContent(config, modulePath)
	if err != nil {
		return err
	}
	write := !checkMode && !dryRun
	runtimeActions, err := ensureGoRuntimeFiles(".", false)
	if err != nil {
		return fmt.Errorf("failed to check runtime files: %w", err)
	}
	for _, f := range goRuntimeFiles {
		if conflict := runtimeConflict(runtimeActions, f.path); conflict != "" {
			return fmt.Errorf("%s is your own file (no bffgen:runtime marker), but generated routes need bffgen's; rename it and run 'bffgen generate' again", conflict)
		}
	}
	if protected := protectedGoEndpoints(config); len(protected) > 0 {
		LogWarning("Go projects do not enforce \"requiresAuth\" or \"roles\" yet; these endpoints are NOT protected:")
		for _, endpoint := range protected {
			fmt.Printf("   - %s\n", endpoint)
		}
	}

	// The routes in main.go use internal/upstream; create or upgrade it first
	if write {
		if runtimeActions, err = ensureGoRuntimeFiles(".", true); err != nil {
			return fmt.Errorf("failed to update runtime files: %w", err)
		}
	}
	printRuntimeActions(runtimeActions, write)

	// main.go is the whole server (Chi router, health check, proxy routes), between bffgen markers
	if err := generateServerMainWithScaffolding(content, generator); err != nil {
		return fmt.Errorf("failed to generate main.go: %w", err)
	}
	state.TrackGeneratedFile("main.go", "", true)
	if checkMode && runtimeChangesPending(runtimeActions) {
		return fmt.Errorf("runtime files are out of date; run 'bffgen generate'")
	}

	// Save generation state
	if !checkMode && !dryRun {
		state.ProjectType = "go"
		if err := utils.SaveState(state); err != nil {
			fmt.Printf("⚠️  Warning: Failed to save generation state: %v\n", err)
		}
	}

	if !checkMode && !dryRun {
		fmt.Println("✅ Code generation completed!")
		fmt.Printf("📁 Updated files:\n")
		fmt.Println("   - main.go (server and proxy routes)")
		fmt.Println("   - internal/upstream (bffgen runtime: timeouts, retries, circuit breaker)")
		fmt.Println("   - internal/bff (bffgen runtime: JWT auth and roles, rate limiting, request IDs)")
		if newRoutes > 0 {
			fmt.Printf("   - Added %d new routes\n", newRoutes)
		}
		if _, err := os.Stat("cmd/server/main.go"); err == nil {
			fmt.Println("ℹ️  cmd/server/main.go (from bffgen < 3.14.1) is no longer updated; the server is main.go. You can delete it.")
		}
		fmt.Println()
		fmt.Println("🚀 Run 'go mod tidy && go run .' to start your BFF server")
		fmt.Println("   Path parameters are now registered as {id}: routes such as /api/users/:id work since bffgen 3.15.")
		fmt.Println()
		fmt.Println("📮 Generate Postman collection: bffgen postman")
		fmt.Println("   This creates a ready-to-import collection for testing your BFF endpoints")
	}

	LogVerboseCommand("Code generation completed successfully")

	return nil
}

// legacyGoMainMarker identifies the placeholder main.go written by bffgen init before 3.14.1
const legacyGoMainMarker = `http.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, "BFF server is running!")
	})`

// generateServerMainWithScaffolding writes the server to main.go between bffgen markers.
// Before 3.14.1, init wrote a placeholder main.go and generate appended the routes after it, outside
// any function, which did not compile; such a file (placeholder, with or without that block) is
// replaced. A main.go without markers that is not the placeholder is the user's and is left alone.
func generateServerMainWithScaffolding(content string, generator *scaffolding.Generator) error {
	const file = "main.go"
	if existing, err := os.ReadFile(file); err == nil {
		content := string(existing)
		begin := strings.Index(content, scaffolding.DefaultMarkers().Begin)
		head := content
		if begin >= 0 {
			head = content[:begin]
		}
		switch {
		case strings.Contains(head, legacyGoMainMarker):
			if !checkMode && !dryRun {
				if err := os.WriteFile(file+".bak", existing, utils.ProjectFilePerm); err != nil {
					return err
				}
				if err := os.Remove(file); err != nil {
					return err
				}
				fmt.Println("ℹ️  Replaced the placeholder main.go from an older bffgen (copy in main.go.bak)")
			}
		case begin < 0:
			return fmt.Errorf("main.go has no bffgen markers, so bffgen will not overwrite it; move your code to another file (or rename main.go) and run generate again")
		}
	}
	return generator.GenerateFile(file, content)
}

// goRoute is one generated proxy route
type goRoute struct {
	ChiMethod string // Get, Post, ...
	Pattern   string // exposed path in Chi form, e.g. /api/users/{id}
	Method    string // backend method
	Path      string // backend path, e.g. /users/{id}
}

// goBackend is one backend of a generated Go server, with its resolved settings
type goBackend struct {
	Name, Var, EnvKey, BaseURL string
	TimeoutMs, Retries         int
	BreakerEnabled             bool
	FailureThreshold           int
	ResetTimeoutMs             int
	Routes                     []goRoute
}

// goParamName is a path parameter name usable with Chi and internal/upstream
var goParamName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// goBackends resolves and validates the backends of a Go config, in name order with endpoints
// in config order, so the same config always gives the same server. Backends without endpoints
// are left out (main.go would not use them).
func goBackends(config *types.BFFConfig) ([]goBackend, error) {
	if config == nil {
		return nil, nil
	}
	names := make([]string, 0, len(config.Services))
	for name := range config.Services {
		names = append(names, name)
	}
	sort.Strings(names)

	vars := map[string]string{}
	routes := map[string]string{}
	var backends []goBackend
	for _, name := range names {
		service := config.Services[name]
		if len(service.Endpoints) == 0 {
			continue
		}
		backend := goBackend{Name: name, EnvKey: nodeEnvKey(name), BaseURL: service.BaseURL}
		if !strings.HasPrefix(service.BaseURL, "http://") && !strings.HasPrefix(service.BaseURL, "https://") {
			return nil, fmt.Errorf("services.%s: baseUrl %q must start with http:// or https://", name, service.BaseURL)
		}
		if err := applyGoResilienceConfig(&backend, service, config.Settings); err != nil {
			return nil, fmt.Errorf("services.%s: %w", name, err)
		}

		backend.Var = goIdentifier(name)
		if other, taken := vars[backend.Var]; taken {
			return nil, fmt.Errorf("services %q and %q both become the Go variable %s; rename one", other, name, backend.Var)
		}
		vars[backend.Var] = name

		for _, endpoint := range service.Endpoints {
			method := strings.ToUpper(endpoint.Method)
			if !nodeRouteMethods[method] {
				return nil, fmt.Errorf("services.%s: endpoint %s has unsupported method %q", name, endpoint.ExposeAs, endpoint.Method)
			}
			exposeAs, path := normalizeRouteParams(endpoint.ExposeAs), normalizeRouteParams(endpoint.Path)
			if err := validateNodeRoutePaths(exposeAs, path); err != nil {
				return nil, fmt.Errorf("services.%s: %w", name, err)
			}
			for _, param := range routeParams(exposeAs) {
				if !goParamName.MatchString(param) {
					return nil, fmt.Errorf("services.%s: path parameter %q in %s must be letters, digits and _", name, param, endpoint.ExposeAs)
				}
			}
			route := goRoute{
				ChiMethod: chiMethod(method),
				Pattern:   colonParam.ReplaceAllString(exposeAs, "{$1}"),
				Method:    method,
				Path:      colonParam.ReplaceAllString(path, "{$1}"),
			}
			// Chi panics at start-up on a pattern registered twice; parameter names don't matter
			key := method + " " + colonParam.ReplaceAllString(exposeAs, ":")
			if other, taken := routes[key]; taken {
				return nil, fmt.Errorf("%s %s is defined twice (services %s and %s)", method, endpoint.ExposeAs, other, name)
			}
			routes[key] = name
			backend.Routes = append(backend.Routes, route)
		}
		backends = append(backends, backend)
	}
	return backends, nil
}

// applyGoResilienceConfig reads timeout, retries and circuitBreaker of a service the same way as
// for bffgen.config.json; settings.timeout and settings.retries are the defaults of services
// that don't set their own.
func applyGoResilienceConfig(backend *goBackend, service types.Service, settings types.Settings) error {
	// as the JSON config would hold them: numbers are float64
	jsonValue := func(v interface{}) interface{} {
		if n, ok := v.(int); ok {
			return float64(n)
		}
		return v
	}
	raw := map[string]interface{}{}
	if service.Timeout != nil {
		raw["timeout"] = jsonValue(service.Timeout)
	} else if settings.Timeout != "" {
		raw["timeout"] = settings.Timeout
	}
	if service.Retries != nil {
		raw["retries"] = float64(*service.Retries)
	} else if settings.Retries != nil {
		raw["retries"] = float64(*settings.Retries)
	}
	if cb := service.CircuitBreaker; cb != nil {
		breaker := map[string]interface{}{}
		if cb.Enabled != nil {
			breaker["enabled"] = *cb.Enabled
		}
		if cb.FailureThreshold != nil {
			breaker["failureThreshold"] = float64(*cb.FailureThreshold)
		}
		if cb.ResetTimeout != nil {
			breaker["resetTimeout"] = jsonValue(cb.ResetTimeout)
		}
		raw["circuitBreaker"] = breaker
	}

	var r templates.RouteTemplateData
	if err := applyResilienceConfig(&r, raw); err != nil {
		return err
	}
	backend.TimeoutMs, backend.Retries = r.Timeout, r.Retries
	backend.BreakerEnabled, backend.FailureThreshold, backend.ResetTimeoutMs = r.BreakerEnabled, r.FailureThreshold, r.ResetTimeout
	return nil
}

// goIdentifier returns the Go variable for a backend, e.g. user-service -> userServiceBackend
func goIdentifier(serviceName string) string {
	id := nodeIdentifier(serviceName)
	if id == "" || id[0] >= '0' && id[0] <= '9' {
		id = "b" + id
	}
	return id + "Backend"
}

// goDuration renders milliseconds as a Go duration expression
func goDuration(ms int) string {
	if ms%1000 == 0 {
		return fmt.Sprintf("%d * time.Second", ms/1000)
	}
	return fmt.Sprintf("%d * time.Millisecond", ms)
}

// goModulePath returns the module path declared in a go.mod file
func goModulePath(goModFile string) (string, error) {
	data, err := os.ReadFile(goModFile)
	if err != nil {
		return "", fmt.Errorf("%s is needed to import internal/upstream: %w", goModFile, err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "module" {
			return strings.Trim(fields[1], `"`), nil
		}
	}
	return "", fmt.Errorf("%s has no module line", goModFile)
}

// protectedGoEndpoints lists the endpoints with requiresAuth or roles, which Go projects do not
// enforce yet
func protectedGoEndpoints(config *types.BFFConfig) []string {
	var list []string
	for name, service := range config.Services {
		for _, endpoint := range service.Endpoints {
			if endpoint.RequiresAuth || len(endpoint.Roles) > 0 {
				list = append(list, fmt.Sprintf("%s %s (%s)", strings.ToUpper(endpoint.Method), endpoint.ExposeAs, name))
			}
		}
	}
	sort.Strings(list)
	return list
}

// generateServerContent renders main.go: a Chi server with a health check and one proxy route per
// endpoint, each backend served by internal/upstream (imported from modulePath). The output is
// gofmt-formatted and depends only on the config.
func generateServerContent(config *types.BFFConfig, modulePath string) (string, error) {
	backends, err := goBackends(config)
	if err != nil {
		return "", err
	}
	port := 8080
	if config != nil && config.Settings.Port > 0 {
		port = config.Settings.Port
	}

	var b strings.Builder
	b.WriteString(`package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
`)
	if len(backends) > 0 {
		fmt.Fprintf(&b, "\n\t%q\n", modulePath+"/internal/upstream")
	}
	b.WriteString(`)

func main() {
	r := chi.NewRouter()

	// Middleware
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.GetHead) // HEAD requests are answered by the GET routes
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"*"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"*"},
		ExposedHeaders:   []string{"Link"},
		AllowCredentials: false,
		MaxAge:           300,
	}))

	// Health check endpoint
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, "BFF server is running!")
	})
`)
	if len(backends) > 0 {
		b.WriteString(`
	// Backends, from bff.config.yaml. Each can be overridden with environment variables
	// (<NAME>_URL, <NAME>_TIMEOUT, <NAME>_RETRIES, ...; see internal/upstream/upstream.go).
	param := upstream.PathParam(chi.URLParam)

`)
	}
	for _, backend := range backends {
		fmt.Fprintf(&b, "\t%s := upstream.New(%q, upstream.Options{\n", backend.Var, backend.Name)
		fmt.Fprintf(&b, "\t\tEnvKey: %q,\n", backend.EnvKey)
		fmt.Fprintf(&b, "\t\tBaseURL: %q,\n", backend.BaseURL)
		fmt.Fprintf(&b, "\t\tTimeout: %s,\n", goDuration(backend.TimeoutMs))
		fmt.Fprintf(&b, "\t\tRetries: %d,\n", backend.Retries)
		fmt.Fprintf(&b, "\t\tBreaker: upstream.BreakerOptions{Enabled: %t, FailureThreshold: %d, ResetTimeout: %s},\n",
			backend.BreakerEnabled, backend.FailureThreshold, goDuration(backend.ResetTimeoutMs))
		b.WriteString("\t})\n")
		for _, route := range backend.Routes {
			fmt.Fprintf(&b, "\tr.%s(%q, %s.Proxy(%q, %q, param))\n", route.ChiMethod, route.Pattern, backend.Var, route.Method, route.Path)
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, `
	port := os.Getenv("PORT")
	if port == "" {
		port = "%d"
	}
	server := &http.Server{
		Addr:              ":" + port,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
		// no WriteTimeout: backend calls are bounded by their own timeouts and retries
	}
	fmt.Printf("🚀 BFF server starting on :%%s\n", port)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
`, port)

	formatted, err := format.Source([]byte(b.String()))
	if err != nil {
		return "", fmt.Errorf("generated main.go does not parse (bffgen bug): %w", err)
	}
	return string(formatted), nil
}

// chiMethod converts HTTP method to Chi router method name
func chiMethod(method string) string {
	switch strings.ToUpper(method) {
	case "GET":
		return "Get"
	case "POST":
		return "Post"
	case "PUT":
		return "Put"
	case "DELETE":
		return "Delete"
	case "PATCH":
		return "Patch"
	case "HEAD":
		return "Head"
	case "OPTIONS":
		return "Options"
	default:
		return "Get" // Default to Get for unknown methods
	}
}
