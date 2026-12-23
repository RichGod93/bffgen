package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/RichGod93/bffgen/v3/internal/pkgmanager"
	"github.com/RichGod93/bffgen/v3/internal/registry"
	"github.com/RichGod93/bffgen/v3/internal/scaffolding"
	"github.com/RichGod93/bffgen/v3/internal/utils"
)

// nodePackageManager resolves the package manager of a new Node.js project: the --pkg-manager
// flag, else the manager that launched bffgen (pnpm dlx, yarn dlx, npx, a package.json script),
// else npm. pnpm and Yarn are pinned to the releases in versions.yaml (nodejs-common).
func nodePackageManager(flag string) (pkgmanager.Manager, error) {
	name := strings.ToLower(strings.TrimSpace(flag))
	if name == "" {
		name = pkgmanager.FromUserAgent(os.Getenv("npm_config_user_agent"))
	}
	if name == "" {
		name = pkgmanager.NPM
	}
	if !pkgmanager.IsNodeManager(name) {
		return pkgmanager.Manager{}, fmt.Errorf("--pkg-manager %q is not a Node.js package manager (use npm, pnpm or yarn)", flag)
	}
	manifest, err := registry.LoadManifest()
	if err != nil {
		return pkgmanager.Manager{}, err
	}
	return pkgmanager.New(name, manifest.NodeSetting(name))
}

// projectPackageManager returns the package manager of an existing Node.js project in dir
// (package.json "packageManager", else its lockfile, else npm), for the commands bffgen prints.
func projectPackageManager(dir string) pkgmanager.Manager {
	return pkgmanager.Manager{Name: pkgmanager.Detect(dir)}
}

// nodeSetting reads a nodejs-common setting from versions.yaml, falling back to def.
func nodeSetting(key, def string) string {
	if manifest, err := registry.LoadManifest(); err == nil {
		if v := manifest.NodeSetting(key); v != "" {
			return v
		}
	}
	return def
}

// isNodeLanguage reports whether the runtime is one of the Node.js targets that get a package.json.
func isNodeLanguage(lang scaffolding.LanguageType) bool {
	return lang == scaffolding.LanguageNodeExpress || lang == scaffolding.LanguageNodeFastify || lang == scaffolding.LanguageNodeApollo
}

// firstInstallEnv is the environment for the first install of a new project:
//   - corepack would otherwise stop to ask before downloading the pinned pnpm/Yarn release;
//   - Yarn makes installs immutable when CI is set, which forbids creating the lockfile that a
//     brand-new project does not have yet.
var firstInstallEnv = []string{"COREPACK_ENABLE_DOWNLOAD_PROMPT=0", "YARN_ENABLE_IMMUTABLE_INSTALLS=false"}

// nodePM returns the project's Node.js package manager, npm if none was chosen.
func (o ProjectOptions) nodePM() pkgmanager.Manager {
	if o.NodePM.Name == "" {
		return pkgmanager.Manager{Name: pkgmanager.NPM}
	}
	return o.NodePM
}

// yarnrc makes Yarn 4 install into node_modules rather than Plug'n'Play, so Jest, ESLint and
// "node src/index.js" resolve packages the usual way.
const yarnrc = `# Yarn 4: install into node_modules (Jest, ESLint and node resolve packages the usual way)
nodeLinker: node-modules
enableTelemetry: false
`

// pnpmWorkspace returns the pnpm settings of a new project. pnpm runs no dependency build scripts
// unless allowBuilds allows them, and fails the install on any it has not been told about
// (strictDepBuilds). The generated dependencies need none, so the ones that ship scripts are
// denied explicitly; entries are only listed for dependencies the project has (pnpm warns about
// the others).
func pnpmWorkspace(graphql bool) string {
	text := `# pnpm settings (https://pnpm.io/settings)
# Dependency build scripts: true runs them, false skips them. A dependency with a build
# script that is not listed here fails the install, so review new ones before allowing them.
allowBuilds:
  # file watcher used by Jest; ships prebuilt binaries, so its fallback build is not needed
  "@parcel/watcher": false
`
	if graphql {
		return text + `  # protobufjs (used by Apollo Server for usage reporting): its postinstall only prepares its CLI
  "@apollo/protobufjs": false
`
	}
	return text + `  # install telemetry in swagger-ui-dist
  "@scarf/scarf": false
`
}

// writePackageManagerFiles writes the files a package manager needs in a new project
// (graphql: an Apollo project).
func writePackageManagerFiles(projectDir string, pm pkgmanager.Manager, graphql bool) error {
	switch pm.Name {
	case pkgmanager.Yarn:
		return os.WriteFile(filepath.Join(projectDir, ".yarnrc.yml"), []byte(yarnrc), utils.ProjectFilePerm)
	case pkgmanager.PNPM:
		return os.WriteFile(filepath.Join(projectDir, "pnpm-workspace.yaml"), []byte(pnpmWorkspace(graphql)), utils.ProjectFilePerm)
	}
	return nil
}
