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
	"strconv"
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
		fmt.Println("   - main.go (server, proxy and aggregate routes)")
		fmt.Println("   - internal/upstream (bffgen runtime: timeouts, retries, circuit breaker, aggregates)")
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
	ChiMethod string   // Get, Post, ...
	Pattern   string   // exposed path in Chi form, e.g. /api/users/{id}
	Method    string   // backend method
	Path      string   // backend path, e.g. /users/{id}
	Auth      bool     // requiresAuth, or roles given
	Roles     []string // any one of them is required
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
// that no aggregate uses are left out (main.go would not use them).
func goBackends(config *types.BFFConfig) ([]goBackend, error) {
	if config == nil {
		return nil, nil
	}
	names := make([]string, 0, len(config.Services))
	for name := range config.Services {
		names = append(names, name)
	}
	sort.Strings(names)

	usedByAggregates := map[string]bool{}
	for _, aggregate := range config.Aggregates {
		for _, source := range aggregate.Sources {
			usedByAggregates[source.Backend] = true
		}
	}

	vars := map[string]string{}
	routes := map[string]string{}
	var backends []goBackend
	for _, name := range names {
		service := config.Services[name]
		if len(service.Endpoints) == 0 && !usedByAggregates[name] {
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
			roles, err := goEndpointRoles(endpoint.Roles)
			if err != nil {
				return nil, fmt.Errorf("services.%s: endpoint %s: %w", name, endpoint.ExposeAs, err)
			}
			route := goRoute{
				ChiMethod: chiMethod(method),
				Pattern:   colonParam.ReplaceAllString(exposeAs, "{$1}"),
				Method:    method,
				Path:      colonParam.ReplaceAllString(path, "{$1}"),
				Auth:      endpoint.RequiresAuth || len(roles) > 0,
				Roles:     roles,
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

// goEndpointRoles checks an endpoint's roles as for bffgen.config.json: role names that are not
// empty and have no whitespace or commas (a roles claim may be one space/comma-separated string).
// Duplicates are dropped; order is kept.
func goEndpointRoles(list []string) ([]string, error) {
	var roles []string
	seen := map[string]bool{}
	for _, role := range list {
		if role == "" || strings.ContainsAny(role, " \t\r\n,") {
			return nil, fmt.Errorf(`roles must be non-empty role names without spaces or commas, got %q`, role)
		}
		if !seen[role] {
			seen[role] = true
			roles = append(roles, role)
		}
	}
	return roles, nil
}

// goAggregate is one generated aggregate route
type goAggregate struct {
	Name    string
	Pattern string // exposed path in Chi form, e.g. /api/dashboard/{id}
	Auth    bool   // requiresAuth, or roles given
	Roles   []string
	Sources []goAggregateSource
}

// goAggregateSource is one backend call of a generated aggregate
type goAggregateSource struct {
	As, Backend string
	Path        string // backend path with {name} parameters, may end in a query string
	Required    bool
}

// goAggregates validates the aggregates of a Go config with the rules of bffgen.config.json
// (parseAggregates) and returns them in config order, paths in Chi form.
func goAggregates(config *types.BFFConfig) ([]goAggregate, error) {
	if config == nil || len(config.Aggregates) == 0 {
		return nil, nil
	}
	specs, err := parseAggregates(goConfigForAggregates(config), false)
	if err != nil {
		return nil, fmt.Errorf("aggregates: %w", err)
	}
	var aggregates []goAggregate
	for _, spec := range specs {
		for _, param := range routeParams(spec.Path) {
			if !goParamName.MatchString(param) {
				return nil, fmt.Errorf("aggregates: %s: path parameter %q must be letters, digits and _", spec.Path, param)
			}
		}
		aggregate := goAggregate{
			Name:    spec.Name,
			Pattern: colonParam.ReplaceAllString(spec.Path, "{$1}"),
			Auth:    spec.RequiresAuth,
			Roles:   spec.Roles,
		}
		for _, source := range spec.Sources {
			aggregate.Sources = append(aggregate.Sources, goAggregateSource{
				As:       source.As,
				Backend:  source.Backend,
				Path:     colonParam.ReplaceAllString(source.Path, "{$1}"),
				Required: source.Required,
			})
		}
		aggregates = append(aggregates, aggregate)
	}
	return aggregates, nil
}

// goConfigForAggregates gives the parts of a Go config that parseAggregates checks in the
// shape of bffgen.config.json: backends (name, endpoints' method and exposeAs) and aggregates.
func goConfigForAggregates(config *types.BFFConfig) map[string]interface{} {
	names := make([]string, 0, len(config.Services))
	for name := range config.Services {
		names = append(names, name)
	}
	sort.Strings(names)
	backends := []interface{}{}
	for _, name := range names {
		endpoints := []interface{}{}
		for _, endpoint := range config.Services[name].Endpoints {
			endpoints = append(endpoints, map[string]interface{}{"method": endpoint.Method, "exposeAs": endpoint.ExposeAs})
		}
		backends = append(backends, map[string]interface{}{"name": name, "endpoints": endpoints})
	}

	aggregates := []interface{}{}
	for _, aggregate := range config.Aggregates {
		entry := map[string]interface{}{"exposeAs": aggregate.ExposeAs, "requiresAuth": aggregate.RequiresAuth}
		if aggregate.Name != "" {
			entry["name"] = aggregate.Name
		}
		if aggregate.Method != "" {
			entry["method"] = aggregate.Method
		}
		if aggregate.Roles != nil {
			roles := make([]interface{}, len(aggregate.Roles))
			for i, role := range aggregate.Roles {
				roles[i] = role
			}
			entry["roles"] = roles
		}
		sources := []interface{}{}
		for _, source := range aggregate.Sources {
			src := map[string]interface{}{"backend": source.Backend, "path": source.Path, "required": source.Required}
			if source.As != "" {
				src["as"] = source.As
			}
			sources = append(sources, src)
		}
		entry["sources"] = sources
		aggregates = append(aggregates, entry)
	}
	return map[string]interface{}{"backends": backends, "aggregates": aggregates}
}

// needsGoAuth reports whether any route requires a token
func needsGoAuth(backends []goBackend) bool {
	for _, backend := range backends {
		for _, route := range backend.Routes {
			if route.Auth {
				return true
			}
		}
	}
	return false
}

// goStringList renders strings as Go literals separated by ", "
func goStringList(list []string) string {
	quoted := make([]string, len(list))
	for i, s := range list {
		quoted[i] = strconv.Quote(s)
	}
	return strings.Join(quoted, ", ")
}

// generateServerContent renders main.go: a Chi server with a health check, one proxy route per
// endpoint and one route per aggregate, each backend served by internal/upstream (imported from
// modulePath). The output is gofmt-formatted and depends only on the config.
func generateServerContent(config *types.BFFConfig, modulePath string) (string, error) {
	aggregates, err := goAggregates(config)
	if err != nil {
		return "", err
	}
	backends, err := goBackends(config)
	if err != nil {
		return "", err
	}
	port := 8080
	// Without settings.corsOrigins (projects before 3.16), any origin, without credentials, as before
	corsOrigins := []string{"*"}
	if config != nil {
		if config.Settings.Port > 0 {
			port = config.Settings.Port
		}
		if len(config.Settings.CORSOrigins) > 0 {
			corsOrigins = config.Settings.CORSOrigins
		}
	}
	for _, origin := range corsOrigins {
		if origin != "*" && !strings.HasPrefix(origin, "http://") && !strings.HasPrefix(origin, "https://") {
			return "", fmt.Errorf("settings.corsOrigins: %q must be \"*\" or start with http:// or https://", origin)
		}
	}
	hasRoutes := len(backends) > 0
	auth := needsGoAuth(backends)
	for _, aggregate := range aggregates {
		auth = auth || aggregate.Auth
	}

	var b strings.Builder
	b.WriteString(`package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
`)
	if hasRoutes {
		fmt.Fprintf(&b, "\n\t%q\n\t%q\n", modulePath+"/internal/bff", modulePath+"/internal/upstream")
	}
	b.WriteString(`)

func main() {
	r := chi.NewRouter()

	// Middleware
`)
	if hasRoutes {
		b.WriteString("\tr.Use(bff.RequestID) // X-Request-ID: kept when well formed, else generated; returned and forwarded\n")
	}
	fmt.Fprintf(&b, `	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.GetHead) // HEAD requests are answered by the GET routes

	// CORS: CORS_ORIGINS (comma-separated) overrides settings.corsOrigins of bff.config.yaml.
	// Credentials (cookies) are allowed unless any origin is allowed ("*"), which browsers refuse.
	corsOrigins := []string{%s}
	if v := os.Getenv("CORS_ORIGINS"); v != "" {
		corsOrigins = strings.Split(v, ",")
		for i := range corsOrigins {
			corsOrigins[i] = strings.TrimSpace(corsOrigins[i])
		}
	}
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   corsOrigins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-Request-ID"},
		ExposedHeaders:   []string{"X-Request-ID"},
		AllowCredentials: !slices.Contains(corsOrigins, "*"),
		MaxAge:           300,
	}))

	// Health check endpoint (not rate limited)
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, "BFF server is running!")
	})
`, goStringList(corsOrigins))
	if hasRoutes {
		if auth {
			b.WriteString(`
	// JWT auth for endpoints with requiresAuth or roles (internal/bff/auth.go): JWT_SECRET, and
	// with ENVIRONMENT=production a missing or weak secret stops the server here
	auth, err := bff.NewAuth()
	if err != nil {
		log.Fatal(err)
	}
`)
		}
		b.WriteString(`
	// Rate limiting per client IP (internal/bff/ratelimit.go): RATE_LIMIT requests per
	// RATE_LIMIT_WINDOW ms (default 100 per 15 minutes); RATE_LIMIT=0 turns it off
	limit := bff.RateLimit(bff.RateLimitOptions{})

	// Backends, from bff.config.yaml. Each can be overridden with environment variables
	// (<NAME>_URL, <NAME>_TIMEOUT, <NAME>_RETRIES, ...; see internal/upstream/upstream.go).
	param := upstream.PathParam(chi.URLParam)

	r.Group(func(r chi.Router) {
		r.Use(limit)

`)
	}
	for i, backend := range backends {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "\t%s := upstream.New(%q, upstream.Options{\n", backend.Var, backend.Name)
		fmt.Fprintf(&b, "\t\tEnvKey: %q,\n", backend.EnvKey)
		fmt.Fprintf(&b, "\t\tBaseURL: %q,\n", backend.BaseURL)
		fmt.Fprintf(&b, "\t\tTimeout: %s,\n", goDuration(backend.TimeoutMs))
		fmt.Fprintf(&b, "\t\tRetries: %d,\n", backend.Retries)
		fmt.Fprintf(&b, "\t\tBreaker: upstream.BreakerOptions{Enabled: %t, FailureThreshold: %d, ResetTimeout: %s},\n",
			backend.BreakerEnabled, backend.FailureThreshold, goDuration(backend.ResetTimeoutMs))
		b.WriteString("\t})\n")
		for _, route := range backend.Routes {
			router := "r"
			if route.Auth {
				router = fmt.Sprintf("r.With(auth.Require(%s))", goStringList(route.Roles))
			}
			fmt.Fprintf(&b, "\t%s.%s(%q, %s.Proxy(%q, %q, param))\n", router, route.ChiMethod, route.Pattern, backend.Var, route.Method, route.Path)
		}
	}
	if len(aggregates) > 0 {
		vars := map[string]string{}
		for _, backend := range backends {
			vars[backend.Name] = backend.Var
		}
		b.WriteString("\n\t// Aggregates: sources called in parallel, a failed optional source leaves its data null\n")
		b.WriteString("\t// (see internal/upstream/aggregate.go)\n")
		for i, aggregate := range aggregates {
			if i > 0 {
				b.WriteString("\n")
			}
			label := ""
			if aggregate.Name != "" {
				label = " (" + aggregate.Name + ")"
			}
			router := "r"
			if aggregate.Auth {
				router = fmt.Sprintf("r.With(auth.Require(%s))", goStringList(aggregate.Roles))
			}
			fmt.Fprintf(&b, "\t// GET %s%s\n", aggregate.Pattern, label)
			fmt.Fprintf(&b, "\t%s.Get(%q, upstream.Aggregate([]upstream.Source{\n", router, aggregate.Pattern)
			for _, source := range aggregate.Sources {
				fmt.Fprintf(&b, "\t\t{As: %q, Upstream: %s, Path: %q", source.As, vars[source.Backend], source.Path)
				if source.Required {
					b.WriteString(", Required: true")
				}
				b.WriteString("},\n")
			}
			b.WriteString("\t}, param))\n")
		}
	}
	if hasRoutes {
		b.WriteString("\t})\n")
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
