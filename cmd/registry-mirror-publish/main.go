package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/pulumi/registry-mirror-tools/pkg/registrymirror"
	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
)

func init() {
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-c
		fmt.Fprintln(os.Stderr, "\nInterrupted. You can safely re-run this command to continue where you left off.")
		os.Exit(130)
	}()
	unix.Umask(0022)
}

func newRootCmd(newApp func() *app) *cobra.Command {
	var opts options

	cmd := &cobra.Command{
		Use:   "registry-mirror-publish <registry-repo>",
		Short: "Publish packages to the registry API",
		Long: `Publish packages to the registry API.

Input: NDJSON from discover (one JSON object per line):
  {"source":"pulumi","publisher":"pulumi","name":"aws","version":"6.55.0","schema_url":"...","docs_url":"..."}

The input MUST include schema_url and docs_url. Use registry-mirror-discover to generate this.

Output: JSON lines to stdout (one per package)`,
		Example: `  # Pipeline from discover
  registry-mirror-discover /path/to/registry --packages aws,random --minor-count 1 | \
    registry-mirror-publish /path/to/registry

  # Single package with dry run
  registry-mirror-discover /path/to/registry --packages aws --minor-count 1 | \
    registry-mirror-publish /path/to/registry --dry-run

  # Interactive mode
  registry-mirror-discover /path/to/registry --packages random --minor-count 1 | \
    registry-mirror-publish /path/to/registry --attended`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return newApp().run(args[0], opts)
		},
	}

	cmd.Flags().BoolVar(&opts.noResolveDeps, "no-resolve-deps", false, "Fail instead of auto-resolving dependencies")
	cmd.Flags().IntVar(&opts.maxDependencyDepth, "max-dependency-depth", 5, "Max recursion depth for dependencies")
	cmd.Flags().IntVar(&opts.maxRetries, "max-retries", 3, "Retries per package for transient errors")
	cmd.Flags().IntVar(&opts.concurrency, "concurrency", 4, "Number of parallel workers for publishing")
	cmd.Flags().BoolVar(&opts.dryRun, "dry-run", false, "Show what would be published without publishing")
	cmd.Flags().BoolVar(&opts.attended, "attended", false, "Interactive mode: confirm each version ([Y]es, [p]ackage, [a]ll, [n]o)")

	cmd.SilenceUsage = true
	return cmd
}

func main() {
	if err := newRootCmd(productionApp).Execute(); err != nil {
		os.Exit(1)
	}
}

func productionApp() *app {
	colors := registrymirror.NewColorWriter(os.Stderr.Fd())
	return &app{
		env: environment{
			apiURL:      os.Getenv("PULUMI_API_URL"),
			token:       os.Getenv("PULUMI_ACCESS_TOKEN"),
			githubToken: os.Getenv("GITHUB_TOKEN"),
			consoleOrg:  os.Getenv("CONSOLE_ORG"),
		},
		stdin:  os.Stdin,
		stdout: os.Stdout,
		stderr: os.Stderr,
		colors: colors,
		newCache: func(apiURL, token string) versionCache {
			return registrymirror.NewAPIPublishedVersionsCache(registrymirror.NewAPIClient(apiURL, token))
		},
		newPublisher: func(cfg registrymirror.PublishConfig) (publisher, error) {
			publishers, err := registrymirror.LoadPublisherMapping(cfg.RegistryRepoPath)
			if err != nil {
				return nil, fmt.Errorf("failed to load publisher mapping: %w", err)
			}
			cfg.PublisherMapping = publishers
			return registrymirror.NewPublisher(cfg), nil
		},
		prompter: &ttyPrompter{stderr: os.Stderr, colors: colors, openTTY: openControllingTerminal},
	}
}

func openControllingTerminal() (*os.File, error) {
	return os.Open("/dev/tty")
}
