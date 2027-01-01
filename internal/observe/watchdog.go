package observe

import (
	"context"
	"fmt"
	"runtime"
	"time"
)

// 既定値。config 側で上書きできるが、ここはコード既定値。
const (
	// WatchdogConsecutiveLimit は「連続して上限を超えた」と判定する回数です。
	WatchdogConsecutiveLimit = 3
	// WatchdogDefaultInterval は自己監視の既定間隔です。
	WatchdogDefaultInterval = 60 * time.Second
	// MetricsLogInterval はメトリクスを記録する既定間隔です。
	MetricsLogInterval = 10 * time.Minute
)

// WatchdogConfig は自己監視 (メモリ上限) の設定です。
// 上限値 0 はそのチェックを無効化します。
type WatchdogConfig struct {
	Interval             time.Duration
	WorkingSetLimitBytes uint64
	HeapAllocLimitBytes  uint64
	ConsecutiveOverLimit int
	Log                  *Log
}

// Watchdog はメモリ使用量の自己監視を行います。
type Watchdog struct {
	Cfg WatchdogConfig
}

// Check は現在の使用量を確認し、上限超過なら (理由, true) を返します。
func (w Watchdog) Check() (reason string, over bool) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)

	var reasons []string
	if w.Cfg.HeapAllocLimitBytes > 0 && uint64(m.HeapAlloc) > w.Cfg.HeapAllocLimitBytes {
		reasons = append(reasons, fmt.Sprintf("heap_alloc=%.1fMB > limit=%.1fMB",
			bytesToMB(uint64(m.HeapAlloc)), bytesToMB(w.Cfg.HeapAllocLimitBytes)))
	}
	if w.Cfg.WorkingSetLimitBytes > 0 {
		if ws, _, ok := processUsage(); ok && ws > w.Cfg.WorkingSetLimitBytes {
			reasons = append(reasons, fmt.Sprintf("working_set=%.1fMB > limit=%.1fMB",
				bytesToMB(ws), bytesToMB(w.Cfg.WorkingSetLimitBytes)))
		}
	}
	if len(reasons) == 0 {
		return "", false
	}
	return joinReasons(reasons), true
}

// Run は ctx が終了するまで一定間隔で使用量を確認します。
// 上限超過が連続して閾値に達した場合は理由を返して終了します。
// ctx 終了時は空文字を返します。
func (w Watchdog) Run(ctx context.Context) (reason string) {
	interval := w.Cfg.Interval
	if interval <= 0 {
		interval = WatchdogDefaultInterval
	}
	threshold := w.Cfg.ConsecutiveOverLimit
	if threshold <= 0 {
		threshold = WatchdogConsecutiveLimit
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	overCount := 0
	for {
		select {
		case <-ctx.Done():
			return ""
		case <-ticker.C:
			if r, over := w.Check(); over {
				overCount++
				if w.Cfg.Log != nil {
					w.Cfg.Log.Eventf("watchdog_over_limit consecutive=%d/%d %s", overCount, threshold, r)
				}
				if overCount >= threshold {
					return r
				}
			} else {
				overCount = 0
			}
		}
	}
}

// StartMetricsLogger は ctx が終了するまで一定間隔でメトリクスを 1 行記録します。
// 起動直後にも 1 度記録します。
func StartMetricsLogger(ctx context.Context, l *Log, interval time.Duration) {
	if l == nil {
		return
	}
	if interval <= 0 {
		interval = MetricsLogInterval
	}
	l.LogMetrics()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			l.LogMetrics()
		}
	}
}

func bytesToMB(b uint64) float64 {
	return float64(b) / (1024 * 1024)
}

func joinReasons(reasons []string) string {
	out := reasons[0]
	for _, r := range reasons[1:] {
		out += "; " + r
	}
	return out
}
