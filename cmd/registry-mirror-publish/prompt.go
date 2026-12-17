package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pulumi/registry-mirror-tools/pkg/registrymirror"
	"golang.org/x/sys/unix"
)

type ttyPrompter struct {
	stderr  io.Writer
	colors  *registrymirror.ColorWriter
	openTTY func() (*os.File, error)
}

func (p *ttyPrompter) Review(specs []registrymirror.PackageSpec) ([]registrymirror.PackageSpec, error) {
	tty, err := p.openTTY()
	if err != nil {
		return nil, fmt.Errorf("cannot open /dev/tty for interactive mode: %w", err)
	}
	defer func() { _ = tty.Close() }()

	flushTTYInput(tty)

	return confirmWithReader(specs, bufio.NewReader(tty), p.stderr, p.colors)
}

func (p *ttyPrompter) ConfirmPublish() bool {
	tty, err := p.openTTY()
	if err != nil {
		return false
	}
	defer func() { _ = tty.Close() }()
	flushTTYInput(tty)

	return readYes(bufio.NewReader(tty))
}

func flushTTYInput(f *os.File) {
	_ = unix.IoctlSetInt(int(f.Fd()), unix.TCFLSH, unix.TCIFLUSH)
}

func readYes(reader *bufio.Reader) bool {
	response, err := reader.ReadString('\n')
	if err != nil {
		return false
	}
	response = strings.TrimSpace(strings.ToLower(response))
	return response == "y" || response == "yes"
}

func confirmWithReader(specs []registrymirror.PackageSpec, reader *bufio.Reader, w io.Writer, colors *registrymirror.ColorWriter) ([]registrymirror.PackageSpec, error) {
	_, _ = fmt.Fprintf(w, "\n%d package versions to review.\n[Y]es, [p]ackage (all versions), [s]kip, [a]ll remaining, [n]o/quit\n\n", len(specs))

	pkgVersionCounts := make(map[string]int)
	for _, spec := range specs {
		key := packageKey(spec)
		pkgVersionCounts[key]++
	}

	approvedPackages := make(map[string]bool)
	pkgVersionSeen := make(map[string]int)
	approveAll := false

	var approved []registrymirror.PackageSpec
	for i, spec := range specs {
		pkgKey := packageKey(spec)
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
		key := packageKey(spec)
		if key == pkgKey {
			count++
		}
	}
	return count
}
