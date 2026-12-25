package types

// BFFConfig represents the complete BFF configuration (bff.config.yaml, Go projects)
type BFFConfig struct {
	Services   map[string]Service `yaml:"services"`
	Aggregates []Aggregate        `yaml:"aggregates,omitempty"`
	Settings   Settings           `yaml:"settings"`
}

// Aggregate is a GET route that calls several backends in parallel and answers with their
// combined responses. Same keys and meaning as "aggregates" in bffgen.config.json.
type Aggregate struct {
	Name         string            `yaml:"name,omitempty"`
	ExposeAs     string            `yaml:"exposeAs"`         // path the BFF exposes, e.g. /api/dashboard/:id
	Method       string            `yaml:"method,omitempty"` // only GET is allowed
	RequiresAuth bool              `yaml:"requiresAuth,omitempty"`
	Roles        []string          `yaml:"roles,omitempty"` // one of them is required; implies RequiresAuth
	Sources      []AggregateSource `yaml:"sources"`
}

// AggregateSource is one backend call of an aggregate
type AggregateSource struct {
	Backend  string `yaml:"backend"`            // a key of services
	Path     string `yaml:"path"`               // backend path; parameters come from exposeAs; may have a query
	As       string `yaml:"as,omitempty"`       // key of its data in the response (default: backend)
	Required bool   `yaml:"required,omitempty"` // a failure fails the aggregate instead of leaving null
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
