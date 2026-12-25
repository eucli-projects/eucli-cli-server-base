package datadir

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"eucli-cli-server-base/internal/exitcode"
	"eucli-cli-server-base/internal/identity"
)

const (
	SourceFlag     = "flag"
	SourceEnv      = "env"
	SourcePortable = "portable"

	renameMaxAttempts  = 8
	renameRetryBackoff = 15 * time.Millisecond
)

// Spec defines the portable storage identity for either the thin CLI or the daemon server.
type Spec struct {
	Subfolder string
	EnvVar    string
	LockFile  string
}

func CLISpec() Spec {
	return Spec{
		Subfolder: identity.CLIDataDirSubdir,
		EnvVar:    identity.CLIDataDirEnvVar,
		LockFile:  identity.CLILockFileName,
	}
}

func ServerSpec() Spec {
	return Spec{
		Subfolder: identity.ServerDataDirSubdir,
		EnvVar:    identity.ServerDataDirEnvVar,
		LockFile:  identity.ServerLockFileName,
	}
}

// Resolved identifies the active data directory and how it was selected.
type Resolved struct {
	Path       string `json:"path"`
	Source     string `json:"source"`
	IsOverride bool   `json:"isOverride"`
	LockFile   string `json:"-"`
}

// Resolve selects the active data directory strictly by precedence:
// 1. --data-dir (explicit empty or file path fails fast, never falls back)
// 2. <Spec.EnvVar> (explicitly set empty or file path fails fast, never falls back)
// 3. <exeDir>/<Spec.Subfolder> (portable default, zero CWD dependency)
func Resolve(spec Spec, flagProvided bool, flagValue string) (Resolved, error) {
	if flagProvided {
		cleaned, err := normalizeExplicit(flagValue, "--data-dir")
		if err != nil {
			return Resolved{}, err
		}
		return Resolved{Path: cleaned, Source: SourceFlag, IsOverride: true, LockFile: spec.LockFile}, nil
	}
	if spec.EnvVar != "" {
		if envVal, ok := os.LookupEnv(spec.EnvVar); ok {
			cleaned, err := normalizeExplicit(envVal, spec.EnvVar)
			if err != nil {
				return Resolved{}, err
			}
			return Resolved{Path: cleaned, Source: SourceEnv, IsOverride: true, LockFile: spec.LockFile}, nil
		}
	}
	exePath, err := os.Executable()
	if err != nil {
		return Resolved{}, exitcode.ConfigErr("DATA_DIR_INVALID", "无法解析可执行文件位置以确定便携数据目录", err)
	}
	if resolvedExe, rerr := filepath.EvalSymlinks(exePath); rerr == nil {
		exePath = resolvedExe
	}
	portableDir := filepath.Join(filepath.Dir(exePath), spec.Subfolder)
	if err := validateNotFile(portableDir, "默认便携数据目录"); err != nil {
		return Resolved{}, err
	}
	return Resolved{Path: portableDir, Source: SourcePortable, IsOverride: false, LockFile: spec.LockFile}, nil
}

func normalizeExplicit(raw, origin string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("显式指定的 %s 不能为空（拒绝回退默认数据目录）", origin), nil)
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("显式指定的 %s=%q 无法解析为合法路径", origin, trimmed), err)
	}
	if err := validateNotFile(abs, origin); err != nil {
		return "", err
	}
	return abs, nil
}

func validateNotFile(dirPath, origin string) error {
	info, err := os.Stat(dirPath)
	if err == nil {
		if !info.IsDir() {
			return exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("%s 指向已有普通文件而非目录：%s（拒绝回退默认数据目录）", origin, dirPath), nil)
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("无法访问 %s（%s）：%v", origin, dirPath, err), err)
	}
	return checkAncestorsNotFile(dirPath, origin)
}

func checkAncestorsNotFile(dirPath, origin string) error {
	cur := filepath.Dir(dirPath)
	for {
		pInfo, pErr := os.Stat(cur)
		if pErr == nil {
			if !pInfo.IsDir() {
				return exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("%s 的上级路径为普通文件而非目录：%s", origin, cur), nil)
			}
			return nil
		}
		if !os.IsNotExist(pErr) {
			return exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("无法访问 %s 的上级路径 %s：%v", origin, cur, pErr), pErr)
		}
		next := filepath.Dir(cur)
		if next == cur {
			return nil
		}
		cur = next
	}
}

// EnsureDir creates the resolved data directory if absent.
func (r Resolved) EnsureDir() error {
	if err := validateNotFile(r.Path, r.Source); err != nil {
		return err
	}
	if err := os.MkdirAll(r.Path, 0o700); err != nil {
		return exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("无法创建数据目录 %s：%v", r.Path, err), err)
	}
	return nil
}

// AtomicWrite writes data safely via sibling temp file, fsync, chmod, and retry-tolerant atomic rename.
func (r Resolved) AtomicWrite(relName string, data []byte, perm os.FileMode) error {
	if err := r.EnsureDir(); err != nil {
		return err
	}
	target := filepath.Join(r.Path, relName)
	tmp, err := os.CreateTemp(r.Path, ".atomic-*")
	if err != nil {
		return exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("数据目录不可写（无法创建临时文件）：%v", err), err)
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return exitcode.InternalErr("写入临时文件失败", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return exitcode.InternalErr("落盘同步失败", err)
	}
	if err := tmp.Close(); err != nil {
		return exitcode.InternalErr("关闭临时文件失败", err)
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		return exitcode.InternalErr("设置文件权限失败", err)
	}
	if err := renameWithRetry(tmpName, target); err != nil {
		return exitcode.InternalErr(fmt.Sprintf("原子替换 %q 失败", target), err)
	}
	ok = true
	return nil
}

func renameWithRetry(src, dst string) error {
	var lastErr error
	for attempt := 0; attempt < renameMaxAttempts; attempt++ {
		lastErr = os.Rename(src, dst)
		if lastErr == nil {
			return nil
		}
		if attempt == renameMaxAttempts-1 {
			break
		}
		timer := time.NewTimer(renameRetryBackoff)
		<-timer.C
	}
	return lastErr
}
