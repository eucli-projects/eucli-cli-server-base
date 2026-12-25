package datadir

import (
	"os"
	"path/filepath"
	"testing"

	"eucli-cli-server-base/internal/exitcode"
)

func TestResolvePrecedenceAndFailFast(t *testing.T) {
	spec := ServerSpec()
	envDir := filepath.Join(t.TempDir(), "env-dir")
	flagDir := filepath.Join(t.TempDir(), "flag-dir")

	t.Setenv(spec.EnvVar, envDir)
	got, err := Resolve(spec, true, flagDir)
	if err != nil {
		t.Fatalf("flag precedence failed: %v", err)
	}
	if got.Path != flagDir || got.Source != SourceFlag || !got.IsOverride {
		t.Fatalf("unexpected flag resolution: %+v", got)
	}

	got, err = Resolve(spec, false, "")
	if err != nil {
		t.Fatalf("env precedence failed: %v", err)
	}
	if got.Path != envDir || got.Source != SourceEnv || !got.IsOverride {
		t.Fatalf("unexpected env resolution: %+v", got)
	}

	// Explicit empty env must fail fast (exit 3), never fall back.
	t.Setenv(spec.EnvVar, "")
	if _, err := Resolve(spec, false, ""); exitcode.FromError(err).ExitCode != exitcode.ConfigInvalid {
		t.Fatalf("expected ConfigInvalid for empty env, got %v", err)
	}

	// Explicit empty flag must fail fast (exit 3).
	if _, err := Resolve(spec, true, "   "); exitcode.FromError(err).ExitCode != exitcode.ConfigInvalid {
		t.Fatalf("expected ConfigInvalid for empty flag, got %v", err)
	}

	// File path instead of dir must fail fast.
	fileTarget := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(fileTarget, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(spec, true, fileTarget); exitcode.FromError(err).ExitCode != exitcode.ConfigInvalid {
		t.Fatalf("expected ConfigInvalid for file path, got %v", err)
	}
}

func TestAcquireInstanceLockAndAtomicWrite(t *testing.T) {
	dir := t.TempDir()
	res, err := Resolve(ServerSpec(), true, dir)
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := res.AcquireInstanceLock()
	if err != nil {
		t.Fatalf("first AcquireInstanceLock failed: %v", err)
	}

	// Second acquisition on the same data dir must fail fast with LOCK_CONFLICT.
	if _, err := res.AcquireInstanceLock(); exitcode.FromError(err).ExitCode != exitcode.Conflict {
		t.Fatalf("expected Conflict on duplicate instance lock, got %v", err)
	}

	if err := unlock(); err != nil {
		t.Fatalf("unlock failed: %v", err)
	}
	// Re-acquire after unlock must succeed.
	unlock2, err := res.AcquireInstanceLock()
	if err != nil {
		t.Fatalf("re-acquire after unlock failed: %v", err)
	}
	_ = unlock2()

	if err := res.AtomicWrite("sample.json", []byte(`{"ok":true}`), 0o600); err != nil {
		t.Fatalf("AtomicWrite failed: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "sample.json"))
	if err != nil || string(raw) != `{"ok":true}` {
		t.Fatalf("unexpected written content: %q err=%v", string(raw), err)
	}
}
