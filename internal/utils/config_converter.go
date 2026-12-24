package utils

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"

	"github.com/RichGod93/bffgen/v3/internal/types"
	"gopkg.in/yaml.v3"
)

// ConvertYAMLToJSON converts bff.config.yaml to bffgen.config.json
func ConvertYAMLToJSON(outputPath string) error {
	// Read YAML file
	yamlPath := "bff.config.yaml"
	if _, err := os.Stat(yamlPath); os.IsNotExist(err) {
		return fmt.Errorf("bff.config.yaml not found")
	}

	config, err := LoadConfig(yamlPath)
	if err != nil {
		return fmt.Errorf("failed to load YAML config: %w", err)
	}

	// Convert to Node.js config format
	nodeConfig := convertGoConfigToNodeJS(config)

	// Determine output path
	if outputPath == "" {
		outputPath = "bffgen.config.json"
	}

	// Write JSON file
	data, err := json.MarshalIndent(nodeConfig, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal JSON: %w", err)
	}

	if err := os.WriteFile(outputPath, data, 0644); err != nil {
		return fmt.Errorf("failed to write JSON file: %w", err)
	}

	fmt.Printf("📄 Converted bff.config.yaml → %s\n", outputPath)
	return nil
}

// ConvertJSONToYAML converts bffgen.config.json to bff.config.yaml
func ConvertJSONToYAML(outputPath string) error {
	// Read JSON file
	jsonPath := "bffgen.config.json"
	if _, err := os.Stat(jsonPath); os.IsNotExist(err) {
		return fmt.Errorf("bffgen.config.json not found")
	}

	data, err := os.ReadFile(jsonPath)
	if err != nil {
		return fmt.Errorf("failed to read JSON config: %w", err)
	}

	var nodeConfig map[string]interface{}
	if err := json.Unmarshal(data, &nodeConfig); err != nil {
		return fmt.Errorf("failed to parse JSON: %w", err)
	}

	// Convert to Go config format
	goConfig := convertNodeJSConfigToGo(nodeConfig)

	// Determine output path
	if outputPath == "" {
		outputPath = "bff.config.yaml"
	}

	// Write YAML file
	yamlData, err := yaml.Marshal(goConfig)
	if err != nil {
		return fmt.Errorf("failed to marshal YAML: %w", err)
	}

	if err := os.WriteFile(outputPath, yamlData, 0644); err != nil {
		return fmt.Errorf("failed to write YAML file: %w", err)
	}

	fmt.Printf("📄 Converted bffgen.config.json → %s\n", outputPath)
	return nil
}

// convertGoConfigToNodeJS converts Go config structure to Node.js format
func convertGoConfigToNodeJS(config *types.BFFConfig) map[string]interface{} {
	result := map[string]interface{}{
		"project": map[string]interface{}{
			"name":      "converted-project",
			"version":   "1.0.0",
			"framework": "express", // Default to express
		},
		"server": map[string]interface{}{
			"port":     config.Settings.Port,
			"host":     "0.0.0.0",
			"nodeEnv":  "development",
			"logLevel": "info",
		},
		"cors": map[string]interface{}{
			"origins":        []string{"http://localhost:3000"},
			"credentials":    true,
			"methods":        []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
			"allowedHeaders": []string{"Content-Type", "Authorization"},
			"maxAge":         3600,
		},
		"rateLimiting": map[string]interface{}{
			"enabled":         true,
			"windowMs":        900000,
			"maxRequests":     100,
			"standardHeaders": true,
			"legacyHeaders":   false,
		},
		"backends": []interface{}{},
	}

	// Convert services to backends, in name order so the output is deterministic
	names := make([]string, 0, len(config.Services))
	for name := range config.Services {
		names = append(names, name)
	}
	sort.Strings(names)
	backends := []interface{}{}
	for _, serviceName := range names {
		service := config.Services[serviceName]
		backend := map[string]interface{}{
			"name":    serviceName,
			"baseUrl": service.BaseURL,
			"healthCheck": map[string]interface{}{
				"enabled":  true,
				"path":     "/health",
				"interval": 60000,
			},
			"endpoints": []interface{}{},
		}
		// resilience settings: the service's own, else the Go defaults from settings
		if timeout := yamlNumberOrString(service.Timeout); timeout != nil {
			backend["timeout"] = timeout
		} else if config.Settings.Timeout != "" {
			backend["timeout"] = config.Settings.Timeout
		}
		if service.Retries != nil {
			backend["retries"] = *service.Retries
		} else if config.Settings.Retries != nil {
			backend["retries"] = *config.Settings.Retries
		}
		if cb := service.CircuitBreaker; cb != nil {
			breaker := map[string]interface{}{}
			if cb.Enabled != nil {
				breaker["enabled"] = *cb.Enabled
			}
			if cb.FailureThreshold != nil {
				breaker["failureThreshold"] = *cb.FailureThreshold
			}
			if reset := yamlNumberOrString(cb.ResetTimeout); reset != nil {
				breaker["resetTimeout"] = reset
			}
			backend["circuitBreaker"] = breaker
		}

		// Convert endpoints
		endpoints := []interface{}{}
		for _, endpoint := range service.Endpoints {
			ep := map[string]interface{}{
				"name":         endpoint.Name,
				"path":         endpoint.Path,
				"method":       endpoint.Method,
				"exposeAs":     endpoint.ExposeAs,
				"requiresAuth": endpoint.RequiresAuth || len(endpoint.Roles) > 0,
			}
			if len(endpoint.Roles) > 0 {
				ep["roles"] = endpoint.Roles
			}
			endpoints = append(endpoints, ep)
		}

		backend["endpoints"] = endpoints
		backends = append(backends, backend)
	}

	result["backends"] = backends
	if aggregates := convertGoAggregatesToNodeJS(config.Aggregates); len(aggregates) > 0 {
		result["aggregates"] = aggregates
	}

	return result
}

// convertGoAggregatesToNodeJS writes the aggregates of a Go config as bffgen.config.json holds them
func convertGoAggregatesToNodeJS(list []types.Aggregate) []interface{} {
	var aggregates []interface{}
	for _, aggregate := range list {
		entry := map[string]interface{}{"exposeAs": aggregate.ExposeAs}
		if aggregate.Name != "" {
			entry["name"] = aggregate.Name
		}
		if aggregate.Method != "" {
			entry["method"] = aggregate.Method
		}
		if aggregate.RequiresAuth {
			entry["requiresAuth"] = true
		}
		if len(aggregate.Roles) > 0 {
			entry["roles"] = aggregate.Roles
		}
		sources := []interface{}{}
		for _, source := range aggregate.Sources {
			src := map[string]interface{}{"backend": source.Backend, "path": source.Path}
			if source.As != "" {
				src["as"] = source.As
			}
			if source.Required {
				src["required"] = true
			}
			sources = append(sources, src)
		}
		entry["sources"] = sources
		aggregates = append(aggregates, entry)
	}
	return aggregates
}

// convertNodeJSAggregatesToGo reads "aggregates" of bffgen.config.json into the Go config. Entries
// are copied as written; generate validates them.
func convertNodeJSAggregatesToGo(raw interface{}) []types.Aggregate {
	list, _ := raw.([]interface{})
	var aggregates []types.Aggregate
	for _, a := range list {
		entry, ok := a.(map[string]interface{})
		if !ok {
			continue
		}
		aggregate := types.Aggregate{
			Name:     getStringOrDefault(entry, "name", ""),
			ExposeAs: getStringOrDefault(entry, "exposeAs", ""),
			Method:   getStringOrDefault(entry, "method", ""),
		}
		aggregate.RequiresAuth, _ = entry["requiresAuth"].(bool)
		if roles, ok := entry["roles"].([]interface{}); ok {
			for _, r := range roles {
				if role, ok := r.(string); ok {
					aggregate.Roles = append(aggregate.Roles, role)
				}
			}
		}
		sources, _ := entry["sources"].([]interface{})
		for _, s := range sources {
			source, ok := s.(map[string]interface{})
			if !ok {
				continue
			}
			src := types.AggregateSource{
				Backend: getStringOrDefault(source, "backend", ""),
				Path:    getStringOrDefault(source, "path", ""),
				As:      getStringOrDefault(source, "as", ""),
			}
			src.Required, _ = source["required"].(bool)
			aggregate.Sources = append(aggregate.Sources, src)
		}
		aggregates = append(aggregates, aggregate)
	}
	return aggregates
}

// convertNodeJSConfigToGo converts Node.js config structure to Go format
func convertNodeJSConfigToGo(nodeConfig map[string]interface{}) *types.BFFConfig {
	config := &types.BFFConfig{
		Services: make(map[string]types.Service),
		// the Node.js defaults, so backends without their own settings behave the same
		Settings: types.Settings{
			Port:    8080,
			Timeout: "10s",
			Retries: intPtr(2),
		},
	}

	// Get server settings
	if server, ok := nodeConfig["server"].(map[string]interface{}); ok {
		if port, ok := server["port"].(float64); ok {
			config.Settings.Port = int(port)
		}
	}

	// Convert backends to services
	if backends, ok := nodeConfig["backends"].([]interface{}); ok {
		for _, b := range backends {
			backend, ok := b.(map[string]interface{})
			if !ok {
				continue
			}

			serviceName, _ := backend["name"].(string)
			baseURL, _ := backend["baseUrl"].(string)

			if serviceName == "" || baseURL == "" {
				continue
			}

			service := types.Service{
				BaseURL:   baseURL,
				Timeout:   jsonNumberOrString(backend["timeout"]),
				Endpoints: []types.Endpoint{},
			}
			if retries, ok := wholeNumber(backend["retries"]); ok {
				service.Retries = intPtr(retries)
			}
			if breaker, ok := backend["circuitBreaker"].(map[string]interface{}); ok {
				cb := &types.CircuitBreaker{ResetTimeout: jsonNumberOrString(breaker["resetTimeout"])}
				if enabled, ok := breaker["enabled"].(bool); ok {
					cb.Enabled = &enabled
				}
				if threshold, ok := wholeNumber(breaker["failureThreshold"]); ok {
					cb.FailureThreshold = intPtr(threshold)
				}
				service.CircuitBreaker = cb
			}

			// Convert endpoints
			if endpoints, ok := backend["endpoints"].([]interface{}); ok {
				for _, e := range endpoints {
					endpoint, ok := e.(map[string]interface{})
					if !ok {
						continue
					}

					ep := types.Endpoint{
						Name:     getStringOrDefault(endpoint, "name", ""),
						Path:     getStringOrDefault(endpoint, "path", ""),
						Method:   getStringOrDefault(endpoint, "method", "GET"),
						ExposeAs: getStringOrDefault(endpoint, "exposeAs", ""),
					}
					ep.RequiresAuth, _ = endpoint["requiresAuth"].(bool)
					if roles, ok := endpoint["roles"].([]interface{}); ok {
						for _, r := range roles {
							if role, ok := r.(string); ok {
								ep.Roles = append(ep.Roles, role)
							}
						}
					}

					service.Endpoints = append(service.Endpoints, ep)
				}
			}

			config.Services[serviceName] = service
		}
	}
	config.Aggregates = convertNodeJSAggregatesToGo(nodeConfig["aggregates"])

	return config
}

func intPtr(n int) *int { return &n }

// wholeNumber returns a JSON number that is a non-negative whole number as an int
func wholeNumber(v interface{}) (int, bool) {
	n, ok := v.(float64)
	if !ok || n < 0 || n != float64(int(n)) {
		return 0, false
	}
	return int(n), true
}

// jsonNumberOrString carries a JSON time setting (ms or a duration string) into the YAML
// config: whole numbers as int, strings as they are, anything else (or nothing) as nil
func jsonNumberOrString(v interface{}) interface{} {
	if s, ok := v.(string); ok {
		return s
	}
	if n, ok := wholeNumber(v); ok {
		return n
	}
	return nil
}

// yamlNumberOrString returns a YAML time setting (ms or a duration string) for JSON, or nil
func yamlNumberOrString(v interface{}) interface{} {
	switch t := v.(type) {
	case int, string:
		return t
	case float64:
		return t
	}
	return nil
}

// getStringOrDefault safely gets a string value with a default
func getStringOrDefault(m map[string]interface{}, key, defaultValue string) string {
	if val, ok := m[key].(string); ok {
		return val
	}
	return defaultValue
}
