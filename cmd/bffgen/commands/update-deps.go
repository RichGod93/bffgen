package commands

import (
	"fmt"
	"sort"
	"time"

	"github.com/RichGod93/bffgen/v3/internal/registry"
	"github.com/spf13/cobra"
)

var updateDepsCmd = &cobra.Command{
	Use:   "update-deps",
	Short: "Check the dependency manifest against npm and PyPI",
	Long: `Check the dependency versions bffgen pins (versions.yaml) against the npm and PyPI registries.

For each package it reports the newest stable release that has been published for at
least --min-age days (default 7), is not deprecated or yanked, and is not newer than the
registry's "latest" tag. Brand-new releases are skipped on purpose: Yarn 4 refuses versions
under a day old, and new releases are where compromised packages show up.

versions.yaml is built into the bffgen binary, so this command changes nothing; it lists
the versions a maintainer would pin in the next bffgen release.

Examples:
  # Check all runtimes
  bffgen update-deps

  # Only the Express dependencies
  bffgen update-deps --runtime nodejs-express

  # Consider releases from the last two weeks too old to trust
  bffgen update-deps --min-age 14`,
	RunE: runUpdateDeps,
}

var (
	updateDryRun  bool
	updateRuntime string
	updateMinAge  int
)

func init() {
	updateDepsCmd.Flags().BoolVar(&updateDryRun, "dry-run", false, "No effect (kept for compatibility: update-deps never writes)")
	_ = updateDepsCmd.Flags().MarkHidden("dry-run")
	updateDepsCmd.Flags().StringVar(&updateRuntime, "runtime", "", "Check only a specific runtime (e.g., nodejs-express)")
	updateDepsCmd.Flags().IntVar(&updateMinAge, "min-age", int(registry.DefaultMinAge/(24*time.Hour)), "Minimum age in days of a suggested release (0 = newest stable)")
}

func runUpdateDeps(cmd *cobra.Command, args []string) error {
	if updateMinAge < 0 {
		return fmt.Errorf("--min-age must be 0 or more days")
	}
	minAge := time.Duration(updateMinAge) * 24 * time.Hour

	manifest, err := registry.LoadManifest()
	if err != nil {
		return fmt.Errorf("failed to load manifest: %w", err)
	}

	fmt.Printf("🔄 Checking dependency versions (releases at least %d day(s) old)...\n\n", updateMinAge)
	fmt.Printf("📋 Manifest version: %s\n", manifest.Metadata.Version)
	fmt.Printf("📅 Last updated: %s\n\n", manifest.Metadata.LastUpdated)

	runtimesToUpdate := manifest.GetRuntimes()
	if updateRuntime != "" {
		runtimesToUpdate = []string{updateRuntime}
	}

	npmClient := registry.NewNPMClient()
	pypiClient := registry.NewPyPIClient()

	cache, err := registry.NewVersionCache()
	if err != nil {
		fmt.Printf("⚠️  Warning: Failed to initialize cache: %v\n", err)
		cache = nil
	}

	totalUpdates := 0
	for _, rt := range runtimesToUpdate {
		versions := manifest.GetAllVersions(rt)
		if len(versions) == 0 {
			continue
		}

		fmt.Printf("📦 %s (%d packages)\n", rt, len(versions))

		// Cached per minimum age, so a pick made under another --min-age is not reused
		cacheKey := fmt.Sprintf("%s@min-age-%dd", rt, updateMinAge)
		updated := 0
		packages := make([]string, 0, len(versions))
		for pkg := range versions {
			packages = append(packages, pkg)
		}
		sort.Strings(packages)
		for _, pkg := range packages {
			var newVersion string
			var cached bool
			if cache != nil {
				newVersion, cached = cache.Get(cacheKey, pkg)
			}

			if !cached {
				var fetchErr error
				if rt == "python-fastapi" {
					newVersion, fetchErr = pypiClient.GetSettledVersionWithRange(pkg, minAge)
				} else {
					newVersion, fetchErr = npmClient.GetSettledVersion(pkg, minAge) // exact: generated projects pin exact versions
				}
				if fetchErr != nil {
					fmt.Printf("  ⚠️  %v\n", fetchErr)
					continue
				}
				if cache != nil {
					if err := cache.Set(cacheKey, pkg, newVersion); err != nil {
						fmt.Printf("  ⚠️  failed to cache %s: %v\n", pkg, err)
					}
				}
			}

			if oldVersion := versions[pkg]; oldVersion != newVersion {
				suffix := ""
				if cached {
					suffix = " (cached)"
				}
				fmt.Printf("  ↑ %s: %s → %s%s\n", pkg, oldVersion, newVersion, suffix)
				updated++
				totalUpdates++
			}
		}

		if updated == 0 {
			fmt.Printf("  ✓ All packages up to date\n")
		} else {
			fmt.Printf("  %d newer version(s) available\n", updated)
		}
		fmt.Println()
	}

	if totalUpdates == 0 {
		fmt.Println("✅ All dependencies are up to date.")
		return nil
	}
	fmt.Printf("ℹ️  %d newer version(s) available. versions.yaml is built into bffgen, so nothing was changed;\n", totalUpdates)
	fmt.Println("   maintainers pin these in internal/registry/versions.yaml for the next release.")
	return nil
}

// UpdateManifestMetadata updates the manifest metadata
// This is a helper function for future use when we implement live fetching
func UpdateManifestMetadata() error {
	// TODO: In v3.3.0, this will:
	// 1. Fetch latest versions from npm/PyPI
	// 2. Update versions.yaml
	// 3. Update metadata timestamp

	// For now, just display current info
	manifest, err := registry.LoadManifest()
	if err != nil {
		return err
	}

	fmt.Printf("Manifest last updated: %s\n", manifest.Metadata.LastUpdated)
	fmt.Printf("BFFGen version: %s\n", manifest.Metadata.BffgenVersion)

	return nil
}
