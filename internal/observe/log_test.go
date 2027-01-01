package observe

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogEventAndMetricsLine(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "obs.log")
	l := NewLog(path, 64)

	l.Eventf("watch_start tasks=%d", 2)
	l.LogMetrics()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("観測ログが読めません: %v", err)
	}
	text := string(data)
	if !strings.Contains(text, "EVENT watch_start tasks=2") {
		t.Errorf("EVENT 行がありません: %q", text)
	}
	for _, key := range []string{"METRICS", "heap_alloc_mb=", "heap_sys_mb=", "num_go=", "working_set_mb=", "handles="} {
		if !strings.Contains(text, key) {
			t.Errorf("メトリクス行に %q がありません: %q", key, text)
		}
	}
}

func TestLogRotation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "obs.log")
	l := NewLog(path, 1) // 1KB 上限

	chunk := strings.Repeat("x", 400)
	for i := 0; i < 5; i++ {
		l.Eventf("%s", chunk)
	}

	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("ログファイルがありません: %v", err)
	}
	if fi.Size() > 1024 {
		t.Errorf("ログファイルサイズが上限を超えています: %d > 1024", fi.Size())
	}
	if _, err := os.Stat(path + ".1"); err != nil {
		t.Errorf("ローテーション先 %s.1 がありません: %v", path, err)
	}
}

func TestDefaultLogAndNilSafety(t *testing.T) {
	prev := Default()
	defer SetDefault(prev)

	path := filepath.Join(t.TempDir(), "obs.log")
	l := NewLog(path, 64)
	SetDefault(l)
	Eventf("hello %s", "world")
	if Default() != l {
		t.Fatal("SetDefault が反映されていない")
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "EVENT hello world") {
		t.Fatalf("既定ログへの Eventf が記録されていない: %v %q", err, string(data))
	}

	// nil レシーバでも panic しない
	var nilLog *Log
	nilLog.Eventf("x")
	nilLog.LogMetrics()
	if nilLog.Path() != "" {
		t.Error("nil ログの Path は空文字であるべき")
	}
	SetDefault(nil)
	Eventf("noop") // panic しないこと
}
