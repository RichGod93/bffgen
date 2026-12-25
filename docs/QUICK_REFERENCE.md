# bffgen Quick Reference Guide

## 🆕 v2.0 Features

```bash
# Validate configuration
bffgen config validate

# Convert config formats
bffgen convert config --from yaml --to json

# Preview changes before applying
bffgen generate --dry-run

# Regenerate files you edited too (your versions are kept as .bak)
bffgen generate --force

# Override runtime detection
bffgen --runtime nodejs-express generate

# Add infrastructure to existing project
bffgen add-infra --ci --docker --compose --health
```

## Commands at a Glance

```bash
# Initialize new project
bffgen init <name> --lang nodejs-express
bffgen init <name> --lang nodejs-fastify
bffgen init <name> --lang python-fastapi
bffgen init <name> --lang go --framework chi

# Generate code (routes, controllers, services)
bffgen generate

# Generate API documentation
bffgen generate-docs

# Add templates
bffgen add-template auth
bffgen add-template ecommerce
bffgen add-template content

# Add custom route
bffgen add-route

# Create Postman collection
bffgen postman

# Run development server (Go only)
bffgen dev

# Check project health
bffgen doctor
```

## Global Flags (All Commands)

```bash
--runtime string     Override runtime detection (go, nodejs-express, nodejs-fastify)
--verbose, -v        Enable verbose output
--no-color           Disable colored output
--config-path        Path to global config (default: ~/.bffgen/config.yaml)
```

## Init Flags

```bash
# Language/Runtime
--lang, -l          go, nodejs-express, nodejs-fastify
--runtime, -r       (alias for --lang)

# Framework
--framework, -f     chi, echo, fiber (Go)
                    express, fastify (Node.js)

# Node.js Specific
--middleware        validation,requestId,all,none
--controller-type   basic, aggregator, both [default: both]
--skip-tests        Don't generate test files
--skip-docs         Don't generate API docs

# Observability (v3.16; metrics are always on, see docs/OBSERVABILITY.md)
--tracing           OpenTelemetry tracing (Node.js, FastAPI), active once OTEL_EXPORTER_OTLP_ENDPOINT is set

# Infrastructure (v2.0)
--include-ci        Generate GitHub Actions workflow
--include-docker    Generate Dockerfile and .dockerignore
--include-health    Generate health check endpoints
--include-compose   Generate docker-compose.yml
--include-all-infra Generate all infrastructure files
```

## Generate Flags (v2.0)

```bash
--dry-run           List what would change; write nothing
--check             Like --dry-run, but exit 1 if generated code is out of date (for CI)
--force             Also regenerate files you edited (your versions are kept as <file>.bak)
--verbose           Show detailed generation steps
```

## Quick Start Recipes

### Express with Full Features

```bash
bffgen init my-bff --lang nodejs-express --middleware all
cd my-bff
bffgen add-template auth
bffgen generate
npm install && npm run dev
```

### Fastify Minimal

```bash
bffgen init my-bff \
  --lang nodejs-fastify \
  --middleware none \
  --skip-tests \
  --skip-docs
cd my-bff
npm install && npm start
```

### Go Chi Server

```bash
bffgen init my-bff --lang go --framework chi
cd my-bff
bffgen add-template ecommerce
bffgen generate
go mod tidy && go run .
```

## Generated File Structure

### Express/Fastify

```
my-bff/
├── src/
│   ├── index.js           # Main server
│   ├── controllers/       # Business logic
│   ├── services/          # HTTP communication
│   ├── middleware/        # Request processing
│   ├── routes/            # Route handlers
│   ├── utils/             # Utilities (logger)
│   └── config/            # Configuration (swagger)
├── tests/                 # Jest tests
├── docs/                  # API documentation
├── jest.config.js
├── package.json
└── bffgen.config.json
```

### Go (experimental)

```
my-bff/
├── main.go                # Chi server and proxy routes (bffgen generate updates it)
├── internal/upstream/     # bffgen runtime: timeouts, retries, circuit breaker, aggregates
├── internal/bff/          # bffgen runtime: JWT auth and roles, rate limiting, request IDs
├── go.mod
└── bff.config.yaml
```

## Common Workflows

### Add New Service Endpoint

```bash
# 1. Add to config manually (bffgen.config.json)
# or use interactive:
bffgen add-route

# 2. Generate code
bffgen generate

# 3. Files created:
# - src/routes/{service}.js
# - src/controllers/{service}.controller.js
# - src/services/{service}.service.js
```

### Generate API Documentation

```bash
# After adding routes
bffgen generate-docs

# Access at http://localhost:8080/api-docs
# Or export: docs/openapi.yaml
```

### Add Tests

```bash
# Tests auto-generated with:
bffgen init my-bff --lang nodejs-express

# Run tests:
cd my-bff
npm test

# Watch mode:
npm run test:watch

# Coverage:
npm run test:coverage
```

## Environment Variables

### Express/Fastify

```env
# Server
NODE_ENV=development
PORT=8080
HOST=0.0.0.0

# CORS
CORS_ORIGINS=http://localhost:3000,http://localhost:5173

# Security
JWT_SECRET=your-secret-key
COOKIE_SECRET=your-cookie-secret

# Logging
LOG_LEVEL=debug

# Backend Services
# (prefix = backend name in upper case, e.g. USERS; see docs/NODEJS_ROUTES.md)
{SERVICE_NAME}_URL=http://localhost:5000/api
{SERVICE_NAME}_TIMEOUT=10000                  # per-attempt timeout in ms
{SERVICE_NAME}_RETRIES=2                      # extra attempts for GET/HEAD/OPTIONS
{SERVICE_NAME}_CIRCUIT_FAILURE_THRESHOLD=5
{SERVICE_NAME}_CIRCUIT_RESET_TIMEOUT=30000

# Rate Limiting (in memory, per instance)
RATE_LIMIT=100

# Optional: Redis for src/utils/cache-manager.js and npm run cache:clear
# REDIS_URL=redis://localhost:6379
```

### Go (experimental)

```bash
PORT=8080                              # listen port (default: settings.port)
USERS_URL=http://users:4001/api        # per backend (<NAME> = backend name in upper case)
USERS_TIMEOUT=2000                     # per-attempt timeout in ms
USERS_RETRIES=1                        # extra attempts for GET/HEAD/OPTIONS
USERS_CIRCUIT_FAILURE_THRESHOLD=3      # consecutive failures that open the circuit
USERS_CIRCUIT_RESET_TIMEOUT=5000       # ms before a trial request
CORS_ORIGINS=https://app.example.com   # comma-separated (default: settings.corsOrigins)
JWT_SECRET=...                         # HS256 key; ENVIRONMENT=production requires 32+ characters
JWT_ROLES_CLAIM=realm_access.roles     # claim with the roles (default: roles, else role)
RATE_LIMIT=100                         # requests per client and window; 0 turns it off
RATE_LIMIT_WINDOW=900000               # window in ms
```

## NPM Scripts (Node.js)

```bash
npm start              # Production server
npm run dev            # Development (node --watch)
npm run dev:watch      # Watch mode
npm test               # Run tests
npm run test:watch     # Test watch mode
npm run test:coverage  # Coverage report
npm run lint           # ESLint
npm run lint:fix       # Auto-fix lint errors
npm run format         # Prettier format
npm run validate       # Lint + format + test
```

## Accessing Generated Features

### Swagger UI

```
http://localhost:8080/api-docs
```

### OpenAPI Spec

```
http://localhost:8080/api-docs/json
```

### Health Checks

```
http://localhost:8080/health      # Health status
http://localhost:8080/ready       # Readiness check
http://localhost:8080/live        # Liveness (Fastify)
```

## Customization

### Modify Controller Logic

Edit `src/controllers/{service}.controller.js` and add:

- Data transformation
- Multi-service aggregation
- Caching logic
- Business rules

### Modify Service Layer

Edit `src/services/{service}.service.js` and customize:

- Request/response interceptors
- Error handling
- Retry logic
- Timeout settings

### Add Custom Middleware

Create `src/middleware/{custom}.js` and register in `src/index.js`

### Extend Tests

Add test files in `tests/unit/` or `tests/integration/`

## Tips & Best Practices

### Controllers

- Use **basic** for simple pass-through
- Use **aggregator** when combining multiple services
- Implement caching in aggregator controllers

### Services

- Configure timeouts per service via env vars
- Use retry logic for transient failures
- Transform backend errors to standard format

### Middleware

- Order matters: logger → auth → validation → routes
- Express 5 sends errors thrown or rejected in async handlers to the error handler itself
- Use Fastify hooks for async operations

### Testing

- Mock HTTP calls with `nock`
- Use global test helpers from `tests/setup.js`
- Separate unit and integration tests

### Logging

- Use structured logging (JSON) in production
- Include request IDs for correlation
- Log errors with stack traces in development

## Troubleshooting

| Issue               | Solution                                    |
| ------------------- | ------------------------------------------- |
| Build fails         | Run `go build ./cmd/bffgen` to check errors |
| npm install fails   | Check Node.js version (>=18.0.0)            |
| Tests fail          | Verify all dependencies installed           |
| Swagger not loading | Check config files in `src/config/`         |
| Logger not working  | Check `logs/` directory permissions         |
| Controller errors   | Ensure service files exist                  |
| Service timeout     | Increase timeout in .env                    |

## Performance

### Build Time

- bffgen binary: ~2 seconds
- Project init: < 1 second
- Code generation: < 500ms
- npm install: ~30 seconds

### Generated Code

- Controllers: ~50 lines each
- Services: ~100 lines each
- Tests: ~80 lines each
- Total: Production-ready in seconds

## Support

- **Documentation**: `docs/` directory
- **Examples**: `examples/` directory
- **GitHub**: Issues and PRs welcome
- **Tests**: Run comprehensive test suite
