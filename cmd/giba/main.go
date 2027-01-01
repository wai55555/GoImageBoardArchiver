package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"os/signal"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"GoImageBoardArchiver/internal/config"
	"GoImageBoardArchiver/internal/core"
	"GoImageBoardArchiver/internal/instance"
	"GoImageBoardArchiver/internal/observe"
	"GoImageBoardArchiver/internal/systray"
)

// グローバル変数
var (
	// ログファイル管理用
	logFile *os.File

	// コマンドラインフラグ
	configFile *string
	cliMode    *bool
	watchMode  *bool
	verifyMode *bool
	repairMode *bool
	forceMode  *bool
)

func init() {
	configFile = flag.String("config", "config.json", "設定ファイルのパス")
	cliMode = flag.Bool("cli", false, "CLIモードで一度だけ実行します。")
	watchMode = flag.Bool("watch", false, "CLI監視モードで実行します。")
	verifyMode = flag.Bool("verify", false, "検証モードで実行")
	repairMode = flag.Bool("repair", false, "検証モード時に修復を試みる")
	forceMode = flag.Bool("force", false, "検証モード時に全スレッドを強制チェックする")
}

// main関数はGIBAアプリケーションのエントリーポイントです。
func main() {
	// --- フラグの定義 ---
	// (グローバル変数で定義済み)
	flag.Parse()

	// --watch は CLI 監視モードを意味する。単独指定でも CLI として動作させる
	// (フラグのヘルプと README の記載に合わせる)。
	if *watchMode {
		*cliMode = true
	}

	// --- ログファイルの設定 ---
	// (setupLoggerで設定されるため、ここでは何もしないが、初期化前にエラーが出るのを防ぐため標準出力にしておく)
	log.SetOutput(os.Stdout)

	// 設定ファイルの読み込み
	cfg, err := config.LoadAndResolve(*configFile)
	if err != nil {
		log.Fatalf("設定ファイルの読み込みに失敗しました: %v", err)
	}
	setupLogger(cfg)

	// --watch は --cli 扱いのため、systrayMode は verify/cli のどちらでもないときだけ true。
	systrayMode := !*verifyMode && !*cliMode

	// --- P5: 単一起動ロック (二重起動防止) ---
	// 失敗しても既存プロセスには一切触れず、理由をログに出して終了する。
	// ダイアログ表示はトレイモードのみ (cli/verify は無人実行され得るため、
	// OK 待ちでブロックせず終了コードを返す)。
	releaseInstance, err := instance.Acquire(instanceMutexName)
	if err != nil {
		if errors.Is(err, instance.ErrAlreadyRunning) {
			const msg = "GIBA は既に起動しています。二重起動は行いません。"
			log.Printf("ERROR: %s", msg)
			if systrayMode {
				showErrorDialog("GIBA", msg)
			}
			os.Exit(1)
		}
		log.Fatalf("単一起動ロックの取得に失敗しました: %v", err)
	}
	defer releaseInstance()

	// --- P2: 観測ログ (enable_log_file とは独立した固定ファイル) ---
	obsLog := observe.NewLog(cfg.MetricsLogPath, cfg.MetricsLogMaxKB)
	observe.SetDefault(obsLog)
	observe.Eventf("startup mode=%s memory_limit_mb=%d watchdog_interval_s=%d watchdog_ws_limit_mb=%d watchdog_heap_limit_mb=%d metrics_log=%s",
		modeName(systrayMode, *verifyMode), cfg.MemoryLimitMB, cfg.WatchdogIntervalSeconds,
		cfg.WatchdogWorkingSetLimitMB, cfg.WatchdogHeapAllocLimitMB, cfg.MetricsLogPath)

	// --- P3: Go のソフトメモリ上限 ---
	if cfg.MemoryLimitMB > 0 {
		debug.SetMemoryLimit(int64(cfg.MemoryLimitMB) << 20)
		log.Printf("Go のソフトメモリ上限を %d MB に設定しました", cfg.MemoryLimitMB)
	} else {
		debug.SetMemoryLimit(math.MaxInt64)
		log.Println("Go のソフトメモリ上限は無効です (memory_limit_mb=0)")
	}

	// モード分岐
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// シグナルハンドリング
	go func() {
		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
		<-sigChan
		log.Println("終了シグナルを受信しました。シャットダウンを開始します...")
		cancel()
	}()

	// --- P2: メトリクスの定期記録 (10 分間隔) ---
	go observe.StartMetricsLogger(ctx, obsLog, observe.MetricsLogInterval)

	// --- P3: ウォッチドッグ (60 秒間隔、連続 3 回超過で停止) ---
	var fatal atomic.Bool
	appExited := make(chan struct{})
	watchdog := observe.Watchdog{Cfg: observe.WatchdogConfig{
		Interval:             time.Duration(cfg.WatchdogIntervalSeconds) * time.Second,
		WorkingSetLimitBytes: mbToBytes(cfg.WatchdogWorkingSetLimitMB),
		HeapAllocLimitBytes:  mbToBytes(cfg.WatchdogHeapAllocLimitMB),
		ConsecutiveOverLimit: observe.WatchdogConsecutiveLimit,
		Log:                  obsLog,
	}}
	go func() {
		reason := watchdog.Run(ctx)
		if reason == "" {
			return // ctx 終了 (通常シャットダウン)
		}
		fatal.Store(true)
		msg := fmt.Sprintf("メモリ上限超過を検知したため GIBA を停止します: %s", reason)
		log.Printf("CRITICAL: %s", msg)
		obsLog.Eventf("watchdog_trigger reason=%s", reason)
		if systrayMode {
			systray.ReportFatalError(msg)
		}
		cancel()
		if systrayMode {
			// エラー表示を少し見せてからトレイを終了する。
			go func() {
				time.Sleep(1 * time.Second)
				systray.RequestQuit()
			}()
		}
		select {
		case <-appExited:
		case <-time.After(10 * time.Second):
			log.Println("CRITICAL: 10 秒以内に終了しなかったため強制終了します (exit code 3)")
			obsLog.Eventf("watchdog_forced_exit")
			os.Exit(3)
		}
	}()

	if *verifyMode {
		// runVerificationModeの引数を修正: (ctx, cfg, targetTaskName, repair, force)
		// targetTaskNameは現状フラグがないので空文字
		runVerificationMode(ctx, cfg, "", *repairMode, *forceMode)
	} else if *cliMode {
		runCliMode(ctx, cfg, *watchMode)
	} else {
		log.Println("実行モード: システムトレイ (デフォルト)")
		runSystrayMode(ctx)
	}
	close(appExited)

	log.Println("アプリケーションが正常にシャットダウンしました。")
	if fatal.Load() {
		// ウォッチドッグによる停止は異常終了コードで返す (自動再起動はしない)。
		os.Exit(3)
	}
}

// instanceMutexName は単一起動ロックの名前です (Windows の名前付き mutex 名)。
const instanceMutexName = "GIBA_SingleInstance_v1"

func modeName(systrayMode, verifyMode bool) string {
	switch {
	case verifyMode:
		return "verify"
	case systrayMode:
		return "systray"
	default:
		return "cli"
	}
}

// mbToBytes は MB 指定をバイトに変換します (0 以下は 0 = 無効)。
func mbToBytes(mb int) uint64 {
	if mb <= 0 {
		return 0
	}
	return uint64(mb) << 20
}

func runVerificationMode(ctx context.Context, cfg *config.Config, targetTaskName string, repair bool, force bool) {
	log.Println("検証モードで起動します。")
	if err := core.RunVerification(ctx, cfg, targetTaskName, repair, force); err != nil {
		log.Printf("検証中にエラーが発生しました: %v", err)
		os.Exit(1)
	}
	log.Println("検証モードを終了します。")
}

func runSystrayMode(ctx context.Context) {
	hideConsole()
	systray.RunSystrayApp(ctx, showConsole, hideConsole, toggleLogger)
}

// setupLogger はログ出力先を設定します。
// config.EnableLogFile が true の場合、ファイルにも出力します。
func setupLogger(cfg *config.Config) {
	err := toggleLogger(cfg.EnableLogFile, cfg.LogFilePath)
	if err != nil {
		return
	}
}

// toggleLogger はログ出力のファイル書き込みを切り替えます。
// enable: trueならファイルにも出力、falseなら標準出力のみ
// path: ログファイルのパス (enable=trueの場合に必要)
func toggleLogger(enable bool, path string) error {
	// 既存のログファイルがあれば閉じる
	if logFile != nil {
		err := logFile.Close()
		if err != nil {
			return err
		}
		logFile = nil
	}

	if enable {
		if path == "" {
			// デフォルトは日付形式
			today := time.Now().Format("2006-01-02")
			path = fmt.Sprintf("giba_%s.log", today)
		}
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
		if err != nil {
			log.Printf("ログファイルを開けませんでした: %v", err)
			return err
		}
		logFile = f
		// 標準出力とファイルの両方に出力
		mw := io.MultiWriter(os.Stdout, f)
		log.SetOutput(mw)
		log.Printf("ログ出力をファイル '%s' に開始しました", path)
	} else {
		// 標準出力のみに戻す
		log.SetOutput(os.Stdout)
		log.Println("ログ出力を標準出力のみに切り替えました")
	}
	return nil
}

// runCliModeは、CLIモードでの実行ロジックを担当します。
func runCliMode(ctx context.Context, cfg *config.Config, isWatch bool) {
	// ログ設定
	setupLogger(cfg)

	log.Printf("CLIモードを開始します (監視モード: %v)", isWatch)

	tasks := cfg.Tasks
	if len(tasks) == 0 {
		log.Println("有効なタスクがありません。終了します。")
		return
	}

	// 並行実行数の制限 (グローバル設定)
	maxConcurrent := cfg.GlobalMaxConcurrentTasks
	if maxConcurrent <= 0 {
		maxConcurrent = 1 // デフォルト
	}
	taskSemaphore := make(chan struct{}, maxConcurrent)
	var wg sync.WaitGroup

	log.Printf("タスク数: %d, 最大並行数: %d", len(tasks), maxConcurrent)

loop:
	for _, task := range tasks {
		if task.Enabled == nil || !*task.Enabled {
			log.Printf("タスク '%s' は無効化されているためスキップします。", task.TaskName)
			continue
		}

		select {
		case <-ctx.Done():
			log.Println("コンテキストがキャンセルされたため、新規タスクの開始を中断します。")
			break loop
		default:
			// 続行
		}

		wg.Add(1)
		taskSemaphore <- struct{}{}

		// task変数をgoroutineに渡すためにコピー
		taskCopy := task

		go func() {
			defer func() { <-taskSemaphore }() // セマフォを解放
			defer wg.Done()                    // WaitGroupカウンタを減らす

			// コピーした変数 `taskCopy` を使う
			core.ExecuteTask(ctx, taskCopy, cfg.Network, cfg.SafetyStopMinDiskGB, isWatch, nil)
		}()
	}
	wg.Wait()
	log.Println("全てのCLIタスクが完了しました。")
}

// setupLogFileは、日付ごとのログファイルを作成し、標準出力とファイルの両方に出力するように設定します。
func _() *os.File {
	// 現在の日付でログファイル名を生成
	today := time.Now().Format("2006-01-02")
	logFileName := fmt.Sprintf("giba_%s.log", today)

	// ログファイルを開く（追記モード）
	logFile, err := os.OpenFile(logFileName, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		log.Printf("WARNING: ログファイルの作成に失敗しました: %v", err)
		return nil
	}

	// 標準出力とファイルの両方に出力
	multiWriter := io.MultiWriter(os.Stdout, logFile)
	log.SetOutput(multiWriter)

	log.Printf("INFO: ログファイルを作成しました: %s", logFileName)
	return logFile
}
