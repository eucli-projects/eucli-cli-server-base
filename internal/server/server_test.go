package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"eucli-cli-server-base/internal/datadir"
	"eucli-cli-server-base/internal/exitcode"
	"eucli-cli-server-base/internal/identity"
	"eucli-cli-server-base/internal/protocol"
)

func TestInitAndPersistenceContracts(t *testing.T) {
	dir := t.TempDir()
	res, err := datadir.Resolve(datadir.ServerSpec(), true, dir)
	if err != nil {
		t.Fatal(err)
	}

	// Cold init persists listen + random 64-hex key.
	cfg1, err := InitConfig(res, "127.0.0.1:18475", "127.0.0.1:18476")
	if err != nil {
		t.Fatalf("cold InitConfig failed: %v", err)
	}
	if cfg1.Listen != "127.0.0.1:18475" || len(cfg1.AuthKey) < 32 {
		t.Fatalf("unexpected initialized config: %+v", cfg1)
	}

	// Duplicate init MUST fail fast with ALREADY_INITIALIZED (Conflict exit 6) without overwriting.
	if _, err := InitConfig(res, "127.0.0.1:19999", ""); exitcode.FromError(err).Code != "ALREADY_INITIALIZED" {
		t.Fatalf("expected ALREADY_INITIALIZED on duplicate InitConfig, got %v", err)
	}

	// LoadOrInitConfig must reuse exact persisted listen & auth key.
	cfg2, created, err := LoadOrInitConfig(res, "", "", false)
	if err != nil || created {
		t.Fatalf("expected existing config reuse, created=%v err=%v", created, err)
	}
	if cfg2.Listen != cfg1.Listen || cfg2.AuthKey != cfg1.AuthKey || cfg2.AdminListen != cfg1.AdminListen {
		t.Fatalf("reloaded config drifted: got %+v want %+v", cfg2, cfg1)
	}
}

func TestConfigValidationGuardsPortsLoopbackAndAuthKey(t *testing.T) {
	validKey := "test-only-" + strings.Repeat("cd34", 8)
	invalidCases := []struct {
		name string
		cfg  Config
	}{
		{"port zero ephemeral forbidden", Config{SchemaVersion: 1, Listen: "127.0.0.1:0", AuthKey: validKey}},
		{"port out of range", Config{SchemaVersion: 1, Listen: "127.0.0.1:70000", AuthKey: validKey}},
		{"non-numeric port", Config{SchemaVersion: 1, Listen: "127.0.0.1:http", AuthKey: validKey}},
		{"admin non-loopback 0.0.0.0 forbidden", Config{SchemaVersion: 1, Listen: "127.0.0.1:18470", AdminListen: "0.0.0.0:18471", AuthKey: validKey}},
		{"admin empty host wildcard forbidden", Config{SchemaVersion: 1, Listen: "127.0.0.1:18470", AdminListen: ":18471", AuthKey: validKey}},
		{"admin external IP forbidden", Config{SchemaVersion: 1, Listen: "127.0.0.1:18470", AdminListen: "192.168.1.10:18471", AuthKey: validKey}},
		{"localhost vs 127.0.0.1 same port conflict", Config{SchemaVersion: 1, Listen: "127.0.0.1:18470", AdminListen: "localhost:18470", AuthKey: validKey}},
		{"wildcard ext vs loopback admin same port conflict", Config{SchemaVersion: 1, Listen: "0.0.0.0:18470", AdminListen: "127.0.0.1:18470", AuthKey: validKey}},
		{"authKey empty", Config{SchemaVersion: 1, Listen: "127.0.0.1:18470", AuthKey: ""}},
		{"authKey whitespace padded", Config{SchemaVersion: 1, Listen: "127.0.0.1:18470", AuthKey: " " + validKey + " "}},
		{"authKey newline", Config{SchemaVersion: 1, Listen: "127.0.0.1:18470", AuthKey: validKey + "\n"}},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.cfg.Validate(); exitcode.FromError(err).ExitCode != exitcode.ConfigInvalid {
				t.Fatalf("expected ConfigInvalid for %s, got %v", tc.name, err)
			}
		})
	}

	dir := t.TempDir()
	res, err := datadir.Resolve(datadir.ServerSpec(), true, dir)
	if err != nil {
		t.Fatal(err)
	}
	badJSON := `{"schemaVersion":1,"listen":"127.0.0.1:18475","authKey":""}`
	if err := os.WriteFile(filepath.Join(dir, "server.json"), []byte(badJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadOrInitConfig(res, "", "", false); exitcode.FromError(err).Code != "AUTH_NOT_READY" {
		t.Fatalf("expected AUTH_NOT_READY when authKey is empty, got %v", err)
	}
}

func TestExternalAndAdminChannelIsolation(t *testing.T) {
	authKey := "test-only-" + strings.Repeat("ab12", 8)
	hs, err := NewHandlerSet(Config{
		SchemaVersion: 1,
		Listen:        "127.0.0.1:18470",
		AdminListen:   "127.0.0.1:18471",
		AuthKey:       authKey,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Public /health on external channel must return 200 and NEVER leak plaintext authKey.
	rec := httptest.NewRecorder()
	hs.ExternalHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), authKey) {
		t.Fatalf("bad /health response: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// 2. Protected /api/v1/ping without token -> 401.
	rec = httptest.NewRecorder()
	hs.ExternalHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/ping", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	// 3. Protected /api/v1/ping with wrong token -> 401.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ping", nil)
	req.Header.Set("Authorization", "Bearer wrong-token")
	rec = httptest.NewRecorder()
	hs.ExternalHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 with wrong token, got %d", rec.Code)
	}

	// 4. Protected /api/v1/ping with valid Bearer token -> 200.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/ping", nil)
	req.Header.Set("Authorization", "Bearer "+authKey)
	rec = httptest.NewRecorder()
	hs.ExternalHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid token, got %d body=%s", rec.Code, rec.Body.String())
	}

	// 5. External channel MUST NOT expose admin routes (/admin/v1/status -> JSON 404).
	req = httptest.NewRequest(http.MethodGet, "/admin/v1/status", nil)
	req.Header.Set("Authorization", "Bearer "+authKey)
	rec = httptest.NewRecorder()
	hs.ExternalHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"NOT_FOUND"`) {
		t.Fatalf("external channel must return JSON 404 on admin route, got %d %s", rec.Code, rec.Body.String())
	}

	// 6. Admin channel serves /admin/v1/status without leaking authKey, and rejects /api/v1/ping with JSON 404.
	rec = httptest.NewRecorder()
	hs.AdminHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/v1/status", nil))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), authKey) {
		t.Fatalf("bad admin status response: code=%d body=%s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/ping", nil)
	req.Header.Set("Authorization", "Bearer "+authKey)
	rec = httptest.NewRecorder()
	hs.AdminHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("admin channel must not expose external API, got %d", rec.Code)
	}

	// 7. Optimistic lock & dry-run on /api/v1/note.
	rev0 := int64(0)
	body, _ := json.Marshal(protocol.UpdateNoteRequest{Note: "preview", ExpectedRev: &rev0, DryRun: true})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/note", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+authKey)
	rec = httptest.NewRecorder()
	hs.ExternalHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("dry-run note failed: %d %s", rec.Code, rec.Body.String())
	}
	body, _ = json.Marshal(protocol.UpdateNoteRequest{Note: "saved", ExpectedRev: &rev0, DryRun: false})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/note", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+authKey)
	rec = httptest.NewRecorder()
	hs.ExternalHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("real note write failed: %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodPut, "/api/v1/note", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+authKey)
	rec = httptest.NewRecorder()
	hs.ExternalHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on stale rev, got %d", rec.Code)
	}
}

func TestServeGracefulShutdownOnContextCancel(t *testing.T) {
	reservePort := func() string {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := ln.Addr().String()
		_ = ln.Close()
		return addr
	}
	extAddr := reservePort()
	adminAddr := reservePort()
	cfg := Config{
		SchemaVersion: 1,
		Listen:        extAddr,
		AdminListen:   adminAddr,
		AuthKey:       "test-only-" + strings.Repeat("ef56", 8),
	}

	ctx, cancel := context.WithCancel(context.Background())
	pr, pw, pipeErr := os.Pipe()
	if pipeErr != nil {
		cancel()
		t.Fatal(pipeErr)
	}
	var outBuf bytes.Buffer
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, cfg, pw)
		_ = pw.Close()
	}()

	// Wait until readiness line arrives on stdout pipe.
	buf := make([]byte, 512)
	n, err := pr.Read(buf)
	_ = pr.Close()
	if err != nil || !strings.Contains(string(buf[:n]), identity.ReadySignalPrefix) {
		cancel()
		t.Fatalf("expected %s signal, got %q err=%v", identity.ReadySignalPrefix, string(buf[:n]), err)
	}
	outBuf.Write(buf[:n])
	if strings.Contains(outBuf.String(), cfg.AuthKey) {
		cancel()
		t.Fatalf("ready output leaked authKey")
	}

	cancel()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case serr := <-done:
		if serr != nil {
			t.Fatalf("graceful shutdown returned error: %v", serr)
		}
	case <-timer.C:
		t.Fatalf("Serve did not exit gracefully on context cancel")
	}
}
