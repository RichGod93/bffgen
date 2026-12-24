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

// graphqlStringEscaper escapes text for a GraphQL string literal (spec section 2.9.4)
var graphqlStringEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

// apolloBackend is one createUpstream() in the generated resolvers
type apolloBackend struct {
	templates.RouteTemplateData
	Var string
}

// apolloField is one generated Query or Mutation field
type apolloField struct {
	Name        string
	Args        string // "" for none
	Type        string
	Description string // escaped for a GraphQL string
	Comment     string // JS comment above the resolver
	ResolverJS  string
	More        bool // another field follows (for the comma)
	method      string
	origin      string // for error messages
}

// apolloType is a generated object type (one per aggregate)
type apolloType struct {
	Name, Description string
	Fields            []apolloTypeField
}

type apolloTypeField struct {
	Name, Type, Description string
}

// apolloSchemaData is the data of both generated GraphQL templates
type apolloSchemaData struct {
	Backends        []apolloBackend
	Imports         string // names required from ../utils/graphql
	Query, Mutation []apolloField
	Types           []apolloType
}

// accessOptions returns the resolver options for path params, auth and roles ("" when none) and
// the note for the field's description
func accessOptions(params []string, auth bool, roles []string) (string, string) {
	var options []string
	if len(params) > 0 {
		options = append(options, "params: "+jsStringArray(params))
	}
	note := ""
	if len(roles) > 0 {
		options = append(options, "roles: "+jsStringArray(roles))
		note = ". Requires one of the roles: " + strings.Join(roles, ", ")
	} else if auth {
		options = append(options, "auth: true")
		note = ". Requires a token"
	}
	if len(options) == 0 {
		return "", note
	}
	return "{ " + strings.Join(options, ", ") + " }", note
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
	roles, err := endpointRoles(endpoint)
	if err != nil {
		return apolloField{}, fmt.Errorf("endpoint %s: %w", origin, err)
	}
	auth, _ := endpoint["requiresAuth"].(bool)
	auth = auth || len(roles) > 0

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

	optionsJS, note := accessOptions(params, auth, roles)
	// path matches safeRoutePath (no quotes or backslashes), so it is written unescaped
	resolver := fmt.Sprintf("endpointResolver(%s, { method: '%s', path: '%s' }", backend.Var, method, path)
	if optionsJS != "" {
		resolver += ", " + optionsJS
	}

	return apolloField{
		Name:        field,
		Args:        strings.Join(args, ", "),
		Type:        fieldType,
		Description: graphqlStringEscaper.Replace(origin + note),
		Comment:     origin,
		ResolverJS:  resolver + ")",
		method:      method,
		origin:      origin,
	}, nil
}

// apolloAggregateField builds the Query field and object type for one aggregate
func apolloAggregateField(spec aggregateSpec, entry map[string]interface{}, vars map[string]string) (apolloField, apolloType, error) {
	origin := "aggregate GET " + spec.Path
	if spec.Name != "" {
		origin = fmt.Sprintf("aggregate %q", spec.Name)
	}
	settings, _ := entry["graphql"].(map[string]interface{})
	if _, ok := settings["type"]; ok {
		return apolloField{}, apolloType{}, fmt.Errorf("%s: graphql.type is not available for aggregates (their type is generated)", origin)
	}
	field, _ := settings["field"].(string)
	if field == "" {
		field = graphqlFieldName(spec.Name)
		if field == "" {
			field = nodeHandlerName("GET", spec.Path)
		}
	}
	if !graphqlName.MatchString(field) || strings.HasPrefix(field, "__") {
		return apolloField{}, apolloType{}, fmt.Errorf("%s: %q is not a valid GraphQL field name; set \"graphql\": {\"field\": \"...\"}", origin, field)
	}

	params := routeParams(spec.Path)
	var args []string
	for _, p := range params {
		if !graphqlName.MatchString(p) {
			return apolloField{}, apolloType{}, fmt.Errorf("%s: path parameter :%s cannot be a GraphQL argument (use letters, digits and _)", origin, p)
		}
		args = append(args, p+": ID!")
	}

	typ := apolloType{
		Name:        strings.ToUpper(field[:1]) + field[1:] + "Aggregate",
		Description: graphqlStringEscaper.Replace(fmt.Sprintf("Data of the %s (%s): one field per source", origin, spec.Path)),
	}
	var sources []string
	var names []string
	for _, src := range spec.Sources {
		if !graphqlName.MatchString(src.As) || strings.HasPrefix(src.As, "__") || src.As == "sources" {
			return apolloField{}, apolloType{}, fmt.Errorf("%s: source %q cannot be a GraphQL field (use letters, digits and _; \"sources\" is reserved); set its \"as\"", origin, src.As)
		}
		note := ""
		if src.Required {
			note = " (required: if it fails, the whole aggregate fails)"
		}
		typ.Fields = append(typ.Fields, apolloTypeField{
			Name:        src.As,
			Type:        "JSON",
			Description: graphqlStringEscaper.Replace(fmt.Sprintf("GET %s on %s%s", src.Path, src.Backend, note)),
		})
		sources = append(sources, fmt.Sprintf("      { as: '%s', upstream: %s, path: '%s', required: %t }",
			src.As, vars[src.Backend], src.Path, src.Required)) // As and Path are validated: no quotes or backslashes
		names = append(names, src.As)
	}
	typ.Fields = append(typ.Fields, apolloTypeField{
		Name:        "sources",
		Type:        "JSON!",
		Description: `Per source: \"ok\", or the error code of its failed call`,
	})

	comment := origin // unnamed: "aggregate GET /api/overview"
	if spec.Name != "" {
		comment = fmt.Sprintf("%s (GET %s)", origin, spec.Path)
	}
	optionsJS, note := accessOptions(params, spec.RequiresAuth, spec.Roles)
	resolver := "aggregateResolver([\n" + strings.Join(sources, ",\n") + "\n    ]"
	if optionsJS != "" {
		resolver += ", " + optionsJS
	}
	return apolloField{
		Name:        field,
		Args:        strings.Join(args, ", "),
		Type:        typ.Name,
		Description: graphqlStringEscaper.Replace(fmt.Sprintf("%s: %s in parallel%s", strings.ToUpper(origin[:1])+origin[1:], strings.Join(names, ", "), note)),
		Comment:     comment,
		ResolverJS:  resolver + ")",
		method:      "GET",
		origin:      origin,
	}, typ, nil
}

// renderApolloFiles renders the generated schema and resolvers from bffgen.config.json.
// userTypes are the types declared in your schema.graphql (for "graphql": {"type": ...}).
func renderApolloFiles(config map[string]interface{}, userTypes map[string]bool) (map[string]string, error) {
	specs, err := parseAggregates(config, false)
	if err != nil {
		return nil, err
	}
	aggregated := map[string]bool{}
	for _, name := range aggregateBackends(specs) {
		aggregated[name] = true
	}

	data := apolloSchemaData{}
	vars := map[string]string{}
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
		if serviceName == "" || (len(endpoints) == 0 && !aggregated[serviceName]) {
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
		vars[serviceName] = backend.Var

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
			if field.method != "GET" {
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
	if len(data.Query)+len(data.Mutation) > 0 {
		data.Imports = ", endpointResolver"
	}

	entries, _ := config["aggregates"].([]interface{})
	typeNames := map[string]string{"Query": "", "Mutation": "", "JSON": ""}
	for i, spec := range specs {
		entry, _ := entries[i].(map[string]interface{})
		field, typ, err := apolloAggregateField(spec, entry, vars)
		if err != nil {
			return nil, err
		}
		key := "Query." + field.Name
		if other, taken := fields[key]; taken {
			return nil, fmt.Errorf("%s and %s would both be the GraphQL field %s; set \"graphql\": {\"field\": \"...\"} on one of them", field.origin, other, key)
		}
		fields[key] = field.origin
		if other, taken := typeNames[typ.Name]; taken || userTypes[typ.Name] || graphqlBuiltinTypes[typ.Name] {
			if other == "" {
				other = "src/graphql/schema.graphql or a built-in type"
			}
			return nil, fmt.Errorf("%s: its type %s is already defined by %s; set \"graphql\": {\"field\": \"...\"} to rename it", field.origin, typ.Name, other)
		}
		typeNames[typ.Name] = field.origin
		data.Query = append(data.Query, field)
		data.Types = append(data.Types, typ)
	}
	if len(specs) > 0 {
		data.Imports += ", aggregateResolver"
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
	usesRoles := false
	backends, _ := config["backends"].([]interface{})
	for _, b := range backends {
		backend, _ := b.(map[string]interface{})
		endpoints, _ := backend["endpoints"].([]interface{})
		for _, e := range endpoints {
			if endpoint, ok := e.(map[string]interface{}); ok && endpoint["roles"] != nil {
				usesRoles = true // validated by renderApolloFiles
			}
		}
	}
	if conflict := runtimeConflict(runtimeActions, filepath.Join("src", "middleware", "authorize.js")); conflict != "" && usesRoles {
		return fmt.Errorf("endpoints use \"roles\", but %s is your own file (no bffgen:runtime marker); rename it and run 'bffgen generate' again", conflict)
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
	printNodeMetricsHint(".", runtimeActions, write)

	resolvers := files[graphqlResolversGeneratedFile]
	fields := strings.Count(resolvers, "endpointResolver(") + strings.Count(resolvers, "aggregateResolver(")
	plural := "s"
	if fields == 1 {
		plural = ""
	}
	fmt.Printf("📝 Generating the GraphQL schema and resolvers (%d field%s) in src/graphql/\n", fields, plural)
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
