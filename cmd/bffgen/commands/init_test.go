package commands

import (
	"strings"
	"testing"

	"github.com/RichGod93/bffgen/v3/internal/scaffolding"
)

func TestGenerateCORSConfig(t *testing.T) {
	tests := []struct {
		name      string
		origins   []string
		framework string
		expected  string
	}{
		{
			name:      "Chi framework with single origin",
			origins:   []string{"http://localhost:3000"},
			framework: "chi",
			expected: `r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"http://localhost:3000"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-CSRF-Token"},
		ExposedHeaders:   []string{"Link"},
		AllowCredentials: true,
		MaxAge:           300,
	}))`,
		},
		{
			name:      "Echo framework with multiple origins",
			origins:   []string{"http://localhost:3000", "https://example.com"},
			framework: "echo",
			expected: `e.Use(middleware.CORSWithConfig(middleware.CORSConfig{
		AllowOrigins:     []string{"http://localhost:3000", "https://example.com"},
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Accept", "Authorization", "Content-Type", "X-CSRF-Token"},
		ExposeHeaders:    []string{"Link"},
		AllowCredentials: true,
		MaxAge:           300,
	}))`,
		},
		{
			name:      "Fiber framework with single origin",
			origins:   []string{"http://localhost:3000"},
			framework: "fiber",
			expected: `app.Use(cors.New(cors.Config{
		AllowOrigins:     "http://localhost:3000",
		AllowMethods:     "GET,POST,PUT,DELETE,OPTIONS",
		AllowHeaders:     "Accept,Authorization,Content-Type,X-CSRF-Token",
		ExposeHeaders:    "Link",
		AllowCredentials: true,
		MaxAge:           300,
	}))`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := generateCORSConfig(tt.origins, tt.framework)
			if result != tt.expected {
				t.Errorf("generateCORSConfig() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestGenerateGoMod(t *testing.T) {
	tests := []struct {
		name        string
		projectName string
		framework   string
		expected    string
	}{
		{
			name:        "Chi framework",
			projectName: "test-project",
			framework:   "chi",
			expected: `module test-project

go 1.25.0

require (
	github.com/go-chi/chi/v5 v5.5.0
	github.com/go-chi/cors v1.2.2
	github.com/golang-jwt/jwt/v5 v5.4.0
	gopkg.in/yaml.v3 v3.0.1
)`,
		},
		{
			name:        "Echo framework",
			projectName: "test-project",
			framework:   "echo",
			expected: `module test-project

go 1.25.0

require (
	github.com/go-chi/chi/v5 v5.5.0 // the generated server is Chi for every framework (for now)
	github.com/go-chi/cors v1.2.2
	github.com/labstack/echo/v4 v4.16.0
	github.com/golang-jwt/jwt/v5 v5.4.0
	gopkg.in/yaml.v3 v3.0.1
)`,
		},
		{
			name:        "Fiber framework",
			projectName: "test-project",
			framework:   "fiber",
			expected: `module test-project

go 1.25.0

require (
	github.com/go-chi/chi/v5 v5.5.0 // the generated server is Chi for every framework (for now)
	github.com/go-chi/cors v1.2.2
	github.com/gofiber/fiber/v2 v2.52.15
	github.com/golang-jwt/jwt/v5 v5.4.0
	gopkg.in/yaml.v3 v3.0.1
)`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := generateGoMod(tt.projectName, tt.framework)
			if result != tt.expected {
				t.Errorf("generateGoMod() = %v, want %v", result, tt.expected)
			}
		})
	}
}

// TestInitAdvertisedLanguagesAreSupported keeps the --lang/--runtime help text in step with
// scaffolding.GetSupportedLanguages (nodejs-yoga was listed for years after its removal).
func TestInitAdvertisedLanguagesAreSupported(t *testing.T) {
	for _, flag := range []string{"lang", "runtime"} {
		usage := initCmd.Flags().Lookup(flag).Usage
		list := usage[strings.Index(usage, "(")+1 : strings.Index(usage, ")")]
		for _, lang := range strings.Split(list, ", ") {
			if !scaffolding.IsValidLanguage(lang) {
				t.Errorf("--%s advertises %q, which init rejects", flag, lang)
			}
		}
	}
	for _, cfg := range scaffolding.GetSupportedLanguages() {
		if !strings.Contains(initCmd.Flags().Lookup("lang").Usage, string(cfg.Type)) {
			t.Errorf("--lang help omits supported language %q", cfg.Type)
		}
	}
}
