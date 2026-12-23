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

// goRuntimeFiles are the files of internal/upstream in generated Go projects
var goRuntimeFiles = []string{"upstream.go", "breaker.go"}

func TestGoRuntimeTemplates(t *testing.T) {
	for _, name := range goRuntimeFiles {
		data, err := templates.TemplateFS.ReadFile("go/upstream/" + name + ".tmpl")
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(data, []byte("(bffgen:runtime 1)")) {
			t.Errorf("%s: no runtime marker", name)
		}
		if bytes.Contains(data, []byte("{{")) {
			t.Errorf("%s: contains template actions; the runtime is copied as is", name)
		}
	}
}

// TestGoRuntime runs testdata/go_runtime against the Go runtime (internal/upstream) in a
// temporary module, with the race detector when cgo is available.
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
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// the go version generated projects declare (init_go.go)
	write("go.mod", []byte("module example.com/upstream\n\ngo 1.25.0\n"))
	for _, name := range goRuntimeFiles {
		data, err := templates.TemplateFS.ReadFile("go/upstream/" + name + ".tmpl")
		if err != nil {
			t.Fatal(err)
		}
		write(name, data)
	}
	tests, err := fs.Glob(os.DirFS("testdata/go_runtime"), "*_test.go")
	if err != nil || len(tests) == 0 {
		t.Fatalf("no tests in testdata/go_runtime: %v", err)
	}
	for _, name := range tests {
		data, err := os.ReadFile(path.Join("testdata/go_runtime", name))
		if err != nil {
			t.Fatal(err)
		}
		write(name, data)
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
	cmd := exec.Command(filepath.Join(filepath.Dir(goBin), "gofmt"), append([]string{"-l"}, goRuntimeFiles...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err == nil && len(bytes.TrimSpace(out)) > 0 {
		t.Errorf("runtime files not gofmt-formatted: %s", out)
	}
	run("vet", ".")
	testArgs := []string{"test", "-count=1"}
	if out, err := exec.Command(goBin, "env", "CGO_ENABLED").Output(); err == nil && strings.TrimSpace(string(out)) == "1" {
		testArgs = append(testArgs, "-race")
	}
	run(append(testArgs, ".")...)
}
