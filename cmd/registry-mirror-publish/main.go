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

var colors = registrymirror.NewColorWriter(os.Stderr.Fd())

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
				fmt.Fprintln(os.Stderr, "No package versions to process")
				return nil
			}

			api := registrymirror.NewAPIClient(apiURL, token)
			cache := registrymirror.NewAPIPublishedVersionsCache(api)

			if attended {
				fmt.Fprintf(os.Stderr, "Checking which versions are already published...\n")
				var unpublished []registrymirror.PackageSpec
				for _, spec := range specs {
					published, err := cache.IsPublished(spec)
					if err != nil {
						return fmt.Errorf("failed to check published status for %s: %w", spec.String(), err)
					}
					if !published {
						unpublished = append(unpublished, spec)
					}
				}

				if len(unpublished) == 0 {
					fmt.Fprintf(os.Stderr, "All %d package versions are already published\n", len(specs))
					return nil
				}

				skippedCount := len(specs) - len(unpublished)
				if skippedCount > 0 {
					fmt.Fprintf(os.Stderr, "Skipping %d already-published versions\n", skippedCount)
				}

				specs = unpublished

				if !confirmSpecs(specs) {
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
				RegistryRepo:           registryRepo,
				APIURL:                 apiURL,
				Token:                  token,
				GithubToken:            githubToken,
				NoResolveDeps:          noResolveDeps,
				MaxDependencyDepth:     maxDependencyDepth,
				MaxRetries:             maxRetries,
				DryRun:                 dryRun,
				KeepArtifacts:          keepArtifacts,
				TempDir:                tempDir,
				PublishedVersionsCache: cache,
			})

			var published, skipped, failed int

			progress := func(current, total int, spec registrymirror.PackageSpec, result *registrymirror.PublishResult) {
				if result == nil {
					fmt.Fprintf(os.Stderr, "%s Processing %s...\n", colors.Colored(registrymirror.ColorCyan, fmt.Sprintf("[%d/%d]", current, total)), spec.String())
				} else {
					jsonBytes, _ := json.Marshal(result)
					fmt.Println(colors.Colored(registrymirror.ColorGray, string(jsonBytes)))

					var statusMsg string
					switch result.Status {
					case "published":
						published++
						statusMsg = colors.Colored(registrymirror.ColorGreen, "Published")
					case "dry_run":
						published++
						statusMsg = colors.Colored(registrymirror.ColorGreen, "Dry run: would publish")
					case "skipped":
						skipped++
						statusMsg = colors.Colored(registrymirror.ColorYellow, "Skipped: "+result.Reason)
					case "failed":
						failed++
						statusMsg = colors.Colored(registrymirror.ColorRed, "Failed: "+result.Reason)
					}
					fmt.Fprintf(os.Stderr, "  %s\n", statusMsg)
				}
			}

			_, err = publisher.PublishWithProgress(specs, progress)
			if err != nil {
				return err
			}

			fmt.Fprintf(os.Stderr, "\nDone. %s, %s, %s\n",
				colors.Colored(registrymirror.ColorGreen, fmt.Sprintf("Published: %d", published)),
				colors.Colored(registrymirror.ColorYellow, fmt.Sprintf("Skipped: %d", skipped)),
				colors.Colored(registrymirror.ColorRed, fmt.Sprintf("Failed: %d", failed)))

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

	cmd.SilenceUsage = true
	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func confirmSpecs(specs []registrymirror.PackageSpec) bool {
	fmt.Fprintf(os.Stderr, "\nPackage versions to publish (%d):\n", len(specs))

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
	defer tty.Close()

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

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
