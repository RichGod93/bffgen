package commands

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RichGod93/bffgen/v3/internal/templates"
)

func TestGoRuntimeTemplates(t *testing.T) {
	for _, f := range goRuntimeFiles {
		name := f.template
		data, err := templates.TemplateFS.ReadFile("go/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if runtimeVersionOf(data) != f.version {
			t.Errorf("%s: runtime marker %d, want %d", name, runtimeVersionOf(data), f.version)
		}
		if bytes.Contains(data, []byte("{{")) {
			t.Errorf("%s: contains template actions; the runtime is copied as is", name)
		}
	}
}

// TestGoRuntime runs testdata/go_runtime/<package> against the Go runtime (internal/upstream and
// internal/bff) in a temporary module, with the race detector when cgo is available. It needs the
// modules in goRuntimeRequires (module cache or proxy).
func TestGoRuntime(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a separate module")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go not on PATH")
	}

	dir := t.TempDir()
	write := func(name string, data []byte) {
		t.Helper()
		target := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// the go version generated projects declare (init_go.go)
	write("go.mod", []byte("module example.com/bff\n\ngo 1.25.0\n\nrequire (\n\t"+strings.Join(goRuntimeRequires, "\n\t")+"\n)\n"))
	var runtimePaths []string
	for _, f := range goRuntimeFiles {
		data, err := templates.TemplateFS.ReadFile("go/" + f.template)
		if err != nil {
			t.Fatal(err)
		}
		runtimePaths = append(runtimePaths, f.path)
		write(f.path, data)
	}
	tests, err := fs.Glob(os.DirFS("testdata/go_runtime"), "*/*_test.go")
	if err != nil || len(tests) == 0 {
		t.Fatalf("no tests in testdata/go_runtime: %v", err)
	}
	for _, name := range tests {
		data, err := os.ReadFile(path.Join("testdata/go_runtime", name))
		if err != nil {
			t.Fatal(err)
		}
		write(filepath.Join("internal", name), data)
	}

	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(goBin, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	cmd := exec.Command(filepath.Join(filepath.Dir(goBin), "gofmt"), append([]string{"-l"}, runtimePaths...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err == nil && len(bytes.TrimSpace(out)) > 0 {
		t.Errorf("runtime files not gofmt-formatted: %s", out)
	}
	run("mod", "tidy")
	run("vet", "./...")
	testArgs := []string{"test", "-count=1"}
	if out, err := exec.Command(goBin, "env", "CGO_ENABLED").Output(); err == nil && strings.TrimSpace(string(out)) == "1" {
		testArgs = append(testArgs, "-race")
	}
	run(append(testArgs, "./...")...)
}

// TestGoModRequiresRuntimeModules: go.mod from init requires the modules the runtime imports, at
// the versions TestGoRuntime tests
func TestGoModRequiresRuntimeModules(t *testing.T) {
	for _, framework := range []string{"chi", "echo", "fiber"} {
		content := generateGoModContent("example", framework)
		for _, require := range goRuntimeRequires {
			if !strings.Contains(content, "\t"+require+"\n") {
				t.Errorf("%s: go.mod lacks %q:\n%s", framework, require, content)
			}
		}
	}
}
