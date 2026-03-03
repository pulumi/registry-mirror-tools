package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pulumi/registry-mirror-tools/pkg/registrymirror"
	"github.com/spf13/cobra"
)

func main() {
	var (
		registryRepo string
		outputDir    string
		githubToken  string
		skipExisting bool
		attended     bool
	)

	cmd := &cobra.Command{
		Use:   "registry-mirror-dig",
		Short: "Dig up artifacts (schema, docs) for historical package versions",
		Long: `Performs git archaeology on the registry repo to find when each version
was published, then retrieves the schema and docs from that point in time.

Input: Package specs from stdin, one of:
  - JSON array: [{"source":"pulumi","publisher":"pulumi","name":"aws","version":"6.55.0"}]
  - Line-separated registry URLs: pulumi/pulumi/aws@6.55.0

Output: Hugo-compatible files written to --output directory`,
		Example: `  # Dig artifacts for packages from scope
  registry-mirror-scope from-usage --limit 10 | \
    registry-mirror-dig --registry-repo /path/to/registry --output /tmp/artifacts

  # Dig a single package using registry URL format
  echo "pulumi/pulumi/aws@6.55.0" | \
    registry-mirror-dig --registry-repo /path/to/registry --output /tmp/artifacts

  # Interactive mode with confirmation
  registry-mirror-scope from-registry --package random | \
    registry-mirror-dig --registry-repo /path/to/registry --output /tmp/artifacts --attended`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if registryRepo == "" {
				return fmt.Errorf("--registry-repo is required")
			}
			if outputDir == "" {
				return fmt.Errorf("--output is required")
			}

			publishers, err := registrymirror.LoadPublisherMapping(registryRepo)
			if err != nil {
				return fmt.Errorf("failed to load publisher mapping: %w", err)
			}

			specs, err := readSpecs()
			if err != nil {
				return fmt.Errorf("failed to read input: %w", err)
			}

			if len(specs) == 0 {
				fmt.Fprintln(os.Stderr, "No packages to process")
				return nil
			}

			if attended {
				if !confirmSpecs(specs, "dig") {
					fmt.Fprintln(os.Stderr, "Aborted")
					return nil
				}
			}

			digger := registrymirror.NewDigger(registrymirror.DigConfig{
				RegistryRepo:     registryRepo,
				OutputDir:        outputDir,
				GithubToken:      githubToken,
				SkipExisting:     skipExisting,
				PublisherMapping: publishers,
			})

			var succeeded, failed int
			progress := func(current, total int, spec registrymirror.PackageSpec, result *registrymirror.DigResult) {
				if result == nil {
					fmt.Fprintf(os.Stderr, "[%d/%d] Digging %s...\n", current, total, spec.String())
				} else if result.Success {
					succeeded++
				} else {
					failed++
					fmt.Fprintf(os.Stderr, "  Failed: %s\n", result.Error)
				}
			}

			if err := digger.DigWithProgress(specs, progress); err != nil {
				return err
			}

			fmt.Fprintf(os.Stderr, "\nDone. Succeeded: %d, Failed: %d, Output: %s\n", succeeded, failed, outputDir)
			return nil
		},
	}

	cmd.Flags().StringVar(&registryRepo, "registry-repo", os.Getenv("REGISTRY_REPO"), "Path to local registry clone (required)")
	cmd.Flags().StringVar(&outputDir, "output", "", "Output directory (required)")
	cmd.Flags().StringVar(&githubToken, "github-token", os.Getenv("GITHUB_TOKEN"), "GitHub token for rate limits")
	cmd.Flags().BoolVar(&skipExisting, "skip-existing", false, "Don't re-fetch if output already exists")
	cmd.Flags().BoolVar(&attended, "attended", false, "Interactive mode: show packages and confirm before processing")

	cmd.SilenceUsage = true
	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func confirmSpecs(specs []registrymirror.PackageSpec, action string) bool {
	fmt.Fprintf(os.Stderr, "\nPackages to %s (%d total):\n", action, len(specs))

	if len(specs) <= 30 {
		for _, spec := range specs {
			fmt.Fprintf(os.Stderr, "  %s\n", spec.String())
		}
	} else {
		type pkgGroup struct {
			key      string
			versions []string
		}
		var groups []pkgGroup
		groupIdx := make(map[string]int)

		for _, spec := range specs {
			key := fmt.Sprintf("%s/%s/%s", spec.Source, spec.Publisher, spec.Name)
			if idx, ok := groupIdx[key]; ok {
				groups[idx].versions = append(groups[idx].versions, spec.Version)
			} else {
				groupIdx[key] = len(groups)
				groups = append(groups, pkgGroup{key: key, versions: []string{spec.Version}})
			}
		}

		for _, g := range groups {
			if len(g.versions) == 1 {
				fmt.Fprintf(os.Stderr, "  %s@%s\n", g.key, g.versions[0])
			} else {
				fmt.Fprintf(os.Stderr, "  %s: %d versions (%s ... %s)\n", g.key, len(g.versions), g.versions[0], g.versions[len(g.versions)-1])
			}
		}
	}

	fmt.Fprintf(os.Stderr, "\nProceed? [y/N]: ")

	tty, err := os.Open("/dev/tty")
	if err != nil {
		return false
	}
	defer func() { _ = tty.Close() }()

	reader := bufio.NewReader(tty)
	response, err := reader.ReadString('\n')
	if err != nil {
		return false
	}
	response = strings.TrimSpace(strings.ToLower(response))
	return response == "y" || response == "yes"
}

func readSpecs() ([]registrymirror.PackageSpec, error) {
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		return nil, err
	}

	input := strings.TrimSpace(string(data))
	if input == "" {
		return nil, nil
	}

	if strings.HasPrefix(input, "[") {
		var specs []registrymirror.PackageSpec
		if err := json.Unmarshal([]byte(input), &specs); err != nil {
			return nil, fmt.Errorf("invalid JSON: %w", err)
		}
		return specs, nil
	}

	var specs []registrymirror.PackageSpec
	scanner := bufio.NewScanner(strings.NewReader(input))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		spec, err := registrymirror.ParsePackageSpec(line)
		if err != nil {
			return nil, fmt.Errorf("invalid package spec %q: %w", line, err)
		}
		specs = append(specs, spec)
	}

	return specs, scanner.Err()
}
