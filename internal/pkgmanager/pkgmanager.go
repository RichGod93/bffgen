// Package pkgmanager knows how npm, pnpm and Yarn spell the commands bffgen prints, runs or
// writes into generated files (package.json scripts, Dockerfile, CI workflow, README).
//
// Yarn means Yarn 4 (Berry), run through corepack, with nodeLinker: node-modules. Yarn 1 is
// frozen upstream and not supported.
package pkgmanager

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Names of the supported package managers, as accepted by --pkg-manager.
const (
	NPM  = "npm"
	PNPM = "pnpm"
	Yarn = "yarn"
)

// Names lists the supported package managers in the order they are offered.
var Names = []string{NPM, PNPM, Yarn}

// Manager is one package manager at the version a generated project pins for it.
type Manager struct {
	Name    string // npm, pnpm or yarn
	Version string // exact version for package.json "packageManager"; empty for npm
}

// New returns the manager called name. version is the exact release to pin in package.json
// ("packageManager", read by corepack and by pnpm/Yarn themselves); it is ignored for npm.
func New(name, version string) (Manager, error) {
	switch name {
	case NPM:
		return Manager{Name: NPM}, nil
	case PNPM, Yarn:
		if version == "" {
			return Manager{}, fmt.Errorf("no version pinned for %s", name)
		}
		return Manager{Name: name, Version: version}, nil
	default:
		return Manager{}, fmt.Errorf("unsupported Node.js package manager %q (use %s)", name, strings.Join(Names, ", "))
	}
}

// IsNodeManager reports whether name is a Node.js package manager bffgen supports.
func IsNodeManager(name string) bool {
	for _, n := range Names {
		if n == name {
			return true
		}
	}
	return false
}

// FromUserAgent returns the package manager that launched this process, from the
// npm_config_user_agent variable that npm, pnpm and Yarn set for the commands they run
// (e.g. "pnpm/12.30.1 npm/? node/v24.1.0 darwin arm64"), or "" if none did.
func FromUserAgent(userAgent string) string {
	name, _, _ := strings.Cut(strings.TrimSpace(userAgent), "/")
	if IsNodeManager(name) {
		return name
	}
	return ""
}

// Detect returns the package manager an existing project uses: the "packageManager" field
// of its package.json, else its lockfile, else npm.
func Detect(projectDir string) string {
	if data, err := os.ReadFile(filepath.Join(projectDir, "package.json")); err == nil {
		var pkg struct {
			PackageManager string `json:"packageManager"`
		}
		if json.Unmarshal(data, &pkg) == nil {
			name, _, _ := strings.Cut(pkg.PackageManager, "@")
			if IsNodeManager(name) {
				return name
			}
		}
	}
	for _, m := range []string{PNPM, Yarn, NPM} {
		if _, err := os.Stat(filepath.Join(projectDir, Manager{Name: m}.Lockfile())); err == nil {
			return m
		}
	}
	return NPM
}

// PackageManagerField is the value for package.json "packageManager" (e.g. "pnpm@12.30.1"),
// or "" for npm, which does not need one.
func (m Manager) PackageManagerField() string {
	if m.Name == NPM || m.Version == "" {
		return ""
	}
	return m.Name + "@" + m.Version
}

// Lockfile is the lockfile the manager writes.
func (m Manager) Lockfile() string {
	switch m.Name {
	case PNPM:
		return "pnpm-lock.yaml"
	case Yarn:
		return "yarn.lock"
	default:
		return "package-lock.json"
	}
}

// Command is the executable and leading arguments to run the manager. Yarn goes through
// corepack when it is installed, so the version pinned in package.json is used even where a
// global Yarn 1 exists. (Node.js 25 and later no longer bundle corepack.)
func (m Manager) Command() []string {
	if m.Name == Yarn {
		if _, err := lookPath("corepack"); err == nil {
			return []string{"corepack", "yarn"}
		}
	}
	return []string{m.name()}
}

var lookPath = exec.LookPath

// Install is the command that installs dependencies in a developer checkout.
func (m Manager) Install() string { return m.name() + " install" }

// InstallArgs is Install as arguments for Command, for bffgen to run itself.
func (m Manager) InstallArgs() []string { return append(m.Command(), "install") }

// Add is the command that adds a dependency to package.json and installs it, e.g.
// "npm install prom-client@15.1.3" or "pnpm add prom-client@15.1.3".
func (m Manager) Add(spec string) string {
	if m.name() == NPM {
		return "npm install " + spec
	}
	return m.name() + " add " + spec
}

// FrozenInstall installs exactly what the lockfile says and fails if it is out of date (CI).
func (m Manager) FrozenInstall() string {
	switch m.Name {
	case PNPM:
		return "pnpm install --frozen-lockfile"
	case Yarn:
		return "yarn install --immutable"
	default:
		return "npm ci"
	}
}

// ProductionInstall installs only production dependencies from the lockfile (container image).
func (m Manager) ProductionInstall() string {
	switch m.Name {
	case PNPM:
		return "pnpm install --frozen-lockfile --prod"
	case Yarn:
		return "yarn workspaces focus --all --production"
	default:
		return "npm ci --omit=dev"
	}
}

// Run is the command that runs a package.json script, e.g. "npm run dev" or "pnpm dev".
func (m Manager) Run(script string) string {
	if m.name() == NPM {
		if script == "test" || script == "start" {
			return "npm " + script
		}
		return "npm run " + script
	}
	return m.name() + " " + script
}

// Audit checks production dependencies for known vulnerabilities of at least high severity.
func (m Manager) Audit() string {
	switch m.Name {
	case PNPM:
		return "pnpm audit --prod --audit-level high"
	case Yarn:
		return "yarn npm audit --environment production --severity high"
	default:
		return "npm audit --omit=dev --audit-level=high"
	}
}

// CorepackEnable reports whether the manager must be enabled with corepack before use (in
// Dockerfiles and CI, where only npm ships with Node.js).
func (m Manager) CorepackEnable() bool { return m.name() != NPM }

// name is the manager's name; the zero Manager is npm.
func (m Manager) name() string {
	if m.Name == "" {
		return NPM
	}
	return m.Name
}
