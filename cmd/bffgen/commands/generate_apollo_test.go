package commands

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// apolloTestConfig returns a config with the given backends and an Apollo project
func apolloTestConfig(t *testing.T, backends string) map[string]interface{} {
	t.Helper()
	var config map[string]interface{}
	raw := `{"project": {"runtime": "nodejs-apollo", "framework": "apollo"}, "backends": ` + backends + `}`
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		t.Fatal(err)
	}
	return config
}

const apolloTestBackends = `[
  {"name": "user-service", "baseUrl": "http://localhost:4001", "timeout": "2s", "endpoints": [
    {"name": "list_users", "method": "GET", "path": "/users", "exposeAs": "/api/users"},
    {"name": "getUser", "method": "get", "path": "/users/{id}", "exposeAs": "/api/users/:id"},
    {"name": "create-user", "method": "POST", "path": "/users", "exposeAs": "/api/users"},
    {"method": "DELETE", "path": "/users/:id", "exposeAs": "/api/users/:id"}
  ]},
  {"name": "orders", "baseUrl": "http://localhost:4002", "endpoints": [
    {"name": "orders", "method": "GET", "path": "/orders", "exposeAs": "/api/orders",
     "graphql": {"field": "allOrders", "type": "[Order!]"}}
  ]},
  {"name": "unused", "baseUrl": "http://localhost:4003"}
]`

func TestRenderApolloFiles(t *testing.T) {
	files, err := renderApolloFiles(apolloTestConfig(t, apolloTestBackends), map[string]bool{"Order": true})
	if err != nil {
		t.Fatal(err)
	}
	schema, resolvers := files[graphqlSchemaGeneratedFile], files[graphqlResolversGeneratedFile]
	for _, want := range []string{
		"status: String!",
		"listUsers(query: JSON): JSON",
		"getUser(id: ID!, query: JSON): JSON",
		"allOrders(query: JSON): [Order!]",
		"type Mutation {",
		"createUser(query: JSON, input: JSON): JSON",
		"deleteUsersById(id: ID!, query: JSON, input: JSON): JSON", // no name: method + path
		`"GET /users/:id on user-service"`,
	} {
		if !strings.Contains(schema, want) {
			t.Errorf("schema lacks %q:\n%s", want, schema)
		}
	}
	for _, want := range []string{
		"const userServiceUpstream = createUpstream('user-service', {",
		"timeout: 2000,",
		"getUser: endpointResolver(userServiceUpstream, { method: 'GET', path: '/users/:id' }, { params: ['id'] }),",
		"allOrders: endpointResolver(ordersUpstream, { method: 'GET', path: '/orders' })\n",
		"deleteUsersById: endpointResolver(userServiceUpstream, { method: 'DELETE', path: '/users/:id' }, { params: ['id'] })\n",
	} {
		if !strings.Contains(resolvers, want) {
			t.Errorf("resolvers lack %q:\n%s", want, resolvers)
		}
	}
	if strings.Contains(resolvers, "unused") {
		t.Error("a backend without endpoints must not get an upstream")
	}

	// No backends: the status field only, and no Mutation type (an empty type is invalid GraphQL)
	files, err = renderApolloFiles(apolloTestConfig(t, `[]`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(files[graphqlSchemaGeneratedFile], "Mutation") || strings.Contains(files[graphqlResolversGeneratedFile], "createUpstream") {
		t.Error("a config without endpoints must generate only the status field")
	}
}

func TestRenderApolloFilesErrors(t *testing.T) {
	endpoint := func(fields string) string {
		return `[{"name": "svc", "baseUrl": "http://localhost:4001", "endpoints": [` + fields + `]}]`
	}
	cases := map[string]struct{ backends, want string }{
		"same field": {endpoint(`{"name": "users", "method": "GET", "path": "/a"}, {"name": "users", "method": "GET", "path": "/b"}`),
			"would both be the GraphQL field Query.users"},
		"status taken":  {endpoint(`{"name": "status", "method": "GET", "path": "/a"}`), "Query.status"},
		"bad override":  {endpoint(`{"name": "a", "method": "GET", "path": "/a", "graphql": {"field": "my-field"}}`), "not a valid GraphQL field name"},
		"reserved name": {endpoint(`{"name": "a", "method": "GET", "path": "/a", "graphql": {"field": "__a"}}`), "not a valid GraphQL field name"},
		"undeclared type": {endpoint(`{"name": "a", "method": "GET", "path": "/a", "graphql": {"type": "User"}}`),
			"type User is not declared in src/graphql/schema.graphql"},
		"non-null field":  {endpoint(`{"name": "a", "method": "GET", "path": "/a", "graphql": {"type": "String!"}}`), "fields stay nullable"},
		"head":            {endpoint(`{"name": "a", "method": "HEAD", "path": "/a"}`), "HEAD endpoints cannot be GraphQL fields"},
		"empty roles":     {endpoint(`{"name": "a", "method": "GET", "path": "/a", "roles": []}`), "roles"},
		"role with space": {endpoint(`{"name": "a", "method": "GET", "path": "/a", "roles": ["a b"]}`), "roles"},
		"reserved param":  {endpoint(`{"name": "a", "method": "GET", "path": "/a/:input"}`), "query and input are reserved"},
		"unsafe path":     {endpoint(`{"name": "a", "method": "GET", "path": "/a'b"}`), "URL path characters"},
		"backend name":    {`[{"name": "my svc", "endpoints": [{"name": "a", "method": "GET", "path": "/a"}]}]`, "backend names"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := renderApolloFiles(apolloTestConfig(t, c.backends), nil)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want an error containing %q", err, c.want)
			}
		})
	}

}

// apolloAggregateConfig returns a config with three backends and the given aggregates
func apolloAggregateConfig(t *testing.T, aggregates string) map[string]interface{} {
	t.Helper()
	config := apolloTestConfig(t, `[
	  {"name": "users", "baseUrl": "http://localhost:4001", "endpoints": [{"name": "get_user", "method": "GET", "path": "/users/:id"}]},
	  {"name": "orders", "baseUrl": "http://localhost:4002", "timeout": 500},
	  {"name": "reviews", "baseUrl": "http://localhost:4003"}
	]`)
	var list interface{}
	if err := json.Unmarshal([]byte(aggregates), &list); err != nil {
		t.Fatal(err)
	}
	config["aggregates"] = list
	return config
}

func TestRenderApolloAggregates(t *testing.T) {
	files, err := renderApolloFiles(apolloAggregateConfig(t, `[
	  {"name": "dashboard", "exposeAs": "/api/dashboard/:id", "roles": ["user"], "sources": [
	    {"backend": "users", "path": "/users/:id", "as": "user", "required": true},
	    {"backend": "orders", "path": "/orders?userId=:id", "as": "orders"},
	    {"backend": "reviews", "path": "/reviews/:id"}
	  ]},
	  {"exposeAs": "/api/overview", "sources": [{"backend": "orders", "path": "/orders"}]}
	]`), nil)
	if err != nil {
		t.Fatal(err)
	}
	schema, resolvers := files[graphqlSchemaGeneratedFile], files[graphqlResolversGeneratedFile]
	for _, want := range []string{
		"dashboard(id: ID!): DashboardAggregate",
		"getApiOverview: GetApiOverviewAggregate", // no name: method + path; no arguments, no ()
		"type DashboardAggregate {",
		"  user: JSON\n",
		`"GET /orders?userId=:id on orders"`,
		"  reviews: JSON\n", // "as" defaults to the backend name
		"  sources: JSON!\n",
		`Requires one of the roles: user"`,
	} {
		if !strings.Contains(schema, want) {
			t.Errorf("schema lacks %q:\n%s", want, schema)
		}
	}
	for _, want := range []string{
		"const { JSONScalar, endpointResolver, aggregateResolver } = require('../utils/graphql');",
		"const ordersUpstream = createUpstream('orders', {", // a backend used only by aggregates
		"timeout: 500,",
		"      { as: 'user', upstream: usersUpstream, path: '/users/:id', required: true },\n",
		"      { as: 'orders', upstream: ordersUpstream, path: '/orders?userId=:id', required: false },\n",
		"    ], { params: ['id'], roles: ['user'] }),\n",
		"getApiOverview: aggregateResolver([\n      { as: 'orders', upstream: ordersUpstream, path: '/orders', required: false }\n    ])\n",
	} {
		if !strings.Contains(resolvers, want) {
			t.Errorf("resolvers lack %q:\n%s", want, resolvers)
		}
	}

	// Aggregates only: no endpointResolver import (it would be an unused variable for ESLint)
	only, err := renderApolloFiles(apolloTestConfig(t, `[{"name": "orders", "baseUrl": "http://localhost:4002"}]`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(only[graphqlResolversGeneratedFile], "const { JSONScalar } = require") {
		t.Error("a config without fields must import only JSONScalar")
	}
	config := apolloAggregateConfig(t, `[{"name": "o", "exposeAs": "/api/o", "sources": [{"backend": "orders", "path": "/orders"}]}]`)
	config["backends"] = config["backends"].([]interface{})[1:]
	only, err = renderApolloFiles(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(only[graphqlResolversGeneratedFile], "const { JSONScalar, aggregateResolver } = require") {
		t.Errorf("aggregates only must import aggregateResolver alone:\n%s", only[graphqlResolversGeneratedFile])
	}
}

func TestRenderApolloAggregatesErrors(t *testing.T) {
	agg := func(extra, sources string) string {
		return `[{"name": "dash", "exposeAs": "/api/dash/:id"` + extra + `, "sources": [` + sources + `]}]`
	}
	src := `{"backend": "orders", "path": "/orders/:id"}`
	cases := map[string]struct {
		aggregates string
		types      map[string]bool
		want       string
	}{
		"dash in as":      {agg("", `{"backend": "orders", "path": "/o", "as": "my-orders"}`), nil, `source "my-orders" cannot be a GraphQL field`},
		"sources as":      {agg("", `{"backend": "orders", "path": "/o", "as": "sources"}`), nil, `"sources" is reserved`},
		"field taken":     {agg(`, "graphql": {"field": "getUser"}`, src), nil, "would both be the GraphQL field Query.getUser"},
		"type taken":      {agg("", src), map[string]bool{"DashAggregate": true}, "its type DashAggregate is already defined"},
		"type override":   {agg(`, "graphql": {"type": "Dash"}`, src), nil, "graphql.type is not available for aggregates"},
		"unknown backend": {agg("", `{"backend": "nope", "path": "/x"}`), nil, `backend "nope" is not configured`},
		"two types": {`[{"name": "a_b", "exposeAs": "/api/1", "sources": [{"backend": "orders", "path": "/o"}]},
		  {"name": "aB", "exposeAs": "/api/2", "sources": [{"backend": "orders", "path": "/o"}]}]`, nil, "would both be the GraphQL field Query.aB"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := renderApolloFiles(apolloAggregateConfig(t, c.aggregates), c.types)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want an error containing %q", err, c.want)
			}
		})
	}
}

func TestRenderApolloFilesAuth(t *testing.T) {
	files, err := renderApolloFiles(apolloTestConfig(t, `[{"name": "svc", "baseUrl": "http://localhost:4001", "endpoints": [
	  {"name": "me", "method": "GET", "path": "/me", "requiresAuth": true},
	  {"name": "delete_user", "method": "DELETE", "path": "/users/:id", "roles": ["admin", "ops"]},
	  {"name": "open", "method": "GET", "path": "/open"}
	]}]`), nil)
	if err != nil {
		t.Fatal(err)
	}
	resolvers, schema := files[graphqlResolversGeneratedFile], files[graphqlSchemaGeneratedFile]
	for _, want := range []string{
		"me: endpointResolver(svcUpstream, { method: 'GET', path: '/me' }, { auth: true }),",
		"deleteUser: endpointResolver(svcUpstream, { method: 'DELETE', path: '/users/:id' }, { params: ['id'], roles: ['admin', 'ops'] })",
		"open: endpointResolver(svcUpstream, { method: 'GET', path: '/open' })\n",
	} {
		if !strings.Contains(resolvers, want) {
			t.Errorf("resolvers lack %q:\n%s", want, resolvers)
		}
	}
	quoted, err := renderApolloFiles(apolloTestConfig(t, `[{"name": "svc", "endpoints": [{"name": "a", "method": "GET", "path": "/a", "roles": ["x\"y"]}]}]`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(quoted[graphqlSchemaGeneratedFile], `roles: x\"y"`) {
		t.Errorf("role not escaped in the description:\n%s", quoted[graphqlSchemaGeneratedFile])
	}
	for _, want := range []string{`"GET /me on svc. Requires a token"`, `"DELETE /users/:id on svc. Requires one of the roles: admin, ops"`} {
		if !strings.Contains(schema, want) {
			t.Errorf("schema lacks %q:\n%s", want, schema)
		}
	}
}

func TestUserSchemaTypes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schema.graphql")
	writeFile(t, path, "# type Example { id: ID! }\ntype Order {\n  id: ID!\n}\nenum Status { A }\nextend type Query { me: Order }\n")
	got := userSchemaTypes(path)
	for _, want := range []string{"Order", "Status", "Query"} {
		if !got[want] {
			t.Errorf("%s not found", want)
		}
	}
	if got["Example"] {
		t.Error("types in comments must not count")
	}
	if len(userSchemaTypes(filepath.Join(t.TempDir(), "missing.graphql"))) != 0 {
		t.Error("a missing file declares no types")
	}
}

func TestApolloGenerate_RegenerationSafety(t *testing.T) {
	app := initApolloProject(t)
	configPath := filepath.Join(app, "bffgen.config.json")
	var config map[string]interface{}
	if err := json.Unmarshal([]byte(readFile(t, configPath)), &config); err != nil {
		t.Fatal(err)
	}
	var backends interface{}
	_ = json.Unmarshal([]byte(apolloTestBackends), &backends)
	config["backends"] = backends
	data, _ := json.MarshalIndent(config, "", "  ")
	writeFile(t, configPath, string(data))
	writeFile(t, filepath.Join(app, "src/graphql/schema.graphql"), "type Order { id: ID! }\n")

	before := snapshot(t, app)
	if err := inDir(t, app, false, true, false, generateNodeJS); err == nil {
		t.Error("--check succeeded with pending changes")
	}
	if err := inDir(t, app, true, false, false, generateNodeJS); err != nil {
		t.Fatal(err)
	}
	if d := diffSnapshots(before, snapshot(t, app)); len(d) > 0 {
		t.Fatalf("--dry-run/--check changed files: %v", d)
	}

	if err := inDir(t, app, false, false, false, generateNodeJS); err != nil {
		t.Fatal(err)
	}
	generated := snapshot(t, app)
	if !strings.Contains(generated[graphqlSchemaGeneratedFile], "allOrders(query: JSON): [Order!]") {
		t.Fatalf("schema not generated:\n%s", generated[graphqlSchemaGeneratedFile])
	}
	if _, ok := generated["src/routes/user-service.js"]; ok {
		t.Error("Apollo projects must not get REST route files")
	}

	// Idempotent
	if err := inDir(t, app, false, false, false, generateNodeJS); err != nil {
		t.Fatal(err)
	}
	if d := diffSnapshots(generated, snapshot(t, app)); len(d) > 0 {
		t.Errorf("second run changed files: %v", d)
	}
	if err := inDir(t, app, false, true, false, generateNodeJS); err != nil {
		t.Errorf("--check failed on an up-to-date project: %v", err)
	}

	// An edited generated file is kept; the other one follows the config
	custom := generated[graphqlResolversGeneratedFile] + "\n// my change\n"
	writeFile(t, filepath.Join(app, graphqlResolversGeneratedFile), custom)
	writeFile(t, configPath, strings.Replace(readFile(t, configPath), `"list_users"`, `"all_users"`, 1))
	if err := inDir(t, app, false, false, false, generateNodeJS); err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(app, graphqlResolversGeneratedFile)) != custom {
		t.Error("edited resolvers.generated.js was overwritten")
	}
	if !strings.Contains(readFile(t, filepath.Join(app, graphqlSchemaGeneratedFile)), "allUsers(query: JSON)") {
		t.Error("unedited schema did not follow the config change")
	}

	// --force regenerates and keeps a .bak
	if err := inDir(t, app, false, false, true, generateNodeJS); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readFile(t, filepath.Join(app, graphqlResolversGeneratedFile)), "allUsers: endpointResolver(") {
		t.Error("--force did not regenerate resolvers.generated.js")
	}
	if readFile(t, filepath.Join(app, graphqlResolversGeneratedFile+".bak")) != custom {
		t.Error("--force did not keep the edited file as .bak")
	}
}

func TestApolloGenerate_Deterministic(t *testing.T) {
	config := apolloTestConfig(t, apolloTestBackends)
	types := map[string]bool{"Order": true}
	a, err := renderApolloFiles(config, types)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		b, _ := renderApolloFiles(config, types)
		for p := range a {
			if a[p] != b[p] {
				t.Fatalf("%s differs between runs", p)
			}
		}
	}
}
