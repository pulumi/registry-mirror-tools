package registrymirror

import (
	"os"

	"golang.org/x/term"
)

const (
	ColorReset  = "\033[0m"
	ColorRed    = "\033[31m"
	ColorGreen  = "\033[32m"
	ColorYellow = "\033[33m"
	ColorCyan   = "\033[36m"
	ColorGray   = "\033[90m"
)

type ColorWriter struct {
	enabled bool
}

func NewColorWriter(fd uintptr) *ColorWriter {
	enabled := os.Getenv("NO_COLOR") == "" && os.Getenv("CI") == "" && term.IsTerminal(int(fd))
	return &ColorWriter{enabled: enabled}
}

func NewPlainColorWriter() *ColorWriter {
	return &ColorWriter{}
}

func (c *ColorWriter) Colored(color, s string) string {
	if !c.enabled {
		return s
	}
	return color + s + ColorReset
}

func (c *ColorWriter) Enabled() bool {
	return c.enabled
}
