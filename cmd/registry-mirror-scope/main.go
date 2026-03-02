package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/pulumi/registry-mirror-tools/pkg/registrymirror"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

var noColor = os.Getenv("NO_COLOR") != "" || os.Getenv("CI") != "" || !term.IsTerminal(int(os.Stdout.Fd()))

const (
	colorReset = "\033[0m"
	colorGray  = "\033[90m"
	colorCyan  = "\033[36m"
)

func colored(color, s string) string {
	if noColor {
		return s
	}
	return color + s + colorReset
}

var (
	registryRepo   string
	packages       string
	versionRange   string
	latestPerMajor bool
	majorCount     int
	outputFormat   string
)

func main() {
	rootCmd := &cobra.Command{
		Use:   "registry-mirror-scope",
		Short: "Build lists of package@version pairs for mirroring",
		Long: `Enumerate package versions from the registry repo history.

Examples:
  # All versions of aws and random
  registry-mirror-scope --packages aws,random

  # Latest of each major for aws
  registry-mirror-scope --packages aws --latest-per-major

  # Latest 3 majors for aws
  registry-mirror-scope --packages aws --latest-per-major --major-count 3

  # Versions >= 4.0.0
  registry-mirror-scope --packages aws --versions ">=4.0.0"

  # Combine: latest of each major >= 4.0.0
  registry-mirror-scope --packages aws --versions ">=4.0.0" --latest-per-major`,
		RunE: run,
	}

	rootCmd.Flags().StringVar(&registryRepo, "registry-repo", os.Getenv("REGISTRY_REPO"), "Path to local registry clone (required)")
	rootCmd.Flags().StringVar(&packages, "packages", "", "Comma-separated package names (or empty for all)")
	rootCmd.Flags().StringVar(&versionRange, "versions", "", "Semver range filter (e.g., \">=4.0.0\", \"6.x\", \"^5.0.0\")")
	rootCmd.Flags().BoolVar(&latestPerMajor, "latest-per-major", false, "Select only latest version per major")
	rootCmd.Flags().IntVar(&majorCount, "major-count", 0, "Limit to N most recent major versions (requires --latest-per-major)")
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

	if majorCount > 0 && !latestPerMajor {
		return fmt.Errorf("--major-count requires --latest-per-major")
	}

	builder, err := registrymirror.NewScopeBuilder(registrymirror.ScopeConfig{
		RegistryRepo: registryRepo,
	})
	if err != nil {
		return fmt.Errorf("failed to initialize: %w", err)
	}
	defer builder.Close()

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
		fmt.Fprintf(os.Stderr, "%s %s: %d versions\n", colored(colorCyan, fmt.Sprintf("[%d/%d]", current, total)), pkgName, len(specs))
		if outputFormat == "json" {
			allSpecs = append(allSpecs, specs...)
		} else {
			for _, spec := range specs {
				fmt.Println(colored(colorGray, spec.String()))
			}
		}
	}

	_, err = builder.BuildWithProgress(registrymirror.ScopeOptions{
		Packages:       pkgList,
		VersionRange:   versionRange,
		LatestPerMajor: latestPerMajor,
		MajorCount:     majorCount,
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
