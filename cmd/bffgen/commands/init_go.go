// File: init_go.go
// Purpose: Go-specific project initialization
// Contains all logic for scaffolding Go BFF projects

package commands

import (
	"os"
	"path/filepath"

	"github.com/RichGod93/bffgen/v3/internal/scaffolding"
	"github.com/RichGod93/bffgen/v3/internal/types"
	"github.com/RichGod93/bffgen/v3/internal/utils"
)

// createGoModFile creates go.mod file for Go projects
func createGoModFile(projectName, framework string) error {
	content := generateGoModContent(projectName, framework)
	return os.WriteFile(filepath.Join(projectName, "go.mod"), []byte(content), utils.ProjectFilePerm)
}

// generateGoMod generates go.mod file content (legacy wrapper for tests)
func generateGoMod(projectName, framework string) string {
	return generateGoModContent(projectName, framework)
}

// generateGoModContent creates content for go.mod file
func generateGoModContent(projectName, framework string) string {
	baseContent := `module ` + projectName + `

go 1.25.0

require (
	gopkg.in/yaml.v3 v3.0.1
)`

	switch framework {
	case "chi":
		return `module ` + projectName + `

go 1.25.0

require (
	github.com/go-chi/chi/v5 v5.5.0
	github.com/go-chi/cors v1.2.2
	github.com/golang-jwt/jwt/v5 v5.4.0
	gopkg.in/yaml.v3 v3.0.1
)`
	case "echo":
		return `module ` + projectName + `

go 1.25.0

require (
	github.com/go-chi/chi/v5 v5.5.0 // the generated server is Chi for every framework (for now)
	github.com/go-chi/cors v1.2.2
	github.com/labstack/echo/v4 v4.16.0
	github.com/golang-jwt/jwt/v5 v5.4.0
	gopkg.in/yaml.v3 v3.0.1
)`
	case "fiber":
		return `module ` + projectName + `

go 1.25.0

require (
	github.com/go-chi/chi/v5 v5.5.0 // the generated server is Chi for every framework (for now)
	github.com/go-chi/cors v1.2.2
	github.com/gofiber/fiber/v2 v2.52.15
	github.com/golang-jwt/jwt/v5 v5.4.0
	gopkg.in/yaml.v3 v3.0.1
)`
	default:
		return baseContent
	}
}

// createGoMainFile writes main.go: the same Chi server that bffgen generate writes (no routes yet),
// between bffgen markers so generate can update it. Echo and Fiber are not generated yet; those
// projects get the Chi server too.
func createGoMainFile(projectName, framework string, corsOrigins []string) error {
	server, err := generateServerContent(&types.BFFConfig{Settings: types.Settings{CORSOrigins: corsOrigins}}, projectName)
	if err != nil {
		return err
	}
	content := scaffolding.NewGenerator().WrapContent(server)
	return os.WriteFile(filepath.Join(projectName, "main.go"), []byte(content), utils.ProjectFilePerm)
}

// generateCORSConfig generates CORS config for Go frameworks (legacy wrapper for tests)
func generateCORSConfig(origins []string, framework string) string {
	return generateCORSConfigWithLang(origins, framework, scaffolding.LanguageGo)
}

// generateCORSConfigWithLang generates CORS config with language support
func generateCORSConfigWithLang(origins []string, framework string, langType scaffolding.LanguageType) string {
	// For Node.js, return empty for now (it will be in the template)
	if langType != scaffolding.LanguageGo {
		return ""
	}

	originsStr := ""
	for i, origin := range origins {
		if i > 0 {
			originsStr += ", "
		}
		originsStr += `"` + origin + `"`
	}

	switch framework {
	case "chi":
		return `r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{` + originsStr + `},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-CSRF-Token"},
		ExposedHeaders:   []string{"Link"},
		AllowCredentials: true,
		MaxAge:           300,
	}))`
	case "echo":
		return `e.Use(middleware.CORSWithConfig(middleware.CORSConfig{
		AllowOrigins:     []string{` + originsStr + `},
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Accept", "Authorization", "Content-Type", "X-CSRF-Token"},
		ExposeHeaders:    []string{"Link"},
		AllowCredentials: true,
		MaxAge:           300,
	}))`
	case "fiber":
		originsStr = ""
		for i, origin := range origins {
			if i > 0 {
				originsStr += ","
			}
			originsStr += origin
		}
		return `app.Use(cors.New(cors.Config{
		AllowOrigins:     "` + originsStr + `",
		AllowMethods:     "GET,POST,PUT,DELETE,OPTIONS",
		AllowHeaders:     "Accept,Authorization,Content-Type,X-CSRF-Token",
		ExposeHeaders:    "Link",
		AllowCredentials: true,
		MaxAge:           300,
	}))`
	default:
		return ""
	}
}
