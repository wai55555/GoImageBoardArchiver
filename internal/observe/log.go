// Package observe は、GIBA の観測ログ (メトリクス・操作イベント) と
// メモリ上限ウォッチドッグを提供します。
//
// 観測ログは `enable_log_file` とは独立した固定ファイルへ 1 行ずつ追記します。
// サイズ上限を超えたら `<path>.1` へローテーションします。
package observe

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// Log は観測ログ (メトリクス / 操作イベント) の追記先です。
type Log struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	now      func() time.Time
}

// NewLog は観測ログを作成します。path が空なら既定ファイル名、
// maxKB が 0 以下なら既定サイズ上限 (1024KB) を使います。
func NewLog(path string, maxKB int) *Log {
	if path == "" {
		path = "giba_metrics.log"
	}
	if maxKB <= 0 {
		maxKB = 1024
	}
	return &Log{
		path:     path,
		maxBytes: int64(maxKB) * 1024,
		now:      time.Now,
	}
}

// Path は出力先パスを返します。
func (l *Log) Path() string {
	if l == nil {
		return ""
	}
	return l.path
}

var (
	defaultMu  sync.RWMutex
	defaultLog *Log
)

// SetDefault はパッケージ既定の観測ログを設定します。nil を渡すと無効化します。
func SetDefault(l *Log) {
	defaultMu.Lock()
	defaultLog = l
	defaultMu.Unlock()
}

// Default はパッケージ既定の観測ログを返します (未設定なら nil)。
func Default() *Log {
	defaultMu.RLock()
	defer defaultMu.RUnlock()
	return defaultLog
}

// Eventf は既定ログへ操作イベントを記録します。既定ログ未設定なら何もしません。
func Eventf(format string, args ...interface{}) {
	if l := Default(); l != nil {
		l.Eventf(format, args...)
	}
}

// Eventf は操作イベント (監視開始/停止・手動実行・設定再読込など) を 1 行で記録します。
func (l *Log) Eventf(format string, args ...interface{}) {
	if l == nil {
		return
	}
	msg := fmt.Sprintf(format, args...)
	l.write(fmt.Sprintf("%s EVENT %s", l.now().Format("2006-01-02 15:04:05"), msg))
}

// LogMetrics は現在のメモリ・goroutine・プロセス資源を 1 行で記録します。
func (l *Log) LogMetrics() {
	if l == nil {
		return
	}
	l.write(l.metricsLine())
}

func (l *Log) metricsLine() string {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)

	ws := "na"
	handles := "na"
	if workingSet, h, ok := processUsage(); ok {
		ws = fmt.Sprintf("%.2f", float64(workingSet)/(1024*1024))
		handles = fmt.Sprintf("%d", h)
	}

	return fmt.Sprintf("%s METRICS heap_alloc_mb=%.2f heap_sys_mb=%.2f num_go=%d working_set_mb=%s handles=%s",
		l.now().Format("2006-01-02 15:04:05"),
		float64(m.HeapAlloc)/(1024*1024),
		float64(m.HeapSys)/(1024*1024),
		runtime.NumGoroutine(),
		ws,
		handles,
	)
}

// write は 1 行を追記します。追記でサイズ上限を超える場合は
// `<path>` を `<path>.1` へリネームしてから新規ファイルに書きます。
func (l *Log) write(line string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if dir := filepath.Dir(l.path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return
		}
	}

	entry := line + "\n"
	if fi, err := os.Stat(l.path); err == nil && fi.Size()+int64(len(entry)) > l.maxBytes {
		_ = os.Remove(l.path + ".1")
		_ = os.Rename(l.path, l.path+".1")
	}

	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(entry)
}
