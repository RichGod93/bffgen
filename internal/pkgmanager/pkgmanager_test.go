package pkgmanager

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestNew(t *testing.T) {
	if m, err := New(NPM, "ignored"); err != nil || m.Version != "" || m.PackageManagerField() != "" {
		t.Fatalf("npm: %+v %v", m, err)
	}
	if m, err := New(PNPM, "12.30.1"); err != nil || m.PackageManagerField() != "pnpm@12.30.1" {
		t.Fatalf("pnpm: %+v %v", m, err)
	}
	if _, err := New(Yarn, ""); err == nil {
		t.Fatal("yarn without a pinned version must fail")
	}
	if _, err := New("pip", ""); err == nil {
		t.Fatal("pip is not a Node.js package manager")
	}
}

func TestCommands(t *testing.T) {
	cases := []struct {
		m                                             Manager
		install, frozen, prod, dev, test, lock, audit string
	}{
		{Manager{Name: NPM}, "npm install", "npm ci", "npm ci --omit=dev", "npm run dev", "npm test", "package-lock.json",
			"npm audit --omit=dev --audit-level=high"},
		{Manager{Name: PNPM, Version: "1"}, "pnpm install", "pnpm install --frozen-lockfile", "pnpm install --frozen-lockfile --prod",
			"pnpm dev", "pnpm test", "pnpm-lock.yaml", "pnpm audit --prod --audit-level high"},
		{Manager{Name: Yarn, Version: "4"}, "yarn install", "yarn install --immutable", "yarn workspaces focus --all --production",
			"yarn dev", "yarn test", "yarn.lock", "yarn npm audit --environment production --severity high"},
	}
	for _, c := range cases {
		got := []string{c.m.Install(), c.m.FrozenInstall(), c.m.ProductionInstall(), c.m.Run("dev"), c.m.Run("test"), c.m.Lockfile(), c.m.Audit()}
		want := []string{c.install, c.frozen, c.prod, c.dev, c.test, c.lock, c.audit}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", c.m.Name, got, want)
		}
	}
}

func TestZeroManagerIsNPM(t *testing.T) {
	var m Manager
	if m.Install() != "npm install" || m.Run("lint") != "npm run lint" || m.CorepackEnable() || m.Lockfile() != "package-lock.json" {
		t.Errorf("zero Manager should behave as npm: %q %q", m.Install(), m.Run("lint"))
	}
}

func TestYarnCommandUsesCorepackWhenAvailable(t *testing.T) {
	orig := lookPath
	t.Cleanup(func() { lookPath = orig })

	lookPath = func(string) (string, error) { return "/usr/bin/corepack", nil }
	if got := (Manager{Name: Yarn}).InstallArgs(); !reflect.DeepEqual(got, []string{"corepack", "yarn", "install"}) {
		t.Errorf("with corepack: %q", got)
	}
	lookPath = func(string) (string, error) { return "", errors.New("not found") }
	if got := (Manager{Name: Yarn}).InstallArgs(); !reflect.DeepEqual(got, []string{"yarn", "install"}) {
		t.Errorf("without corepack: %q", got)
	}
	if got := (Manager{Name: PNPM}).InstallArgs(); !reflect.DeepEqual(got, []string{"pnpm", "install"}) {
		t.Errorf("pnpm: %q", got)
	}
}

func TestFromUserAgent(t *testing.T) {
	for ua, want := range map[string]string{
		"pnpm/12.30.1 npm/? node/v24.1.0 darwin arm64": PNPM,
		"yarn/4.19.0 npm/? node/v22.0.0 linux x64":     Yarn,
		"npm/11.0.0 node/v24.1.0 darwin arm64":         NPM,
		"bun/1.2.0 npm/? node/v24 darwin arm64":        "",
		"":                                             "",
	} {
		if got := FromUserAgent(ua); got != want {
			t.Errorf("FromUserAgent(%q) = %q, want %q", ua, got, want)
		}
	}
}

func TestDetect(t *testing.T) {
	write := func(dir, name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	empty := t.TempDir()
	if got := Detect(empty); got != NPM {
		t.Errorf("no package.json: %q", got)
	}

	field := t.TempDir()
	write(field, "package.json", `{"packageManager": "yarn@4.19.0+sha512.abc"}`)
	write(field, "pnpm-lock.yaml", "") // the field wins over a stray lockfile
	if got := Detect(field); got != Yarn {
		t.Errorf("packageManager field: %q", got)
	}

	lock := t.TempDir()
	write(lock, "package.json", `{"name": "x"}`)
	write(lock, "pnpm-lock.yaml", "")
	if got := Detect(lock); got != PNPM {
		t.Errorf("pnpm lockfile: %q", got)
	}
}
