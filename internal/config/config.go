// Package config は、アプリケーションの設定ファイル(config.json)の構造定義と、
// その読み込み、解決（テンプレートのマージなど）に関する機能を提供します。
package config

// Config は config.json ファイル全体を表すルート構造体です。
type Config struct {
	ConfigVersion            string          `json:"config_version"`
	GlobalSaveRootDirectory  string          `json:"global_save_root_directory,omitempty"`
	WebUITheme               string          `json:"web_ui_theme,omitempty"`
	Network                  NetworkSettings `json:"network"`
	GlobalMaxConcurrentTasks int             `json:"global_max_concurrent_tasks"`
	SafetyStopMinDiskGB      float64         `json:"safety_stop_min_disk_gb"`
	NotificationWebhookURL   string          `json:"notification_webhook_url,omitempty"`
	TaskTemplates            map[string]Task `json:"task_templates"`
	Tasks                    []Task          `json:"tasks"`
	EnableLogFile            bool            `json:"enable_log_file"`
	LogFilePath              string          `json:"log_file_path,omitempty"`

	// --- メモリ安全・観測性 (P2/P3) ---
	// 未設定時の既定値は loader.go で解決する。
	// MemoryLimitMB は Go のソフトメモリ上限 (debug.SetMemoryLimit)。0 で無効。
	MemoryLimitMB int `json:"memory_limit_mb"`
	// WatchdogIntervalSeconds は自己監視 (ウォッチドッグ) の確認間隔。
	WatchdogIntervalSeconds int `json:"watchdog_interval_seconds"`
	// WatchdogWorkingSetLimitMB はプロセスのワーキングセット上限。0 で当該チェック無効。
	WatchdogWorkingSetLimitMB int `json:"watchdog_working_set_limit_mb"`
	// WatchdogHeapAllocLimitMB は Go ヒープ (HeapAlloc) 上限。0 で当該チェック無効。
	WatchdogHeapAllocLimitMB int `json:"watchdog_heap_alloc_limit_mb"`
	// MetricsLogPath は観測ログ (enable_log_file と独立) の出力先。
	MetricsLogPath string `json:"metrics_log_path"`
	// MetricsLogMaxKB は観測ログ 1 ファイルのサイズ上限 (KB)。超えたら .1 へローテーションする。
	MetricsLogMaxKB int `json:"metrics_log_max_kb"`
}

// 既定値 (P2/P3)。
const (
	DefaultMemoryLimitMB             = 512
	DefaultWatchdogIntervalSeconds   = 60
	DefaultWatchdogWorkingSetLimitMB = 2048
	DefaultWatchdogHeapAllocLimitMB  = 1024
	DefaultMetricsLogPath            = "giba_metrics.log"
	DefaultMetricsLogMaxKB           = 1024
)

// NetworkSettings は、HTTPリクエストに関するグローバルな設定を保持します。
type NetworkSettings struct {
	UserAgent               string            `json:"user_agent"`
	DefaultHeaders          map[string]string `json:"default_headers"`
	PerDomainIntervalMillis map[string]int    `json:"per_domain_interval_ms"`
	RequestTimeoutMillis    int               `json:"request_timeout_ms"`
}

// Task は単一のアーカイブタスクを定義します。
type Task struct {
	Enabled           *bool  `json:"enabled,omitempty"`
	TaskName          string `json:"task_name,omitempty"`
	UseTemplate       string `json:"use_template,omitempty"`
	SiteAdapter       string `json:"site_adapter,omitempty"`
	TargetBoardURL    string `json:"target_board_url,omitempty"`
	SaveRootDirectory string `json:"save_root_directory,omitempty"`
	DirectoryFormat   string `json:"directory_format,omitempty"`
	FilenameFormat    string `json:"filename_format,omitempty"`
	SearchKeyword     string `json:"search_keyword,omitempty"`
	// SearchKeywords は、複数キーワードのOR検索用リストです（いずれか1つでもタイトルに
	// 含まれれば一致）。空でない場合、こちらが SearchKeyword より優先されます。
	// SearchKeyword は手書きconfig.jsonとの後方互換のために残しています。
	SearchKeywords         []string               `json:"search_keywords,omitempty"`
	ExcludeKeywords        []string               `json:"exclude_keywords,omitempty"`
	MinimumMediaCount      int                    `json:"minimum_media_count,omitempty"`
	WatchIntervalMillis    int                    `json:"watch_interval_ms,omitempty"`
	MaxConcurrentDownloads int                    `json:"max_concurrent_downloads,omitempty"`
	PostContentFilters     *PostContentFilters    `json:"post_content_filters,omitempty"`
	RetryCount             int                    `json:"retry_count,omitempty"`
	RetryWaitMillis        int                    `json:"retry_wait_ms,omitempty"`
	RequestTimeoutMillis   int                    `json:"request_timeout_ms,omitempty"`
	RequestIntervalMillis  int                    `json:"request_interval_ms,omitempty"`
	NotifyOnComplete       bool                   `json:"notify_on_complete,omitempty"`
	NotifyOnError          bool                   `json:"notify_on_error,omitempty"`
	EnableHistorySkip      bool                   `json:"enable_history_skip,omitempty"`
	EnableResumeSupport    bool                   `json:"enable_resume_support,omitempty"`
	EnableLogFile          bool                   `json:"enable_log_file,omitempty"`
	LogLevel               string                 `json:"log_level,omitempty"`
	EnableMetadataIndex    bool                   `json:"enable_metadata_index,omitempty"`
	FutabaCatalogSettings  *FutabaCatalogSettings `json:"futaba_catalog_settings,omitempty"`
}

// PostContentFilters はスレッド本文の内容に基づくフィルタ条件を定義します。
type PostContentFilters struct {
	IncludeAnyText   []string `json:"include_any_text,omitempty"`
	ExcludeAllText   []string `json:"exclude_all_text,omitempty"`
	IncludeAuthorIDs []string `json:"include_author_ids,omitempty"`
}

// FutabaCatalogSettings は、ふたばちゃんねるの 'cxyl' Cookieの各値を定義します。
// 例: 9x100x20x0x0
type FutabaCatalogSettings struct {
	// Cols はカタログの横のカラム数です (cx)。
	Cols int `json:"cols"`
	// Rows はカタログの縦の行数です (cy)。
	Rows int `json:"rows"`
	// TitleLength はスレッドタイトルの最大表示文字数です (cl)。
	TitleLength int `json:"title_length"`
}
