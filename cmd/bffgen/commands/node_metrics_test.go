package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RichGod93/bffgen/v3/internal/scaffolding"
)

// initNodeProject creates a Node.js project "app" in a temporary directory and returns its path
func initNodeProject(t *testing.T, lang scaffolding.LanguageType, framework string) string {
	t.Helper()
	return initProjectWith(t, lang, framework, ProjectOptions{})
}

// initProjectWith is initNodeProject with extra options (e.g. Tracing)
func initProjectWith(t *testing.T, lang scaffolding.LanguageType, framework string, extra ProjectOptions) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Chdir(dir)

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.WriteString(strings.Repeat("\n", 20))
	_ = w.Close()
	stdin := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = stdin })

	opts := extra
	opts.LanguageExplicit, opts.SkipInstall, opts.MiddlewareFlag = true, true, "none"
	if _, _, _, err := initializeProjectWithOptions("app", lang, framework, opts); err != nil {
		t.Fatalf("init: %v", err)
	}
	return filepath.Join(dir, "app")
}

func TestNodeInit_Metrics(t *testing.T) {
	for _, tc := range []struct {
		lang      scaffolding.LanguageType
		framework string
		wiring    []string
	}{
		{scaffolding.LanguageNodeExpress, "express", []string{"app.use(metrics.expressMiddleware());", "metrics.startServer()", "metricsServer?.close()"}},
		{scaffolding.LanguageNodeFastify, "fastify", []string{"metrics.fastifyHook(fastify);", "metrics.startServer()", "metricsServer.close("}},
		{scaffolding.LanguageNodeApollo, "apollo", []string{"app.use(metrics.expressMiddleware());", "metrics.startServer()"}},
	} {
		t.Run(tc.framework, func(t *testing.T) {
			app := initNodeProject(t, tc.lang, tc.framework)
			read := func(p string) string {
				t.Helper()
				data, err := os.ReadFile(filepath.Join(app, filepath.FromSlash(p)))
				if err != nil {
					t.Fatalf("expected %s: %v", p, err)
				}
				return string(data)
			}

			var pkg struct {
				Dependencies map[string]string `json:"dependencies"`
			}
			if err := json.Unmarshal([]byte(read("package.json")), &pkg); err != nil {
				t.Fatalf("package.json: %v", err)
			}
			if pkg.Dependencies["prom-client"] != "15.1.3" {
				t.Errorf("package.json prom-client = %q, want the pinned 15.1.3", pkg.Dependencies["prom-client"])
			}

			if !strings.Contains(read("src/utils/metrics.js"), "bffgen:runtime 1") {
				t.Error("src/utils/metrics.js lacks its runtime marker")
			}
			index := read("src/index.js")
			for _, want := range append([]string{"require('./utils/metrics')"}, tc.wiring...) {
				if !strings.Contains(index, want) {
					t.Errorf("src/index.js lacks %q", want)
				}
			}
			if strings.Contains(index, "'/metrics'") {
				t.Error("metrics must not be served on the public port")
			}

			if strings.Contains(read("bffgen.config.json"), `"monitoring"`) {
				t.Error("bffgen.config.json still has the unused features.monitoring block")
			}
			if !strings.Contains(read(".env.example"), "METRICS_PORT=9464") {
				t.Error(".env.example does not document METRICS_PORT")
			}
		})
	}
}

func TestEnsureNodeRuntimeFiles_UserMetricsFile(t *testing.T) {
	dir := t.TempDir()
	mine := filepath.Join(dir, "src", "utils", "metrics.js")
	if err := os.MkdirAll(filepath.Dir(mine), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mine, []byte("module.exports = { mine: true };\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, write := range []bool{false, true} {
		_, err := ensureNodeRuntimeFiles(dir, "express", write)
		if err == nil || !strings.Contains(err.Error(), filepath.Join("src", "utils", "metrics.js")) {
			t.Fatalf("write=%v: want an error naming metrics.js, got %v", write, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "src", "utils", "upstream.js")); !os.IsNotExist(err) {
		t.Error("runtime files were written although metrics.js is the user's")
	}
	if data, _ := os.ReadFile(mine); string(data) != "module.exports = { mine: true };\n" {
		t.Error("the user's metrics.js was changed")
	}
}

func TestPrintNodeMetricsHint(t *testing.T) {
	metricsPath := filepath.Join("src", "utils", "metrics.js")
	created := []runtimeAction{{Path: metricsPath, Action: "created"}}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"dependencies":{"express":"5.3.0"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out := captureOutput(func() { printNodeMetricsHint(dir, created, true) })
	for _, want := range []string{"npm install prom-client@15.1.3", "metrics.expressMiddleware()", "metrics.fastifyHook(fastify)", "metrics.startServer()"} {
		if !strings.Contains(out, want) {
			t.Errorf("hint lacks %q:\n%s", want, out)
		}
	}

	if out := captureOutput(func() { printNodeMetricsHint(dir, nil, true) }); out != "" {
		t.Errorf("hint printed although metrics.js already existed:\n%s", out)
	}

	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"dependencies":{"prom-client":"15.1.3"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if out := captureOutput(func() { printNodeMetricsHint(dir, created, true) }); out != "" {
		t.Errorf("hint printed although prom-client is installed:\n%s", out)
	}
}

func TestPythonInit_Metrics(t *testing.T) {
	app := initNodeProject(t, scaffolding.LanguagePythonFastAPI, "fastapi")
	read := func(p string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(app, filepath.FromSlash(p)))
		if err != nil {
			t.Fatalf("expected %s: %v", p, err)
		}
		return string(data)
	}
	if !strings.Contains(read("requirements.txt"), "prometheus-client>=0.27.0,<1.0.0") {
		t.Error("requirements.txt lacks prometheus-client")
	}
	if !strings.Contains(read("utils/metrics.py"), "bffgen:runtime 1") {
		t.Error("utils/metrics.py lacks its runtime marker")
	}
	main := read("main.py")
	for _, want := range []string{"from utils import metrics", "app.add_middleware(metrics.MetricsMiddleware)",
		"metrics_server = metrics.start_server()", "metrics.stop_server(metrics_server)"} {
		if !strings.Contains(main, want) {
			t.Errorf("main.py lacks %q", want)
		}
	}
	// The metrics middleware is added last, so it is the outermost one
	if strings.Index(main, "app.add_middleware(metrics.MetricsMiddleware)") < strings.Index(main, "CORSMiddleware,") {
		t.Error("MetricsMiddleware must be added after CORSMiddleware")
	}
	if !strings.Contains(read("tests/conftest.py"), `os.environ.setdefault("METRICS_PORT", "0")`) {
		t.Error("tests must not open the metrics server on its default port")
	}
}

func TestEnsurePythonRuntimeFiles_UserMetricsFile(t *testing.T) {
	dir := t.TempDir()
	mine := filepath.Join(dir, "utils", "metrics.py")
	if err := os.MkdirAll(filepath.Dir(mine), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mine, []byte("MINE = True\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ensurePythonRuntimeFiles(dir, true); err == nil || !strings.Contains(err.Error(), filepath.Join("utils", "metrics.py")) {
		t.Fatalf("want an error naming utils/metrics.py, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "utils", "upstream.py")); !os.IsNotExist(err) {
		t.Error("runtime files were written although metrics.py is the user's")
	}
}

func TestPrintPythonMetricsHint(t *testing.T) {
	created := []runtimeAction{{Path: filepath.Join("utils", "metrics.py"), Action: "created"}}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "requirements.txt"), []byte("fastapi>=0.168.1,<1.0.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := captureOutput(func() { printPythonMetricsHint(dir, created, true) })
	for _, want := range []string{"prometheus-client>=0.27.0,<1.0.0", "app.add_middleware(metrics.MetricsMiddleware)", "metrics.start_server()"} {
		if !strings.Contains(out, want) {
			t.Errorf("hint lacks %q:\n%s", want, out)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "requirements.txt"), []byte("prometheus-client>=0.27.0,<1.0.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out := captureOutput(func() { printPythonMetricsHint(dir, created, true) }); out != "" {
		t.Errorf("hint printed although prometheus-client is a requirement:\n%s", out)
	}
}
