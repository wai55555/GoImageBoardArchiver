package config

import (
	"os"
	"path/filepath"
	"testing"
)

// TestSafetySettingsDefaults は P2/P3 の新規 config 項目が未設定のとき既定値になることを検証します。
func TestSafetySettingsDefaults(t *testing.T) {
	t.Parallel()
	cfg, err := ParseAndResolve([]byte(`{"config_version":"1.0","tasks":[]}`))
	if err != nil {
		t.Fatalf("ParseAndResolve: %v", err)
	}
	if cfg.MemoryLimitMB != DefaultMemoryLimitMB || DefaultMemoryLimitMB != 512 {
		t.Errorf("MemoryLimitMB = %d, want 512 (DefaultMemoryLimitMB=%d)", cfg.MemoryLimitMB, DefaultMemoryLimitMB)
	}
	if cfg.WatchdogIntervalSeconds != 60 {
		t.Errorf("WatchdogIntervalSeconds = %d, want 60", cfg.WatchdogIntervalSeconds)
	}
	if cfg.WatchdogWorkingSetLimitMB != 2048 {
		t.Errorf("WatchdogWorkingSetLimitMB = %d, want 2048", cfg.WatchdogWorkingSetLimitMB)
	}
	if cfg.WatchdogHeapAllocLimitMB != 1024 {
		t.Errorf("WatchdogHeapAllocLimitMB = %d, want 1024", cfg.WatchdogHeapAllocLimitMB)
	}
	if cfg.MetricsLogPath != "giba_metrics.log" {
		t.Errorf("MetricsLogPath = %q, want giba_metrics.log", cfg.MetricsLogPath)
	}
	if cfg.MetricsLogMaxKB != 1024 {
		t.Errorf("MetricsLogMaxKB = %d, want 1024", cfg.MetricsLogMaxKB)
	}
}

// TestSafetySettingsExplicitValues は明示指定 (0 で無効化を含む) が維持されることを検証します。
func TestSafetySettingsExplicitValues(t *testing.T) {
	t.Parallel()
	cfg, err := ParseAndResolve([]byte(`{
		"config_version":"1.0",
		"memory_limit_mb": 0,
		"watchdog_interval_seconds": 15,
		"watchdog_working_set_limit_mb": 0,
		"watchdog_heap_alloc_limit_mb": 256,
		"metrics_log_path": "logs/obs.log",
		"metrics_log_max_kb": 64,
		"tasks": []
	}`))
	if err != nil {
		t.Fatalf("ParseAndResolve: %v", err)
	}
	if cfg.MemoryLimitMB != 0 {
		t.Errorf("MemoryLimitMB = %d, want 0 (明示指定で無効)", cfg.MemoryLimitMB)
	}
	if cfg.WatchdogIntervalSeconds != 15 {
		t.Errorf("WatchdogIntervalSeconds = %d, want 15", cfg.WatchdogIntervalSeconds)
	}
	if cfg.WatchdogWorkingSetLimitMB != 0 {
		t.Errorf("WatchdogWorkingSetLimitMB = %d, want 0", cfg.WatchdogWorkingSetLimitMB)
	}
	if cfg.WatchdogHeapAllocLimitMB != 256 {
		t.Errorf("WatchdogHeapAllocLimitMB = %d, want 256", cfg.WatchdogHeapAllocLimitMB)
	}
	if cfg.MetricsLogPath != "logs/obs.log" {
		t.Errorf("MetricsLogPath = %q, want logs/obs.log", cfg.MetricsLogPath)
	}
	if cfg.MetricsLogMaxKB != 64 {
		t.Errorf("MetricsLogMaxKB = %d, want 64", cfg.MetricsLogMaxKB)
	}
}

// TestSafetySettingsInvalidFallsBack は負値や 0 以下の間隔が既定値へ戻ることを検証します。
func TestSafetySettingsInvalidFallsBack(t *testing.T) {
	t.Parallel()
	cfg, err := ParseAndResolve([]byte(`{
		"config_version":"1.0",
		"memory_limit_mb": -1,
		"watchdog_interval_seconds": 0,
		"watchdog_working_set_limit_mb": -5,
		"watchdog_heap_alloc_limit_mb": -1,
		"metrics_log_path": "",
		"metrics_log_max_kb": 0,
		"tasks": []
	}`))
	if err != nil {
		t.Fatalf("ParseAndResolve: %v", err)
	}
	if cfg.MemoryLimitMB != DefaultMemoryLimitMB {
		t.Errorf("MemoryLimitMB = %d, want default %d", cfg.MemoryLimitMB, DefaultMemoryLimitMB)
	}
	if cfg.WatchdogIntervalSeconds != DefaultWatchdogIntervalSeconds {
		t.Errorf("WatchdogIntervalSeconds = %d, want default %d", cfg.WatchdogIntervalSeconds, DefaultWatchdogIntervalSeconds)
	}
	if cfg.WatchdogWorkingSetLimitMB != DefaultWatchdogWorkingSetLimitMB {
		t.Errorf("WatchdogWorkingSetLimitMB = %d, want default %d", cfg.WatchdogWorkingSetLimitMB, DefaultWatchdogWorkingSetLimitMB)
	}
	if cfg.WatchdogHeapAllocLimitMB != DefaultWatchdogHeapAllocLimitMB {
		t.Errorf("WatchdogHeapAllocLimitMB = %d, want default %d", cfg.WatchdogHeapAllocLimitMB, DefaultWatchdogHeapAllocLimitMB)
	}
	if cfg.MetricsLogPath != DefaultMetricsLogPath {
		t.Errorf("MetricsLogPath = %q, want default %q", cfg.MetricsLogPath, DefaultMetricsLogPath)
	}
	if cfg.MetricsLogMaxKB != DefaultMetricsLogMaxKB {
		t.Errorf("MetricsLogMaxKB = %d, want default %d", cfg.MetricsLogMaxKB, DefaultMetricsLogMaxKB)
	}
}

// TestExistingConfigFileStillLoads は、リポジトリの実 config.json (新規項目なし) が
// そのまま読み込め、新規項目に既定値が入ることを検証します (実ファイルは変更しない)。
func TestExistingConfigFileStillLoads(t *testing.T) {
	path := filepath.Join("..", "..", "config.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("config.json が読めないためスキップ: %v", err)
	}
	cfg, err := ParseAndResolve(data)
	if err != nil {
		t.Fatalf("既存 config.json の解析に失敗しました: %v", err)
	}
	if cfg.MemoryLimitMB != DefaultMemoryLimitMB {
		t.Errorf("MemoryLimitMB = %d, want default %d", cfg.MemoryLimitMB, DefaultMemoryLimitMB)
	}
	if cfg.MetricsLogPath != DefaultMetricsLogPath {
		t.Errorf("MetricsLogPath = %q, want default %q", cfg.MetricsLogPath, DefaultMetricsLogPath)
	}
	if cfg.WatchdogIntervalSeconds != DefaultWatchdogIntervalSeconds {
		t.Errorf("WatchdogIntervalSeconds = %d, want default %d", cfg.WatchdogIntervalSeconds, DefaultWatchdogIntervalSeconds)
	}
}
