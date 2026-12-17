package registrymirror

import (
	"os"
	"testing"
)

func TestIsPiped(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close(); _ = writer.Close() }()
	if !IsPiped(reader) {
		t.Error("IsPiped(pipe) = false, want true")
	}

	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = devNull.Close() }()
	if IsPiped(devNull) {
		t.Error("IsPiped(character device) = true, want false")
	}

	closed, _ := os.Open(os.DevNull)
	_ = closed.Close()
	if IsPiped(closed) {
		t.Error("IsPiped(closed file) = true, want false")
	}
}
