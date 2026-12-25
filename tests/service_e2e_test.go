package tests

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"eucli-cli-server-base/internal/exitcode"
	"eucli-cli-server-base/internal/identity"
)

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func reserveFreeLoopbackAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

type runningServer struct {
	cmd      *exec.Cmd
	ready    string
	done     chan struct{}
	waitErr  error
	stopOnce sync.Once
}

func startDaemon(t *testing.T, serverBin, cwd string, args ...string) *runningServer {
	t.Helper()
	cmd := exec.Command(serverBin, args...)
	cmd.Dir = cwd
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderrBuf := &lockedBuffer{}
	cmd.Stderr = stderrBuf
	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start %s: %v", serverBin, err)
	}

	readyCh := make(chan string, 1)
	stdoutDone := make(chan struct{})
	go func() {
		defer close(stdoutDone)
		sc := bufio.NewScanner(stdoutPipe)
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, identity.ReadySignalPrefix) {
				select {
				case readyCh <- line:
				default:
				}
			}
		}
	}()

	rs := &runningServer{cmd: cmd, done: make(chan struct{})}
	go func() {
		// Wait until stdout pipe reader drains before cmd.Wait() per os/exec contract.
		<-stdoutDone
		rs.waitErr = cmd.Wait()
		close(rs.done)
	}()

	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case line := <-readyCh:
		rs.ready = line
		return rs
	case <-rs.done:
		t.Fatalf("daemon exited before ready signal: err=%v stderr=%s", rs.waitErr, stderrBuf.String())
	case <-timer.C:
		_ = cmd.Process.Kill()
		waitTimer := time.NewTimer(2 * time.Second)
		select {
		case <-rs.done:
		case <-waitTimer.C:
		}
		waitTimer.Stop()
		t.Fatalf("timed out waiting for %s ready signal; stderr=%s", identity.ReadySignalPrefix, stderrBuf.String())
	}
	return nil
}

func (rs *runningServer) stop(t *testing.T) {
	t.Helper()
	if rs == nil || rs.cmd == nil || rs.cmd.Process == nil {
		return
	}
	rs.stopOnce.Do(func() {
		_ = rs.cmd.Process.Kill()
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		select {
		case <-rs.done:
		case <-timer.C:
			t.Fatalf("timed out waiting for daemon process exit")
		}
	})
}

func TestE2EDualBinaryAuthAndChannelIsolation(t *testing.T) {
	serverBin := buildBin(t, "./cmd/eucli-serviced", identity.ServerBinName)
	cliBin := buildBin(t, "./cmd/eucli-service", identity.CLIBinName)

	emptyCWD := t.TempDir()
	serverDataDir := filepath.Join(t.TempDir(), "server-data")
	cliDataDir := filepath.Join(t.TempDir(), "cli-data")
	extAddr := reserveFreeLoopbackAddr(t)
	adminAddr := reserveFreeLoopbackAddr(t)

	// 1. Cold start persists listen, adminListen, and random 0600 authKey; emits ready signal without leaking key.
	srv1 := startDaemon(t, serverBin, emptyCWD,
		"--data-dir", serverDataDir,
		"--listen", extAddr,
		"--admin-listen", adminAddr,
	)
	defer srv1.stop(t)

	serverCfgPath := filepath.Join(serverDataDir, identity.ServerConfigFile)
	rawCfg, err := os.ReadFile(serverCfgPath)
	if err != nil {
		t.Fatalf("cold start must persist %s: %v", identity.ServerConfigFile, err)
	}
	if runtime.GOOS != "windows" {
		if info, serr := os.Stat(serverCfgPath); serr == nil && info.Mode().Perm() != 0o600 {
			t.Fatalf("expected %s permissions 0600, got %o", serverCfgPath, info.Mode().Perm())
		}
	}
	var persisted struct {
		Listen      string `json:"listen"`
		AdminListen string `json:"adminListen"`
		AuthKey     string `json:"authKey"`
	}
	if err := json.Unmarshal(rawCfg, &persisted); err != nil || len(persisted.AuthKey) < 32 {
		t.Fatalf("invalid persisted server config: %s err=%v", string(rawCfg), err)
	}
	if strings.Contains(srv1.ready, persisted.AuthKey) {
		t.Fatalf("ready signal must NEVER leak plaintext authKey: %s", srv1.ready)
	}

	// 2. Duplicate running instance on the same data dir must fail fast with LOCK_CONFLICT (exit 6).
	_, errOut, code := runCLI(t, serverBin, emptyCWD, "", nil, "--data-dir", serverDataDir, "--listen", reserveFreeLoopbackAddr(t))
	if code != exitcode.Conflict || !strings.Contains(errOut, "LOCK_CONFLICT") {
		t.Fatalf("expected LOCK_CONFLICT exit 6 for 2nd server on same dataDir, got code=%d stderr=%s", code, errOut)
	}

	// 3. External /health succeeds without auth and NEVER leaks authKey; protected /api/v1/ping rejects missing key.
	httpClient := &http.Client{Timeout: identity.ClientProbeTimeout}
	resp, err := httpClient.Get("http://" + extAddr + "/health")
	if err != nil {
		t.Fatalf("GET /health failed: %v", err)
	}
	healthBody, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || strings.Contains(string(healthBody), persisted.AuthKey) {
		t.Fatalf("bad /health: status=%d body=%s", resp.StatusCode, string(healthBody))
	}

	unauthResp, err := httpClient.Get("http://" + extAddr + "/api/v1/ping")
	if err != nil {
		t.Fatalf("unauth GET /api/v1/ping failed: %v", err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without Bearer key, got %d", unauthResp.StatusCode)
	}

	// 4. Two-channel isolation: external port rejects /admin/v1/status (404); admin port serves /admin/v1/status and rejects /api/v1/ping (404).
	extAdminReq, _ := http.NewRequest(http.MethodGet, "http://"+extAddr+"/admin/v1/status", nil)
	extAdminReq.Header.Set("Authorization", "Bearer "+persisted.AuthKey)
	extAdminResp, err := httpClient.Do(extAdminReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = extAdminResp.Body.Close()
	if extAdminResp.StatusCode != http.StatusNotFound {
		t.Fatalf("external port must not serve admin route, got %d", extAdminResp.StatusCode)
	}

	adminResp, err := httpClient.Get("http://" + adminAddr + "/admin/v1/status")
	if err != nil {
		t.Fatalf("admin status failed: %v", err)
	}
	adminBody, _ := io.ReadAll(adminResp.Body)
	_ = adminResp.Body.Close()
	if adminResp.StatusCode != http.StatusOK || strings.Contains(string(adminBody), persisted.AuthKey) {
		t.Fatalf("bad admin status: code=%d body=%s", adminResp.StatusCode, string(adminBody))
	}
	adminAPIResp, err := httpClient.Get("http://" + adminAddr + "/api/v1/ping")
	if err != nil {
		t.Fatal(err)
	}
	_ = adminAPIResp.Body.Close()
	if adminAPIResp.StatusCode != http.StatusNotFound {
		t.Fatalf("admin channel must not expose external API, got %d", adminAPIResp.StatusCode)
	}

	// 5. Thin CLI connects via saved named target, verifies ping, wrong-key rejection, dry-run & optimistic lock.
	_, errOut, code = runCLI(t, cliBin, emptyCWD, persisted.AuthKey, nil,
		"--data-dir", cliDataDir, "server", "add", "main-srv", "--url", "http://"+extAddr, "--key-file", "-")
	if code != 0 {
		t.Fatalf("cli server add failed: code=%d err=%s", code, errOut)
	}
	if runtime.GOOS != "windows" {
		clientCfgPath := filepath.Join(cliDataDir, identity.CLIConfigFile)
		if info, serr := os.Stat(clientCfgPath); serr == nil && info.Mode().Perm() != 0o600 {
			t.Fatalf("expected %s permissions 0600, got %o", clientCfgPath, info.Mode().Perm())
		}
	}

	out, errOut, code := runCLI(t, cliBin, emptyCWD, "", nil,
		"--data-dir", cliDataDir, "--json", "ping", "--server", "main-srv")
	if code != 0 || !strings.Contains(out, `"ok": true`) {
		t.Fatalf("cli ping failed: code=%d out=%s err=%s", code, out, errOut)
	}

	// Wrong one-shot key fails with AuthFailed (exit 8).
	_, _, code = runCLI(t, cliBin, emptyCWD, "", nil,
		"--data-dir", cliDataDir, "ping", "--url", "http://"+extAddr, "--key", "wrong-key")
	if code != exitcode.AuthFailed {
		t.Fatalf("expected AuthFailed exit 8 on wrong key, got %d", code)
	}

	// Note update dry-run + real write + stale conflict.
	_, errOut, code = runCLI(t, cliBin, emptyCWD, "", nil,
		"--data-dir", cliDataDir, "note", "set", "--server", "main-srv", "--note", "preview-only", "--expected-rev", "0", "--dry-run")
	if code != 0 {
		t.Fatalf("note dry-run failed: code=%d err=%s", code, errOut)
	}
	_, errOut, code = runCLI(t, cliBin, emptyCWD, "", nil,
		"--data-dir", cliDataDir, "note", "set", "--server", "main-srv", "--note", "real-v1", "--expected-rev", "0")
	if code != 0 {
		t.Fatalf("note set failed: code=%d err=%s", code, errOut)
	}
	_, _, code = runCLI(t, cliBin, emptyCWD, "", nil,
		"--data-dir", cliDataDir, "note", "set", "--server", "main-srv", "--note", "stale", "--expected-rev", "0")
	if code != exitcode.Conflict {
		t.Fatalf("expected Conflict exit 6 on stale expected-rev, got %d", code)
	}

	// 6. Stop srv1, verify duplicate `init` hits ALREADY_INITIALIZED (NOT LOCK_CONFLICT), then restart srv2 WITHOUT --listen!
	srv1.stop(t)
	_, errOut, code = runCLI(t, serverBin, emptyCWD, "", nil, "init", "--data-dir", serverDataDir)
	if code != exitcode.Conflict || !strings.Contains(errOut, "ALREADY_INITIALIZED") {
		t.Fatalf("expected ALREADY_INITIALIZED exit 6 after daemon stopped, got code=%d stderr=%s", code, errOut)
	}

	srv2 := startDaemon(t, serverBin, emptyCWD, "--data-dir", serverDataDir)
	defer srv2.stop(t)
	out, errOut, code = runCLI(t, cliBin, emptyCWD, "", nil,
		"--data-dir", cliDataDir, "--json", "ping", "--server", "main-srv")
	if code != 0 || !strings.Contains(out, `"ok": true`) {
		t.Fatalf("ping after server restart must reuse persisted port & key: code=%d out=%s err=%s", code, out, errOut)
	}

	// 7. Thin CLI NEVER auto-spawns background server when daemon is stopped!
	srv2.stop(t)
	out, errOut, code = runCLI(t, cliBin, emptyCWD, "", nil,
		"--data-dir", cliDataDir, "--json", "ping", "--server", "main-srv")
	if code != exitcode.ServerUnreachable || !strings.Contains(out, "SERVER_UNREACHABLE") {
		t.Fatalf("expected SERVER_UNREACHABLE exit 7 when daemon stopped, got code=%d out=%s err=%s", code, out, errOut)
	}
	if conn, dialErr := net.DialTimeout("tcp", extAddr, 300*time.Millisecond); dialErr == nil {
		_ = conn.Close()
		t.Fatalf("port %s unexpectedly open — thin CLI must NEVER auto-spawn server!", extAddr)
	}

	// 8. Prerequisite auth guards: both empty authKey AND --require-existing-config on blank dir refuse to bind external port!
	brokenDir := filepath.Join(t.TempDir(), "broken-server")
	brokenPort := reserveFreeLoopbackAddr(t)
	if err := os.MkdirAll(brokenDir, 0o700); err != nil {
		t.Fatal(err)
	}
	brokenCfg := fmt.Sprintf(`{"schemaVersion":1,"listen":%q,"authKey":""}`, brokenPort)
	if err := os.WriteFile(filepath.Join(brokenDir, identity.ServerConfigFile), []byte(brokenCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	_, errOut, code = runCLI(t, serverBin, emptyCWD, "", nil, "--data-dir", brokenDir)
	if code != exitcode.ConfigInvalid || !strings.Contains(errOut, "AUTH_NOT_READY") {
		t.Fatalf("expected AUTH_NOT_READY exit 3 when prerequisite authKey is empty, got code=%d err=%s", code, errOut)
	}
	if conn, dialErr := net.DialTimeout("tcp", brokenPort, 300*time.Millisecond); dialErr == nil {
		_ = conn.Close()
		t.Fatalf("broken server must refuse to open external port %s", brokenPort)
	}

	blankReqDir := filepath.Join(t.TempDir(), "blank-require-existing")
	blankReqPort := reserveFreeLoopbackAddr(t)
	_, errOut, code = runCLI(t, serverBin, emptyCWD, "", nil,
		"--data-dir", blankReqDir, "--listen", blankReqPort, "--require-existing-config")
	if code != exitcode.ConfigInvalid || !strings.Contains(errOut, "AUTH_NOT_READY") {
		t.Fatalf("expected AUTH_NOT_READY exit 3 for --require-existing-config on blank dir, got code=%d err=%s", code, errOut)
	}
	if conn, dialErr := net.DialTimeout("tcp", blankReqPort, 300*time.Millisecond); dialErr == nil {
		_ = conn.Close()
		t.Fatalf("--require-existing-config must refuse to open external port %s", blankReqPort)
	}

	// 9. Zero CWD pollution after all operations.
	entries, err := os.ReadDir(emptyCWD)
	if err != nil || len(entries) != 0 {
		t.Fatalf("dual-binary flow polluted CWD: %v", entries)
	}
}
