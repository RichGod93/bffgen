// File: init_nodejs.go
// Purpose: Node.js-specific project initialization
// Contains all logic for scaffolding Express and Fastify BFF projects

package commands

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/RichGod93/bffgen/v3/internal/scaffolding"
	"github.com/RichGod93/bffgen/v3/internal/templates"
	"github.com/RichGod93/bffgen/v3/internal/types"
	"github.com/RichGod93/bffgen/v3/internal/utils"
)

// createNodeExpressMainFileWithOptions creates Express index.js from template with options
func createNodeExpressMainFileWithOptions(projectName string, backendServs []types.BackendService, opts ProjectOptions) error {
	return createExpressProject(projectName, backendServs, opts, false)
}

// createNodeApolloMainFileWithOptions creates an Apollo (nodejs-apollo) project: the Express project
// with Apollo Server at /graphql instead of REST routes
func createNodeApolloMainFileWithOptions(projectName string, backendServs []types.BackendService, opts ProjectOptions) error {
	return createExpressProject(projectName, backendServs, opts, true)
}

// createExpressProject writes an Express project; graphql makes it the Apollo variant
func createExpressProject(projectName string, backendServs []types.BackendService, opts ProjectOptions, graphql bool) error {
	loader := templates.NewTemplateLoader(scaffolding.LanguageNodeExpress)
	runtime, framework := "nodejs-express", "express"
	if graphql {
		runtime, framework = string(scaffolding.LanguageNodeApollo), "apollo"
	}

	// Convert backend services to template format
	var services []templates.BackendServiceData
	for _, svc := range backendServs {
		services = append(services, templates.BackendServiceData{
			Name:    svc.Name,
			BaseURL: svc.BaseURL,
			Port:    svc.Port,
		})
	}

	// Prepare template data
	data := &templates.TemplateData{
		ProjectName:        projectName,
		Runtime:            runtime,
		Framework:          framework,
		CORSOrigins:        templates.FormatCORSOriginsForJSON([]string{"localhost:3000", "localhost:3001"}),
		CORSOriginsJS:      templates.FormatCORSOriginsForJS([]string{"localhost:3000", "localhost:3001"}),
		CORSOriginsEnv:     templates.FormatCORSOriginsForEnv([]string{"localhost:3000", "localhost:3001"}),
		BackendRoutes:      templates.GenerateExpressRoutes(services),
		BackendServicesEnv: templates.GenerateBackendServicesEnv(services),
		BackendsJSON:       templates.GenerateBackendsJSON(services),
		BackendServices:    services,
		PM:                 opts.nodePM(),
		NodeEngines:        nodeSetting("node_version", "^22.20.0 || >=24"),
		// GraphQL projects describe themselves through introspection, not docs/openapi.json
		APIDocs: !opts.SkipDocs && !graphql,
		GraphQL: graphql,
		Tracing: opts.Tracing,
	}
	if graphql {
		data.BackendRoutes = "// (none: this project serves its backends through GraphQL, see src/graphql/)"
		// Apollo Server needs 22.18+; its tests need 24.9+ (Jest loads the ESM-only package through VM modules)
		data.NodeEngines = nodeSetting("node_version_apollo", ">=24.9.0")
	}

	versions, err := templates.LoadVersions("nodejs-express")
	if err != nil {
		return err
	}
	if graphql {
		// The nodejs-apollo section holds only the GraphQL packages; everything else is the Express project's
		extra, err := templates.LoadVersions(runtime)
		if err != nil {
			return err
		}
		for name, version := range extra {
			versions[name] = version
		}
	}
	data.Versions = versions

	// Render templates
	indexContent, err := loader.RenderTemplate("express", "index.js.tmpl", data)
	if err != nil {
		return err
	}

	packageContent, err := loader.RenderTemplate("express", "package.json.tmpl", data)
	if err != nil {
		return err
	}

	envContent, err := loader.RenderTemplate("express", "env.tmpl", data)
	if err != nil {
		return err
	}

	gitignoreContent, err := loader.RenderTemplate("express", "gitignore.tmpl", data)
	if err != nil {
		return err
	}

	eslintConfigContent, err := loader.RenderTemplate("express", "eslint.config.js.tmpl", data)
	if err != nil {
		return err
	}

	bffgenConfigContent, err := loader.RenderTemplate("express", "bffgen.config.json.tmpl", data)
	if err != nil {
		return err
	}

	// Write files to src/
	if err := os.WriteFile(filepath.Join(projectName, "src", "index.js"), []byte(indexContent), utils.ProjectFilePerm); err != nil {
		return err
	}
	if err := writeNodeTracingFile(projectName, loader, data); err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(projectName, "package.json"), []byte(packageContent), utils.ProjectFilePerm); err != nil {
		return err
	}

	if err := writePackageManagerFiles(projectName, data.PM, graphql); err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(projectName, ".env.example"), []byte(envContent), utils.ProjectFilePerm); err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(projectName, ".gitignore"), []byte(gitignoreContent), utils.ProjectFilePerm); err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(projectName, "eslint.config.js"), []byte(eslintConfigContent), utils.ProjectFilePerm); err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(projectName, "bffgen.config.json"), []byte(bffgenConfigContent), utils.ProjectFilePerm); err != nil {
		return err
	}

	// Generate middleware files
	if err := createExpressMiddleware(projectName, loader); err != nil {
		return err
	}

	// Generate logger utility
	if err := createLoggerUtility(projectName, scaffolding.LanguageNodeExpress, "express"); err != nil {
		return fmt.Errorf("failed to create logger utility: %w", err)
	}

	// Generate aggregation utilities
	if err := createAggregationUtilities(projectName, scaffolding.LanguageNodeExpress, "express"); err != nil {
		return fmt.Errorf("failed to create aggregation utilities: %w", err)
	}

	// Generate example controllers (optional; they are REST controllers)
	if !graphql {
		if err := createExampleControllers(projectName, scaffolding.LanguageNodeExpress, "express"); err != nil {
			// Non-fatal, just log warning
			fmt.Printf("Warning: failed to create example controllers: %v\n", err)
		}
	}

	// Generate optional Redis setup files
	if err := createRedisSetupFiles(projectName, scaffolding.LanguageNodeExpress, "express"); err != nil {
		// Non-fatal, just log warning
		fmt.Printf("Warning: failed to create Redis setup files: %v\n", err)
	}

	// Generate HTTP client and service files (framework "apollo" adds the GraphQL runtime)
	if err := createServiceFiles(projectName, scaffolding.LanguageNodeExpress, framework); err != nil {
		return fmt.Errorf("failed to create service files: %w", err)
	}

	if graphql {
		if err := createGraphQLFiles(projectName, opts.SkipTests); err != nil {
			return fmt.Errorf("failed to create GraphQL files: %w", err)
		}
	}

	// Conditionally generate test files
	if !opts.SkipTests {
		if err := createTestFiles(projectName, scaffolding.LanguageNodeExpress, "express"); err != nil {
			return fmt.Errorf("failed to create test files: %w", err)
		}
	}

	// Conditionally generate Swagger files
	if data.APIDocs {
		if err := createSwaggerFiles(projectName, scaffolding.LanguageNodeExpress, "express", projectName); err != nil {
			return fmt.Errorf("failed to create swagger files: %w", err)
		}
	}

	return nil
}

// createNodeFastifyMainFileWithOptions creates Fastify index.js from template with options
func createNodeFastifyMainFileWithOptions(projectName string, backendServs []types.BackendService, opts ProjectOptions) error {
	loader := templates.NewTemplateLoader(scaffolding.LanguageNodeFastify)

	// Convert backend services to template format
	var services []templates.BackendServiceData
	for _, svc := range backendServs {
		services = append(services, templates.BackendServiceData{
			Name:    svc.Name,
			BaseURL: svc.BaseURL,
			Port:    svc.Port,
		})
	}

	// Prepare template data
	data := &templates.TemplateData{
		ProjectName:        projectName,
		Runtime:            "nodejs-fastify",
		Framework:          "fastify",
		CORSOrigins:        templates.FormatCORSOriginsForJSON([]string{"localhost:3000", "localhost:3001"}),
		CORSOriginsJS:      templates.FormatCORSOriginsForJS([]string{"localhost:3000", "localhost:3001"}),
		CORSOriginsEnv:     templates.FormatCORSOriginsForEnv([]string{"localhost:3000", "localhost:3001"}),
		BackendRoutes:      templates.GenerateFastifyRoutes(services),
		BackendServicesEnv: templates.GenerateBackendServicesEnv(services),
		BackendsJSON:       templates.GenerateBackendsJSON(services),
		BackendServices:    services,
		PM:                 opts.nodePM(),
		NodeEngines:        nodeSetting("node_version", "^22.20.0 || >=24"),
		APIDocs:            !opts.SkipDocs,
		Tracing:            opts.Tracing,
	}

	versions, err := templates.LoadVersions(data.Runtime)
	if err != nil {
		return err
	}
	data.Versions = versions

	// Render templates
	indexContent, err := loader.RenderTemplate("fastify", "index.js.tmpl", data)
	if err != nil {
		return err
	}

	packageContent, err := loader.RenderTemplate("fastify", "package.json.tmpl", data)
	if err != nil {
		return err
	}

	envContent, err := loader.RenderTemplate("fastify", "env.tmpl", data)
	if err != nil {
		return err
	}

	gitignoreContent, err := loader.RenderTemplate("fastify", "gitignore.tmpl", data)
	if err != nil {
		return err
	}

	eslintConfigContent, err := loader.RenderTemplate("fastify", "eslint.config.js.tmpl", data)
	if err != nil {
		return err
	}

	bffgenConfigContent, err := loader.RenderTemplate("fastify", "bffgen.config.json.tmpl", data)
	if err != nil {
		return err
	}

	// Write files to src/
	if err := os.WriteFile(filepath.Join(projectName, "src", "index.js"), []byte(indexContent), utils.ProjectFilePerm); err != nil {
		return err
	}
	if err := writeNodeTracingFile(projectName, loader, data); err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(projectName, "package.json"), []byte(packageContent), utils.ProjectFilePerm); err != nil {
		return err
	}

	if err := writePackageManagerFiles(projectName, data.PM, false); err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(projectName, ".env.example"), []byte(envContent), utils.ProjectFilePerm); err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(projectName, ".gitignore"), []byte(gitignoreContent), utils.ProjectFilePerm); err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(projectName, "eslint.config.js"), []byte(eslintConfigContent), utils.ProjectFilePerm); err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(projectName, "bffgen.config.json"), []byte(bffgenConfigContent), utils.ProjectFilePerm); err != nil {
		return err
	}

	// Generate middleware files
	if err := createFastifyMiddleware(projectName, loader); err != nil {
		return err
	}

	// Generate logger utility
	if err := createLoggerUtility(projectName, scaffolding.LanguageNodeFastify, "fastify"); err != nil {
		return fmt.Errorf("failed to create logger utility: %w", err)
	}

	// Generate aggregation utilities
	if err := createAggregationUtilities(projectName, scaffolding.LanguageNodeFastify, "fastify"); err != nil {
		return fmt.Errorf("failed to create aggregation utilities: %w", err)
	}

	// Generate example controllers (optional)
	if err := createExampleControllers(projectName, scaffolding.LanguageNodeFastify, "fastify"); err != nil {
		// Non-fatal, just log warning
		fmt.Printf("Warning: failed to create example controllers: %v\n", err)
	}

	// Generate optional Redis setup files
	if err := createRedisSetupFiles(projectName, scaffolding.LanguageNodeFastify, "fastify"); err != nil {
		// Non-fatal, just log warning
		fmt.Printf("Warning: failed to create Redis setup files: %v\n", err)
	}

	// Generate HTTP client and service files
	if err := createServiceFiles(projectName, scaffolding.LanguageNodeFastify, "fastify"); err != nil {
		return fmt.Errorf("failed to create service files: %w", err)
	}

	// Conditionally generate test files
	if !opts.SkipTests {
		if err := createTestFiles(projectName, scaffolding.LanguageNodeFastify, "fastify"); err != nil {
			return fmt.Errorf("failed to create test files: %w", err)
		}
	}

	// Conditionally generate Swagger files
	if !opts.SkipDocs {
		if err := createSwaggerFiles(projectName, scaffolding.LanguageNodeFastify, "fastify", projectName); err != nil {
			return fmt.Errorf("failed to create swagger files: %w", err)
		}
	}

	return nil
}

// createExpressMiddleware creates middleware files for Express
func createExpressMiddleware(projectName string, loader *templates.TemplateLoader) error {
	// Create middleware directory
	middlewareDir := filepath.Join(projectName, "src", "middleware")

	// Render middleware templates
	errorContent, err := loader.RenderTemplate("express", "middleware-error.js.tmpl", &templates.TemplateData{})
	if err != nil {
		return fmt.Errorf("failed to render error middleware: %w", err)
	}

	// Write middleware files
	if err := os.WriteFile(filepath.Join(middlewareDir, "errorHandler.js"), []byte(errorContent), utils.ProjectFilePerm); err != nil {
		return err
	}

	return nil
}

// createFastifyMiddleware creates middleware files for Fastify
func createFastifyMiddleware(projectName string, loader *templates.TemplateLoader) error {
	// Create middleware directory
	middlewareDir := filepath.Join(projectName, "src", "middleware")

	// Render middleware templates
	errorContent, err := loader.RenderTemplate("fastify", "middleware-error.js.tmpl", &templates.TemplateData{})
	if err != nil {
		return fmt.Errorf("failed to render error middleware: %w", err)
	}

	// Write middleware files
	if err := os.WriteFile(filepath.Join(middlewareDir, "errorHandler.js"), []byte(errorContent), utils.ProjectFilePerm); err != nil {
		return err
	}

	return nil
}

// createLoggerUtility creates the logger utility file
func createLoggerUtility(projectName string, langType scaffolding.LanguageType, framework string) error {
	loader := templates.NewTemplateLoader(langType)

	data := &templates.TemplateData{
		Framework: framework,
	}

	loggerContent, err := loader.RenderTemplate(framework, "logger.js.tmpl", data)
	if err != nil {
		return fmt.Errorf("failed to render logger: %w", err)
	}

	utilsDir := filepath.Join(projectName, "src", "utils")
	if err := os.MkdirAll(utilsDir, utils.ProjectDirPerm); err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(utilsDir, "logger.js"), []byte(loggerContent), utils.ProjectFilePerm)
}

// createAggregationUtilities creates the aggregation utility files
func createAggregationUtilities(projectName string, langType scaffolding.LanguageType, framework string) error {
	loader := templates.NewTemplateLoader(langType)
	utilsDir := filepath.Join(projectName, "src", "utils")

	data := &templates.TemplateData{
		Framework: framework,
	}

	// List of utility files to create
	utilities := []struct {
		template string
		filename string
	}{
		{"aggregator.js.tmpl", "aggregator.js"},
		{"cache-manager.js.tmpl", "cache-manager.js"},
		{"circuit-breaker.js.tmpl", "circuit-breaker.js"},
		{"response-transformer.js.tmpl", "response-transformer.js"},
		{"request-batcher.js.tmpl", "request-batcher.js"},
		{"field-selector.js.tmpl", "field-selector.js"},
	}

	for _, util := range utilities {
		content, err := loader.RenderTemplate(framework, util.template, data)
		if err != nil {
			return fmt.Errorf("failed to render %s: %w", util.template, err)
		}

		if err := os.WriteFile(filepath.Join(utilsDir, util.filename), []byte(content), utils.ProjectFilePerm); err != nil {
			return fmt.Errorf("failed to write %s: %w", util.filename, err)
		}
	}

	return nil
}

// createExampleControllers creates example aggregation controllers
func createExampleControllers(projectName string, langType scaffolding.LanguageType, framework string) error {
	loader := templates.NewTemplateLoader(langType)
	examplesDir := filepath.Join(projectName, "src", "examples")

	if err := os.MkdirAll(examplesDir, utils.ProjectDirPerm); err != nil {
		return err
	}

	data := &templates.TemplateData{
		Framework: framework,
	}

	// List of example files to create
	examples := []struct {
		template string
		filename string
	}{
		{"examples/user-dashboard.controller.js.tmpl", "user-dashboard.controller.js"},
		{"examples/ecommerce-catalog.controller.js.tmpl", "ecommerce-catalog.controller.js"},
	}

	for _, example := range examples {
		content, err := loader.RenderTemplate(framework, example.template, data)
		if err != nil {
			// Examples are optional, log but don't fail
			fmt.Printf("Warning: failed to render %s: %v\n", example.template, err)
			continue
		}

		if err := os.WriteFile(filepath.Join(examplesDir, example.filename), []byte(content), utils.ProjectFilePerm); err != nil {
			fmt.Printf("Warning: failed to write %s: %v\n", example.filename, err)
			continue
		}
	}

	return nil
}

// createRedisSetupFiles creates optional Redis and script files
func createRedisSetupFiles(projectName string, langType scaffolding.LanguageType, framework string) error {
	loader := templates.NewTemplateLoader(langType)

	data := &templates.TemplateData{
		ProjectName: filepath.Base(projectName),
		Framework:   framework,
	}

	// Create docker-compose.yml
	dockerComposeContent, err := loader.RenderTemplate(framework, "docker-compose.yml.tmpl", data)
	if err != nil {
		return fmt.Errorf("failed to render docker-compose.yml: %w", err)
	}

	if err := os.WriteFile(filepath.Join(projectName, "docker-compose.yml"), []byte(dockerComposeContent), utils.ProjectFilePerm); err != nil {
		return fmt.Errorf("failed to write docker-compose.yml: %w", err)
	}

	// Create scripts directory and clear-cache.js
	scriptsDir := filepath.Join(projectName, "scripts")
	if err := os.MkdirAll(scriptsDir, utils.ProjectDirPerm); err != nil {
		return err
	}

	clearCacheContent, err := loader.RenderTemplate(framework, "scripts/clear-cache.js.tmpl", data)
	if err != nil {
		return fmt.Errorf("failed to render clear-cache.js: %w", err)
	}

	if err := os.WriteFile(filepath.Join(scriptsDir, "clear-cache.js"), []byte(clearCacheContent), utils.ProjectFilePerm); err != nil {
		return fmt.Errorf("failed to write clear-cache.js: %w", err)
	}

	return nil
}

// createServiceFiles creates the HTTP client and service files
func createServiceFiles(projectName string, langType scaffolding.LanguageType, framework string) error {
	loader := templates.NewTemplateLoader(langType)

	// Create httpClient.js (base HTTP client)
	httpClientContent, err := loader.RenderTemplate(framework, "service-base.js.tmpl", &templates.TemplateData{})
	if err != nil {
		return fmt.Errorf("failed to render HTTP client: %w", err)
	}

	servicesDir := filepath.Join(projectName, "src", "services")
	if err := os.MkdirAll(servicesDir, utils.ProjectDirPerm); err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(servicesDir, "httpClient.js"), []byte(httpClientContent), utils.ProjectFilePerm); err != nil {
		return err
	}

	// Runtime that generated routes use to call backends
	_, err = ensureNodeRuntimeFiles(projectName, framework, true)
	return err
}

// createTestFiles creates Jest configuration and sample test files
func createTestFiles(projectName string, langType scaffolding.LanguageType, framework string) error {
	loader := templates.NewTemplateLoader(langType)

	// Create jest.config.js
	jestConfigContent, err := loader.RenderTemplate(framework, "jest.config.js.tmpl", &templates.TemplateData{})
	if err != nil {
		return fmt.Errorf("failed to render jest config: %w", err)
	}

	if err := os.WriteFile(filepath.Join(projectName, "jest.config.js"), []byte(jestConfigContent), utils.ProjectFilePerm); err != nil {
		return err
	}

	// Create setup-tests.js
	setupTestsContent, err := loader.RenderTemplate(framework, "setup-tests.js.tmpl", &templates.TemplateData{})
	if err != nil {
		return fmt.Errorf("failed to render test setup: %w", err)
	}

	testsDir := filepath.Join(projectName, "tests")
	if err := os.WriteFile(filepath.Join(testsDir, "setup.js"), []byte(setupTestsContent), utils.ProjectFilePerm); err != nil {
		return err
	}

	// Create sample route test
	routeTestContent, err := loader.RenderTemplate(framework, "test-route.test.js.tmpl", &templates.TemplateData{})
	if err != nil {
		return fmt.Errorf("failed to render route test: %w", err)
	}

	integrationDir := filepath.Join(testsDir, "integration")
	if err := os.MkdirAll(integrationDir, utils.ProjectDirPerm); err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(integrationDir, "health.test.js"), []byte(routeTestContent), utils.ProjectFilePerm)
}

// createSwaggerFiles creates src/config/swagger-setup.js, which serves docs/openapi.json
// (written by bffgen generate) at /api-docs
func createSwaggerFiles(projectName string, langType scaffolding.LanguageType, framework string, projectDisplayName string) error {
	loader := templates.NewTemplateLoader(langType)
	data := &templates.TemplateData{ProjectName: projectDisplayName}

	configDir := filepath.Join(projectName, "src", "config")
	if err := os.MkdirAll(configDir, utils.ProjectDirPerm); err != nil {
		return err
	}
	swaggerSetupContent, err := loader.RenderTemplate(framework, "swagger-setup.js.tmpl", data)
	if err != nil {
		return fmt.Errorf("failed to render swagger setup: %w", err)
	}
	return os.WriteFile(filepath.Join(configDir, "swagger-setup.js"), []byte(swaggerSetupContent), utils.ProjectFilePerm)
}

// createAdditionalMiddleware creates optional middleware files based on selection
func createAdditionalMiddleware(projectName string, langType scaffolding.LanguageType, framework string, middlewareTypes []string) error {
	loader := templates.NewTemplateLoader(langType)
	middlewareDir := filepath.Join(projectName, "src", "middleware")

	for _, mwType := range middlewareTypes {
		var templateName string
		var fileName string

		switch mwType {
		case "validation":
			templateName = "middleware-validation.js.tmpl"
			fileName = "validation.js"
		case "logger":
			// Removed in 3.13: the file was never loaded, src/index.js already logs every request
			fmt.Println("ℹ️  --middleware logger is no longer generated: every request is already logged by src/index.js")
			continue
		case "requestId":
			templateName = "middleware-requestId.js.tmpl"
			fileName = "requestId.js"
		default:
			continue
		}

		content, err := loader.RenderTemplate(framework, templateName, &templates.TemplateData{})
		if err != nil {
			return fmt.Errorf("failed to render %s middleware: %w", mwType, err)
		}

		if err := os.WriteFile(filepath.Join(middlewareDir, fileName), []byte(content), utils.ProjectFilePerm); err != nil {
			return err
		}
	}

	return nil
}

// writeNodeTracingFile writes src/tracing.js for projects created with --tracing
func writeNodeTracingFile(projectName string, loader *templates.TemplateLoader, data *templates.TemplateData) error {
	if !data.Tracing {
		return nil
	}
	framework := data.Framework
	if framework == "apollo" {
		framework = "express"
	}
	content, err := loader.RenderTemplate(framework, "tracing.js.tmpl", &templates.TemplateData{ProjectName: data.ProjectName, Framework: framework})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(projectName, "src", "tracing.js"), []byte(content), utils.ProjectFilePerm)
}
