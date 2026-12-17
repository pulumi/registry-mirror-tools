package registrymirror

import "testing"

func TestColorWriter_DisabledWhenNotATerminal(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("CI", "")

	w := NewColorWriter(^uintptr(0))

	if w.Enabled() {
		t.Error("Enabled() = true for an invalid file descriptor")
	}
	if got := w.Colored(ColorRed, "x"); got != "x" {
		t.Errorf("Colored() = %q, want plain text when disabled", got)
	}
}

func TestColorWriter_ColoredWhenEnabled(t *testing.T) {
	w := &ColorWriter{enabled: true}

	if got, want := w.Colored(ColorGreen, "ok"), ColorGreen+"ok"+ColorReset; got != want {
		t.Errorf("Colored() = %q, want %q", got, want)
	}
}

func TestPlainColorWriter(t *testing.T) {
	w := NewPlainColorWriter()

	if w.Enabled() || w.Colored(ColorRed, "x") != "x" {
		t.Error("plain writer must not add colors")
	}
}
