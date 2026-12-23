package commands

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/RichGod93/bffgen/v3/internal/registry"
	"github.com/spf13/cobra"
)

var updateDepsCmd = &cobra.Command{
	Use:   "update-deps",
	Short: "Check (or update) the dependency manifest against npm and PyPI",
	Long: `Check the dependency versions bffgen pins (versions.yaml) against the npm and PyPI registries.

For each package it finds the newest stable release that has been published for at
least --min-age days (default 7), is not deprecated or yanked, and is not newer than the
registry's "latest" tag. Brand-new releases are skipped on purpose: Yarn 4 refuses versions
under a day old, and new releases are where compromised packages show up. The pnpm and Yarn
releases written to generated projects (nodejs-common) are checked too.

Updates that leave the current release line are "major" and are only listed, unless --major
is given: another major version (or another minor of a 0.x package) for Node.js, a release
past the range's upper bound for Python. Python ranges keep their upper bound otherwise.

versions.yaml is built into the bffgen binary. --write updates the file in a bffgen
checkout (` + registry.ManifestPath + `, or --manifest); the new versions reach users with
the next bffgen release.

Examples:
  # Check all runtimes
  bffgen update-deps

  # Only the Express dependencies
  bffgen update-deps --runtime nodejs-express

  # In a bffgen checkout: apply the updates within each release line
  bffgen update-deps --write

  # Consider releases from the last two weeks too new to trust
  bffgen update-deps --min-age 14`,
	RunE: runUpdateDeps,
}

var (
	updateDryRun   bool
	updateRuntime  string
	updateMinAge   int
	updateWrite    bool
	updateMajor    bool
	updateManifest string
	updateReport   string
)

func init() {
	updateDepsCmd.Flags().BoolVar(&updateDryRun, "dry-run", false, "No effect (kept for compatibility: update-deps writes only with --write)")
	_ = updateDepsCmd.Flags().MarkHidden("dry-run")
	updateDepsCmd.Flags().StringVar(&updateRuntime, "runtime", "", "Check only a specific runtime (e.g., nodejs-express, nodejs-common)")
	updateDepsCmd.Flags().IntVar(&updateMinAge, "min-age", int(registry.DefaultMinAge/(24*time.Hour)), "Minimum age in days of a suggested release (0 = newest stable)")
	updateDepsCmd.Flags().BoolVar(&updateWrite, "write", false, "Write the updates to versions.yaml (in a bffgen checkout)")
	updateDepsCmd.Flags().BoolVar(&updateMajor, "major", false, "Also apply major updates")
	updateDepsCmd.Flags().StringVar(&updateManifest, "manifest", "", "versions.yaml to read and write (default with --write: "+registry.ManifestPath+")")
	updateDepsCmd.Flags().StringVar(&updateReport, "report", "", "Also write the result as Markdown to this file (e.g. for a pull request body)")
}

// depLookup finds the settled release of one package
type depLookup func(runtime, pkg string) (string, error)

func runUpdateDeps(cmd *cobra.Command, args []string) error {
	if updateMinAge < 0 {
		return fmt.Errorf("--min-age must be 0 or more days")
	}
	minAge := time.Duration(updateMinAge) * 24 * time.Hour

	manifestPath := updateManifest
	if manifestPath == "" && updateWrite {
		manifestPath = registry.ManifestPath
	}
	var manifest *registry.Manifest
	var data []byte
	var err error
	if manifestPath != "" {
		manifest, data, err = registry.LoadManifestFile(manifestPath)
		if os.IsNotExist(err) {
			return fmt.Errorf("%s not found: --write works in a bffgen checkout (or pass --manifest)", manifestPath)
		}
	} else {
		manifest, err = registry.LoadManifest()
	}
	if err != nil {
		return fmt.Errorf("failed to load manifest: %w", err)
	}

	fmt.Printf("🔄 Checking dependency versions (releases at least %d day(s) old)...\n\n", updateMinAge)
	fmt.Printf("📋 Manifest version: %s\n", manifest.Metadata.Version)
	fmt.Printf("📅 Last updated: %s\n\n", manifest.Metadata.LastUpdated)

	var cache *registry.VersionCache
	if !updateWrite { // --write always asks the registries
		if cache, err = registry.NewVersionCache(); err != nil {
			fmt.Printf("⚠️  Warning: Failed to initialize cache: %v\n", err)
			cache = nil
		}
	}
	npmClient := registry.NewNPMClient()
	pypiClient := registry.NewPyPIClient()
	lookup := func(rt, pkg string) (string, error) {
		// Cached per minimum age, so a pick made under another --min-age is not reused. "v2": entries
		// hold one version; bffgen <= 3.13 cached Python ranges (">=0.29.0,<1.0.0") under the old key,
		// which the planner skipped, so updates went unreported until the entry expired.
		cacheKey := fmt.Sprintf("%s@min-age-%dd@v2", rt, updateMinAge)
		if cache != nil {
			if v, ok := cache.Get(cacheKey, pkg); ok {
				return v, nil
			}
		}
		var v string
		var err error
		switch {
		case rt == "python-fastapi":
			v, err = pypiClient.GetSettledVersion(pkg, minAge)
		case rt == "nodejs-common":
			v, err = npmClient.GetSettledVersion(registry.NodeToolPackages[pkg], minAge)
		default:
			v, err = npmClient.GetSettledVersion(pkg, minAge) // exact: generated projects pin exact versions
		}
		if err == nil && cache != nil {
			if cerr := cache.Set(cacheKey, pkg, v); cerr != nil {
				fmt.Printf("  ⚠️  failed to cache %s: %v\n", pkg, cerr)
			}
		}
		return v, err
	}

	runtimes := manifest.GetRuntimes()
	sort.Strings(runtimes)
	runtimes = append(runtimes, "nodejs-common")
	if updateRuntime != "" {
		runtimes = []string{updateRuntime}
	}

	changes, failures := planUpdates(manifest, runtimes, lookup)
	var apply, held []registry.Change
	for _, c := range changes {
		if c.Major && !updateMajor {
			held = append(held, c)
		} else {
			apply = append(apply, c)
		}
	}

	if updateWrite && len(apply) > 0 {
		out, err := registry.ApplyChanges(data, apply, time.Now())
		if err != nil {
			return fmt.Errorf("failed to update %s: %w", manifestPath, err)
		}
		if err := os.WriteFile(manifestPath, out, 0o644); err != nil {
			return fmt.Errorf("failed to write %s: %w", manifestPath, err)
		}
	}

	fmt.Println()
	switch {
	case len(changes) == 0:
		fmt.Println("✅ All dependencies are up to date.")
	case updateWrite:
		fmt.Printf("✅ %d update(s) written to %s", len(apply), manifestPath)
		if len(held) > 0 {
			fmt.Printf("; %d major update(s) not applied (--major applies them)", len(held))
		}
		fmt.Println(".")
	default:
		fmt.Printf("ℹ️  %d update(s) available (%d major). Nothing was changed: versions.yaml is built\n", len(changes), countMajor(changes))
		fmt.Println("   into bffgen; maintainers apply them with `bffgen update-deps --write` in a bffgen checkout.")
	}
	if len(failures) > 0 {
		fmt.Printf("⚠️  %d package(s) could not be checked.\n", len(failures))
	}

	if updateReport != "" {
		if err := os.WriteFile(updateReport, []byte(markdownReport(apply, held, failures, updateWrite)), 0o644); err != nil {
			return fmt.Errorf("failed to write %s: %w", updateReport, err)
		}
	}
	return nil
}

// planUpdates prints and returns the changes for the given runtimes, in order
func planUpdates(manifest *registry.Manifest, runtimes []string, lookup depLookup) (changes []registry.Change, failures []string) {
	for _, rt := range runtimes {
		versions := manifest.GetAllVersions(rt)
		packages := make([]string, 0, len(versions))
		for pkg := range versions {
			if rt == "nodejs-common" && registry.NodeToolPackages[pkg] == "" {
				continue // node_version, docker_node_image: not packages
			}
			packages = append(packages, pkg)
		}
		if len(packages) == 0 {
			continue
		}
		sort.Strings(packages)
		fmt.Printf("📦 %s (%d packages)\n", rt, len(packages))

		found := 0
		for _, pkg := range packages {
			settled, err := lookup(rt, pkg)
			if err != nil {
				fmt.Printf("  ⚠️  %v\n", err)
				failures = append(failures, rt+": "+pkg)
				continue
			}
			old := versions[pkg]
			plan := registry.PlanExact
			if rt == "python-fastapi" {
				plan = registry.PlanRange
			}
			next, major, ok := plan(old, settled)
			if !ok {
				continue
			}
			mark := "↑"
			if major {
				mark = "⚠ major:"
			}
			fmt.Printf("  %s %s: %s → %s\n", mark, pkg, old, next)
			changes = append(changes, registry.Change{Runtime: rt, Key: pkg, Old: old, New: next, Major: major})
			found++
		}
		if found == 0 {
			fmt.Printf("  ✓ All packages up to date\n")
		}
		fmt.Println()
	}
	return changes, failures
}

func countMajor(changes []registry.Change) int {
	n := 0
	for _, c := range changes {
		if c.Major {
			n++
		}
	}
	return n
}

func markdownReport(apply, held []registry.Change, failures []string, written bool) string {
	var b strings.Builder
	table := func(cs []registry.Change) {
		b.WriteString("| Section | Package | From | To |\n|---|---|---|---|\n")
		for _, c := range cs {
			fmt.Fprintf(&b, "| %s | `%s` | `%s` | `%s` |\n", c.Runtime, c.Key, c.Old, c.New)
		}
		b.WriteString("\n")
	}
	verb := "Available"
	if written {
		verb = "Applied"
	}
	fmt.Fprintf(&b, "### %s updates (%d)\n\n", verb, len(apply))
	if len(apply) > 0 {
		table(apply)
	} else {
		b.WriteString("None.\n\n")
	}
	if len(held) > 0 {
		fmt.Fprintf(&b, "### Major updates, not applied (%d)\n\nThese leave the current release line; they need a manual upgrade and a check of the generated templates.\n\n", len(held))
		table(held)
	}
	if len(failures) > 0 {
		fmt.Fprintf(&b, "### Could not be checked (%d)\n\n", len(failures))
		for _, f := range failures {
			fmt.Fprintf(&b, "- %s\n", f)
		}
		b.WriteString("\n")
	}
	return b.String()
}
