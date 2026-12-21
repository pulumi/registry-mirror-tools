package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/pulumi/registry-mirror-tools/pkg/registrymirror"
)

type versionCache interface {
	IsPublished(spec registrymirror.PackageSpec) (bool, error)
	CacheStats() (packages int, versions int)
}

type publisher interface {
	PublishWithProgress(specs []registrymirror.PackageSpec, progress registrymirror.ProgressFunc) ([]registrymirror.PublishResult, error)
}

type prompter interface {
	Review(specs []registrymirror.PackageSpec) ([]registrymirror.PackageSpec, error)
	ConfirmPublish() bool
}

type environment struct {
	apiURL      string
	token       string
	githubToken string
	consoleOrg  string
}

type options struct {
	noResolveDeps      bool
	maxDependencyDepth int
	maxRetries         int
	concurrency        int
	dryRun             bool
	attended           bool
}

type app struct {
	env          environment
	stdin        io.Reader
	stdout       io.Writer
	stderr       io.Writer
	colors       *registrymirror.ColorWriter
	newCache     func(apiURL, token string) versionCache
	newPublisher func(cfg registrymirror.PublishConfig) (publisher, error)
	prompter     prompter
}

func packageKey(spec registrymirror.PackageSpec) string {
	return fmt.Sprintf("%s/%s/%s", spec.Source, spec.Publisher, spec.Name)
}

func (a *app) run(registryRepo string, opts options) error {
	if a.env.apiURL == "" {
		return fmt.Errorf("PULUMI_API_URL is required (no default to prevent accidental production publishes)")
	}
	apiURL, err := checkAPIURL(a.env.apiURL)
	if err != nil {
		return err
	}
	a.env.apiURL = apiURL
	if a.env.token == "" && !opts.dryRun {
		return fmt.Errorf("PULUMI_ACCESS_TOKEN is required (or use --dry-run)")
	}

	specs, err := registrymirror.ParseSpecsFromReader(a.stdin)
	if err != nil {
		return fmt.Errorf("failed to read input: %w", err)
	}

	if len(specs) == 0 {
		_, _ = fmt.Fprintln(a.stderr, "No package versions to process")
		return nil
	}

	cache := a.newCache(a.env.apiURL, a.env.token)

	if opts.attended {
		approved, err := a.selectAttended(specs, cache)
		if err != nil {
			return err
		}
		if approved == nil {
			return nil
		}
		specs = approved
	}

	p, err := a.newPublisher(registrymirror.PublishConfig{
		APIURL:                 a.env.apiURL,
		Token:                  a.env.token,
		GithubToken:            a.env.githubToken,
		RegistryRepoPath:       registryRepo,
		NoResolveDeps:          opts.noResolveDeps,
		MaxDependencyDepth:     opts.maxDependencyDepth,
		MaxRetries:             opts.maxRetries,
		Concurrency:            opts.concurrency,
		DryRun:                 opts.dryRun,
		ConsoleOrg:             a.env.consoleOrg,
		Log:                    a.stderr,
		PublishedVersionsCache: cache,
	})
	if err != nil {
		return err
	}

	tally := &tally{}
	if _, err := p.PublishWithProgress(specs, a.progressReporter(tally)); err != nil {
		return err
	}

	_, _ = fmt.Fprintf(a.stderr, "\nDone. %s, %s, %s\n",
		a.colors.Colored(registrymirror.ColorGreen, fmt.Sprintf("Published: %d", tally.published)),
		a.colors.Colored(registrymirror.ColorYellow, fmt.Sprintf("Skipped: %d", tally.skipped)),
		a.colors.Colored(registrymirror.ColorRed, fmt.Sprintf("Failed: %d", tally.failed)))

	if tally.failed > 0 {
		return fmt.Errorf("%d packages failed", tally.failed)
	}

	return nil
}

func (a *app) selectAttended(specs []registrymirror.PackageSpec, cache versionCache) ([]registrymirror.PackageSpec, error) {
	unpublished, err := a.filterUnpublished(specs, cache)
	if err != nil {
		return nil, err
	}

	pkgsCached, versCached := cache.CacheStats()
	_, _ = fmt.Fprintf(a.stderr, "Cache: %d packages, %d versions total\n", pkgsCached, versCached)

	if len(unpublished) == 0 {
		_, _ = fmt.Fprintf(a.stderr, "All %d package versions are already published\n", len(specs))
		return nil, nil
	}

	if skipped := len(specs) - len(unpublished); skipped > 0 {
		_, _ = fmt.Fprintf(a.stderr, "Skipping %d already-published versions\n", skipped)
	}

	approved, err := a.prompter.Review(unpublished)
	if err != nil {
		return nil, err
	}
	if approved == nil {
		return nil, nil
	}
	if len(approved) == 0 {
		_, _ = fmt.Fprintln(a.stderr, "No versions selected")
		return nil, nil
	}

	_, _ = fmt.Fprintf(a.stderr, "\n%s Publish %d versions? [y/N]: ",
		a.colors.Colored(registrymirror.ColorCyan, "Ready."),
		len(approved))
	if !a.prompter.ConfirmPublish() {
		_, _ = fmt.Fprintln(a.stderr, "Cancelled")
		return nil, nil
	}

	return approved, nil
}

func (a *app) filterUnpublished(specs []registrymirror.PackageSpec, cache versionCache) ([]registrymirror.PackageSpec, error) {
	_, _ = fmt.Fprintf(a.stderr, "Checking which package versions are already published...\n")

	totalPackages := make(map[string]bool)
	for _, spec := range specs {
		totalPackages[packageKey(spec)] = true
	}

	var unpublished []registrymirror.PackageSpec
	checked := make(map[string]bool)
	for _, spec := range specs {
		key := packageKey(spec)
		if !checked[key] {
			checked[key] = true
			_, _ = fmt.Fprintf(a.stderr, "%s Checking %s...\n",
				a.colors.Colored(registrymirror.ColorCyan, fmt.Sprintf("[%d/%d]", len(checked), len(totalPackages))),
				spec.Name)
		}
		published, err := cache.IsPublished(spec)
		if err != nil {
			_, _ = fmt.Fprintln(a.stderr)
			return nil, fmt.Errorf("failed to check published status for %s: %w", spec.String(), err)
		}
		if !published {
			unpublished = append(unpublished, spec)
		}
	}
	_, _ = fmt.Fprintln(a.stderr)

	return unpublished, nil
}

type tally struct {
	published int
	skipped   int
	failed    int
}

func (a *app) progressReporter(t *tally) registrymirror.ProgressFunc {
	return func(current, total int, spec registrymirror.PackageSpec, result *registrymirror.PublishResult) {
		if result == nil {
			_, _ = fmt.Fprintf(a.stderr, "%s Starting %s...\n\n",
				a.colors.Colored(registrymirror.ColorCyan, fmt.Sprintf("[%d/%d]", current, total)), spec.String())
			return
		}

		_, _ = fmt.Fprintf(a.stderr, "Done: %s\n", spec.String())
		jsonBytes, _ := json.Marshal(result)
		_, _ = fmt.Fprintln(a.stdout, a.colors.Colored(registrymirror.ColorGray, "[output] "+string(jsonBytes)))

		if result.RegistryYAML != "" {
			_, _ = fmt.Fprintf(a.stderr, "%s\n", a.colors.Colored(registrymirror.ColorGray, "[yaml] "+result.RegistryYAML))
		}

		var statusMsg string
		switch result.Status {
		case "published":
			t.published++
			url := strings.Replace(result.ConsoleURL, "$ORG", a.colors.Colored(registrymirror.ColorYellow, "$ORG"), 1)
			statusMsg = a.colors.Colored(registrymirror.ColorGreen, "Published: ") + url
		case "dry_run":
			t.published++
			statusMsg = a.colors.Colored(registrymirror.ColorGreen, "Dry run: would publish")
		case "skipped":
			t.skipped++
			statusMsg = a.colors.Colored(registrymirror.ColorYellow, "Skipped: "+result.Reason)
		case "failed":
			t.failed++
			statusMsg = a.colors.Colored(registrymirror.ColorRed, "Failed: "+result.Reason)
		}
		_, _ = fmt.Fprintf(a.stderr, "%s\n\n", statusMsg)
	}
}

// checkAPIURL refuses an API URL that would send the access token in cleartext to another machine.
func checkAPIURL(raw string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return "", fmt.Errorf("PULUMI_API_URL must be an absolute http(s) URL, got %q", raw)
	}
	if parsed.Scheme == "http" {
		switch parsed.Hostname() {
		case "localhost", "127.0.0.1", "::1":
		default:
			return "", fmt.Errorf("PULUMI_API_URL must use https unless it points at localhost, got %q", raw)
		}
	}
	return strings.TrimRight(raw, "/"), nil
}
