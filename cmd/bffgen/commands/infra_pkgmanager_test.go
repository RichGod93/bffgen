package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RichGod93/bffgen/v3/internal/pkgmanager"
	"github.com/RichGod93/bffgen/v3/internal/scaffolding"
)

func renderNodeInfra(t *testing.T, pm pkgmanager.Manager) (dockerfile, ci string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "shop")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := generateDockerfile(dir, scaffolding.LanguageNodeExpress, "express", 8080, pm); err != nil {
		t.Fatal(err)
	}
	if err := generateCIWorkflow(dir, scaffolding.LanguageNodeExpress, true, pm); err != nil {
		t.Fatal(err)
	}
	d, err := os.ReadFile(filepath.Join(dir, "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := os.ReadFile(filepath.Join(dir, ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(d), string(c)
}

func TestNodeInfraFollowsPackageManager(t *testing.T) {
	cases := []struct {
		pm                 pkgmanager.Manager
		dockerWant         []string
		ciWant, ciNotWant  []string
		dockerNotWantNames []string
	}{
		{
			pm:                 pkgmanager.Manager{Name: pkgmanager.NPM},
			dockerWant:         []string{"COPY package.json package-lock.json ./", "RUN npm ci --omit=dev"},
			ciWant:             []string{"cache: 'npm'", "run: npm ci", "run: npm run lint", "run: npm test -- --coverage"},
			ciNotWant:          []string{"corepack", "pnpm/action-setup"},
			dockerNotWantNames: []string{"corepack"},
		},
		{
			pm:         pkgmanager.Manager{Name: pkgmanager.PNPM, Version: "12.30.1"},
			dockerWant: []string{"RUN corepack enable", "COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./", "RUN pnpm install --frozen-lockfile --prod"},
			ciWant:     []string{"uses: pnpm/action-setup@v6", "cache: 'pnpm'", "run: pnpm install --frozen-lockfile", "run: pnpm test --coverage"},
			ciNotWant:  []string{"npm ci"},
		},
		{
			pm:         pkgmanager.Manager{Name: pkgmanager.Yarn, Version: "4.19.0"},
			dockerWant: []string{"RUN corepack enable", "COPY package.json yarn.lock .yarnrc.yml ./", "RUN yarn workspaces focus --all --production"},
			ciWant:     []string{"run: corepack enable", "run: yarn install --immutable", "run: yarn lint"},
			ciNotWant:  []string{"cache: 'yarn'", "npm ci"},
		},
	}
	for _, c := range cases {
		t.Run(c.pm.Name, func(t *testing.T) {
			dockerfile, ci := renderNodeInfra(t, c.pm)
			for _, want := range append(c.dockerWant,
				"FROM node:24-alpine",
				"USER node",
				"fetch('http://127.0.0.1:8080/health')",
			) {
				if !strings.Contains(dockerfile, want) {
					t.Errorf("Dockerfile lacks %q:\n%s", want, dockerfile)
				}
			}
			for _, notWant := range append(c.dockerNotWantNames, "/healthz", "--only=production", "apk add") {
				if strings.Contains(dockerfile, notWant) {
					t.Errorf("Dockerfile contains %q", notWant)
				}
			}
			for _, want := range append(c.ciWant, "node-version: ['22.x', '24.x']", "name: codecov-shop", "shop:latest") {
				if !strings.Contains(ci, want) {
					t.Errorf("CI workflow lacks %q:\n%s", want, ci)
				}
			}
			for _, notWant := range append(c.ciNotWant, "18.x", "20.x", "|| true") {
				if strings.Contains(ci, notWant) {
					t.Errorf("CI workflow contains %q", notWant)
				}
			}
		})
	}
}

func TestWritePackageManagerFiles(t *testing.T) {
	for name, want := range map[string]string{
		pkgmanager.Yarn: ".yarnrc.yml",
		pkgmanager.PNPM: "pnpm-workspace.yaml",
	} {
		dir := t.TempDir()
		if err := writePackageManagerFiles(dir, pkgmanager.Manager{Name: name}, false); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, want)); err != nil {
			t.Errorf("%s: %s not written", name, want)
		}
	}
	dir := t.TempDir()
	if err := writePackageManagerFiles(dir, pkgmanager.Manager{Name: pkgmanager.NPM}, false); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("npm needs no extra files, got %d", len(entries))
	}
}

func TestNodePackageManagerResolution(t *testing.T) {
	t.Setenv("npm_config_user_agent", "pnpm/12.30.1 npm/? node/v24.1.0 darwin arm64")
	if pm, err := nodePackageManager(""); err != nil || pm.Name != pkgmanager.PNPM || pm.Version == "" {
		t.Errorf("user agent: %+v %v", pm, err)
	}
	if pm, err := nodePackageManager("Yarn"); err != nil || pm.PackageManagerField() == "" || !strings.HasPrefix(pm.PackageManagerField(), "yarn@4.") {
		t.Errorf("flag wins over user agent: %+v %v", pm, err)
	}
	t.Setenv("npm_config_user_agent", "")
	if pm, err := nodePackageManager(""); err != nil || pm.Name != pkgmanager.NPM {
		t.Errorf("default: %+v %v", pm, err)
	}
	if _, err := nodePackageManager("poetry"); err == nil {
		t.Error("poetry is not a Node.js package manager")
	}
}

func TestOpenAPIJSONUsesTemplatedPaths(t *testing.T) {
	config := map[string]interface{}{
		"project": map[string]interface{}{"name": "shop"},
		"backends": []interface{}{map[string]interface{}{
			"name": "users", "baseUrl": "http://localhost:4001/api",
			"endpoints": []interface{}{
				map[string]interface{}{"name": "get", "method": "GET", "path": "/users/:id", "exposeAs": "/api/users/:id"},
				map[string]interface{}{"name": "orders", "method": "GET", "path": "/users/{userId}/orders", "exposeAs": "/api/users/{userId}/orders"},
			},
		}},
	}
	first, err := openAPIJSON(config)
	if err != nil {
		t.Fatal(err)
	}
	second, _ := openAPIJSON(config)
	if first != second {
		t.Error("openAPIJSON is not deterministic")
	}
	for _, want := range []string{`"/api/users/{id}"`, `"/api/users/{userId}/orders"`, `"in": "path"`, `"name": "userId"`} {
		if !strings.Contains(first, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(first, `/:id": {`) {
		t.Error("Express-style :param left in OpenAPI paths")
	}
}

// pnpm fails the install on unlisted build scripts and warns about listed ones that are missing,
// so each target lists exactly the dependencies with build scripts that it installs
func TestPnpmWorkspaceBuildScripts(t *testing.T) {
	rest, apollo := pnpmWorkspace(false), pnpmWorkspace(true)
	for _, c := range []struct {
		text, want, not string
	}{
		{rest, `"@scarf/scarf": false`, "@apollo/protobufjs"},
		{apollo, `"@apollo/protobufjs": false`, "@scarf/scarf"},
	} {
		if !strings.Contains(c.text, c.want) || strings.Contains(c.text, c.not) {
			t.Errorf("want %s and no %s in:\n%s", c.want, c.not, c.text)
		}
		if !strings.Contains(c.text, `"@parcel/watcher": false`) {
			t.Errorf("@parcel/watcher missing:\n%s", c.text)
		}
	}
}
