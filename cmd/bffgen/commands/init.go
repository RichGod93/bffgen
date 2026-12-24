package commands

import (
	"fmt"
	"os"
	"strings"

	"github.com/RichGod93/bffgen/v3/internal/pkgmanager"
	"github.com/RichGod93/bffgen/v3/internal/scaffolding"
	"github.com/RichGod93/bffgen/v3/internal/templates"
	"github.com/RichGod93/bffgen/v3/internal/types"
	"github.com/spf13/cobra"
)

var initCmd = &cobra.Command{
	Use:   "init [project-name]",
	Short: "Initialize a new BFF project",
	Long:  `Initialize a new BFF project with support for Go, Node.js (Express/Fastify/Apollo), Python (FastAPI), and GraphQL.`,
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		projectName := args[0]

		// Validate project name early
		validator := NewProjectNameValidator()
		if err := validator.Validate(projectName); err != nil {
			ValidateError(err, "project-name")
			os.Exit(1)
		}

		// Get flags
		langFlag, _ := cmd.Flags().GetString("lang")
		runtimeFlag, _ := cmd.Flags().GetString("runtime")
		frameworkFlag, _ := cmd.Flags().GetString("framework")
		middlewareFlag, _ := cmd.Flags().GetString("middleware")
		controllerType, _ := cmd.Flags().GetString("controller-type")
		skipTests, _ := cmd.Flags().GetBool("skip-tests")
		skipDocs, _ := cmd.Flags().GetBool("skip-docs")
		tracing, _ := cmd.Flags().GetBool("tracing")
		noTUI, _ := cmd.Flags().GetBool("no-tui")
		templateFlag, _ := cmd.Flags().GetString("template")

		pkgManager, _ := cmd.Flags().GetString("pkg-manager")
		skipInstall, _ := cmd.Flags().GetBool("skip-install")

		// Python-specific flags
		asyncFlag, _ := cmd.Flags().GetBool("async")

		// Infrastructure flags
		includeCI, _ := cmd.Flags().GetBool("include-ci")
		includeDocker, _ := cmd.Flags().GetBool("include-docker")
		includeHealth, _ := cmd.Flags().GetBool("include-health")
		includeCompose, _ := cmd.Flags().GetBool("include-compose")
		includeAllInfra, _ := cmd.Flags().GetBool("include-all-infra")

		// If include-all-infra is set, enable all infrastructure features
		if includeAllInfra {
			includeCI = true
			includeDocker = true
			includeHealth = true
			includeCompose = true
		}

		languageType := scaffolding.LanguageGo
		framework := "chi"
		var backendServices []types.BackendService
		var corsOriginsList []string

		// Check if template flag is provided
		if templateFlag != "" {
			if err := initializeFromTemplate(projectName, templateFlag); err != nil {
				fmt.Printf("Error initializing from template: %v\n", err)
				os.Exit(1)
			}
			return
		}

		// Use TUI by default when no language/runtime flags are set and --no-tui is not specified
		useTUI := langFlag == "" && runtimeFlag == "" && !noTUI
		tuiPM := ""
		if useTUI {
			var ok bool
			languageType, framework, corsOriginsList, _, backendServices, _, ok, tuiPM = runTUI(projectName, pkgManager)
			if !ok {
				fmt.Println("\n⚠️  Project initialization cancelled.")
				os.Exit(0)
			}
		}

		// Determine language from flags if not using TUI
		if !useTUI {
			if langFlag != "" {
				if reason, ok := scaffolding.UnavailableLanguageReason(langFlag); ok {
					HandleError(fmt.Errorf("--lang %s: %s. Supported: %s", langFlag, reason, scaffolding.SupportedLanguageNames), "language validation")
				}
				if !scaffolding.IsValidLanguage(langFlag) {
					HandleError(fmt.Errorf("invalid language '%s'. Supported: %s", langFlag, scaffolding.SupportedLanguageNames), "language validation")
				}
				languageType = scaffolding.LanguageType(langFlag)
				config := scaffolding.GetLanguageConfig(languageType)
				framework = config.Framework
			} else if runtimeFlag != "" {
				if reason, ok := scaffolding.UnavailableLanguageReason(runtimeFlag); ok {
					HandleError(fmt.Errorf("--runtime %s: %s. Supported: %s", runtimeFlag, reason, scaffolding.SupportedLanguageNames), "runtime validation")
				}
				if !scaffolding.IsValidLanguage(runtimeFlag) {
					HandleError(fmt.Errorf("invalid runtime '%s'. Supported: %s", runtimeFlag, scaffolding.SupportedLanguageNames), "runtime validation")
				}
				languageType = scaffolding.LanguageType(runtimeFlag)
				config := scaffolding.GetLanguageConfig(languageType)
				framework = config.Framework
			}

			// Override framework if specified
			if frameworkFlag != "" {
				framework = frameworkFlag
			}
		}

		// --pkg-manager means npm/pnpm/yarn for Node.js and pip/poetry for Python. The language
		// may still be asked later (--no-tui without --lang), so both are resolved here.
		pythonPM, nodeFlag := pkgManager, ""
		if pkgmanager.IsNodeManager(strings.ToLower(pkgManager)) {
			pythonPM, nodeFlag = "", pkgManager
		} else if pkgManager != "" && pkgManager != "pip" && pkgManager != "poetry" {
			HandleError(fmt.Errorf("unknown --pkg-manager %q (Node.js: npm, pnpm, yarn; Python: pip, poetry)", pkgManager), "package manager")
		}
		languageKnown := langFlag != "" || runtimeFlag != "" || useTUI
		if languageKnown && pkgManager != "" {
			switch {
			case isNodeLanguage(languageType) && nodeFlag == "":
				HandleError(fmt.Errorf("--pkg-manager %q is not a Node.js package manager (use npm, pnpm or yarn)", pkgManager), "package manager")
			case languageType == scaffolding.LanguagePythonFastAPI && pythonPM == "":
				HandleError(fmt.Errorf("--pkg-manager %q is not a Python package manager (use pip or poetry)", pkgManager), "package manager")
			case !isNodeLanguage(languageType) && languageType != scaffolding.LanguagePythonFastAPI:
				HandleError(fmt.Errorf("--pkg-manager is not used for %s projects", languageType), "package manager")
			}
		}
		if nodeFlag == "" && tuiPM != "" && isNodeLanguage(languageType) {
			nodeFlag = tuiPM // chosen in the TUI
		}
		nodePM, pmErr := nodePackageManager(nodeFlag)
		if pmErr != nil {
			HandleError(pmErr, "package manager")
		}
		pkgManager = pythonPM

		// Prepare project options
		opts := ProjectOptions{
			NodePM:           nodePM,
			SkipInstall:      skipInstall,
			MiddlewareFlag:   middlewareFlag,
			ControllerType:   controllerType,
			SkipTests:        skipTests,
			SkipDocs:         skipDocs,
			LanguageExplicit: langFlag != "" || runtimeFlag != "" || useTUI,
			// Infrastructure options
			IncludeCI:      includeCI,
			IncludeDocker:  includeDocker,
			IncludeHealth:  includeHealth,
			IncludeCompose: includeCompose,
			// Python-specific options
			PkgManager:     pkgManager,
			AsyncEndpoints: asyncFlag,
			Tracing:        tracing,
		}
		if languageKnown {
			if err := checkTracingSupported(languageType, opts); err != nil {
				HandleError(err, "tracing")
			}
		}

		// Initialize project (skip prompt-based config if TUI was used)
		var err error
		if useTUI {
			// Use TUI-collected configuration
			err = initializeProjectWithTUIConfig(projectName, languageType, framework, corsOriginsList, backendServices, opts)
		} else {
			// Use existing prompt-based flow
			languageType, framework, backendServices, err = initializeProjectWithOptions(projectName, languageType, framework, opts)
		}
		if err != nil {
			HandleError(err, "project initialization")
		}

		LogSuccess(fmt.Sprintf("BFF project '%s' initialized successfully", projectName))

		// Check tools and show personalized guidance
		showPostInitGuidance(projectName, string(languageType), framework, backendServices, opts)

		showBackendConfigSummary(backendServices)
		showSetupInstructions(backendServices, projectName)

		// Go projects have no JWT auth yet; Node.js and Python projects verify JWTs with JWT_SECRET
		if languageType != scaffolding.LanguageGo {
			fmt.Println()
			fmt.Println("🔐 Authentication:")
			fmt.Println("   Set JWT_SECRET in .env to a random value of at least 32 characters")
			fmt.Println("   (e.g. openssl rand -base64 48) before running in production.")
		}

		fmt.Println()
		fmt.Println("🔍 Run 'bffgen doctor' to check your project health")
	},
}

func init() {
	initCmd.Flags().StringP("lang", "l", "", "Programming language/runtime ("+scaffolding.SupportedLanguageNames+")")
	initCmd.Flags().StringP("runtime", "r", "", "Programming language/runtime ("+scaffolding.SupportedLanguageNames+") - alias for --lang")
	initCmd.Flags().StringP("framework", "f", "", "Framework (chi, echo, fiber for Go; express, fastify, apollo for Node.js; fastapi for Python; gqlgen for Go GraphQL)")
	initCmd.Flags().String("middleware", "", "Comma-separated list of middleware to include (validation,requestId,all,none)")
	initCmd.Flags().String("controller-type", "both", "Controller type for Node.js projects (basic,aggregator,both)")
	initCmd.Flags().Bool("skip-tests", false, "Skip test file generation")
	initCmd.Flags().Bool("skip-docs", false, "Skip API documentation generation")
	initCmd.Flags().Bool("tracing", false, "Add OpenTelemetry tracing, active when OTEL_EXPORTER_OTLP_ENDPOINT is set (Node.js and Python)")
	initCmd.Flags().Bool("no-tui", false, "Disable interactive Terminal UI and use traditional prompts instead")
	initCmd.Flags().StringP("template", "t", "", "Use an installed project template (see 'bffgen template list' and 'bffgen template install')")

	initCmd.Flags().String("pkg-manager", "", "Package manager: npm, pnpm or yarn for Node.js (default: the one running bffgen, else npm); pip or poetry for Python (default: pip)")
	initCmd.Flags().Bool("skip-install", false, "Do not install dependencies after creating a Node.js project")

	// Python-specific flags
	initCmd.Flags().Bool("async", true, "Generate async FastAPI endpoints (default: true)")

	// Infrastructure scaffolding flags
	initCmd.Flags().Bool("include-ci", false, "Generate GitHub Actions CI/CD workflow")
	initCmd.Flags().Bool("include-docker", false, "Generate production Dockerfile and .dockerignore")
	initCmd.Flags().Bool("include-health", false, "Generate enhanced health checks with dependency checking")
	initCmd.Flags().Bool("include-compose", false, "Generate development docker-compose.yml")
	initCmd.Flags().Bool("include-all-infra", false, "Generate all infrastructure files (CI, Docker, health checks, docker-compose)")
}

// initializeFromTemplate creates a project from a template
func initializeFromTemplate(projectName, templateName string) error {
	fmt.Printf("\n🎨 Using template: %s\n", templateName)
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	// Get template
	templatesDir, err := templates.GetDefaultTemplatesDir()
	if err != nil {
		return fmt.Errorf("failed to get templates directory: %w", err)
	}

	manager := templates.NewManager(templatesDir)
	template, err := manager.Get(templateName)
	if err != nil {
		return fmt.Errorf("template not found: %w", err)
	}

	// Map template language to scaffolding language type
	var langType scaffolding.LanguageType
	var framework string

	switch template.Language {
	case "nodejs-express":
		langType = scaffolding.LanguageNodeExpress
		framework = "express"
	case "nodejs-fastify":
		langType = scaffolding.LanguageNodeFastify
		framework = "fastify"
	case "go", "go-chi":
		langType = scaffolding.LanguageGo
		framework = "chi"
	case "go-echo":
		langType = scaffolding.LanguageGo
		framework = "echo"
	case "go-fiber":
		langType = scaffolding.LanguageGo
		framework = "fiber"
	case "python-fastapi":
		langType = scaffolding.LanguagePythonFastAPI
		framework = "fastapi"
	default:
		return fmt.Errorf("unsupported template language: %s", template.Language)
	}

	fmt.Printf("📦 Language: %s (%s)\n", langType, framework)
	fmt.Printf("🔧 Creating base BFF project...\n\n")

	// Create project directory structure
	if err := os.MkdirAll(projectName, 0755); err != nil {
		return fmt.Errorf("failed to create project directory: %w", err)
	}

	if err := createProjectDirectories(projectName, langType); err != nil {
		return fmt.Errorf("failed to create directories: %w", err)
	}

	// Use template defaults for backend services and CORS
	backendServices := []types.BackendService{
		{Name: "api", BaseURL: "http://localhost:8000", Port: 8000},
	}
	corsOrigins := []string{"http://localhost:3000"}

	// Create CORS config
	corsConfig := generateCORSConfigWithLang(corsOrigins, framework, langType)

	// Copy auth package for Go projects
	if langType == scaffolding.LanguageGo {
		if err := copyAuthPackage(projectName); err != nil {
			fmt.Printf("⚠️  Warning: Could not copy auth package: %v\n", err)
		}
	}

	// Create dependency files
	opts := ProjectOptions{
		CORSOrigins:      corsOrigins,
		MiddlewareFlag:   "all",
		ControllerType:   "both",
		SkipTests:        false,
		SkipDocs:         false,
		LanguageExplicit: true,
		IncludeCI:        false,
		IncludeDocker:    false,
		IncludeHealth:    false,
		IncludeCompose:   false,
		PkgManager:       "pip",
		NodePM:           pkgmanager.Manager{Name: pkgmanager.NPM},
		AsyncEndpoints:   true,
	}

	if err := createDependencyFilesWithOptions(projectName, langType, framework, opts); err != nil {
		return fmt.Errorf("failed to create dependency files: %w", err)
	}

	// Create main file
	if err := createMainFileWithOptions(projectName, langType, framework, corsConfig, backendServices, opts); err != nil {
		return fmt.Errorf("failed to create main file: %w", err)
	}

	fmt.Printf("\n🎨 Applying template customizations...\n")

	// Collect variable values
	vars := make(map[string]string)
	vars["PROJECT_NAME"] = projectName
	vars["PORT"] = "8080"

	// Use default values for variables
	for _, v := range template.Variables {
		if v.Default != "" {
			vars[v.Name] = template.GetVariableValue(v.Name, vars)
		}
	}

	// Overlay template files on top of base project
	scaffolder := templates.NewScaffolder(template, vars)

	// Prepare complex data for template execution (e.g. for GraphQL data sources)
	var templateServices []templates.BackendServiceData
	for _, svc := range backendServices {
		templateServices = append(templateServices, templates.BackendServiceData{
			Name:    svc.Name,
			BaseURL: svc.BaseURL,
			Port:    svc.Port,
		})
	}

	templateData := struct {
		ProjectName     string
		BackendServices []templates.BackendServiceData
		Variables       map[string]string
	}{
		ProjectName:     projectName,
		BackendServices: templateServices,
		Variables:       vars,
	}
	scaffolder.SetData(templateData)

	if err := scaffolder.OverlayFiles(projectName, "."); err != nil {
		return fmt.Errorf("failed to apply template: %w", err)
	}

	fmt.Println("\n✅ Project created successfully!")
	fmt.Printf("\n📋 Template: %s (v%s)\n", template.Name, template.Version)
	fmt.Printf("📁 Location: %s/\n", projectName)

	if len(template.Features) > 0 {
		fmt.Printf("\n✨ Features included:\n")
		for _, feature := range template.Features {
			fmt.Printf("   ✓ %s\n", feature)
		}
	}

	fmt.Printf("\n🚀 Next steps:\n")
	fmt.Printf("  1. cd %s\n", projectName)
	fmt.Printf("  2. Review configuration files\n")
	fmt.Printf("  3. Set up environment variables\n")
	fmt.Printf("  4. Install dependencies\n")
	fmt.Printf("  5. Start development\n\n")

	return nil
}
