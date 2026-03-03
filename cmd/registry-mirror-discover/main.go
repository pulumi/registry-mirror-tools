package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/pulumi/registry-mirror-tools/pkg/registrymirror"
	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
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
		Use:   "registry-mirror-discover",
		Short: "Discover package versions with schema URLs",
		Long: `Enumerate package versions from the registry repo history and resolve schema URLs.

Two input modes:
  1. Package names via flags (discovers versions):
     registry-mirror-discover --packages aws,random --minor-count 1

  2. Package specs from stdin (resolves URLs only):
     echo "pulumi/pulumi/aws@6.0.0" | registry-mirror-discover

Output: NDJSON (newline-delimited JSON) by default, or JSON array with --format json-array`,
		Example: `  # Discover latest version per major for aws
  registry-mirror-discover --packages aws --minor-count 1

  # Discover multiple packages
  registry-mirror-discover --packages aws,gcp,random --minor-count 1 --major-count 3

  # Filter by semver range
  registry-mirror-discover --packages aws --versions ">=6.0.0"

  # Resolve URLs for specific specs from stdin
  echo "pulumi/pulumi/aws@6.55.0" | registry-mirror-discover

  # Pipe to publish
  registry-mirror-discover --packages random --minor-count 1 | registry-mirror-publish`,
		RunE: run,
	}

	rootCmd.Flags().StringVar(&registryRepo, "registry-repo", os.Getenv("REGISTRY_REPO"), "Path to local registry clone (required)")
	rootCmd.Flags().StringVar(&packages, "packages", "", "Comma-separated package names (or empty for all)")
	rootCmd.Flags().StringVar(&versionRange, "versions", "", "Semver range filter (e.g., \">=4.0.0\", \"6.x\", \"^5.0.0\")")
	rootCmd.Flags().IntVar(&minorCount, "minor-count", 0, "Keep N latest minors per major (0 = all versions)")
	rootCmd.Flags().IntVar(&majorCount, "major-count", 0, "Limit to N most recent majors")
	rootCmd.Flags().StringVar(&outputFormat, "format", "ndjson", "Output format: 'ndjson' (default) or 'json-array'")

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

	discoverer, err := registrymirror.NewDiscoverer(registrymirror.DiscoverConfig{
		RegistryRepo:     registryRepo,
		PublisherMapping: publishers,
	})
	if err != nil {
		return fmt.Errorf("failed to initialize: %w", err)
	}
	defer func() { _ = discoverer.Close() }()

	hasStdin := hasStdinInput()
	hasPackages := packages != ""

	if hasStdin && hasPackages {
		return fmt.Errorf("cannot use both stdin input and --packages flag")
	}

	var specs []registrymirror.PackageSpec

	if hasStdin {
		specs, err = handleStdinMode(discoverer)
		if err != nil {
			return err
		}
	} else {
		specs, err = handlePackagesMode(discoverer)
		if err != nil {
			return err
		}
	}

	return outputSpecs(specs)
}

func hasStdinInput() bool {
	stat, _ := os.Stdin.Stat()
	return (stat.Mode() & os.ModeCharDevice) == 0
}

func handleStdinMode(discoverer *registrymirror.Discoverer) ([]registrymirror.PackageSpec, error) {
	specs, err := registrymirror.ParseSpecsFromReader(os.Stdin)
	if err != nil {
		return nil, fmt.Errorf("failed to parse stdin: %w", err)
	}

	if len(specs) == 0 {
		return nil, nil
	}

	resolved := make([]registrymirror.PackageSpec, 0, len(specs))
	for i, spec := range specs {
		fmt.Fprintf(os.Stderr, "%s Resolving %s...\n",
			stderrColors.Colored(registrymirror.ColorCyan, fmt.Sprintf("[%d/%d]", i+1, len(specs))),
			spec.String())

		r, err := discoverer.ResolveSpec(spec)
		if err != nil {
			fmt.Fprintf(os.Stderr, "  %s: %v\n", stderrColors.Colored(registrymirror.ColorYellow, "warning"), err)
		}
		resolved = append(resolved, r)
	}

	return resolved, nil
}

func handlePackagesMode(discoverer *registrymirror.Discoverer) ([]registrymirror.PackageSpec, error) {
	var pkgList []string
	if packages != "" {
		pkgList = strings.Split(packages, ",")
		for i := range pkgList {
			pkgList[i] = strings.TrimSpace(pkgList[i])
		}
	}

	progress := func(current, total int, pkgName string, specs []registrymirror.PackageSpec) {
		if specs == nil {
			return
		}
		fmt.Fprintf(os.Stderr, "%s %s: %d versions\n",
			stderrColors.Colored(registrymirror.ColorCyan, fmt.Sprintf("[%d/%d]", current, total)),
			pkgName, len(specs))
	}

	return discoverer.DiscoverWithProgress(registrymirror.DiscoverOptions{
		Packages:     pkgList,
		VersionRange: versionRange,
		MinorCount:   minorCount,
		MajorCount:   majorCount,
	}, progress)
}

func outputSpecs(specs []registrymirror.PackageSpec) error {
	if len(specs) == 0 {
		return nil
	}

	switch outputFormat {
	case "json-array":
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(specs)

	case "ndjson", "":
		for _, spec := range specs {
			data, err := json.Marshal(spec)
			if err != nil {
				return err
			}
			fmt.Println(string(data))
		}
		return nil

	default:
		return fmt.Errorf("unknown format: %s (use 'ndjson' or 'json-array')", outputFormat)
	}
}

func init() {
	unix.Umask(0022)
}
