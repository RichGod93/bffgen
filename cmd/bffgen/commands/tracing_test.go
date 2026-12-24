package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RichGod93/bffgen/v3/internal/scaffolding"
)

func readProjectFile(t *testing.T, app, p string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(app, filepath.FromSlash(p)))
	if err != nil {
		t.Fatalf("expected %s: %v", p, err)
	}
	return string(data)
}

func TestNodeInit_Tracing(t *testing.T) {
	for _, tc := range []struct {
		lang      scaffolding.LanguageType
		framework string
		inst      string // framework instrumentation package
		shutdown  string
	}{
		{scaffolding.LanguageNodeExpress, "express", "@opentelemetry/instrumentation-express", "shutdownTracing().finally(() => process.exit(0))"},
		{scaffolding.LanguageNodeFastify, "fastify", "@fastify/otel", "await shutdownTracing();"},
		{scaffolding.LanguageNodeApollo, "apollo", "@opentelemetry/instrumentation-express", "Promise.allSettled([stopGraphQL(), shutdownTracing()])"},
	} {
		t.Run(tc.framework, func(t *testing.T) {
			app := initProjectWith(t, tc.lang, tc.framework, ProjectOptions{Tracing: true})

			var pkg struct {
				Dependencies map[string]string `json:"dependencies"`
			}
			if err := json.Unmarshal([]byte(readProjectFile(t, app, "package.json")), &pkg); err != nil {
				t.Fatalf("package.json: %v", err)
			}
			for _, dep := range []string{"@opentelemetry/api", "@opentelemetry/sdk-node", "@opentelemetry/exporter-trace-otlp-http",
				"@opentelemetry/instrumentation-http", tc.inst} {
				if pkg.Dependencies[dep] == "" {
					t.Errorf("package.json lacks %s", dep)
				}
			}

			tracing := readProjectFile(t, app, "src/tracing.js")
			for _, want := range []string{"OTEL_EXPORTER_OTLP_ENDPOINT", "new NodeSDK(", "'bff.backend'", "createContextKey('bffgen.upstream.attempt')", "serviceName: process.env.OTEL_SERVICE_NAME || 'app'"} {
				if !strings.Contains(tracing, want) {
					t.Errorf("src/tracing.js lacks %q", want)
				}
			}
			if strings.Contains(tracing, "{{") {
				t.Error("src/tracing.js has unrendered template actions")
			}

			index := readProjectFile(t, app, "src/index.js")
			if !strings.HasPrefix(strings.SplitN(index, "\n", 4)[2], "const { shutdownTracing } = require('./tracing');") {
				t.Errorf("src/index.js must require ./tracing before anything else:\n%s", strings.Join(strings.SplitN(index, "\n", 5)[:4], "\n"))
			}
			if !strings.Contains(index, tc.shutdown) {
				t.Errorf("src/index.js does not flush spans on shutdown (%q)", tc.shutdown)
			}
		})
	}
}

func TestNodeInit_NoTracingByDefault(t *testing.T) {
	app := initNodeProject(t, scaffolding.LanguageNodeExpress, "express")
	if _, err := os.Stat(filepath.Join(app, "src", "tracing.js")); !os.IsNotExist(err) {
		t.Error("src/tracing.js written without --tracing")
	}
	if strings.Contains(readProjectFile(t, app, "package.json"), "@opentelemetry/sdk-node") ||
		strings.Contains(readProjectFile(t, app, "src/index.js"), "tracing") {
		t.Error("tracing set up without --tracing")
	}
	// The header allowlist forwards trace context in every project
	if !strings.Contains(readProjectFile(t, app, "src/utils/upstream.js"), "'traceparent',") {
		t.Error("upstream.js does not forward traceparent")
	}
}

func TestPythonInit_Tracing(t *testing.T) {
	app := initProjectWith(t, scaffolding.LanguagePythonFastAPI, "fastapi", ProjectOptions{Tracing: true})
	reqs := readProjectFile(t, app, "requirements.txt")
	for _, want := range []string{"opentelemetry-sdk>=1.46.2,<1.47.0", "opentelemetry-exporter-otlp-proto-http",
		"opentelemetry-instrumentation-fastapi>=0.67b2,<0.68", "opentelemetry-instrumentation-httpx"} {
		if !strings.Contains(reqs, want) {
			t.Errorf("requirements.txt lacks %q", want)
		}
	}
	main := readProjectFile(t, app, "main.py")
	for _, want := range []string{"from tracing import setup_tracing, shutdown_tracing", "setup_tracing(app)", "shutdown_tracing()"} {
		if !strings.Contains(main, want) {
			t.Errorf("main.py lacks %q", want)
		}
	}
	tracing := readProjectFile(t, app, "tracing.py")
	if !strings.Contains(tracing, `SERVICE_NAME: "app"`) || !strings.Contains(tracing, "current_attempt.get()") {
		t.Error("tracing.py lacks the service name default or the attempt hook")
	}

	plain := initNodeProject(t, scaffolding.LanguagePythonFastAPI, "fastapi")
	if strings.Contains(readProjectFile(t, plain, "requirements.txt"), "opentelemetry") || strings.Contains(readProjectFile(t, plain, "main.py"), "tracing") {
		t.Error("tracing set up without --tracing")
	}
	if _, err := os.Stat(filepath.Join(plain, "tracing.py")); !os.IsNotExist(err) {
		t.Error("tracing.py written without --tracing")
	}
}

func TestCheckTracingSupported(t *testing.T) {
	if err := checkTracingSupported(scaffolding.LanguageGo, ProjectOptions{Tracing: true}); err == nil {
		t.Error("--tracing accepted for Go")
	}
	for _, lang := range []scaffolding.LanguageType{scaffolding.LanguageNodeExpress, scaffolding.LanguageNodeFastify,
		scaffolding.LanguageNodeApollo, scaffolding.LanguagePythonFastAPI} {
		if err := checkTracingSupported(lang, ProjectOptions{Tracing: true}); err != nil {
			t.Errorf("%s: %v", lang, err)
		}
	}
	if err := checkTracingSupported(scaffolding.LanguageGo, ProjectOptions{}); err != nil {
		t.Errorf("Go without --tracing: %v", err)
	}
}
