//go:build !windows

package datadir

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"eucli-cli-server-base/internal/exitcode"
)

const (
	lockTimeout        = 5 * time.Second
	initialLockBackoff = 5 * time.Millisecond
	maxLockBackoff     = 40 * time.Millisecond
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
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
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
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		return f.Close()
	}, nil
}

// WithWriteLock serializes short read-modify-write operations across processes via Unix flock.
func (r Resolved) WithWriteLock(fn func() error) error {
	if err := r.EnsureDir(); err != nil {
		return err
	}
	f, err := os.OpenFile(r.lockFilePath(), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("无法打开数据目录锁文件：%v", err), err)
	}
	defer func() { _ = f.Close() }()

	deadline := time.Now().Add(lockTimeout)
	backoff := initialLockBackoff
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) && !errors.Is(err, syscall.EINTR) {
			return exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("获取数据目录写锁失败：%v", err), err)
		}
		if time.Now().After(deadline) {
			return exitcode.ConflictErr("LOCK_TIMEOUT", fmt.Sprintf("获取数据目录写锁超时：%v", err))
		}
		timer := time.NewTimer(backoff)
		<-timer.C
		if backoff < maxLockBackoff {
			backoff *= 2
		}
	}
	defer func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }()

	return fn()
}
