package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/pulumi/registry-mirror-tools/pkg/registrymirror"
	"github.com/spf13/cobra"
)

var stderrColors = registrymirror.NewColorWriter(os.Stderr.Fd())

var (
	registryRepo string
	packages     string
	versionRange string
	minorCount   int
	majorCount   int
	outputFormat string
)

func main() {
	rootCmd := &cobra.Command{
		Use:   "registry-mirror-scope",
		Short: "Build lists of package@version pairs for mirroring",
		Long: `Enumerate package versions from the registry repo history.

Examples:
  registry-mirror-scope --packages aws,random
  registry-mirror-scope --packages aws --minor-count 1
  registry-mirror-scope --packages aws --minor-count 1 --major-count 3
  registry-mirror-scope --packages aws --versions ">=4.0.0"
  registry-mirror-scope --packages aws --versions ">=4.0.0" --minor-count 1`,
		RunE: run,
	}

	rootCmd.Flags().StringVar(&registryRepo, "registry-repo", os.Getenv("REGISTRY_REPO"), "Path to local registry clone (required)")
	rootCmd.Flags().StringVar(&packages, "packages", "", "Comma-separated package names (or empty for all)")
	rootCmd.Flags().StringVar(&versionRange, "versions", "", "Semver range filter (e.g., \">=4.0.0\", \"6.x\", \"^5.0.0\")")
	rootCmd.Flags().IntVar(&minorCount, "minor-count", 0, "Keep N latest minors per major (0 = all versions)")
	rootCmd.Flags().IntVar(&majorCount, "major-count", 0, "Limit to N most recent majors (requires --minor-count)")
	rootCmd.Flags().StringVar(&outputFormat, "format", "lines", "Output format: 'lines' or 'json'")

	rootCmd.SilenceUsage = true
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func run(cmd *cobra.Command, args []string) error {
	if registryRepo == "" {
		return fmt.Errorf("--registry-repo or REGISTRY_REPO is required")
	}

	publishers, err := registrymirror.LoadPublisherMapping(registryRepo)
	if err != nil {
		return fmt.Errorf("failed to load publisher mapping: %w", err)
	}

	builder, err := registrymirror.NewScopeBuilder(registrymirror.ScopeConfig{
		RegistryRepo:     registryRepo,
		PublisherMapping: publishers,
	})
	if err != nil {
		return fmt.Errorf("failed to initialize: %w", err)
	}
	defer func() { _ = builder.Close() }()

	var pkgList []string
	if packages != "" {
		pkgList = strings.Split(packages, ",")
		for i := range pkgList {
			pkgList[i] = strings.TrimSpace(pkgList[i])
		}
	}

	var allSpecs []registrymirror.PackageSpec
	progress := func(current, total int, pkgName string, specs []registrymirror.PackageSpec) {
		if specs == nil {
			return
		}
		fmt.Fprintf(os.Stderr, "%s %s: %d versions\n", stderrColors.Colored(registrymirror.ColorCyan, fmt.Sprintf("[%d/%d]", current, total)), pkgName, len(specs))
		if outputFormat == "json" {
			allSpecs = append(allSpecs, specs...)
		} else {
			for _, spec := range specs {
				fmt.Println(spec.String())
			}
		}
	}

	_, err = builder.BuildWithProgress(registrymirror.ScopeOptions{
		Packages:     pkgList,
		VersionRange: versionRange,
		MinorCount:   minorCount,
		MajorCount:   majorCount,
	}, progress)
	if err != nil {
		return err
	}

	if outputFormat == "json" {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(allSpecs)
	}

	return nil
}
