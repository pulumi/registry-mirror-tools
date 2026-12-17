package main

import (
	"fmt"
	"io"

	"github.com/pulumi/registry-mirror-tools/pkg/registrymirror"
)

type discoverer interface {
	ResolveSpec(spec registrymirror.PackageSpec) (registrymirror.PackageSpec, error)
	DiscoverWithProgress(opts registrymirror.DiscoverOptions, progress registrymirror.DiscoverProgressFunc) ([]registrymirror.PackageSpec, error)
	Close() error
}

type options struct {
	packages     string
	versionRange string
	minorCount   int
	majorCount   int
	format       string
}

type app struct {
	stdin      io.Reader
	stdinPiped bool
	stdout     io.Writer
	stderr     io.Writer
	colors     *registrymirror.ColorWriter
	open       func(registryRepo string) (discoverer, error)
}

func (a *app) run(registryRepo string, opts options) error {
	d, err := a.open(registryRepo)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()

	if a.stdinPiped && opts.packages != "" {
		return fmt.Errorf("cannot use both stdin input and --packages flag")
	}

	var specs []registrymirror.PackageSpec
	if a.stdinPiped {
		specs, err = a.resolveFromStdin(d)
	} else {
		specs, err = a.discoverPackages(d, opts)
	}
	if err != nil {
		return err
	}

	return registrymirror.WriteSpecs(a.stdout, specs, opts.format)
}

func (a *app) resolveFromStdin(d discoverer) ([]registrymirror.PackageSpec, error) {
	specs, err := registrymirror.ParseSpecsFromReader(a.stdin)
	if err != nil {
		return nil, fmt.Errorf("failed to parse stdin: %w", err)
	}

	resolved := make([]registrymirror.PackageSpec, 0, len(specs))
	for i, spec := range specs {
		_, _ = fmt.Fprintf(a.stderr, "%s Resolving %s...\n",
			a.colors.Colored(registrymirror.ColorCyan, fmt.Sprintf("[%d/%d]", i+1, len(specs))),
			spec.String())

		r, err := d.ResolveSpec(spec)
		if err != nil {
			_, _ = fmt.Fprintf(a.stderr, "  %s: %v\n", a.colors.Colored(registrymirror.ColorYellow, "warning"), err)
		}
		resolved = append(resolved, r)
	}

	return resolved, nil
}

func (a *app) discoverPackages(d discoverer, opts options) ([]registrymirror.PackageSpec, error) {
	progress := func(current, total int, pkgName string, specs []registrymirror.PackageSpec) {
		if specs == nil {
			return
		}
		_, _ = fmt.Fprintf(a.stderr, "%s %s: %d versions\n",
			a.colors.Colored(registrymirror.ColorCyan, fmt.Sprintf("[%d/%d]", current, total)),
			pkgName, len(specs))
	}

	return d.DiscoverWithProgress(registrymirror.DiscoverOptions{
		Packages:     registrymirror.SplitList(opts.packages),
		VersionRange: opts.versionRange,
		MinorCount:   opts.minorCount,
		MajorCount:   opts.majorCount,
	}, progress)
}
