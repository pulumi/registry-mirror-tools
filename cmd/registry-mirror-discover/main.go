package main

import (
	"fmt"
	"os"

	"github.com/pulumi/registry-mirror-tools/pkg/registrymirror"
	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
)

func newRootCmd(newApp func() *app) *cobra.Command {
	var opts options

	rootCmd := &cobra.Command{
		Use:   "registry-mirror-discover <registry-repo>",
		Short: "Discover package versions with schema URLs",
		Long: `Enumerate package versions from the registry repo history and resolve schema URLs.

Two input modes:
  1. Package names via flags (discovers versions):
     registry-mirror-discover /path/to/registry --packages aws,random --minor-count 1

  2. Package specs from stdin (resolves URLs only):
     echo "pulumi/pulumi/aws@6.0.0" | registry-mirror-discover /path/to/registry

Output: NDJSON (newline-delimited JSON) by default, or JSON array with --format json-array`,
		Example: `  # Discover latest version per major for aws
  registry-mirror-discover /path/to/registry --packages aws --minor-count 1

  # Discover multiple packages
  registry-mirror-discover /path/to/registry --packages aws,gcp,random --minor-count 1 --major-count 3

  # Filter by semver range
  registry-mirror-discover /path/to/registry --packages aws --versions ">=6.0.0"

  # Resolve URLs for specific specs from stdin
  echo "pulumi/pulumi/aws@6.55.0" | registry-mirror-discover /path/to/registry

  # Pipe to publish
  registry-mirror-discover /path/to/registry --packages random --minor-count 1 | registry-mirror-publish /path/to/registry`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return newApp().run(args[0], opts)
		},
	}

	rootCmd.Flags().StringVar(&opts.packages, "packages", "", "Comma-separated package names (or empty for all)")
	rootCmd.Flags().StringVar(&opts.versionRange, "versions", "", "Semver range filter (e.g., \">=4.0.0\", \"6.x\", \"^5.0.0\")")
	rootCmd.Flags().IntVar(&opts.minorCount, "minor-count", 0, "Keep N latest minors per major (0 = all versions)")
	rootCmd.Flags().IntVar(&opts.majorCount, "major-count", 0, "Limit to N most recent majors")
	rootCmd.Flags().StringVar(&opts.format, "format", "ndjson", "Output format: 'ndjson' (default) or 'json-array'")

	rootCmd.SilenceUsage = true
	return rootCmd
}

func main() {
	if err := newRootCmd(productionApp).Execute(); err != nil {
		os.Exit(1)
	}
}

func productionApp() *app {
	return &app{
		stdin:      os.Stdin,
		stdinPiped: registrymirror.IsPiped(os.Stdin),
		stdout:     os.Stdout,
		stderr:     os.Stderr,
		colors:     registrymirror.NewColorWriter(os.Stderr.Fd()),
		open:       openDiscoverer,
	}
}

func openDiscoverer(registryRepo string) (discoverer, error) {
	publishers, err := registrymirror.LoadPublisherMapping(registryRepo)
	if err != nil {
		return nil, fmt.Errorf("failed to load publisher mapping: %w", err)
	}

	d, err := registrymirror.NewDiscoverer(registrymirror.DiscoverConfig{
		RegistryRepo:     registryRepo,
		PublisherMapping: publishers,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to initialize: %w", err)
	}
	return d, nil
}

func init() {
	unix.Umask(0022)
}
