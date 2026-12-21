package main

import (
	"fmt"
	"io"

	"github.com/pulumi/registry-mirror-tools/pkg/registrymirror"
)

type prober interface {
	ProbeSpecs(specs []registrymirror.PackageSpec, progress func(current, total int)) ([]registrymirror.PackageSpec, error)
}

type options struct {
	concurrency int
	format      string
}

type app struct {
	stdin      io.Reader
	stdinPiped bool
	stdout     io.Writer
	stderr     io.Writer
	colors     *registrymirror.ColorWriter
	newProber  func(concurrency int) prober
}

func (a *app) run(opts options) error {
	if !a.stdinPiped {
		return fmt.Errorf("no input: provide package specs via stdin")
	}

	specs, err := registrymirror.ParseSpecsFromReader(a.stdin)
	if err != nil {
		return fmt.Errorf("failed to parse stdin: %w", err)
	}

	if len(specs) == 0 {
		return nil
	}

	progress := func(current, total int) {
		_, _ = fmt.Fprintf(a.stderr, "%s Probing %s...\n",
			a.colors.Colored(registrymirror.ColorCyan, fmt.Sprintf("[%d/%d]", current, total)),
			specs[current-1].String())
	}

	results, err := a.newProber(opts.concurrency).ProbeSpecs(specs, progress)
	if err != nil {
		return err
	}

	var found []registrymirror.PackageSpec
	for _, spec := range results {
		if spec.SchemaURL == "" {
			_, _ = fmt.Fprintf(a.stderr, "%s: schema not found, skipping\n",
				a.colors.Colored(registrymirror.ColorYellow, spec.String()))
			continue
		}
		found = append(found, spec)
	}

	return registrymirror.WriteSpecs(a.stdout, found, opts.format)
}
