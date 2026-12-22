package registry

import (
	"regexp"
	"strings"
	"testing"
)

// Generated Node.js projects pin exact dependency versions, so the same bffgen release always
// scaffolds the same dependency set, whichever package manager installs it.
func TestNodeDependenciesArePinnedExactly(t *testing.T) {
	m, err := LoadManifest()
	if err != nil {
		t.Fatal(err)
	}
	exact := regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	for runtime, deps := range m.Runtimes {
		if !strings.HasPrefix(runtime, "nodejs-") || runtime == "nodejs-common" {
			continue
		}
		for pkg, version := range deps {
			if !exact.MatchString(version) {
				t.Errorf("%s: %s is %q, want an exact version like 1.2.3", runtime, pkg, version)
			}
		}
	}
}

func TestNodeCommonSettings(t *testing.T) {
	m, err := LoadManifest()
	if err != nil {
		t.Fatal(err)
	}
	exact := regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	for _, key := range []string{"pnpm", "yarn"} {
		if v := m.NodeSetting(key); !exact.MatchString(v) {
			t.Errorf("nodejs-common.%s = %q, want an exact version for package.json \"packageManager\"", key, v)
		}
	}
	if v := m.NodeSetting("yarn"); !strings.HasPrefix(v, "4.") {
		t.Errorf("nodejs-common.yarn = %q: generated projects are set up for Yarn 4 (.yarnrc.yml nodeLinker)", v)
	}
	if v := m.NodeSetting("node_version"); v != "^22.20.0 || >=24" {
		t.Errorf("nodejs-common.node_version = %q, want ^22.20.0 || >=24", v)
	}
	if v := m.NodeSetting("docker_node_image"); !strings.HasPrefix(v, "node:") {
		t.Errorf("nodejs-common.docker_node_image = %q", v)
	}
}
