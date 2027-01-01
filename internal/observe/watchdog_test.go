package observe

import (
	"context"
	"testing"
	"time"
)

func TestWatchdogCheck(t *testing.T) {
	t.Parallel()

	// 上限を極端に小さくすれば超過と判定される。
	w := Watchdog{Cfg: WatchdogConfig{HeapAllocLimitBytes: 1}}
	if _, over := w.Check(); !over {
		t.Error("HeapAlloc 上限 1 バイトで超過にならなかった")
	}

	// 上限を極端に大きければ超過しない。
	w = Watchdog{Cfg: WatchdogConfig{HeapAllocLimitBytes: 1 << 60}}
	if reason, over := w.Check(); over {
		t.Errorf("HeapAlloc 上限 1EiB なのに超過と判定された: %s", reason)
	}

	// 両方 0 なら無効 (超過しない)。
	w = Watchdog{Cfg: WatchdogConfig{}}
	if _, over := w.Check(); over {
		t.Error("上限 0 (無効) なのに超過と判定された")
	}
}

func TestWatchdogRunTriggersAfterConsecutiveOverLimit(t *testing.T) {
	t.Parallel()
	l := NewLog(t.TempDir()+"/obs.log", 64)
	w := Watchdog{Cfg: WatchdogConfig{
		Interval:             5 * time.Millisecond,
		HeapAllocLimitBytes:  1, // 常に超過
		ConsecutiveOverLimit: 3,
		Log:                  l,
	}}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan string, 1)
	go func() { done <- w.Run(ctx) }()

	select {
	case reason := <-done:
		if reason == "" {
			t.Fatal("超過継続時に理由が空だった")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ウォッチドッグが 2 秒以内に発火しなかった")
	}
}

func TestWatchdogRunReturnsEmptyOnContextDone(t *testing.T) {
	t.Parallel()
	w := Watchdog{Cfg: WatchdogConfig{
		Interval:             5 * time.Millisecond,
		HeapAllocLimitBytes:  1 << 60,
		WorkingSetLimitBytes: 0,
		ConsecutiveOverLimit: 3,
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	if reason := w.Run(ctx); reason != "" {
		t.Fatalf("ctx 終了時は空文字を返すべき: %q", reason)
	}
}

func TestStartMetricsLoggerWritesAndStops(t *testing.T) {
	t.Parallel()
	path := t.TempDir() + "/obs.log"
	l := NewLog(path, 64)
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan struct{})
	go func() {
		defer close(done)
		StartMetricsLogger(ctx, l, 10*time.Millisecond)
	}()

	time.Sleep(60 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(1 * time.Second):
		t.Fatal("StartMetricsLogger が ctx 終了で停止しなかった")
	}

	data, err := readFileString(path)
	if err != nil || data == "" {
		t.Fatalf("メトリクスが記録されていません: %v", err)
	}
}
