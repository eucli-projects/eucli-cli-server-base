package tests

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"eucli-cli-server-base/internal/cli"
	"eucli-cli-server-base/internal/exitcode"
	"eucli-cli-server-base/internal/identity"
	"eucli-cli-server-base/internal/protocol"
)

func buildBin(t *testing.T, pkg, name string) string {
	t.Helper()
	outDir := t.TempDir()
	binName := name
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(outDir, binName)
	cmd := exec.Command("go", "build", "-o", binPath, pkg)
	cmd.Dir = ".."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build %s failed: %v\n%s", pkg, err, string(out))
	}
	return binPath
}

func runCLI(t *testing.T, bin, cwd, stdin string, env map[string]string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = cwd
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	baseEnv := os.Environ()
	for k, v := range env {
		baseEnv = append(baseEnv, k+"="+v)
	}
	cmd.Env = baseEnv
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else {
			t.Fatalf("exec failed: %v", err)
		}
	}
	return stdout.String(), stderr.String(), code
}

func TestContractThinCLIZeroTransitiveServerDependency(t *testing.T) {
	cmd := exec.Command("go", "list", "-f", "{{range .Deps}}{{println .}}{{end}}", "./cmd/eucli-service")
	cmd.Dir = ".."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list deps failed: %v\n%s", err, string(out))
	}
	for _, dep := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if strings.Contains(dep, "internal/server") {
			t.Fatalf("thin CLI binary MUST NOT transitively import internal/server, found dep: %s", dep)
		}
	}
}

func TestContractCLIPrinciplesAndNoHiddenServe(t *testing.T) {
	cliBin := buildBin(t, "./cmd/eucli-service", identity.CLIBinName)
	emptyCWD := t.TempDir()
	freshDataDir := filepath.Join(t.TempDir(), "cli-data")

	// 1. --version and --version --json report version.json single source of truth.
	out, _, code := runCLI(t, cliBin, emptyCWD, "", nil, "--version")
	if code != 0 || !strings.Contains(out, exitcode.AppVersion()) {
		t.Fatalf("bad --version: code=%d out=%q", code, out)
	}
	out, _, code = runCLI(t, cliBin, emptyCWD, "", nil, "--version", "--json")
	if code != 0 || !strings.Contains(out, `"version": "`+exitcode.AppVersion()+`"`) {
		t.Fatalf("bad --version --json: code=%d out=%q", code, out)
	}

	// 2. --help concise usage + offline guide topics + unknown guide flags rejected (exit 2).
	out, _, code = runCLI(t, cliBin, emptyCWD, "", nil, "--help")
	if code != 0 || !strings.Contains(out, "guide") || !strings.Contains(out, "ping") {
		t.Fatalf("bad --help: code=%d out=%q", code, out)
	}
	out, _, code = runCLI(t, cliBin, emptyCWD, "", nil, "guide", "overview")
	if code != 0 || !strings.Contains(out, identity.ServerBinName) {
		t.Fatalf("bad guide overview: code=%d out=%q", code, out)
	}
	_, _, code = runCLI(t, cliBin, emptyCWD, "", nil, "guide", "nonexistent")
	if code != exitcode.NotFound {
		t.Fatalf("expected NotFound (5) for unknown guide topic, got %d", code)
	}
	_, _, code = runCLI(t, cliBin, emptyCWD, "", nil, "guide", "--bad")
	if code != exitcode.InvalidArgument {
		t.Fatalf("expected InvalidArgument (2) for unknown guide flag, got %d", code)
	}

	// 3. Strictly FORBIDS hidden `serve` subcommand inside thin CLI!
	_, errOut, code := runCLI(t, cliBin, emptyCWD, "", nil, "serve")
	if code != exitcode.InvalidArgument || !strings.Contains(errOut, identity.ServerBinName) {
		t.Fatalf("thin CLI must reject hidden serve with guidance to %s: code=%d stderr=%q", identity.ServerBinName, code, errOut)
	}

	// 4. Dry-run add on non-existent dataDir must leave zero directory or lock file on disk.
	secretKey := `k&|<>^$"secret-9999`
	out, errOut, code = runCLI(t, cliBin, emptyCWD, secretKey, nil,
		"--data-dir", freshDataDir, "--json",
		"server", "add", "local", "--url", "http://127.0.0.1:18470", "--key-file", "-", "--dry-run")
	if code != 0 {
		t.Fatalf("dry-run server add failed: code=%d out=%s err=%s", code, out, errOut)
	}
	if _, statErr := os.Stat(freshDataDir); !os.IsNotExist(statErr) {
		t.Fatalf("dry-run must NOT create dataDir on disk, statErr=%v", statErr)
	}

	// 5. Real add via stdin (--key-file -) with special shell characters, then verify masked output.
	out, errOut, code = runCLI(t, cliBin, emptyCWD, secretKey, nil,
		"--data-dir", freshDataDir, "--json",
		"server", "add", "local", "--url", "http://127.0.0.1:18470", "--key-file", "-")
	if code != 0 {
		t.Fatalf("server add via stdin failed: code=%d out=%s err=%s", code, out, errOut)
	}
	if strings.Contains(out, secretKey) {
		t.Fatalf("server add JSON output must mask plaintext key: %s", out)
	}

	// 6. Cross-mode, value-stealing, duplicate flag, and negative version rejections.
	_, _, code = runCLI(t, cliBin, emptyCWD, "", nil, "--data-dir", freshDataDir, "config", "set", "--url", "http://127.0.0.1:18470", "--key", "k")
	if code != exitcode.InvalidArgument {
		t.Fatalf("multi-server mode must reject config set, got %d", code)
	}
	_, _, code = runCLI(t, cliBin, emptyCWD, "", nil, "--data-dir", "--json", "config", "show")
	if code != exitcode.InvalidArgument {
		t.Fatalf("--data-dir --json must fail fast instead of creating ./--json, got %d", code)
	}
	_, _, code = runCLI(t, cliBin, emptyCWD, "", nil, "--data-dir", freshDataDir, "server", "remove", "local", "--url", "http://127.0.0.1:18470")
	if code != exitcode.InvalidArgument {
		t.Fatalf("server remove must reject inapplicable --url flag, got %d", code)
	}
	_, _, code = runCLI(t, cliBin, emptyCWD, "", nil, "--data-dir", freshDataDir, "server", "remove", "local", "--expected-version", "-1")
	if code != exitcode.InvalidArgument {
		t.Fatalf("negative --expected-version must fail with exit 2, got %d", code)
	}

	// 7. Multi-server mode strictly forbids implicit default server on ping!
	out, errOut, code = runCLI(t, cliBin, emptyCWD, "", nil, "--data-dir", freshDataDir, "--json", "ping")
	if code != exitcode.InvalidArgument {
		t.Fatalf("expected InvalidArgument when --server omitted in multi-server mode: code=%d out=%s err=%s", code, out, errOut)
	}
	var errEnv struct {
		OK    bool `json:"ok"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(out), &errEnv); err != nil || errEnv.OK || errEnv.Error.Code != "TARGET_REQUIRED" {
		t.Fatalf("expected JSON TARGET_REQUIRED error envelope, got: %s", out)
	}

	// 8. Zero CWD pollution invariant.
	entries, err := os.ReadDir(emptyCWD)
	if err != nil || len(entries) != 0 {
		t.Fatalf("CLI polluted CWD: entries=%v err=%v", entries, err)
	}
}

func TestContractSingleServerModeEndToEnd(t *testing.T) {
	validKey := "single-mode-" + strings.Repeat("9a8b", 6)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+validKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(protocol.PingResponse{OK: true, Version: exitcode.AppVersion(), Service: identity.ServerBinName})
	}))
	defer srv.Close()

	dataDir := filepath.Join(t.TempDir(), "single-cli-data")
	var out, errBuf bytes.Buffer

	// Multi-server command `server list` must be rejected in ModeSingleServer.
	if code := cli.RunWithMode([]string{"--data-dir", dataDir, "server", "list"}, nil, &out, &errBuf, identity.ModeSingleServer); code != exitcode.InvalidArgument {
		t.Fatalf("expected InvalidArgument for server list in single-server mode, got %d", code)
	}

	// Configure sole server via config set, then ping directly without --server.
	out.Reset()
	errBuf.Reset()
	code := cli.RunWithMode(
		[]string{"--data-dir", dataDir, "config", "set", "--url", srv.URL, "--key-file", "-"},
		strings.NewReader(validKey), &out, &errBuf, identity.ModeSingleServer,
	)
	if code != exitcode.OK {
		t.Fatalf("single-server config set failed: code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	code = cli.RunWithMode([]string{"--data-dir", dataDir, "--json", "ping"}, nil, &out, &errBuf, identity.ModeSingleServer)
	if code != exitcode.OK || !strings.Contains(out.String(), `"ok": true`) {
		t.Fatalf("single-server direct ping failed: code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}
}
