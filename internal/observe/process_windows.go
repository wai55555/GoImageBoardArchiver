//go:build windows

package observe

import (
	"syscall"
	"unsafe"
)

var (
	kernel32Proc              = syscall.NewLazyDLL("kernel32.dll")
	psapiProc                 = syscall.NewLazyDLL("psapi.dll")
	procK32ProcessMemoryInfo  = kernel32Proc.NewProc("K32GetProcessMemoryInfo")
	procProcessMemoryInfo     = psapiProc.NewProc("GetProcessMemoryInfo")
	procGetProcessHandleCount = kernel32Proc.NewProc("GetProcessHandleCount")
)

// processMemoryCounters は Win32 の PROCESS_MEMORY_COUNTERS 構造体です。
type processMemoryCounters struct {
	Cb                     uint32
	PageFaultCount         uint32
	PeakWorkingSetSize     uintptr
	WorkingSetSize         uintptr
	QuotaPeakPagedPool     uintptr
	QuotaPagedPoolUsage    uintptr
	QuotaPeakNonPagedPool  uintptr
	QuotaNonPagedPoolUsage uintptr
	PagefileUsage          uintptr
	PeakPagefileUsage      uintptr
}

// processUsage は自プロセスのワーキングセット (バイト) とハンドル数を返します。
func processUsage() (workingSetBytes uint64, handles uint32, ok bool) {
	h, err := syscall.GetCurrentProcess()
	if err != nil {
		return 0, 0, false
	}

	var pmc processMemoryCounters
	pmc.Cb = uint32(unsafe.Sizeof(pmc))
	r, _, _ := procK32ProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.Cb))
	if r == 0 {
		// 古い Windows では K32GetProcessMemoryInfo が無いため psapi 版へフォールバックする。
		r, _, _ = procProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.Cb))
	}
	if r != 0 {
		workingSetBytes = uint64(pmc.WorkingSetSize)
		ok = true
	}

	var count uint32
	r2, _, _ := procGetProcessHandleCount.Call(uintptr(h), uintptr(unsafe.Pointer(&count)))
	if r2 != 0 {
		handles = count
	}

	return workingSetBytes, handles, ok
}
