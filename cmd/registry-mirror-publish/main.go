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
		registryRepo       string
		apiURL             string
		token              string
		githubToken        string
		noResolveDeps      bool
		maxDependencyDepth int
		maxRetries         int
		dryRun             bool
		keepArtifacts      bool
		attended           bool
	)

	cmd := &cobra.Command{
		Use:   "registry-mirror-publish",
		Short: "Publish packages to the registry API",
		Long: `Full publishing pipeline for Pulumi Cloud. Performs git archaeology internally,
fetches artifacts, resolves dependencies, and uploads to the registry API.

Input: Package specs from stdin, one of:
  - JSON array: [{"source":"pulumi","publisher":"pulumi","name":"aws","version":"6.55.0"}]
  - Line-separated registry URLs: pulumi/pulumi/aws@6.55.0

Output: JSON lines to stdout (one per package)`,
		Example: `  # Direct pipeline from scope
  registry-mirror-scope from-usage --limit 10 | \
    registry-mirror-publish --registry-repo /path/to/registry

  # Single package with dry run
  echo "pulumi/pulumi/aws@6.55.0" | \
    registry-mirror-publish --registry-repo /path/to/registry --dry-run

  # Interactive mode
  registry-mirror-scope from-registry --package random | \
    registry-mirror-publish --registry-repo /path/to/registry --attended`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if registryRepo == "" {
				return fmt.Errorf("--registry-repo is required")
			}
			if token == "" && !dryRun {
				return fmt.Errorf("--token or PULUMI_ACCESS_TOKEN is required")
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
				if !confirmSpecs(specs, "publish") {
					fmt.Fprintln(os.Stderr, "Aborted")
					return nil
				}
			}

			var tempDir string
			if keepArtifacts {
				tempDir, err = os.MkdirTemp("", "registry-mirror-artifacts-*")
				if err != nil {
					return fmt.Errorf("failed to create temp dir: %w", err)
				}
				fmt.Fprintf(os.Stderr, "Keeping artifacts in: %s\n", tempDir)
			}

			publisher := registrymirror.NewPublisher(registrymirror.PublishConfig{
				RegistryRepo:       registryRepo,
				APIURL:             apiURL,
				Token:              token,
				GithubToken:        githubToken,
				NoResolveDeps:      noResolveDeps,
				MaxDependencyDepth: maxDependencyDepth,
				MaxRetries:         maxRetries,
				DryRun:             dryRun,
				KeepArtifacts:      keepArtifacts,
				TempDir:            tempDir,
			})

			enc := json.NewEncoder(os.Stdout)
			var published, skipped, failed int

			progress := func(current, total int, spec registrymirror.PackageSpec, result *registrymirror.PublishResult) {
				if result == nil {
					fmt.Fprintf(os.Stderr, "[%d/%d] Processing %s...\n", current, total, spec.String())
				} else {
					enc.Encode(result)
					switch result.Status {
					case "published", "dry_run":
						published++
					case "skipped":
						skipped++
					case "failed":
						failed++
					}
				}
			}

			_, err = publisher.PublishWithProgress(specs, progress)
			if err != nil {
				return err
			}

			fmt.Fprintf(os.Stderr, "\nDone. Published: %d, Skipped: %d, Failed: %d\n", published, skipped, failed)

			if failed > 0 {
				return fmt.Errorf("%d packages failed", failed)
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&registryRepo, "registry-repo", os.Getenv("REGISTRY_REPO"), "Path to local registry clone (required)")
	cmd.Flags().StringVar(&apiURL, "api-url", envOr("PULUMI_API_URL", "https://api.pulumi.com"), "Registry API URL")
	cmd.Flags().StringVar(&token, "token", os.Getenv("PULUMI_ACCESS_TOKEN"), "API token")
	cmd.Flags().StringVar(&githubToken, "github-token", os.Getenv("GITHUB_TOKEN"), "GitHub token for rate limits")
	cmd.Flags().BoolVar(&noResolveDeps, "no-resolve-deps", false, "Fail instead of auto-resolving dependencies")
	cmd.Flags().IntVar(&maxDependencyDepth, "max-dependency-depth", 5, "Max recursion depth for dependencies")
	cmd.Flags().IntVar(&maxRetries, "max-retries", 3, "Retries per package for transient errors")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Show what would be published without publishing")
	cmd.Flags().BoolVar(&keepArtifacts, "keep-artifacts", false, "Keep dug artifacts in temp dir (for debugging)")
	cmd.Flags().BoolVar(&attended, "attended", false, "Interactive mode: show packages and confirm before processing")

	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func confirmSpecs(specs []registrymirror.PackageSpec, action string) bool {
	fmt.Fprintf(os.Stderr, "\nPackages to %s (%d total):\n", action, len(specs))
	limit := 10
	for i, spec := range specs {
		if i >= limit {
			fmt.Fprintf(os.Stderr, "  ... and %d more\n", len(specs)-limit)
			break
		}
		fmt.Fprintf(os.Stderr, "  %s\n", spec.String())
	}
	fmt.Fprintf(os.Stderr, "\nProceed? [y/N]: ")

	reader := bufio.NewReader(os.Stdin)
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

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
