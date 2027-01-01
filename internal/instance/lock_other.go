//go:build !windows

package instance

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// Acquire はロックファイル (flock) で単一起動を確保します。
// 既に取得済みなら ErrAlreadyRunning を返します。
func Acquire(name string) (release func(), err error) {
	lockPath := filepath.Join(os.TempDir(), name+".lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("ロックファイルを開けませんでした (%s): %w", lockPath, err)
	}

	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if err == syscall.EWOULDBLOCK || err == syscall.EAGAIN {
			return nil, ErrAlreadyRunning
		}
		return nil, fmt.Errorf("ロックファイルの取得に失敗しました (%s): %w", lockPath, err)
	}

	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}
