// File: init_apollo.go
// Purpose: GraphQL files of Apollo (nodejs-apollo) projects

package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/RichGod93/bffgen/v3/internal/scaffolding"
	"github.com/RichGod93/bffgen/v3/internal/templates"
	"github.com/RichGod93/bffgen/v3/internal/utils"
)

// Generated GraphQL files, owned by `bffgen generate` (regeneration-safe, see generated_files.go)
const (
	graphqlSchemaGeneratedFile    = "src/graphql/schema.generated.graphql"
	graphqlResolversGeneratedFile = "src/graphql/resolvers.generated.js"
)

// apolloPreviewEnv lets bffgen's own tests create Apollo projects before the target is offered
const apolloPreviewEnv = "BFFGEN_PREVIEW_APOLLO"

// previewLanguage reports whether lang may be used although init does not offer it yet
func previewLanguage(lang string) bool {
	return lang == string(scaffolding.LanguageNodeApollo) && os.Getenv(apolloPreviewEnv) == "1"
}

// createGraphQLFiles writes the GraphQL part of an Apollo project: the Apollo server, your schema
// and resolver files (created once), the GraphQL test, and the generated schema and resolvers
// rendered from the project's bffgen.config.json
func createGraphQLFiles(projectName string, skipTests bool) error {
	loader := templates.NewTemplateLoader(scaffolding.LanguageNodeApollo)
	userFiles := map[string]string{
		"src/graphql/server.js":      "server.js.tmpl",
		"src/graphql/schema.graphql": "schema.graphql.tmpl",
		"src/graphql/resolvers.js":   "resolvers.js.tmpl",
	}
	if !skipTests {
		userFiles["tests/integration/graphql.test.js"] = "graphql.test.js.tmpl"
	}
	paths := make([]string, 0, len(userFiles))
	for p := range userFiles {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		target := filepath.Join(projectName, filepath.FromSlash(p))
		if _, err := os.Stat(target); err == nil {
			continue // never replace a file of the user's
		}
		content, err := loader.RenderTemplate("apollo", userFiles[p], &templates.TemplateData{})
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), utils.ProjectDirPerm); err != nil {
			return err
		}
		if err := os.WriteFile(target, []byte(content), utils.ProjectFilePerm); err != nil {
			return err
		}
	}

	configData, err := os.ReadFile(filepath.Join(projectName, "bffgen.config.json"))
	if err != nil {
		return err
	}
	var config map[string]interface{}
	if err := json.Unmarshal(configData, &config); err != nil {
		return fmt.Errorf("failed to parse bffgen.config.json: %w", err)
	}
	generated, err := renderApolloFiles(config, nil)
	if err != nil {
		return err
	}
	for p, content := range generated {
		target := filepath.Join(projectName, filepath.FromSlash(p))
		if err := os.WriteFile(target, []byte(content), utils.ProjectFilePerm); err != nil {
			return err
		}
	}
	// generate owns these from the start, so it may update them until you edit them
	return recordGeneratedFiles(projectName, generated)
}
