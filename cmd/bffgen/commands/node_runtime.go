// File: node_runtime.go
// Purpose: Runtime support files that generated Node.js and Python routes depend on

package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/RichGod93/bffgen/v3/internal/registry"
	"github.com/RichGod93/bffgen/v3/internal/scaffolding"
	"github.com/RichGod93/bffgen/v3/internal/templates"
	"github.com/RichGod93/bffgen/v3/internal/utils"
)

// Each runtime template carries a "bffgen:runtime <n>" marker. Bump a file's version here and
// in its template whenever newly generated routes need a changed copy of that file; only files
// whose version changed are replaced in existing projects.
var runtimeMarker = regexp.MustCompile(`bffgen:runtime (\d+)`)

// runtimeFile maps a template to the project file it is written to
type runtimeFile struct {
	template string
	path     string
	version  int // runtime version generated routes expect
	// userIfUnmarked: bffgen never wrote this file without a marker (it was added in 3.8), so an
	// existing file without one is the user's own and is never replaced
	userIfUnmarked bool
	// required: other runtime files require this one, so a file of the user's in its place stops
	// ensureRuntimeFiles before anything is written (only meaningful with userIfUnmarked)
	required bool
}

// nodeRuntimeFiles are written by init and kept current by generate
var nodeRuntimeFiles = []runtimeFile{
	{template: "upstream.js.tmpl", version: 5, path: filepath.Join("src", "utils", "upstream.js")},
	{template: "service-base.js.tmpl", version: 3, path: filepath.Join("src", "services", "httpClient.js")},
	{template: "circuit-breaker.js.tmpl", version: 2, path: filepath.Join("src", "utils", "circuit-breaker.js")},
	// Added in 3.16; upstream.js and httpClient.js require it
	{template: "metrics.js.tmpl", version: 1, path: filepath.Join("src", "utils", "metrics.js"), userIfUnmarked: true, required: true},
	{template: "authorize.js.tmpl", version: 1, path: filepath.Join("src", "middleware", "authorize.js"), userIfUnmarked: true},
	// Before 3.10 init wrote a framework-specific auth.js without a marker; it is replaced (with a backup)
	{template: "auth.js.tmpl", version: 3, path: filepath.Join("src", "middleware", "auth.js")},
}

// apolloRuntimeFiles are written, in addition to nodeRuntimeFiles, for Apollo (nodejs-apollo) projects
var apolloRuntimeFiles = []runtimeFile{
	{template: "graphql-runtime.js.tmpl", version: 2, path: filepath.Join("src", "utils", "graphql.js")},
}

// pythonRuntimeFiles are written by init and kept current by generate (templates under python/common)
var pythonRuntimeFiles = []runtimeFile{
	{template: "upstream.py.tmpl", version: 4, path: filepath.Join("utils", "upstream.py")},
	{template: "http_client.py.tmpl", version: 2, path: filepath.Join("services", "http_client.py")},
	{template: "circuit_breaker.py.tmpl", version: 2, path: filepath.Join("utils", "circuit_breaker.py")},
	// Added in 3.16; upstream.py and http_client.py import it
	{template: "metrics.py.tmpl", version: 1, path: filepath.Join("utils", "metrics.py"), userIfUnmarked: true, required: true},
	{template: "authorize.py.tmpl", version: 1, path: filepath.Join("utils", "authorize.py"), userIfUnmarked: true},
	// Added in 3.16; main.py of new projects uses it (slowapi found no routes in current FastAPI)
	{template: "rate_limit.py.tmpl", version: 1, path: filepath.Join("utils", "rate_limit.py"), userIfUnmarked: true},
}

// goRuntimeFiles are written and kept current by generate in Go projects (templates under go/)
var goRuntimeFiles = []runtimeFile{
	{template: "upstream/upstream.go.tmpl", version: 2, path: filepath.Join("internal", "upstream", "upstream.go"), userIfUnmarked: true},
	{template: "upstream/breaker.go.tmpl", version: 1, path: filepath.Join("internal", "upstream", "breaker.go"), userIfUnmarked: true},
	// Added in 3.17: aggregates
	{template: "upstream/aggregate.go.tmpl", version: 1, path: filepath.Join("internal", "upstream", "aggregate.go"), userIfUnmarked: true},
	// Added in 3.16: JWT auth and roles, rate limiting, request IDs
	{template: "bff/auth.go.tmpl", version: 1, path: filepath.Join("internal", "bff", "auth.go"), userIfUnmarked: true},
	{template: "bff/ratelimit.go.tmpl", version: 1, path: filepath.Join("internal", "bff", "ratelimit.go"), userIfUnmarked: true},
	{template: "bff/requestid.go.tmpl", version: 1, path: filepath.Join("internal", "bff", "requestid.go"), userIfUnmarked: true},
}

// goRuntimeRequires are the modules the Go runtime files import, as go.mod require lines
var goRuntimeRequires = []string{
	"github.com/golang-jwt/jwt/v5 v5.4.0",
}

// runtimeAction describes what ensureRuntimeFiles did (or would do) to one file
type runtimeAction struct {
	Path   string
	Action string // "created", "updated", or "conflict" (a file of the user's is in the way; left alone)
	Backup string // previous copy, for "updated"
}

// runtimeChangesPending reports whether ensureRuntimeFiles would write anything (for --check)
func runtimeChangesPending(actions []runtimeAction) bool {
	for _, a := range actions {
		if a.Action != "conflict" {
			return true
		}
	}
	return false
}

// runtimeConflict returns the conflicting file for a runtime template, or ""
func runtimeConflict(actions []runtimeAction, path string) string {
	for _, a := range actions {
		if a.Action == "conflict" && a.Path == path {
			return a.Path
		}
	}
	return ""
}

// ensureNodeRuntimeFiles keeps the Node.js runtime files in projectDir current (see ensureRuntimeFiles)
func ensureNodeRuntimeFiles(projectDir, framework string, write bool) ([]runtimeAction, error) {
	langType := scaffolding.LanguageNodeExpress
	files := nodeRuntimeFiles
	switch framework {
	case "fastify":
		langType = scaffolding.LanguageNodeFastify
	case "apollo":
		// Apollo projects are Express projects that also serve /graphql
		framework = "express"
		files = append(append([]runtimeFile{}, nodeRuntimeFiles...), apolloRuntimeFiles...)
	}
	loader := templates.NewTemplateLoader(langType)
	render := func(name string) (string, error) {
		return loader.RenderTemplate(framework, name, &templates.TemplateData{Framework: framework})
	}
	return ensureRuntimeFiles(projectDir, files, render, write)
}

// ensurePythonRuntimeFiles keeps the Python runtime files in projectDir current (see ensureRuntimeFiles)
func ensurePythonRuntimeFiles(projectDir string, write bool) ([]runtimeAction, error) {
	render := func(name string) (string, error) {
		content, err := templates.TemplateFS.ReadFile("python/common/" + name)
		return string(content), err
	}
	return ensureRuntimeFiles(projectDir, pythonRuntimeFiles, render, write)
}

// ensureGoRuntimeFiles keeps internal/upstream and internal/bff in projectDir current (see ensureRuntimeFiles)
func ensureGoRuntimeFiles(projectDir string, write bool) ([]runtimeAction, error) {
	render := func(name string) (string, error) {
		content, err := templates.TemplateFS.ReadFile("go/" + name)
		return string(content), err
	}
	return ensureRuntimeFiles(projectDir, goRuntimeFiles, render, write)
}

// ensureRuntimeFiles makes sure the runtime files in projectDir exist and match their version.
// Missing files are created. A file with an older (or no) runtime marker is replaced, and the
// previous copy is kept as <file>.bak. Files that already carry the current marker are left
// alone, including any local edits. With write=false nothing is written and the returned
// actions describe what would happen; earlier backups are never overwritten (see backupPath).
func ensureRuntimeFiles(projectDir string, files []runtimeFile, render func(string) (string, error), write bool) ([]runtimeAction, error) {
	for _, file := range files {
		if !file.required {
			continue
		}
		existing, err := os.ReadFile(filepath.Join(projectDir, file.path))
		if err == nil && runtimeVersionOf(existing) == 0 {
			return nil, fmt.Errorf("%s is your own file (no bffgen:runtime marker), but the bffgen runtime needs that path; rename it and run 'bffgen generate' again", file.path)
		}
	}

	var actions []runtimeAction
	for _, file := range files {
		path := filepath.Join(projectDir, file.path)

		existing, err := os.ReadFile(path)
		var action runtimeAction
		switch {
		case os.IsNotExist(err):
			action = runtimeAction{Path: file.path, Action: "created"}
		case err != nil:
			return actions, err
		case runtimeVersionOf(existing) == file.version:
			continue
		case runtimeVersionOf(existing) == 0 && file.userIfUnmarked:
			actions = append(actions, runtimeAction{Path: file.path, Action: "conflict"})
			continue
		default:
			action = runtimeAction{Path: file.path, Action: "updated", Backup: backupPath(projectDir, file.path)}
		}
		actions = append(actions, action)

		if !write {
			continue
		}

		content, err := render(file.template)
		if err != nil {
			return actions, fmt.Errorf("failed to render %s: %w", file.template, err)
		}
		if existing != nil {
			if err := os.WriteFile(filepath.Join(projectDir, action.Backup), existing, utils.ProjectFilePerm); err != nil {
				return actions, err
			}
		}
		if err := os.MkdirAll(filepath.Dir(path), utils.ProjectDirPerm); err != nil {
			return actions, err
		}
		if err := os.WriteFile(path, []byte(content), utils.ProjectFilePerm); err != nil {
			return actions, err
		}
	}

	return actions, nil
}

// printRuntimeActions reports what ensureRuntimeFiles did, or would do when write is false
func printRuntimeActions(actions []runtimeAction, write bool) {
	for _, a := range actions {
		switch {
		case a.Action == "conflict":
			fmt.Printf("⚠️  %s wasn't written by bffgen, so it was kept. Endpoints with \"roles\" need bffgen's version:\n", a.Path)
			fmt.Println("   rename yours and run 'bffgen generate' again")
		case !write:
			fmt.Printf("🔍 Would %s %s\n", map[string]string{"created": "create", "updated": "update"}[a.Action], a.Path)
		case a.Backup != "":
			fmt.Printf("♻️  Updated %s to the current bffgen runtime (previous copy: %s)\n", a.Path, a.Backup)
		default:
			fmt.Printf("✅ Created %s\n", a.Path)
		}
	}
}

// printNodeMetricsHint tells the owner of a project created before 3.16 how to turn on the
// metrics that the runtime files now record. bffgen never edits package.json or src/index.js.
func printNodeMetricsHint(projectDir string, actions []runtimeAction, write bool) {
	created := false
	for _, a := range actions {
		if a.Path == filepath.Join("src", "utils", "metrics.js") && a.Action == "created" {
			created = true
		}
	}
	if !created {
		return
	}
	if pkg, err := os.ReadFile(filepath.Join(projectDir, "package.json")); err == nil && strings.Contains(string(pkg), `"prom-client"`) {
		return
	}
	version := "15.1.3"
	if manifest, err := registry.LoadManifest(); err == nil {
		if v := manifest.GetVersion("nodejs-express", "prom-client"); v != "" {
			version = v
		}
	}
	verb := "records"
	if !write {
		verb = "would record"
	}
	fmt.Printf("📈 The runtime %s Prometheus metrics once prom-client is installed. To serve them on port 9464:\n", verb)
	fmt.Printf("   1. %s\n", projectPackageManager(projectDir).Add("prom-client@"+version))
	fmt.Println("   2. in src/index.js: const metrics = require('./utils/metrics'); then")
	fmt.Println("      Express: app.use(metrics.expressMiddleware()) before the other middleware, and metrics.startServer() after app.listen(...)")
	fmt.Println("      Fastify: metrics.fastifyHook(fastify) right after Fastify(...), and metrics.startServer() after fastify.listen(...)")
	fmt.Println("   See the comment at the top of src/utils/metrics.js for the settings")
}

// printPythonMetricsHint tells the owner of a FastAPI project created before 3.16 how to turn on
// the metrics that the runtime files now record. bffgen never edits requirements.txt or main.py.
func printPythonMetricsHint(projectDir string, actions []runtimeAction, write bool) {
	created := false
	for _, a := range actions {
		if a.Path == filepath.Join("utils", "metrics.py") && a.Action == "created" {
			created = true
		}
	}
	if !created {
		return
	}
	if reqs, err := os.ReadFile(filepath.Join(projectDir, "requirements.txt")); err == nil && strings.Contains(string(reqs), "prometheus-client") {
		return
	}
	version := ">=0.27.0,<1.0.0"
	if manifest, err := registry.LoadManifest(); err == nil {
		if v := manifest.GetVersion("python-fastapi", "prometheus-client"); v != "" {
			version = v
		}
	}
	verb := "records"
	if !write {
		verb = "would record"
	}
	fmt.Printf("📈 The runtime %s Prometheus metrics once prometheus-client is installed. To serve them on port 9464:\n", verb)
	fmt.Printf("   1. add prometheus-client%s to requirements.txt and install it\n", version)
	fmt.Println("   2. in main.py: from utils import metrics; app.add_middleware(metrics.MetricsMiddleware) after the other")
	fmt.Println("      middleware, and in lifespan: server = metrics.start_server() before yield, metrics.stop_server(server) after")
	fmt.Println("   See the docstring of utils/metrics.py for the settings")
}

// runtimeVersionOf returns the bffgen:runtime version in a file, or 0 if it has none
func runtimeVersionOf(content []byte) int {
	m := runtimeMarker.FindSubmatch(content)
	if m == nil {
		return 0
	}
	v, _ := strconv.Atoi(string(m[1]))
	return v
}
