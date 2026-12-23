package registry

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// ManifestPath is versions.yaml relative to the root of a bffgen checkout
const ManifestPath = "internal/registry/versions.yaml"

// NodeToolPackages maps the package-manager settings in nodejs-common to their npm packages.
// Yarn means Yarn 4 (Berry), published as @yarnpkg/cli-dist.
var NodeToolPackages = map[string]string{
	"pnpm": "pnpm",
	"yarn": "@yarnpkg/cli-dist",
}

// Change is one version update in versions.yaml
type Change struct {
	Runtime string // section, e.g. nodejs-express
	Key     string // package or setting name
	Old     string
	New     string
	Major   bool // crosses a major version (Node) or the range's upper bound (Python)
}

// LoadManifestFile reads and parses a versions.yaml file from disk
func LoadManifestFile(path string) (*Manifest, []byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	var manifest Manifest
	if err := yaml.Unmarshal(data, &manifest); err != nil {
		return nil, nil, fmt.Errorf("failed to parse %s: %w", path, err)
	}
	return &manifest, data, nil
}

// PlanExact decides the update of an exact Node.js pin to the settled release.
// ok is false when nothing changes (settled is not newer, or either is not a plain version).
// major is true when the update leaves the current release line: another major, or for 0.x
// another minor (semver: 0.x minors may break).
func PlanExact(current, settled string) (next string, major, ok bool) {
	if !isStableVersion(current) || !isStableVersion(settled) || compareVersions(settled, current) <= 0 {
		return "", false, false
	}
	return settled, !sameLine(current, settled), true
}

// PlanRange decides the update of a Python range ">=low,<high" (or ">=low") to the settled release.
// The lower bound rises to settled. Within the upper bound the upper bound is kept, so deliberately
// tight ranges (httpx ">=0.28.0,<0.29.0") stay tight; past it the update is major, and the new
// upper bound keeps the old one's shape (next 0.x minor, or next major).
func PlanRange(current, settled string) (next string, major, ok bool) {
	low, high, parsed := parseRange(current)
	if !parsed || !isStableVersion(settled) || compareVersions(settled, low) <= 0 {
		return "", false, false
	}
	if high == "" {
		return ">=" + settled, false, true
	}
	if compareVersions(settled, high) < 0 {
		return ">=" + settled + ",<" + high, false, true
	}
	return ">=" + settled + ",<" + nextBound(settled, high), true, true
}

var rangeRE = regexp.MustCompile(`^>=\s*([0-9][0-9.]*)\s*(?:,\s*<\s*([0-9][0-9.]*))?$`)

func parseRange(r string) (low, high string, ok bool) {
	m := rangeRE.FindStringSubmatch(strings.TrimSpace(r))
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

func segments(v string) (major, minor int) {
	parts := strings.Split(v, ".")
	major, _ = strconv.Atoi(parts[0])
	if len(parts) > 1 {
		minor, _ = strconv.Atoi(parts[1])
	}
	return major, minor
}

func sameLine(a, b string) bool {
	amaj, amin := segments(a)
	bmaj, bmin := segments(b)
	return amaj == bmaj && (amaj > 0 || amin == bmin)
}

// nextBound is the exclusive upper bound after v, shaped like high: "0.N.0" bounds move to the next
// 0.x minor, others to the next major.
func nextBound(v, high string) string {
	vmaj, vmin := segments(v)
	if hmaj, _ := segments(high); hmaj == 0 && vmaj == 0 {
		return fmt.Sprintf("0.%d.0", vmin+1)
	}
	return fmt.Sprintf("%d.0.0", vmaj+1)
}

var (
	sectionRE = regexp.MustCompile(`^([A-Za-z][\w-]*):\s*(#.*)?$`)
	entryRE   = regexp.MustCompile(`^(\s+)("?)([^"\s:#]+)("?):(\s*)"([^"]*)"(.*)$`)
)

// ApplyChanges rewrites versions.yaml line by line, so comments and layout stay as they are, and
// sets metadata.last_updated to now. Every change must match exactly one entry.
func ApplyChanges(data []byte, changes []Change, now time.Time) ([]byte, error) {
	want := make(map[string]Change, len(changes))
	for _, c := range changes {
		want[c.Runtime+"\x00"+c.Key] = c
	}
	done := make(map[string]bool, len(changes))

	lines := strings.Split(string(data), "\n")
	section := ""
	for i, line := range lines {
		if m := sectionRE.FindStringSubmatch(line); m != nil {
			section = m[1]
			continue
		}
		m := entryRE.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		key := m[3]
		if section == "metadata" && key == "last_updated" {
			lines[i] = m[1] + m[2] + key + m[4] + ":" + m[5] + `"` + now.UTC().Format("2006-01-02T15:04:05Z") + `"` + m[7]
			continue
		}
		id := section + "\x00" + key
		c, ok := want[id]
		if !ok {
			continue
		}
		if done[id] {
			return nil, fmt.Errorf("%s: %s appears twice", section, key)
		}
		if m[6] != c.Old {
			return nil, fmt.Errorf("%s: %s is %q in the file, expected %q", section, key, m[6], c.Old)
		}
		lines[i] = m[1] + m[2] + key + m[4] + ":" + m[5] + `"` + c.New + `"` + m[7]
		done[id] = true
	}
	for id, c := range want {
		if !done[id] {
			return nil, fmt.Errorf("%s: %s not found", c.Runtime, c.Key)
		}
	}
	return []byte(strings.Join(lines, "\n")), nil
}
