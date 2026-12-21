package main

import (
	"os"

	"github.com/pulumi/registry-mirror-tools/pkg/registrymirror"
	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
)

func newRootCmd(newApp func() *app) *cobra.Command {
	var opts options

	rootCmd := &cobra.Command{
		Use:   "registry-upstream-discover",
		Short: "Discover package versions by probing GitHub directly",
		Long: `Probe GitHub repositories to find schema files for package versions.

Unlike registry-mirror-discover which uses registry repo history, this tool
probes GitHub directly. Useful for finding versions that were released but
never added to the registry.

Input: Package specs from stdin (source/publisher/name@version)
Output: NDJSON (newline-delimited JSON) by default, or JSON array with --format json-array`,
		Example: `  # Probe a single version
  echo "pulumi/pulumi/aws@6.0.0" | registry-upstream-discover

  # Probe multiple versions
  cat versions.txt | registry-upstream-discover --concurrency 4

  # Pipe to publish
  echo "pulumi/pulumi/random@4.16.0" | registry-upstream-discover | registry-mirror-publish /path/to/registry --dry-run`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return newApp().run(opts)
		},
	}

	rootCmd.Flags().IntVar(&opts.concurrency, "concurrency", 2, "Number of concurrent probes")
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
		newProber:  newGitHubProber,
	}
}

func newGitHubProber(concurrency int) prober {
	fetcher := registrymirror.NewFetcher(os.Getenv("GITHUB_TOKEN"))
	return registrymirror.NewUpstreamProber(fetcher, concurrency)
}

func init() {
	unix.Umask(0022)
}
