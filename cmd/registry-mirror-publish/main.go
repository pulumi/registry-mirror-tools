package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/pulumi/registry-mirror-tools/pkg/registrymirror"
	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
)

var colors = registrymirror.NewColorWriter(os.Stderr.Fd())

func init() {
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-c
		fmt.Fprintln(os.Stderr, "\nInterrupted. You can safely re-run this command to continue where you left off.")
		os.Exit(130)
	}()
}

func main() {
	var (
		apiURL             string
		token              string
		githubToken        string
		noResolveDeps      bool
		maxDependencyDepth int
		maxRetries         int
		concurrency        int
		dryRun             bool
		attended           bool
	)

	cmd := &cobra.Command{
		Use:   "registry-mirror-publish",
		Short: "Publish packages to the registry API",
		Long: `Publish packages to the registry API.

Input: NDJSON from discover (one JSON object per line):
  {"source":"pulumi","publisher":"pulumi","name":"aws","version":"6.55.0","schema_url":"...","docs_url":"..."}

The input MUST include schema_url and docs_url. Use registry-mirror-discover to generate this.

Output: JSON lines to stdout (one per package)`,
		Example: `  # Pipeline from discover
  registry-mirror-discover --packages aws,random --minor-count 1 | \
    registry-mirror-publish

  # Single package with dry run
  registry-mirror-discover --packages aws --minor-count 1 | \
    registry-mirror-publish --dry-run

  # Interactive mode
  registry-mirror-discover --packages random --minor-count 1 | \
    registry-mirror-publish --attended`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if apiURL == "" {
				return fmt.Errorf("--api-url or PULUMI_API_URL is required (no default to prevent accidental production publishes)")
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
				fmt.Fprintf(os.Stderr, "Checking which package versions are already published...\n")

				uniquePackages := make(map[string]bool)
				for _, spec := range specs {
					uniquePackages[fmt.Sprintf("%s/%s/%s", spec.Source, spec.Publisher, spec.Name)] = true
				}
				totalPackages := len(uniquePackages)

				var unpublished []registrymirror.PackageSpec
				checkedPackages := make(map[string]bool)
				pkgCount := 0
				for _, spec := range specs {
					pkgKey := fmt.Sprintf("%s/%s/%s", spec.Source, spec.Publisher, spec.Name)
					if !checkedPackages[pkgKey] {
						checkedPackages[pkgKey] = true
						pkgCount++
						fmt.Fprintf(os.Stderr, "%s Checking %s...\n",
							colors.Colored(registrymirror.ColorCyan, fmt.Sprintf("[%d/%d]", pkgCount, totalPackages)),
							spec.Name)
					}
					published, err := cache.IsPublished(spec)
					if err != nil {
						fmt.Fprintln(os.Stderr)
						return fmt.Errorf("failed to check published status for %s: %w", spec.String(), err)
					}
					if !published {
						unpublished = append(unpublished, spec)
					}
				}
				fmt.Fprintln(os.Stderr)

				pkgsCached, versCached := cache.CacheStats()
				fmt.Fprintf(os.Stderr, "Cache: %d packages, %d versions total\n", pkgsCached, versCached)

				if len(unpublished) == 0 {
					fmt.Fprintf(os.Stderr, "All %d package versions are already published\n", len(specs))
					return nil
				}

				skippedCount := len(specs) - len(unpublished)
				if skippedCount > 0 {
					fmt.Fprintf(os.Stderr, "Skipping %d already-published versions\n", skippedCount)
				}

				specs = unpublished

				approved, err := confirmInteractive(specs)
				if err != nil {
					return err
				}
				if approved == nil {
					return nil
				}
				if len(approved) == 0 {
					fmt.Fprintln(os.Stderr, "No versions selected")
					return nil
				}

				fmt.Fprintf(os.Stderr, "\n%s Publish %d versions? [y/N]: ",
					colors.Colored(registrymirror.ColorCyan, "Ready."),
					len(approved))
				if !confirmFromTTY() {
					fmt.Fprintln(os.Stderr, "Cancelled")
					return nil
				}

				specs = approved
			}

			publisher := registrymirror.NewPublisher(registrymirror.PublishConfig{
				APIURL:                 apiURL,
				Token:                  token,
				GithubToken:            githubToken,
				NoResolveDeps:          noResolveDeps,
				MaxDependencyDepth:     maxDependencyDepth,
				MaxRetries:             maxRetries,
				Concurrency:            concurrency,
				DryRun:                 dryRun,
				PublishedVersionsCache: cache,
			})

			var published, skipped, failed int

			progress := func(current, total int, spec registrymirror.PackageSpec, result *registrymirror.PublishResult) {
				if result == nil {
					fmt.Fprintf(os.Stderr, "%s Starting %s...\n\n", colors.Colored(registrymirror.ColorCyan, fmt.Sprintf("[%d/%d]", current, total)), spec.String())
				} else {
					fmt.Fprintf(os.Stderr, "Done: %s\n", spec.String())
					jsonBytes, _ := json.Marshal(result)
					fmt.Println(colors.Colored(registrymirror.ColorGray, "[output] "+string(jsonBytes)))

					if result.RegistryYAML != "" {
						fmt.Fprintf(os.Stderr, "%s\n", colors.Colored(registrymirror.ColorGray, "[yaml] "+result.RegistryYAML))
					}

					var statusMsg string
					switch result.Status {
					case "published":
						published++
						url := strings.Replace(result.ConsoleURL, "$ORG", colors.Colored(registrymirror.ColorYellow, "$ORG"), 1)
						statusMsg = colors.Colored(registrymirror.ColorGreen, "Published: ") + url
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
					fmt.Fprintf(os.Stderr, "%s\n\n", statusMsg)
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

	cmd.Flags().StringVar(&apiURL, "api-url", os.Getenv("PULUMI_API_URL"), "Registry API URL (required)")
	cmd.Flags().StringVar(&token, "token", os.Getenv("PULUMI_ACCESS_TOKEN"), "API token")
	cmd.Flags().StringVar(&githubToken, "github-token", os.Getenv("GITHUB_TOKEN"), "GitHub token for rate limits")
	cmd.Flags().BoolVar(&noResolveDeps, "no-resolve-deps", false, "Fail instead of auto-resolving dependencies")
	cmd.Flags().IntVar(&maxDependencyDepth, "max-dependency-depth", 5, "Max recursion depth for dependencies")
	cmd.Flags().IntVar(&maxRetries, "max-retries", 3, "Retries per package for transient errors")
	cmd.Flags().IntVar(&concurrency, "concurrency", 4, "Number of parallel workers for publishing")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Show what would be published without publishing")
	cmd.Flags().BoolVar(&attended, "attended", false, "Interactive mode: confirm each version ([Y]es, [p]ackage, [a]ll, [n]o)")

	cmd.SilenceUsage = true
	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func confirmInteractive(specs []registrymirror.PackageSpec) ([]registrymirror.PackageSpec, error) {
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return nil, fmt.Errorf("cannot open /dev/tty for interactive mode: %w", err)
	}
	defer func() { _ = tty.Close() }()

	flushTTYInput(tty)

	return confirmWithReader(specs, bufio.NewReader(tty), os.Stderr)
}

func confirmWithReader(specs []registrymirror.PackageSpec, reader *bufio.Reader, w io.Writer) ([]registrymirror.PackageSpec, error) {
	_, _ = fmt.Fprintf(w, "\n%d package versions to review.\n[Y]es, [p]ackage (all versions), [s]kip, [a]ll remaining, [n]o/quit\n\n", len(specs))

	pkgVersionCounts := make(map[string]int)
	for _, spec := range specs {
		key := fmt.Sprintf("%s/%s/%s", spec.Source, spec.Publisher, spec.Name)
		pkgVersionCounts[key]++
	}

	approvedPackages := make(map[string]bool)
	pkgVersionSeen := make(map[string]int)
	approveAll := false

	var approved []registrymirror.PackageSpec
	for i, spec := range specs {
		pkgKey := fmt.Sprintf("%s/%s/%s", spec.Source, spec.Publisher, spec.Name)
		pkgVersionSeen[pkgKey]++

		if approveAll || approvedPackages[pkgKey] {
			approved = append(approved, spec)
			continue
		}

		versionInfo := ""
		if total := pkgVersionCounts[pkgKey]; total > 1 {
			versionInfo = colors.Colored(registrymirror.ColorGray, fmt.Sprintf(" (%d of %d)", pkgVersionSeen[pkgKey], total))
		}

		for {
			_, _ = fmt.Fprintf(w, "%s %s%s %s: ",
				colors.Colored(registrymirror.ColorCyan, fmt.Sprintf("[%d/%d]", i+1, len(specs))),
				spec.String(),
				versionInfo,
				colors.Colored(registrymirror.ColorGray, "[Y/p/s/a/n]"))

			response, err := reader.ReadString('\n')
			if err != nil {
				return nil, err
			}
			response = strings.TrimSpace(strings.ToLower(response))

			switch response {
			case "", "y":
				_, _ = fmt.Fprintln(w, colors.Colored(registrymirror.ColorGreen, "added"))
				approved = append(approved, spec)
			case "p":
				approvedPackages[pkgKey] = true
				approved = append(approved, spec)
				remaining := countRemaining(specs[i+1:], pkgKey)
				_, _ = fmt.Fprintf(w, "%s (+%d more versions)\n", colors.Colored(registrymirror.ColorGreen, "added"), remaining)
			case "s":
				_, _ = fmt.Fprintln(w, colors.Colored(registrymirror.ColorYellow, "skip"))
			case "a":
				approveAll = true
				approved = append(approved, spec)
				_, _ = fmt.Fprintf(w, "%s (+%d remaining)\n", colors.Colored(registrymirror.ColorGreen, "added"), len(specs)-i-1)
			case "n", "q":
				_, _ = fmt.Fprintln(w, colors.Colored(registrymirror.ColorYellow, "quit"))
				return nil, nil
			default:
				_, _ = fmt.Fprintf(w, "unknown %q, try again\n", response)
				continue
			}
			break
		}
	}

	return approved, nil
}

func countRemaining(specs []registrymirror.PackageSpec, pkgKey string) int {
	count := 0
	for _, spec := range specs {
		key := fmt.Sprintf("%s/%s/%s", spec.Source, spec.Publisher, spec.Name)
		if key == pkgKey {
			count++
		}
	}
	return count
}

func readSpecs() ([]registrymirror.PackageSpec, error) {
	return registrymirror.ParseSpecsFromReader(os.Stdin)
}

func flushTTYInput(f *os.File) {
	_ = unix.IoctlSetInt(int(f.Fd()), unix.TCFLSH, unix.TCIFLUSH)
}

func confirmFromTTY() bool {
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return false
	}
	defer func() { _ = tty.Close() }()
	flushTTYInput(tty)

	reader := bufio.NewReader(tty)
	response, err := reader.ReadString('\n')
	if err != nil {
		return false
	}
	response = strings.TrimSpace(strings.ToLower(response))
	return response == "y" || response == "yes"
}
