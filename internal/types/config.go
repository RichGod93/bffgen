package types

// BFFConfig represents the complete BFF configuration (bff.config.yaml, Go projects)
type BFFConfig struct {
	Services map[string]Service `yaml:"services"`
	Settings Settings           `yaml:"settings"`
}

// Service represents a backend service configuration. Timeout, Retries and CircuitBreaker
// have the same meaning as in bffgen.config.json; unset values fall back to Settings and then
// to bffgen's defaults.
type Service struct {
	BaseURL        string          `yaml:"baseUrl"`
	Timeout        interface{}     `yaml:"timeout,omitempty"` // per attempt: ms, or a duration such as "5s"
	Retries        *int            `yaml:"retries,omitempty"` // extra attempts for GET, HEAD, OPTIONS
	CircuitBreaker *CircuitBreaker `yaml:"circuitBreaker,omitempty"`
	Endpoints      []Endpoint      `yaml:"endpoints"`
}

// CircuitBreaker configures the circuit breaker of one backend
type CircuitBreaker struct {
	Enabled          *bool       `yaml:"enabled,omitempty"`          // default true
	FailureThreshold *int        `yaml:"failureThreshold,omitempty"` // consecutive failures that open it
	ResetTimeout     interface{} `yaml:"resetTimeout,omitempty"`     // ms, or a duration such as "30s"
}

// Endpoint represents a single API endpoint
type Endpoint struct {
	Name     string `yaml:"name"`
	Path     string `yaml:"path"`
	Method   string `yaml:"method"`
	ExposeAs string `yaml:"exposeAs"`
	// RequiresAuth: a valid JWT is required (401 otherwise). Roles: one of them is required (403
	// otherwise; implies RequiresAuth). Same meaning as in bffgen.config.json.
	RequiresAuth bool     `yaml:"requiresAuth,omitempty"`
	Roles        []string `yaml:"roles,omitempty"`
}

// Settings represents global BFF settings
type Settings struct {
	Port    int    `yaml:"port"`
	Timeout string `yaml:"timeout"`           // default per-attempt timeout of backends, e.g. "10s"
	Retries *int   `yaml:"retries,omitempty"` // default retries of backends
	// CORSOrigins are the origins allowed by CORS (overridden by CORS_ORIGINS); unset: any ("*")
	CORSOrigins []string `yaml:"corsOrigins,omitempty"`
}
