//go:build windows

package datadir

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"

	"eucli-cli-server-base/internal/exitcode"
)

const (
	lockfileExclusiveLock   = 0x00000002
	lockfileFailImmediately = 0x00000001
	winErrLockViolation     = syscall.Errno(33)
	lockTimeout             = 5 * time.Second
	initialLockBackoff      = 5 * time.Millisecond
	maxLockBackoff          = 40 * time.Millisecond
)

var (
	modKernel32      = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = modKernel32.NewProc("LockFileEx")
	procUnlockFileEx = modKernel32.NewProc("UnlockFileEx")
)

func (r Resolved) lockFilePath() string {
	name := r.LockFile
	if name == "" {
		name = ".lock"
	}
	return filepath.Join(r.Path, name)
}

// AcquireInstanceLock immediately acquires a non-blocking exclusive process-lifetime lock.
// Fails fast with ConflictErr(LOCK_CONFLICT) if another server instance already holds this data dir.
func (r Resolved) AcquireInstanceLock() (func() error, error) {
	if err := r.EnsureDir(); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(r.lockFilePath(), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("无法打开实例锁文件：%v", err), err)
	}
	if err := tryLockOnce(f.Fd()); err != nil {
		_ = f.Close()
		if errors.Is(err, winErrLockViolation) {
			return nil, exitcode.ConflictErr("LOCK_CONFLICT", fmt.Sprintf("数据目录 %s 已被另一个常驻服务实例占用", r.Path))
		}
		return nil, exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("获取实例锁失败：%v", err), err)
	}
	released := false
	return func() error {
		if released {
			return nil
		}
		released = true
		_ = unlockFile(f.Fd())
		return f.Close()
	}, nil
}

// WithWriteLock serializes short read-modify-write operations across processes via Win32 LockFileEx.
func (r Resolved) WithWriteLock(fn func() error) error {
	if err := r.EnsureDir(); err != nil {
		return err
	}
	f, err := os.OpenFile(r.lockFilePath(), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("无法打开数据目录锁文件：%v", err), err)
	}
	defer func() { _ = f.Close() }()

	if err := lockExclusive(f.Fd(), lockTimeout); err != nil {
		if errors.Is(err, winErrLockViolation) {
			return exitcode.ConflictErr("LOCK_TIMEOUT", fmt.Sprintf("获取数据目录写锁超时：%v", err))
		}
		return exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("获取数据目录写锁失败：%v", err), err)
	}
	defer func() { _ = unlockFile(f.Fd()) }()

	return fn()
}

func tryLockOnce(fd uintptr) error {
	var ov syscall.Overlapped
	r1, _, err := procLockFileEx.Call(
		fd,
		uintptr(lockfileExclusiveLock|lockfileFailImmediately),
		0,
		1,
		0,
		uintptr(unsafe.Pointer(&ov)),
	)
	if r1 != 0 {
		return nil
	}
	return err
}

func lockExclusive(fd uintptr, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	backoff := initialLockBackoff
	for {
		err := tryLockOnce(fd)
		if err == nil {
			return nil
		}
		if !errors.Is(err, winErrLockViolation) {
			return err
		}
		if time.Now().After(deadline) {
			return winErrLockViolation
		}
		timer := time.NewTimer(backoff)
		<-timer.C
		if backoff < maxLockBackoff {
			backoff *= 2
		}
	}
}

func unlockFile(fd uintptr) error {
	var ov syscall.Overlapped
	r1, _, err := procUnlockFileEx.Call(fd, 0, 1, 0, uintptr(unsafe.Pointer(&ov)))
	if r1 == 0 {
		return err
	}
	return nil
}
