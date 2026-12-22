package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/RichGod93/bffgen/v3/internal/utils"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

var generateDocsCmd = &cobra.Command{
	Use:   "generate-docs",
	Short: "Generate OpenAPI documentation from config",
	Long:  `Generate OpenAPI 3.0 specification from bffgen.config.json`,
	Run: func(cmd *cobra.Command, args []string) {
		if err := generateDocs(); err != nil {
			fmt.Fprintf(os.Stderr, "Error generating docs: %v\n", err)
			os.Exit(1)
		}
	},
}

var (
	outputFormat string
	outputPath   string
)

func init() {
	generateDocsCmd.Flags().StringVarP(&outputFormat, "format", "f", "yaml", "Output format (yaml or json)")
	generateDocsCmd.Flags().StringVarP(&outputPath, "output", "o", "docs/openapi.yaml", "Output file path")
}

func generateDocs() error {
	fmt.Println("📚 Generating OpenAPI documentation from bffgen.config.json")

	// Check if config file exists
	if _, err := os.Stat("bffgen.config.json"); os.IsNotExist(err) {
		fmt.Println("❌ bffgen.config.json not found in current directory")
		fmt.Println("💡 Run 'bffgen init <project-name>' first or navigate to a BFF project directory")
		return fmt.Errorf("config file not found")
	}

	// Load bffgen.config.json
	configData, err := os.ReadFile("bffgen.config.json")
	if err != nil {
		return fmt.Errorf("failed to read config: %w", err)
	}

	var config map[string]interface{}
	if err := json.Unmarshal(configData, &config); err != nil {
		return fmt.Errorf("failed to parse config: %w", err)
	}

	if backends, _ := config["backends"].([]interface{}); len(backends) == 0 {
		fmt.Println("⚠️  No backends configured in bffgen.config.json")
		return nil
	}
	openAPISpec, err := buildOpenAPIDocument(config)
	if err != nil {
		// generate rejects this config; leave the aggregates out rather than document them wrongly
		fmt.Printf("⚠️  Aggregates not documented: %v\n", err)
	}

	// Create docs directory if it doesn't exist
	docsDir := filepath.Dir(outputPath)
	if err := os.MkdirAll(docsDir, utils.ProjectDirPerm); err != nil {
		return fmt.Errorf("failed to create docs directory: %w", err)
	}

	// Write output based on format
	var outputData []byte
	if outputFormat == "json" {
		outputData, err = json.MarshalIndent(openAPISpec, "", "  ")
		if err != nil {
			return fmt.Errorf("failed to marshal JSON: %w", err)
		}
	} else {
		outputData, err = yaml.Marshal(openAPISpec)
		if err != nil {
			return fmt.Errorf("failed to marshal YAML: %w", err)
		}
	}

	if err := os.WriteFile(outputPath, outputData, utils.ProjectFilePerm); err != nil {
		return fmt.Errorf("failed to write output file: %w", err)
	}

	fmt.Println()
	fmt.Printf("✅ OpenAPI documentation generated successfully!\n")
	fmt.Printf("📁 Output file: %s\n", outputPath)
	fmt.Println()
	fmt.Println("💡 You can now:")
	fmt.Println("   1. View it in Swagger UI: http://localhost:8080/api-docs")
	fmt.Println("   2. Import it into Postman")
	fmt.Println("   3. Use it for API client generation")

	return nil
}

// buildOpenAPIDocument builds the OpenAPI document for a bffgen.config.json: one operation per
// endpoint and aggregate. With an invalid "aggregates" section it returns the document without
// aggregates, and the error.
func buildOpenAPIDocument(config map[string]interface{}) (map[string]interface{}, error) {
	projectInfo, _ := config["project"].(map[string]interface{})
	projectName, _ := projectInfo["name"].(string)
	if projectName == "" {
		projectName = "BFF API"
	}
	backends, _ := config["backends"].([]interface{})
	spec := generateOpenAPISpec(projectName, backends)
	aggregates, err := parseAggregates(config, false)
	addAggregateDocs(spec, aggregates)
	openAPIPathParams(spec)
	return spec, err
}

// openAPIPathParams rewrites route paths (/users/:id, also /users/{id} in the config) to OpenAPI
// templates (/users/{id}) and declares each path parameter, as OpenAPI requires.
func openAPIPathParams(spec map[string]interface{}) {
	paths := spec["paths"].(map[string]interface{})
	out := make(map[string]interface{}, len(paths))
	for path, item := range paths {
		route := normalizeRouteParams(path)
		names := routeParams(route)
		if len(names) == 0 {
			out[path] = item
			continue
		}
		pathItem := item.(map[string]interface{})
		params := make([]map[string]interface{}, 0, len(names))
		for _, name := range names {
			params = append(params, map[string]interface{}{
				"name": name, "in": "path", "required": true, "schema": map[string]interface{}{"type": "string"},
			})
		}
		pathItem["parameters"] = params
		out[colonParam.ReplaceAllString(route, "{$1}")] = pathItem
	}
	spec["paths"] = out
}

// openAPIJSON is buildOpenAPIDocument as indented JSON with a final newline (keys sorted, so
// the same config always gives the same bytes)
func openAPIJSON(config map[string]interface{}) (string, error) {
	spec, err := buildOpenAPIDocument(config)
	if err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(spec, "", "  ")
	if err != nil {
		return "", err
	}
	return string(data) + "\n", nil
}

func generateOpenAPISpec(projectName string, backends []interface{}) map[string]interface{} {
	spec := map[string]interface{}{
		"openapi": "3.0.0",
		"info": map[string]interface{}{
			"title":       projectName + " API",
			"version":     "1.0.0",
			"description": "Backend-for-Frontend API generated by bffgen",
			"contact": map[string]interface{}{
				"name": "API Support",
			},
			"license": map[string]interface{}{
				"name": "MIT",
			},
		},
		"servers": []map[string]interface{}{
			{
				"url":         "http://localhost:8080",
				"description": "Development server",
			},
		},
		"tags":       generateTags(backends),
		"paths":      generatePaths(backends),
		"components": generateComponents(),
	}

	return spec
}

func generateTags(backends []interface{}) []map[string]interface{} {
	tags := []map[string]interface{}{
		{
			"name":        "health",
			"description": "Health check endpoints",
		},
		{
			"name":        "auth",
			"description": "Authentication endpoints",
		},
	}

	for _, backend := range backends {
		backendMap, ok := backend.(map[string]interface{})
		if !ok {
			continue
		}

		serviceName, _ := backendMap["name"].(string)
		if serviceName != "" {
			tags = append(tags, map[string]interface{}{
				"name":        serviceName,
				"description": fmt.Sprintf("%s service endpoints", toTitleCase(serviceName)),
			})
		}
	}

	return tags
}

func generatePaths(backends []interface{}) map[string]interface{} {
	paths := map[string]interface{}{
		"/health": map[string]interface{}{
			"get": map[string]interface{}{
				"tags":        []string{"health"},
				"summary":     "Health check",
				"description": "Check if the BFF service is running",
				"responses": map[string]interface{}{
					"200": map[string]interface{}{
						"description": "Service is healthy",
						"content": map[string]interface{}{
							"application/json": map[string]interface{}{
								"schema": map[string]interface{}{
									"$ref": "#/components/schemas/HealthResponse",
								},
							},
						},
					},
				},
			},
		},
	}

	for _, backend := range backends {
		backendMap, ok := backend.(map[string]interface{})
		if !ok {
			continue
		}

		serviceName, _ := backendMap["name"].(string)
		endpoints, ok := backendMap["endpoints"].([]interface{})
		if !ok || len(endpoints) == 0 {
			continue
		}

		for _, ep := range endpoints {
			endpoint, ok := ep.(map[string]interface{})
			if !ok {
				continue
			}

			path, _ := endpoint["exposeAs"].(string)
			method, _ := endpoint["method"].(string)
			requiresAuth, _ := endpoint["requiresAuth"].(bool)
			roles, err := endpointRoles(endpoint)
			if err != nil {
				// generate rejects this config; document the endpoint as protected, never as public
				fmt.Printf("⚠️  %s %s: %v\n", method, path, err)
			}
			requiresAuth = requiresAuth || endpoint["roles"] != nil

			if path == "" || method == "" {
				continue
			}

			// Initialize path if it doesn't exist
			if paths[path] == nil {
				paths[path] = make(map[string]interface{})
			}

			pathItem := paths[path].(map[string]interface{})

			// Create operation
			operation := map[string]interface{}{
				"tags":        []string{serviceName},
				"summary":     fmt.Sprintf("%s %s", method, path),
				"description": fmt.Sprintf("Proxies to %s service", serviceName),
				"responses": map[string]interface{}{
					"200": map[string]interface{}{
						"description": "Successful response",
						"content": map[string]interface{}{
							"application/json": map[string]interface{}{
								"schema": map[string]interface{}{
									"type": "object",
								},
							},
						},
					},
					"400": map[string]interface{}{
						"$ref": "#/components/responses/BadRequest",
					},
					"500": map[string]interface{}{
						"$ref": "#/components/responses/InternalServerError",
					},
				},
			}

			if requiresAuth {
				operation["security"] = []map[string]interface{}{
					{"bearerAuth": []string{}},
				}
				operation["responses"].(map[string]interface{})["401"] = map[string]interface{}{
					"$ref": "#/components/responses/Unauthorized",
				}
			}
			if len(roles) > 0 {
				operation["description"] = fmt.Sprintf("Proxies to %s service. Requires one of the roles: %s", serviceName, strings.Join(roles, ", "))
				operation["responses"].(map[string]interface{})["403"] = map[string]interface{}{
					"$ref": "#/components/responses/Forbidden",
				}
			}

			pathItem[strings.ToLower(method)] = operation
		}
	}

	return paths
}

// addAggregateDocs adds an operation per aggregate (see aggregates.go) to an OpenAPI spec
func addAggregateDocs(spec map[string]interface{}, aggregates []aggregateSpec) {
	if len(aggregates) == 0 {
		return
	}
	spec["tags"] = append(spec["tags"].([]map[string]interface{}), map[string]interface{}{
		"name":        "aggregates",
		"description": "Routes that combine several backend responses",
	})
	paths := spec["paths"].(map[string]interface{})
	for _, a := range aggregates {
		var sources []string
		dataProps := map[string]interface{}{}
		statusProps := map[string]interface{}{}
		for _, src := range a.Sources {
			note := ""
			if src.Required {
				note = ", required"
			}
			sources = append(sources, fmt.Sprintf("%s (%s %s%s)", src.As, src.Backend, src.Path, note))
			dataProps[src.As] = map[string]interface{}{"description": fmt.Sprintf("Response of %s %s, or null if it failed", src.Backend, src.Path), "nullable": true}
			statusProps[src.As] = map[string]interface{}{"type": "string", "description": `"ok" or the failure code, e.g. UPSTREAM_TIMEOUT`}
		}
		description := "Calls its sources in parallel: " + strings.Join(sources, "; ") +
			". A failed optional source leaves its data null (partial response, Cache-Control: no-store); a failed required source, or every source failing, fails the request."
		responses := map[string]interface{}{
			"200": map[string]interface{}{
				"description": "Combined responses",
				"content": map[string]interface{}{"application/json": map[string]interface{}{"schema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"data":    map[string]interface{}{"type": "object", "properties": dataProps},
						"sources": map[string]interface{}{"type": "object", "properties": statusProps},
					},
				}}},
			},
			"502": map[string]interface{}{"description": "A required source returned 5xx (UPSTREAM_ERROR)"},
			"503": map[string]interface{}{"description": "A required source is unreachable or its circuit is open (UPSTREAM_UNAVAILABLE, CIRCUIT_OPEN)"},
			"504": map[string]interface{}{"description": "A required source timed out (UPSTREAM_TIMEOUT)"},
		}
		operation := map[string]interface{}{
			"tags":        []string{"aggregates"},
			"summary":     "GET " + a.Path,
			"description": description,
			"responses":   responses,
		}
		if a.RequiresAuth {
			operation["security"] = []map[string]interface{}{{"bearerAuth": []string{}}}
			responses["401"] = map[string]interface{}{"$ref": "#/components/responses/Unauthorized"}
		}
		if len(a.Roles) > 0 {
			operation["description"] = description + " Requires one of the roles: " + strings.Join(a.Roles, ", ")
			responses["403"] = map[string]interface{}{"$ref": "#/components/responses/Forbidden"}
		}
		if paths[a.Path] == nil {
			paths[a.Path] = map[string]interface{}{}
		}
		paths[a.Path].(map[string]interface{})["get"] = operation
	}
}

func generateComponents() map[string]interface{} {
	return map[string]interface{}{
		"securitySchemes": map[string]interface{}{
			"bearerAuth": map[string]interface{}{
				"type":         "http",
				"scheme":       "bearer",
				"bearerFormat": "JWT",
				"description":  "JWT Bearer token authentication",
			},
		},
		"schemas": map[string]interface{}{
			"Error": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"error": map[string]interface{}{
						"type":        "string",
						"description": "Error type",
					},
					"message": map[string]interface{}{
						"type":        "string",
						"description": "Error message",
					},
					"statusCode": map[string]interface{}{
						"type":        "integer",
						"description": "HTTP status code",
					},
				},
			},
			"HealthResponse": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"status": map[string]interface{}{
						"type":        "string",
						"enum":        []string{"healthy", "unhealthy"},
						"description": "Health status",
					},
					"timestamp": map[string]interface{}{
						"type":        "string",
						"format":      "date-time",
						"description": "Current timestamp",
					},
					"uptime": map[string]interface{}{
						"type":        "number",
						"description": "Server uptime in seconds",
					},
					"environment": map[string]interface{}{
						"type":        "string",
						"enum":        []string{"development", "test", "production"},
						"description": "Current environment",
					},
				},
			},
		},
		"responses": map[string]interface{}{
			"BadRequest": map[string]interface{}{
				"description": "Bad request - validation error",
				"content": map[string]interface{}{
					"application/json": map[string]interface{}{
						"schema": map[string]interface{}{
							"$ref": "#/components/schemas/Error",
						},
					},
				},
			},
			"Unauthorized": map[string]interface{}{
				"description": "Unauthorized - authentication required",
				"content": map[string]interface{}{
					"application/json": map[string]interface{}{
						"schema": map[string]interface{}{
							"$ref": "#/components/schemas/Error",
						},
					},
				},
			},
			"Forbidden": map[string]interface{}{
				"description": "Forbidden - authenticated, but without a required role",
				"content": map[string]interface{}{
					"application/json": map[string]interface{}{
						"schema": map[string]interface{}{
							"$ref": "#/components/schemas/Error",
						},
					},
				},
			},
			"InternalServerError": map[string]interface{}{
				"description": "Internal server error",
				"content": map[string]interface{}{
					"application/json": map[string]interface{}{
						"schema": map[string]interface{}{
							"$ref": "#/components/schemas/Error",
						},
					},
				},
			},
		},
	}
}
