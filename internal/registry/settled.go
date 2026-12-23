package registry

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// DefaultMinAge is how old a release must be before update-deps suggests it. Yarn 4 refuses
// versions under a day old (npmMinimalAgeGate), and brand-new releases are where compromised
// packages show up; versions.yaml follows the same 7-day rule.
const DefaultMinAge = 7 * 24 * time.Hour

// release is one published version of a package
type release struct {
	version   string
	published time.Time
	withdrawn bool // npm: deprecated; PyPI: every file yanked
}

// pickSettled returns the highest stable version that was published at least minAge before now,
// is not withdrawn, and is not higher than latest (the registry's "latest" tag; "" = no cap).
// Pre-releases are never picked.
func pickSettled(releases []release, latest string, minAge time.Duration, now time.Time) (string, error) {
	best := ""
	for _, r := range releases {
		if r.withdrawn || !isStableVersion(r.version) || r.published.IsZero() || now.Sub(r.published) < minAge {
			continue
		}
		if latest != "" && isStableVersion(latest) && compareVersions(r.version, latest) > 0 {
			continue
		}
		if best == "" || compareVersions(r.version, best) > 0 {
			best = r.version
		}
	}
	if best == "" {
		return "", fmt.Errorf("no stable release is at least %s old", formatAge(minAge))
	}
	return best, nil
}

// isStableVersion reports whether v is a plain release: dot-separated numbers only
// (no "-beta.1", "rc1", ".dev0", "+build").
func isStableVersion(v string) bool {
	if v == "" {
		return false
	}
	for _, part := range strings.Split(v, ".") {
		if part == "" {
			return false
		}
		if _, err := strconv.Atoi(part); err != nil {
			return false
		}
	}
	return true
}

// compareVersions compares two stable versions segment by segment (missing segments are 0)
func compareVersions(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		var x, y int
		if i < len(as) {
			x, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			y, _ = strconv.Atoi(bs[i])
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

// formatAge renders a duration in days when it is a whole number of days
func formatAge(d time.Duration) string {
	if d%(24*time.Hour) == 0 {
		days := int(d / (24 * time.Hour))
		if days == 1 {
			return "1 day"
		}
		return fmt.Sprintf("%d days", days)
	}
	return d.String()
}
