package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/pulumi/registry-mirror-tools/pkg/registrymirror"
	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
)

var stderrColors = registrymirror.NewColorWriter(os.Stderr.Fd())

var (
	concurrency  int
	outputFormat string
)

func main() {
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
  echo "pulumi/pulumi/random@4.16.0" | registry-upstream-discover | registry-mirror-publish --dry-run`,
		RunE: run,
	}

	rootCmd.Flags().IntVar(&concurrency, "concurrency", 2, "Number of concurrent probes")
	rootCmd.Flags().StringVar(&outputFormat, "format", "ndjson", "Output format: 'ndjson' (default) or 'json-array'")

	rootCmd.SilenceUsage = true
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func run(cmd *cobra.Command, args []string) error {
	if !hasStdinInput() {
		return fmt.Errorf("no input: provide package specs via stdin")
	}

	specs, err := registrymirror.ParseSpecsFromReader(os.Stdin)
	if err != nil {
		return fmt.Errorf("failed to parse stdin: %w", err)
	}

	if len(specs) == 0 {
		return nil
	}

	fetcher := registrymirror.NewFetcher(os.Getenv("GITHUB_TOKEN"))
	prober := registrymirror.NewUpstreamProber(fetcher, concurrency)

	progress := func(current, total int) {
		spec := specs[current-1]
		fmt.Fprintf(os.Stderr, "%s Probing %s...\n",
			stderrColors.Colored(registrymirror.ColorCyan, fmt.Sprintf("[%d/%d]", current, total)),
			spec.String())
	}

	results, err := prober.ProbeSpecs(specs, progress)
	if err != nil {
		return err
	}

	var output []registrymirror.PackageSpec
	for _, spec := range results {
		if spec.SchemaURL == "" {
			fmt.Fprintf(os.Stderr, "%s: schema not found, skipping\n",
				stderrColors.Colored(registrymirror.ColorYellow, spec.String()))
			continue
		}
		output = append(output, spec)
	}

	return outputSpecs(output)
}

func hasStdinInput() bool {
	stat, _ := os.Stdin.Stat()
	return (stat.Mode() & os.ModeCharDevice) == 0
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
