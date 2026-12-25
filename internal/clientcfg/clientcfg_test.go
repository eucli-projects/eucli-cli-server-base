package clientcfg

import (
	"os"
	"path/filepath"
	"testing"

	"eucli-cli-server-base/internal/datadir"
	"eucli-cli-server-base/internal/exitcode"
	"eucli-cli-server-base/internal/identity"
)

func TestMultiServerModeForbidsDefaultServerAndDryRunZeroSideEffect(t *testing.T) {
	freshDir := filepath.Join(t.TempDir(), "brand-new-cli-dir")
	res, err := datadir.Resolve(datadir.CLISpec(), true, freshDir)
	if err != nil {
		t.Fatal(err)
	}
	st := NewStore(res)

	// Dry-run add on a brand-new dir must NOT create the directory or lock file on disk.
	ver0 := int64(0)
	dryCfg, err := st.UpsertServer("prod", "http://127.0.0.1:18470", "tok-12345678", &ver0, true)
	if err != nil {
		t.Fatalf("dry-run upsert failed: %v", err)
	}
	if dryCfg.Version != 1 {
		t.Fatalf("expected dry-run preview version 1, got %d", dryCfg.Version)
	}
	if _, statErr := os.Stat(freshDir); !os.IsNotExist(statErr) {
		t.Fatalf("dry-run must NOT create data dir or lock file on disk, statErr=%v", statErr)
	}

	// Real add with expected version 0.
	saved, err := st.UpsertServer("prod", "http://127.0.0.1:18470/", "tok-12345678", &ver0, false)
	if err != nil || saved.Version != 1 {
		t.Fatalf("real upsert failed: %+v err=%v", saved, err)
	}

	// Stale expected version must fail with Conflict (exit 6).
	if _, err := st.UpsertServer("staging", "http://127.0.0.1:18471", "tok-87654321", &ver0, false); exitcode.FromError(err).ExitCode != exitcode.Conflict {
		t.Fatalf("expected Conflict on stale version, got %v", err)
	}

	// Multi-server mode MUST fail fast when no --server is specified (even with only 1 server!).
	if _, err := saved.ResolveTarget(identity.ModeMultiServer, TargetInput{}); exitcode.FromError(err).Code != "TARGET_REQUIRED" {
		t.Fatalf("multi-server mode MUST reject missing --server (no default server), got %v", err)
	}

	// Mixing --server with --url must be rejected (prevents sending prod's key to another host).
	if _, err := saved.ResolveTarget(identity.ModeMultiServer, TargetInput{
		ServerSet: true, ServerName: "prod", URLSet: true, URL: "http://127.0.0.1:19999",
	}); exitcode.FromError(err).ExitCode != exitcode.InvalidArgument {
		t.Fatalf("mixing --server and --url must fail fast, got %v", err)
	}

	// Explicit empty --key must fail fast (no silent fallback).
	if _, err := saved.ResolveTarget(identity.ModeMultiServer, TargetInput{
		ServerSet: true, ServerName: "prod", KeySet: true, Key: "",
	}); exitcode.FromError(err).ExitCode != exitcode.InvalidArgument {
		t.Fatalf("explicit empty --key must fail fast, got %v", err)
	}

	// Explicit --server resolves cleanly with trailing slash normalized.
	target, err := saved.ResolveTarget(identity.ModeMultiServer, TargetInput{ServerSet: true, ServerName: "prod"})
	if err != nil {
		t.Fatalf("explicit server resolve failed: %v", err)
	}
	if target.URL != "http://127.0.0.1:18470" || target.Key != "tok-12345678" {
		t.Fatalf("unexpected target: %+v", target)
	}

	// One-shot --url and --key override works without touching stored config.
	override, err := saved.ResolveTarget(identity.ModeMultiServer, TargetInput{
		URLSet: true, URL: "http://127.0.0.1:19999", KeySet: true, Key: "oneshot-key",
	})
	if err != nil || override.URL != "http://127.0.0.1:19999" || override.Key != "oneshot-key" {
		t.Fatalf("one-shot override failed: %+v err=%v", override, err)
	}
}

func TestSingleServerModeConnectsDirectly(t *testing.T) {
	res, err := datadir.Resolve(datadir.CLISpec(), true, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st := NewStore(res)

	saved, err := st.SetSingle("http://127.0.0.1:18470", "single-secret-9999", nil, false)
	if err != nil {
		t.Fatalf("SetSingle failed: %v", err)
	}
	target, err := saved.ResolveTarget(identity.ModeSingleServer, TargetInput{})
	if err != nil {
		t.Fatalf("single-server resolve failed: %v", err)
	}
	if target.URL != "http://127.0.0.1:18470" || target.Key != "single-secret-9999" {
		t.Fatalf("unexpected single target: %+v", target)
	}
	if MaskKey("single-secret-9999") == "single-secret-9999" {
		t.Fatalf("MaskKey must never return plaintext key")
	}
}

func TestValidationRejectsBadNamesURLsKeysAndSchemaVersion(t *testing.T) {
	dir := t.TempDir()
	res, err := datadir.Resolve(datadir.CLISpec(), true, dir)
	if err != nil {
		t.Fatal(err)
	}
	st := NewStore(res)

	if _, err := st.UpsertServer(" prod ", "http://127.0.0.1:18470", "tok", nil, false); exitcode.FromError(err).ExitCode != exitcode.InvalidArgument {
		t.Fatalf("expected InvalidArgument for padded server name, got %v", err)
	}
	if _, err := st.UpsertServer("Bad Name!", "http://127.0.0.1:18470", "tok", nil, false); exitcode.FromError(err).ExitCode != exitcode.InvalidArgument {
		t.Fatalf("expected InvalidArgument for bad server name, got %v", err)
	}
	if _, err := st.UpsertServer("ok", "ftp://127.0.0.1:18470", "tok", nil, false); exitcode.FromError(err).ExitCode != exitcode.InvalidArgument {
		t.Fatalf("expected InvalidArgument for non-http URL, got %v", err)
	}
	if _, err := st.UpsertServer("ok", "http://127.0.0.1:18470?a=1", "tok", nil, false); exitcode.FromError(err).ExitCode != exitcode.InvalidArgument {
		t.Fatalf("expected InvalidArgument for query in URL, got %v", err)
	}
	if _, err := st.UpsertServer("ok", "http://user:pass@127.0.0.1:18470", "tok", nil, false); exitcode.FromError(err).ExitCode != exitcode.InvalidArgument {
		t.Fatalf("expected InvalidArgument for userinfo in URL, got %v", err)
	}
	if _, err := st.UpsertServer("ok", "http://127.0.0.1:18470", "line1\nline2", nil, false); exitcode.FromError(err).ExitCode != exitcode.InvalidArgument {
		t.Fatalf("expected InvalidArgument for newline in key, got %v", err)
	}

	// Unsupported schemaVersion on disk must fail fast.
	if err := os.WriteFile(st.Path(), []byte(`{"schemaVersion":99,"version":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Load(); exitcode.FromError(err).ExitCode != exitcode.ConfigInvalid {
		t.Fatalf("expected ConfigInvalid on unsupported schemaVersion, got %v", err)
	}
}
