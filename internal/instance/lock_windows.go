//go:build windows

package instance

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutexW = kernel32.NewProc("CreateMutexW")
)

const errorAlreadyExists syscall.Errno = 183

// Acquire は name の名前付き mutex を取得します。
// 既に取得済みなら既存プロセスには触れず ErrAlreadyRunning を返します。
func Acquire(name string) (release func(), err error) {
	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, fmt.Errorf("mutex 名の変換に失敗しました (%s): %w", name, err)
	}

	h, _, lastErr := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(namePtr)))
	if h == 0 {
		return nil, fmt.Errorf("単一起動 mutex の作成に失敗しました (%s): %v", name, lastErr)
	}

	if errno, ok := lastErr.(syscall.Errno); ok && errno == errorAlreadyExists {
		// このプロセスが開いたハンドルだけ閉じる (既存プロセスの mutex は残る)。
		_ = syscall.CloseHandle(syscall.Handle(h))
		return nil, ErrAlreadyRunning
	}

	return func() {
		_ = syscall.CloseHandle(syscall.Handle(h))
	}, nil
}
