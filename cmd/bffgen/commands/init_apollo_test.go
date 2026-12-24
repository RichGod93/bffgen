package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RichGod93/bffgen/v3/internal/scaffolding"
)

// initApolloProject creates an Apollo project "app" in a temporary directory and returns its path
func initApolloProject(t *testing.T) string {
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

	if _, _, _, err := initializeProjectWithOptions("app", scaffolding.LanguageNodeApollo, "apollo",
		ProjectOptions{LanguageExplicit: true, SkipInstall: true, MiddlewareFlag: "none"}); err != nil {
		t.Fatalf("init: %v", err)
	}
	return filepath.Join(dir, "app")
}

func TestInitApolloProject(t *testing.T) {
	app := initApolloProject(t)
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
		Scripts      map[string]string `json:"scripts"`
		Engines      map[string]string `json:"engines"`
	}
	if err := json.Unmarshal([]byte(read("package.json")), &pkg); err != nil {
		t.Fatalf("package.json: %v", err)
	}
	for _, dep := range []string{"@apollo/server", "@as-integrations/express5", "graphql", "express"} {
		if pkg.Dependencies[dep] == "" {
			t.Errorf("package.json has no %s", dep)
		}
	}
	if _, ok := pkg.Dependencies["swagger-ui-express"]; ok {
		t.Error("GraphQL projects do not serve Swagger UI")
	}
	if !strings.Contains(pkg.Scripts["test"], "--experimental-vm-modules") {
		t.Errorf("test script must load Jest with VM modules (Apollo Server is ESM-only): %q", pkg.Scripts["test"])
	}
	if pkg.Engines["node"] != ">=24.9.0" {
		t.Errorf("engines.node = %q", pkg.Engines["node"])
	}

	config := read("bffgen.config.json")
	if !strings.Contains(config, `"runtime": "nodejs-apollo"`) || !strings.Contains(config, `"framework": "apollo"`) {
		t.Error("bffgen.config.json must name the nodejs-apollo runtime and the apollo framework")
	}

	index := read("src/index.js")
	for _, want := range []string{"require('./graphql/server')", "app.use('/graphql', graphqlHandler)", "['/api/', '/graphql']", "stopGraphQL()"} {
		if !strings.Contains(index, want) {
			t.Errorf("src/index.js lacks %q", want)
		}
	}
	if strings.Contains(index, "setupSwagger") {
		t.Error("src/index.js must not set up Swagger in a GraphQL project")
	}

	for _, p := range []string{"src/graphql/server.js", "src/graphql/schema.graphql", "src/graphql/resolvers.js",
		"src/utils/graphql.js", "src/utils/upstream.js", "tests/integration/graphql.test.js"} {
		read(p)
	}
	if !strings.Contains(read("src/utils/graphql.js"), "bffgen:runtime 2") {
		t.Error("src/utils/graphql.js must carry its runtime marker")
	}
	if !strings.Contains(read(graphqlSchemaGeneratedFile), "status: String!") {
		t.Error("the generated schema must have the status field")
	}

	// generate owns the generated files from the start
	manifest := read(".bffgen/generated.json")
	for _, p := range []string{graphqlSchemaGeneratedFile, graphqlResolversGeneratedFile} {
		if !strings.Contains(manifest, p) {
			t.Errorf(".bffgen/generated.json does not record %s", p)
		}
	}
}

func TestCreateGraphQLFilesKeepsUserFiles(t *testing.T) {
	app := initApolloProject(t)
	schema := filepath.Join(app, "src", "graphql", "schema.graphql")
	mine := "type Mine { id: ID! }\n"
	if err := os.WriteFile(schema, []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := createGraphQLFiles(app, false); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(schema)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != mine {
		t.Errorf("schema.graphql was replaced: %q", got)
	}
}

func TestApolloRuntimeFiles(t *testing.T) {
	dir := t.TempDir()
	actions, err := ensureNodeRuntimeFiles(dir, "apollo", true)
	if err != nil {
		t.Fatal(err)
	}
	created := map[string]bool{}
	for _, a := range actions {
		created[filepath.ToSlash(a.Path)] = a.Action == "created"
	}
	for _, p := range []string{"src/utils/upstream.js", "src/utils/graphql.js", "src/middleware/auth.js"} {
		if !created[p] {
			t.Errorf("%s was not created for an Apollo project", p)
		}
	}
	// REST projects do not get the GraphQL runtime
	restDir := t.TempDir()
	if _, err := ensureNodeRuntimeFiles(restDir, "express", true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(restDir, "src", "utils", "graphql.js")); !os.IsNotExist(err) {
		t.Error("Express projects must not get src/utils/graphql.js")
	}
}
