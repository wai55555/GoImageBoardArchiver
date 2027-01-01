//go:build !windows

package observe

import (
	"os"
	"runtime"
	"strconv"
	"strings"
)

// processUsage は Linux では /proc からワーキングセット相当 (RSS) と fd 数を読みます。
// 取得できない環境では ok=false を返します。
func processUsage() (workingSetBytes uint64, handles uint32, ok bool) {
	if runtime.GOOS != "linux" {
		return 0, 0, false
	}

	if data, err := os.ReadFile("/proc/self/statm"); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) >= 2 {
			if pages, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
				workingSetBytes = pages * uint64(os.Getpagesize())
				ok = true
			}
		}
	}

	if entries, err := os.ReadDir("/proc/self/fd"); err == nil {
		handles = uint32(len(entries))
	}

	return workingSetBytes, handles, ok
}
