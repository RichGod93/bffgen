package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RichGod93/bffgen/v3/internal/scaffolding"
)

// The --no-tui prompt picks the language; the project layout must follow that choice and not
// the language passed in before the prompt (regression: Express projects failed with
// "open <name>/src/index.js: no such file or directory").
func TestPromptedLanguageDecidesLayout(t *testing.T) {
	cases := []struct {
		answer string
		lang   scaffolding.LanguageType
		file   string
	}{
		{"", scaffolding.LanguageNodeExpress, "src/index.js"}, // the default (option 1)
		{"3", scaffolding.LanguageNodeApollo, "src/graphql/server.js"},
		{"4", scaffolding.LanguagePythonFastAPI, "main.py"},
	}
	for _, c := range cases {
		t.Run(string(c.lang), func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("HOME", dir)
			t.Chdir(dir)

			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			_, _ = w.WriteString(c.answer + strings.Repeat("\n", 20))
			_ = w.Close()
			stdin := os.Stdin
			os.Stdin = r
			t.Cleanup(func() { os.Stdin = stdin })

			got, _, _, err := initializeProjectWithOptions("app", scaffolding.LanguageGo, "chi",
				ProjectOptions{SkipInstall: true, SkipTests: true, SkipDocs: true, MiddlewareFlag: "none"})
			if err != nil {
				t.Fatalf("init: %v", err)
			}
			if got != c.lang {
				t.Fatalf("language = %s, want %s", got, c.lang)
			}
			if _, err := os.Stat(filepath.Join(dir, "app", c.file)); err != nil {
				t.Fatalf("expected %s: %v", c.file, err)
			}
		})
	}
}
