package ioinput

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"eucli-cli-server-base/internal/exitcode"
)

func TestSessionInputChannels(t *testing.T) {
	sess := NewSession(strings.NewReader("secret<&|>^$line1\nline2"))
	val, set, err := sess.ReadTextOption(false, "", true, "-", "key")
	if err != nil || !set || val != "secret<&|>^$line1\nline2" {
		t.Fatalf("stdin read failed: val=%q set=%v err=%v", val, set, err)
	}

	// Re-consuming stdin in the same session must fail fast.
	if _, _, err := sess.ReadTextOption(false, "", true, "-", "note"); exitcode.FromError(err).ExitCode != exitcode.InvalidArgument {
		t.Fatalf("expected InvalidArgument on duplicate stdin read, got %v", err)
	}

	// Mutually exclusive direct + file flag must fail fast.
	if _, _, err := NewSession(nil).ReadTextOption(true, "a", true, "b.txt", "note"); exitcode.FromError(err).ExitCode != exitcode.InvalidArgument {
		t.Fatalf("expected InvalidArgument on mutually exclusive flags, got %v", err)
	}

	// Reading from real file succeeds.
	f := filepath.Join(t.TempDir(), "payload.txt")
	if err := os.WriteFile(f, []byte("from-file"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, set, err := NewSession(nil).ReadTextOption(false, "", true, f, "note")
	if err != nil || !set || got != "from-file" {
		t.Fatalf("file read failed: got=%q set=%v err=%v", got, set, err)
	}
}
