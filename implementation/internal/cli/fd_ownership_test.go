package cli

import (
	"io"
	"os"
	"runtime"
	"testing"
)

func TestReadSecretDoesNotTakeOwnershipOfCallerFD(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := io.WriteString(w, "borrowed-secret\n"); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	value, err := readSecret(io.Discard, "test", "", int(r.Fd()), false, true)
	if err != nil || value != "borrowed-secret" {
		t.Fatalf("readSecret value=%q err=%v", value, err)
	}
	// Force GC so an os.NewFile finalizer would run if one had been installed;
	// the caller's descriptor must remain open and valid.
	runtime.GC()
	runtime.GC()
	if _, err := r.Stat(); err != nil {
		t.Fatalf("caller fd was closed by CLI wrapper: %v", err)
	}
}
