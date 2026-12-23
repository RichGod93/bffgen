// File: generate_apollo.go
// Purpose: GraphQL schema and resolvers of Apollo (nodejs-apollo) projects, from bffgen.config.json

package commands

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"

	"github.com/RichGod93/bffgen/v3/internal/scaffolding"
	"github.com/RichGod93/bffgen/v3/internal/templates"
)

// graphqlName matches a GraphQL name (spec section 2.1.9); names starting with "__" are reserved
var graphqlName = regexp.MustCompile(`^[_A-Za-z][_0-9A-Za-z]*$`)

// graphqlTypeRef matches the output types an endpoint may declare: T, [T] or [T!] (the field itself
// stays nullable, so that one failing backend does not null the whole response)
var graphqlTypeRef = regexp.MustCompile(`^(\[)?([_A-Za-z][_0-9A-Za-z]*)(!)?(\])?$`)

// userTypeDecl finds the output types declared in your schema.graphql
var userTypeDecl = regexp.MustCompile(`(?m)^\s*(?:extend\s+)?(?:type|scalar|enum|interface|union)\s+([_A-Za-z][_0-9A-Za-z]*)`)

// graphqlBuiltinTypes can be used in "graphql": {"type": ...} without being declared
var graphqlBuiltinTypes = map[string]bool{"String": true, "Int": true, "Float": true, "Boolean": true, "ID": true, "JSON": true}

// apolloBackend is one createUpstream() in the generated resolvers
type apolloBackend struct {
	templates.RouteTemplateData
	Var string
}

// apolloField is one generated Query or Mutation field
type apolloField struct {
	Name, Args, Type, Description  string
	ServiceName, Var, Method, Path string
	ParamsJS                       string // JS array of path param names, "" when there are none
	More                           bool   // another field follows (for the comma)
	origin                         string // for error messages
}

// apolloSchemaData is the data of both generated GraphQL templates
type apolloSchemaData struct {
	Backends        []apolloBackend
	Query, Mutation []apolloField
}

// userSchemaTypes returns the type names declared in a schema file, or none if it does not exist
func userSchemaTypes(path string) map[string]bool {
	types := map[string]bool{}
	data, err := os.ReadFile(path)
	if err != nil {
		return types
	}
	for _, line := range strings.Split(string(data), "\n") {
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i] // comments, e.g. the examples in a new schema.graphql
		}
		if m := userTypeDecl.FindStringSubmatch(line); m != nil {
			types[m[1]] = true
		}
	}
	return types
}

// graphqlFieldName turns an endpoint name into a camelCase field name: list_users -> listUsers
func graphqlFieldName(name string) string {
	words := strings.FieldsFunc(name, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
	})
	var b strings.Builder
	for i, word := range words {
		if i == 0 {
			b.WriteString(strings.ToLower(word[:1]) + word[1:])
		} else {
			b.WriteString(strings.ToUpper(word[:1]) + word[1:])
		}
	}
	return b.String()
}

// apolloEndpointField builds the field for one endpoint
func apolloEndpointField(backend apolloBackend, endpoint map[string]interface{}, userTypes map[string]bool) (apolloField, error) {
	method, _ := endpoint["method"].(string)
	path, _ := endpoint["path"].(string)
	name, _ := endpoint["name"].(string)
	method = strings.ToUpper(method)
	path = normalizeRouteParams(path)
	origin := fmt.Sprintf("%s %s on %s", method, path, backend.ServiceName)

	switch {
	case method == "HEAD" || method == "OPTIONS":
		return apolloField{}, fmt.Errorf("endpoint %s: %s endpoints cannot be GraphQL fields", origin, method)
	case !nodeRouteMethods[method]:
		return apolloField{}, fmt.Errorf("endpoint %s: unsupported method", origin)
	case !safeRoutePath.MatchString(path):
		return apolloField{}, fmt.Errorf("endpoint %s: path must start with / and contain only URL path characters", origin)
	}
	if endpoint["requiresAuth"] != nil || endpoint["roles"] != nil {
		return apolloField{}, fmt.Errorf("endpoint %s: requiresAuth and roles are not available for GraphQL fields yet (nodejs-apollo preview)", origin)
	}

	settings, _ := endpoint["graphql"].(map[string]interface{})
	field, _ := settings["field"].(string)
	if field == "" {
		field = graphqlFieldName(name)
		if field == "" {
			field = nodeHandlerName(method, path)
		}
	}
	if !graphqlName.MatchString(field) || strings.HasPrefix(field, "__") {
		return apolloField{}, fmt.Errorf("endpoint %s: %q is not a valid GraphQL field name; set \"graphql\": {\"field\": \"...\"}", origin, field)
	}

	fieldType := "JSON"
	if t, ok := settings["type"].(string); ok && t != "" {
		m := graphqlTypeRef.FindStringSubmatch(t)
		switch {
		case m == nil || (m[1] == "") != (m[4] == "") || (m[3] != "" && m[1] == ""):
			return apolloField{}, fmt.Errorf("endpoint %s: graphql.type %q must be a type name, [Type] or [Type!] (fields stay nullable)", origin, t)
		case !graphqlBuiltinTypes[m[2]] && !userTypes[m[2]]:
			return apolloField{}, fmt.Errorf("endpoint %s: graphql.type %q: type %s is not declared in src/graphql/schema.graphql", origin, t, m[2])
		}
		fieldType = t
	}

	var args []string
	params := routeParams(path)
	for _, p := range params {
		if !graphqlName.MatchString(p) || p == "query" || p == "input" {
			return apolloField{}, fmt.Errorf("endpoint %s: path parameter :%s cannot be a GraphQL argument (use letters, digits and _; query and input are reserved)", origin, p)
		}
		args = append(args, p+": ID!")
	}
	args = append(args, "query: JSON")
	if method != "GET" {
		args = append(args, "input: JSON")
	}

	return apolloField{
		Name:        field,
		Args:        strings.Join(args, ", "),
		Type:        fieldType,
		Description: fmt.Sprintf("%s %s on %s", method, path, backend.ServiceName),
		ServiceName: backend.ServiceName,
		Var:         backend.Var,
		Method:      method,
		Path:        path,
		ParamsJS:    map[bool]string{true: jsStringArray(params), false: ""}[len(params) > 0],
		origin:      origin,
	}, nil
}

// renderApolloFiles renders the generated schema and resolvers from bffgen.config.json.
// userTypes are the types declared in your schema.graphql (for "graphql": {"type": ...}).
func renderApolloFiles(config map[string]interface{}, userTypes map[string]bool) (map[string]string, error) {
	if aggregates, ok := config["aggregates"].([]interface{}); ok && len(aggregates) > 0 {
		return nil, fmt.Errorf("\"aggregates\" are not available for GraphQL projects yet (nodejs-apollo preview)")
	}

	data := apolloSchemaData{}
	names := backendNames{}
	fields := map[string]string{"Query.status": "the generated status field"}
	backends, _ := config["backends"].([]interface{})
	for _, b := range backends {
		backendMap, ok := b.(map[string]interface{})
		if !ok {
			continue
		}
		serviceName, _ := backendMap["name"].(string)
		endpoints, _ := backendMap["endpoints"].([]interface{})
		if serviceName == "" || len(endpoints) == 0 {
			continue
		}
		if !nodeServiceName.MatchString(serviceName) {
			return nil, fmt.Errorf("backend %q: use letters, digits, - and _ in backend names", serviceName)
		}
		backend := apolloBackend{Var: nodeIdentifier(serviceName) + "Upstream"}
		if err := names.add(serviceName, "env:"+nodeEnvKey(serviceName), "id:"+backend.Var); err != nil {
			return nil, err
		}
		backend.ServiceName = serviceName
		backend.EnvKey = nodeEnvKey(serviceName)
		backend.BaseURL, _ = backendMap["baseUrl"].(string)
		if err := applyResilienceConfig(&backend.RouteTemplateData, backendMap); err != nil {
			return nil, fmt.Errorf("backend %s: %w", serviceName, err)
		}
		data.Backends = append(data.Backends, backend)

		for _, e := range endpoints {
			endpoint, ok := e.(map[string]interface{})
			if !ok {
				continue
			}
			field, err := apolloEndpointField(backend, endpoint, userTypes)
			if err != nil {
				return nil, err
			}
			parent := "Query"
			if field.Method != "GET" {
				parent = "Mutation"
			}
			key := parent + "." + field.Name
			if other, taken := fields[key]; taken {
				return nil, fmt.Errorf("endpoint %s and %s would both be the GraphQL field %s; set \"graphql\": {\"field\": \"...\"} on one of them", field.origin, other, key)
			}
			fields[key] = field.origin
			if parent == "Query" {
				data.Query = append(data.Query, field)
			} else {
				data.Mutation = append(data.Mutation, field)
			}
		}
	}
	for _, list := range [][]apolloField{data.Query, data.Mutation} {
		for i := range list {
			list[i].More = i < len(list)-1
		}
	}

	loader := templates.NewTemplateLoader(scaffolding.LanguageNodeApollo)
	files := map[string]string{}
	for path, name := range map[string]string{
		graphqlSchemaGeneratedFile:    "schema.generated.graphql.tmpl",
		graphqlResolversGeneratedFile: "resolvers.generated.js.tmpl",
	} {
		content, err := loader.LoadTemplate("apollo", name)
		if err != nil {
			return nil, err
		}
		tmpl, err := template.New(name).Parse(content)
		if err != nil {
			return nil, err
		}
		var buf bytes.Buffer
		if err := tmpl.Execute(&buf, data); err != nil {
			return nil, fmt.Errorf("failed to render %s: %w", name, err)
		}
		files[path] = buf.String()
	}
	return files, nil
}

// generateApollo writes the GraphQL schema and resolvers of an Apollo project (regeneration-safe)
// and keeps its runtime files current
func generateApollo(config map[string]interface{}) error {
	files, err := renderApolloFiles(config, userSchemaTypes(filepath.Join("src", "graphql", "schema.graphql")))
	if err != nil {
		return err
	}

	write := !checkMode && !dryRun
	runtimeActions, err := ensureNodeRuntimeFiles(".", "apollo", false)
	if err != nil {
		return fmt.Errorf("failed to check runtime files: %w", err)
	}
	plan, err := planGeneratedWrites(".", files, forceMode)
	if err != nil {
		return err
	}
	if write {
		if runtimeActions, err = ensureNodeRuntimeFiles(".", "apollo", true); err != nil {
			return fmt.Errorf("failed to update runtime files: %w", err)
		}
	}
	printRuntimeActions(runtimeActions, write)

	fields := strings.Count(files[graphqlResolversGeneratedFile], "endpointResolver(")
	fmt.Printf("📝 Generating the GraphQL schema and resolvers (%d fields) in src/graphql/\n", fields)
	if write {
		if err := plan.apply("."); err != nil {
			return err
		}
	}
	plan.print(write)

	if !write {
		if checkMode && (runtimeChangesPending(runtimeActions) || generatedChangesPending(plan.Actions)) {
			return fmt.Errorf("generated code is out of date; run 'bffgen generate'")
		}
		fmt.Println()
		fmt.Println("🔍 Nothing was written.")
		return nil
	}

	fmt.Println()
	fmt.Println("✅ Code generation completed!")
	fmt.Println()
	fmt.Println("💡 Next steps:")
	fmt.Println("   1. Review src/graphql/schema.generated.graphql (add your own types in schema.graphql)")
	fmt.Println("   2. Start your backend services")
	fmt.Printf("   3. Run: %s, then open http://localhost:8080/graphql\n", projectPackageManager(".").Run("dev"))
	fmt.Println()
	fmt.Println("   Files you edit are kept on the next 'bffgen generate' (see .bffgen/generated.json).")
	return nil
}
