package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"eucli-cli-server-base-devtools/common/localinst"
	"eucli-cli-server-base-devtools/common/toolutil"
)

const (
	reproBuildTimeout = 120 * time.Second
	reproProbeTimeout = 15 * time.Second
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verify-repro-build", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "目标仓库根目录")
	modRel := fs.String("module-dir", ".dev-tools", "Go 模块相对路径（默认 .dev-tools，下游业务仓可改为 .）")
	pkgPath := fs.String("pkg", "./cmd/run-actions", "目标 main 包路径")
	probeFlag := fs.String("probe-arg", "--help", "产物健康探针参数（留空跳过运行探针）")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stdout, "用法: verify-repro-build [选项]\n\n在两处独立临时输出目录与独立编译缓存下双次构建并核验 SHA-256 逐字节一致。\n")
		fs.SetOutput(stdout)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	absRoot, err := toolutil.CanonicalPath(*root)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[verify-repro-build] %v\n", err)
		return 2
	}
	modDir := filepath.Join(absRoot, filepath.FromSlash(*modRel))
	if _, err := os.Stat(filepath.Join(modDir, "go.mod")); err != nil {
		_, _ = fmt.Fprintf(stderr, "[verify-repro-build] 模块目录 %q 缺少 go.mod\n", modDir)
		return 1
	}

	_, hasGit := os.Stat(filepath.Join(absRoot, ".git"))
	sess, err := localinst.NewSession(localinst.SessionOptions{
		Prefix:   "verify-repro",
		RepoRoot: absRoot,
		SkipGit:  hasGit != nil,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[verify-repro-build] 创建隔离会话失败: %v\n", err)
		return 1
	}
	defer func() { _ = sess.Close() }()

	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	binA := filepath.Join(sess.TempDir, "build-a", "artifact"+ext)
	binB := filepath.Join(sess.TempDir, "build-b", "artifact"+ext)
	cacheA := filepath.Join(sess.TempDir, "gocache-a")
	cacheB := filepath.Join(sess.TempDir, "gocache-b")

	if err := buildReproducible(modDir, *pkgPath, binA, cacheA); err != nil {
		sess.MarkFailed()
		_, _ = fmt.Fprintf(stderr, "[verify-repro-build] 首次构建失败: %v\n", err)
		return 1
	}
	if err := buildReproducible(modDir, *pkgPath, binB, cacheB); err != nil {
		sess.MarkFailed()
		_, _ = fmt.Fprintf(stderr, "[verify-repro-build] 二次构建失败: %v\n", err)
		return 1
	}

	shaA, err := toolutil.FileSHA256(binA)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[verify-repro-build] 计算首次构建 SHA-256 失败: %v\n", err)
		return 1
	}
	shaB, err := toolutil.FileSHA256(binB)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[verify-repro-build] 计算二次构建 SHA-256 失败: %v\n", err)
		return 1
	}
	if shaA != shaB {
		sess.MarkFailed()
		_, _ = fmt.Fprintf(stderr, "[verify-repro-build] FAIL: 构建不可复现！shaA=%s != shaB=%s\n", shaA, shaB)
		return 1
	}

	if arg := strings.TrimSpace(*probeFlag); arg != "" {
		if err := probeBinary(binA, sess, arg); err != nil {
			sess.MarkFailed()
			_, _ = fmt.Fprintf(stderr, "[verify-repro-build] FAIL (probe): %v\n", err)
			return 1
		}
	}
	if err := sess.VerifyZeroPollution(); err != nil {
		sess.MarkFailed()
		_, _ = fmt.Fprintf(stderr, "[verify-repro-build] FAIL (zero-pollution): %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "[verify-repro-build] PASS pkg=%s sha256=%s\n", *pkgPath, shaA)
	return 0
}

func buildReproducible(modDir, pkgPath, outBin, goCacheDir string) error {
	if err := os.MkdirAll(filepath.Dir(outBin), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(goCacheDir, 0o755); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), reproBuildTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w -buildid=", "-o", outBin, pkgPath)
	cmd.Dir = modDir
	cmd.Env = toolutil.MergeEnv(os.Environ(), map[string]string{
		"CGO_ENABLED": "0",
		"GOWORK":      "off",
		"GOCACHE":     goCacheDir,
		"GOTMPDIR":    filepath.Dir(goCacheDir),
	}, nil)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func probeBinary(binPath string, sess *localinst.Session, arg string) error {
	ctx, cancel := context.WithTimeout(context.Background(), reproProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, arg)
	cmd.Dir = sess.EmptyCWD
	cmd.Env = sess.IsolatedEnv(nil)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("产物探针执行失败: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}
