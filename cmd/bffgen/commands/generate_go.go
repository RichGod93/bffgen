// File: generate_go.go
// Purpose: Go-specific code generation for Chi, Echo, and Fiber frameworks
// Contains all logic for generating Go BFF projects

package commands

import (
	"fmt"
	"os"
	"strings"

	"github.com/RichGod93/bffgen/v3/internal/scaffolding"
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

	// main.go is the whole server (Chi router, health check, proxy routes), between bffgen markers
	if err := generateServerMainWithScaffolding(config, generator); err != nil {
		return fmt.Errorf("failed to generate main.go: %w", err)
	}
	state.TrackGeneratedFile("main.go", "", true)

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
		if newRoutes > 0 {
			fmt.Printf("   - Added %d new routes\n", newRoutes)
		}
		if _, err := os.Stat("cmd/server/main.go"); err == nil {
			fmt.Println("ℹ️  cmd/server/main.go (from bffgen < 3.14.1) is no longer updated; the server is main.go. You can delete it.")
		}
		fmt.Println()
		fmt.Println("🚀 Run 'go mod tidy && go run .' to start your BFF server")
		fmt.Println()
		fmt.Println("📮 Generate Postman collection: bffgen postman")
		fmt.Println("   This creates a ready-to-import collection for testing your BFF endpoints")
	}

	LogVerboseCommand("Code generation completed successfully")

	return nil
}

func generateProxyRoutesCode(config *types.BFFConfig) string {
	var routes strings.Builder
	routes.WriteString("\t// Generated proxy routes\n")

	for serviceName, service := range config.Services {
		routes.WriteString(fmt.Sprintf("\t// %s service routes\n", serviceName))
		for _, endpoint := range service.Endpoints {
			method := chiMethod(endpoint.Method)
			routes.WriteString(fmt.Sprintf("\tr.%s(\"%s\", createProxyHandler(\"%s\", \"%s\"))\n",
				method, endpoint.ExposeAs, service.BaseURL, endpoint.Path))
		}
		routes.WriteString("\n")
	}

	return routes.String()
}

func generateProxyHandlerFunction() string {
	return `// createProxyHandler creates a reverse proxy handler for the given backend URL and path
func createProxyHandler(backendURL, backendPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Parse the backend URL
		target, err := url.Parse(backendURL)
		if err != nil {
			http.Error(w, fmt.Sprintf("Invalid backend URL: %v", err), http.StatusInternalServerError)
			return
		}

		// Create reverse proxy
		proxy := httputil.NewSingleHostReverseProxy(target)
		
		// Configure proxy behavior
		proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("Proxy error: %v", err)
			http.Error(w, "Bad Gateway", http.StatusBadGateway)
		}

		// Modify the request to use the backend path
		originalPath := r.URL.Path
		r.URL.Path = backendPath
		r.URL.Host = target.Host
		r.URL.Scheme = target.Scheme
		r.Header.Set("X-Forwarded-Host", r.Header.Get("Host"))
		r.Host = target.Host

		// Log the proxy request
		log.Printf("Proxying %s %s -> %s%s", r.Method, originalPath, backendURL, backendPath)

		// Serve the proxy request
		proxy.ServeHTTP(w, r)
	}
}`
}

// legacyGoMainMarker identifies the placeholder main.go written by bffgen init before 3.14.1
const legacyGoMainMarker = `http.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "BFF server is running!")
	})`

// generateServerMainWithScaffolding writes the server to main.go between bffgen markers.
// Before 3.14.1, init wrote a placeholder main.go and generate appended the routes after it, outside
// any function, which did not compile; such a file (placeholder, with or without that block) is
// replaced. A main.go without markers that is not the placeholder is the user's and is left alone.
func generateServerMainWithScaffolding(config *types.BFFConfig, generator *scaffolding.Generator) error {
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
	return generator.GenerateFile(file, generateServerContent(config))
}

// generateServerContent generates the server main content
func generateServerContent(config *types.BFFConfig) string {
	var content strings.Builder

	content.WriteString(`package main

import (
	"fmt"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
)

func main() {
	r := chi.NewRouter()

	// Middleware
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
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
		fmt.Fprint(w, "BFF server is running!")
	})

	// Generated proxy routes
`)

	// Add proxy routes
	for serviceName, service := range config.Services {
		content.WriteString(fmt.Sprintf("\t// %s service routes\n", serviceName))
		for _, endpoint := range service.Endpoints {
			method := chiMethod(endpoint.Method)
			content.WriteString(fmt.Sprintf("\tr.%s(\"%s\", createProxyHandler(\"%s\", \"%s\"))\n",
				method, endpoint.ExposeAs, service.BaseURL, endpoint.Path))
		}
		content.WriteString("\n")
	}

	content.WriteString(fmt.Sprintf(`
	fmt.Println("🚀 BFF server starting on :%d")
	log.Fatal(http.ListenAndServe(":%d", r))
}

// createProxyHandler creates a reverse proxy handler for the given backend URL and path
func createProxyHandler(backendURL, backendPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Parse the backend URL
		target, err := url.Parse(backendURL)
		if err != nil {
			http.Error(w, fmt.Sprintf("Invalid backend URL: %%v", err), http.StatusInternalServerError)
			return
		}

		// Create reverse proxy
		proxy := httputil.NewSingleHostReverseProxy(target)
		
		// Configure proxy behavior
		proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("Proxy error: %%v", err)
			http.Error(w, "Bad Gateway", http.StatusBadGateway)
		}

		// Modify the request to use the backend path
		originalPath := r.URL.Path
		r.URL.Path = backendPath
		r.URL.Host = target.Host
		r.URL.Scheme = target.Scheme
		r.Header.Set("X-Forwarded-Host", r.Header.Get("Host"))
		r.Host = target.Host

		// Log the proxy request
		log.Printf("Proxying %%s %%s -> %%s%%s", r.Method, originalPath, backendURL, backendPath)

		// Serve the proxy request
		proxy.ServeHTTP(w, r)
	}
}`, config.Settings.Port, config.Settings.Port))

	return content.String()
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
