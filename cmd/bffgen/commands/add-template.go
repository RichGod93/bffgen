package commands

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/RichGod93/bffgen/v3/internal/templates"
	"github.com/RichGod93/bffgen/v3/internal/types"
	"github.com/RichGod93/bffgen/v3/internal/utils"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

var addTemplateCmd = &cobra.Command{
	Use:   "add-template [template-name]",
	Short: "Add a predefined template (auth, ecommerce, content, mobile-api, gateway)",
	Long:  `Add a predefined template to your BFF configuration.`,
	Args:  cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		var templateName string
		if len(args) > 0 {
			templateName = args[0]
		} else {
			templateName = selectTemplate()
		}

		if err := addTemplate(templateName); err != nil {
			fmt.Fprintf(os.Stderr, "Error adding template: %v\n", err)
			os.Exit(1)
		}
	},
}

func selectTemplate() string {
	fmt.Println("🔧 Choose a template:")
	fmt.Println("  1) Auth (login, register, refresh token)")
	fmt.Println("  2) E-commerce (products, cart, checkout)")
	fmt.Println("  3) Content (posts, comments, likes)")
	fmt.Println("  4) Mobile API (GraphQL with aggregations, offline sync, push notifications)")
	fmt.Println("  5) Gateway (comprehensive microservices gateway with REST/GraphQL)")
	fmt.Print("✔ Select template (1-5): ")

	reader := bufio.NewReader(os.Stdin)
	choice, _ := reader.ReadString('\n')
	choice = strings.TrimSpace(choice)

	switch choice {
	case "1":
		return "auth"
	case "2":
		return "ecommerce"
	case "3":
		return "content"
	case "4":
		return "mobile-api"
	case "5":
		return "gateway"
	default:
		fmt.Println("❌ Invalid selection, defaulting to auth")
		return "auth"
	}
}

func addTemplate(templateName string) error {
	// Detect project type (Go, Node.js, or Python)
	projectType := detectProjectType()

	if projectType == "unknown" {
		fmt.Println("❌ No BFF project found in current directory")
		fmt.Println("💡 Run 'bffgen init <project-name>' first or navigate to a BFF project directory")
		return fmt.Errorf("no project configuration found")
	}

	fmt.Printf("🔧 Adding template: %s (project type: %s)\n", templateName, projectType)
	fmt.Println()

	// Handle based on project type
	if projectType == "nodejs" {
		return addTemplateNodeJS(templateName)
	}

	if projectType == "python" {
		return addTemplatePython(templateName)
	}

	// Default: Go project
	return addTemplateGo(templateName)
}

// addTemplateGo handles adding templates for Go projects
func addTemplateGo(templateName string) error {
	// Check if config file exists
	if _, err := os.Stat("bff.config.yaml"); os.IsNotExist(err) {
		fmt.Println("❌ bff.config.yaml not found in current directory")
		fmt.Println("💡 Run 'bffgen init <project-name>' first or navigate to a BFF project directory")
		return fmt.Errorf("config file not found")
	}

	fmt.Printf("📝 Generating Go routes for template: %s\n", templateName)
	fmt.Println()

	// Load template file from embedded filesystem
	templatePath := templateName + ".yaml"
	templateData, err := templates.TemplateFS.ReadFile(templatePath)
	if err != nil {
		return fmt.Errorf("template file not found: %s (available: auth, ecommerce, content, mobile-api, gateway)", templateName)
	}

	var templateConfig types.BFFConfig
	if err := yaml.Unmarshal(templateData, &templateConfig); err != nil {
		return fmt.Errorf("failed to parse template file: %w", err)
	}

	// Load existing config
	config, err := utils.LoadConfig("bff.config.yaml")
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	// Initialize services map if nil
	if config.Services == nil {
		config.Services = make(map[string]types.Service)
	}

	// Merge template services into existing config
	mergedCount := 0
	for serviceName, templateService := range templateConfig.Services {
		if existingService, exists := config.Services[serviceName]; exists {
			// Service exists, ask if user wants to merge
			fmt.Printf("⚠️  Service '%s' already exists. Merge endpoints? (y/N): ", serviceName)
			reader := bufio.NewReader(os.Stdin)
			response, _ := reader.ReadString('\n')
			response = strings.TrimSpace(strings.ToLower(response))

			if response == "y" || response == "yes" {
				// Merge endpoints
				existingService.Endpoints = append(existingService.Endpoints, templateService.Endpoints...)
				config.Services[serviceName] = existingService
				mergedCount += len(templateService.Endpoints)
				fmt.Printf("✅ Merged %d endpoints into existing service '%s'\n", len(templateService.Endpoints), serviceName)
			} else {
				fmt.Printf("⏭️  Skipped service '%s'\n", serviceName)
			}
		} else {
			// New service, add it
			config.Services[serviceName] = templateService
			mergedCount += len(templateService.Endpoints)
			fmt.Printf("✅ Added service '%s' with %d endpoints\n", serviceName, len(templateService.Endpoints))
		}
	}

	// Save updated config
	if err := utils.SaveConfig(config, "bff.config.yaml"); err != nil {
		return fmt.Errorf("failed to save config: %w", err)
	}

	fmt.Println()
	fmt.Printf("✅ Template '%s' applied successfully! Added %d total endpoints.\n", templateName, mergedCount)
	fmt.Println("💡 Run 'bffgen generate' to update your Go code")

	return nil
}

// addTemplateNodeJS handles adding templates for Node.js projects
func addTemplateNodeJS(templateName string) error {
	// Check if config file exists
	if _, err := os.Stat("bffgen.config.json"); os.IsNotExist(err) {
		fmt.Println("❌ bffgen.config.json not found in current directory")
		fmt.Println("💡 Run 'bffgen init <project-name>' first or navigate to a BFF project directory")
		return fmt.Errorf("config file not found")
	}

	fmt.Printf("📝 Generating Node.js routes for template: %s\n", templateName)
	fmt.Println()

	// Load template file from embedded filesystem
	templatePath := templateName + ".yaml"
	templateData, err := templates.TemplateFS.ReadFile(templatePath)
	if err != nil {
		return fmt.Errorf("template file not found: %s (available: auth, ecommerce, content, mobile-api, gateway)", templateName)
	}

	var templateConfig types.BFFConfig
	if err := yaml.Unmarshal(templateData, &templateConfig); err != nil {
		return fmt.Errorf("failed to parse template file: %w", err)
	}

	// Load existing bffgen.config.json
	configData, err := os.ReadFile("bffgen.config.json")
	if err != nil {
		return fmt.Errorf("failed to read config: %w", err)
	}

	var config map[string]interface{}
	// Parse as JSON first, fall back to YAML
	if err := json.Unmarshal(configData, &config); err != nil {
		// Try YAML parsing
		if err := yaml.Unmarshal(configData, &config); err != nil {
			return fmt.Errorf("failed to parse config: %w", err)
		}
	}

	// Get or create backends array
	backends, ok := config["backends"].([]interface{})
	if !ok {
		backends = []interface{}{}
	}

	// Add template services as backends
	mergedCount := 0
	// Sorted, so the same template always produces the same config
	serviceNames := make([]string, 0, len(templateConfig.Services))
	for serviceName := range templateConfig.Services {
		serviceNames = append(serviceNames, serviceName)
	}
	sort.Strings(serviceNames)
	for _, serviceName := range serviceNames {
		templateService := templateConfig.Services[serviceName]
		// Create backend entry
		backend := map[string]interface{}{
			"name":    serviceName,
			"baseUrl": templateService.BaseURL,
			"timeout": defaultBackendTimeoutMs,
			"retries": defaultBackendRetries,
			"healthCheck": map[string]interface{}{
				"enabled":  true,
				"path":     "/health",
				"interval": 60000,
			},
		}

		// Add endpoints
		endpoints := []map[string]interface{}{}
		for _, endpoint := range templateService.Endpoints {
			endpoints = append(endpoints, map[string]interface{}{
				"name":         endpoint.Name,
				"path":         endpoint.Path,
				"method":       endpoint.Method,
				"exposeAs":     endpoint.ExposeAs,
				"requiresAuth": false, // Default to false, can be customized
			})
		}
		backend["endpoints"] = endpoints

		backends = append(backends, backend)
		mergedCount += len(templateService.Endpoints)
		fmt.Printf("✅ Added service '%s' with %d endpoints\n", serviceName, len(templateService.Endpoints))
	}

	config["backends"] = backends

	// Save updated config as JSON with proper indentation
	updatedData, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	if err := os.WriteFile("bffgen.config.json", updatedData, utils.ProjectFilePerm); err != nil {
		return fmt.Errorf("failed to save config: %w", err)
	}

	fmt.Println()
	fmt.Printf("✅ Template '%s' applied successfully! Added %d total endpoints.\n", templateName, mergedCount)
	fmt.Println("💡 Run 'bffgen generate' to update your route files")

	return nil
}

// addTemplatePython handles adding templates for Python projects
func addTemplatePython(templateName string) error {
	// Check if config file exists
	if _, err := os.Stat("bffgen.config.py.json"); os.IsNotExist(err) {
		fmt.Println("❌ bffgen.config.py.json not found in current directory")
		fmt.Println("💡 Run 'bffgen init <project-name> --lang python-fastapi' first or navigate to a BFF project directory")
		return fmt.Errorf("config file not found")
	}

	fmt.Printf("📝 Generating Python routes for template: %s\n", templateName)
	fmt.Println()

	// Load template file from embedded filesystem
	templatePath := templateName + ".yaml"
	templateData, err := templates.TemplateFS.ReadFile(templatePath)
	if err != nil {
		return fmt.Errorf("template file not found: %s (available: auth, ecommerce, content, mobile-api, gateway)", templateName)
	}

	var templateConfig types.BFFConfig
	if err := yaml.Unmarshal(templateData, &templateConfig); err != nil {
		return fmt.Errorf("failed to parse template file: %w", err)
	}

	// Load existing bffgen.config.py.json
	configData, err := os.ReadFile("bffgen.config.py.json")
	if err != nil {
		return fmt.Errorf("failed to read config: %w", err)
	}

	var config map[string]interface{}
	if err := json.Unmarshal(configData, &config); err != nil {
		return fmt.Errorf("failed to parse config: %w", err)
	}

	// Get or create backends array
	backends, ok := config["backends"].([]interface{})
	if !ok {
		backends = []interface{}{}
	}

	// Add template services as backends
	mergedCount := 0
	// Sorted, so the same template always produces the same config
	serviceNames := make([]string, 0, len(templateConfig.Services))
	for serviceName := range templateConfig.Services {
		serviceNames = append(serviceNames, serviceName)
	}
	sort.Strings(serviceNames)
	for _, serviceName := range serviceNames {
		templateService := templateConfig.Services[serviceName]
		// Create backend entry
		backend := map[string]interface{}{
			"name": serviceName,
			"url":  templateService.BaseURL,
		}

		// Add endpoints
		endpoints := []map[string]interface{}{}
		for _, endpoint := range templateService.Endpoints {
			upstreamPath := endpoint.Path
			if endpoint.ExposeAs != "" && endpoint.ExposeAs != endpoint.Path {
				upstreamPath = endpoint.Path
			}

			endpoints = append(endpoints, map[string]interface{}{
				"name":         endpoint.Name,
				"path":         endpoint.ExposeAs,
				"method":       endpoint.Method,
				"upstreamPath": upstreamPath,
			})
		}
		backend["endpoints"] = endpoints

		backends = append(backends, backend)
		mergedCount += len(templateService.Endpoints)
		fmt.Printf("✅ Added service '%s' with %d endpoints\n", serviceName, len(templateService.Endpoints))
	}

	config["backends"] = backends

	// Save updated config as JSON with proper indentation
	updatedData, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	if err := os.WriteFile("bffgen.config.py.json", updatedData, utils.ProjectFilePerm); err != nil {
		return fmt.Errorf("failed to save config: %w", err)
	}

	fmt.Println()
	fmt.Printf("✅ Template '%s' applied successfully! Added %d total endpoints.\n", templateName, mergedCount)
	fmt.Println("💡 Run 'bffgen generate' to update your Python routers")

	return nil
}
