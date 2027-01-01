// Package core は、GIBAアプリケーションの中核となるビジネスロジックを実装します。
package core

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"GoImageBoardArchiver/internal/adapter"
	"GoImageBoardArchiver/internal/config"
	"GoImageBoardArchiver/internal/model"
	"GoImageBoardArchiver/internal/network"
)

// ExecuteTask は、単一のタスクの全ライフサイクルを管理・実行します。
func ExecuteTask(ctx context.Context, task config.Task, globalNetworkSettings config.NetworkSettings, safetyStopMinDiskGB float64, isWatchMode bool, statusCh chan<- AppStatus) {

	logger := log.New(os.Stdout, fmt.Sprintf("[%s] ", task.TaskName), log.LstdFlags|log.Ltime)
	logger.Println("タスクを開始します。")

	// --- コンポーネントの初期化 ---
	client, err := network.NewClient(globalNetworkSettings)
	if err != nil {
		logger.Printf("FATAL: ネットワーククライアントの初期化に失敗しました: %v", err)
		return
	}

	siteAdapter, err := adapter.GetAdapter(task.SiteAdapter)
	if err != nil {
		logger.Printf("FATAL: サイトアダプタの取得に失敗しました: %v", err)
		return
	}

	if err := siteAdapter.Prepare(client, task); err != nil {
		logger.Printf("FATAL: サイト固有設定の適用に失敗しました: %v", err)
		return
	}

	// エラー時の再試行バックオフ (P1)。直前に失敗したら 5s → 10s → 20s → 30s と延ばす。
	// 成功したら 0 に戻す。sleep 中も ctx.Done() を監視する。
	var retryBackoff time.Duration

	for {
		// ループ先頭で必ずキャンセルを確認する (P1)。
		// これが無いと、ctx キャンセル後のエラー continue が無律速の密ループになる。
		if err := ctx.Err(); err != nil {
			logger.Printf("コンテキストがキャンセルされたため、タスクを終了します: %v", err)
			return
		}

		if err := checkDiskSpace(task.SaveRootDirectory, safetyStopMinDiskGB); err != nil {
			logger.Printf("CRITICAL: ディスク空き容量のチェックに失敗しました: %v。タスクを一時停止します。", err)
			if !sendStatus(ctx, statusCh, AppStatus{TaskName: task.TaskName, State: StateError, Detail: fmt.Sprintf("ディスク容量不足: %v", err), HasError: true}) {
				logger.Println("シャットダウンシグナルを受信しました。タスクを終了します。")
				return
			}
			retryBackoff = nextBackoff(retryBackoff)
			if !sleepWithContext(ctx, retryBackoff) {
				logger.Println("シャットダウンシグナルを受信しました。タスクを終了します。")
				return
			}
			continue
		}

		if !sendStatus(ctx, statusCh, AppStatus{TaskName: task.TaskName, State: StateRunning, Detail: fmt.Sprintf("タスク '%s' を実行中...", task.TaskName), IsWatching: isWatchMode}) {
			logger.Println("シャットダウンシグナルを受信しました。タスクを終了します。")
			return
		}

		logger.Println("一次フィルタリングを開始します...")
		targetThreads, err := primaryFiltering(ctx, task, client, siteAdapter)
		if err != nil {
			logger.Printf("ERROR: 一次フィルタリングに失敗しました: %v。次のサイクルで再試行します。", err)
			retryBackoff = nextBackoff(retryBackoff)
			if !sleepWithContext(ctx, retryBackoff) {
				logger.Println("シャットダウンシグナルを受信しました。タスクを終了します。")
				return
			}
			continue
		}
		retryBackoff = 0

		if len(targetThreads) == 0 {
			logger.Println("新しい対象スレッドは見つかりませんでした。")
			if !isWatchMode {
				break
			}
		} else {
			logger.Printf("%d件の新しい対象スレッドが見つかりました。", len(targetThreads))

			var threadWg sync.WaitGroup
			maxConcurrentDownloads := task.MaxConcurrentDownloads
			if maxConcurrentDownloads <= 0 {
				maxConcurrentDownloads = 4
			}
			threadSemaphore := make(chan struct{}, maxConcurrentDownloads)

			for _, th := range targetThreads {
				select {
				case <-ctx.Done():
					logger.Println("シャットダウンシグナルにより、新規スレッドの処理を中止します。")
					goto end_loop
				default:
				}

				threadWg.Add(1)
				threadSemaphore <- struct{}{}

				go func(th model.ThreadInfo) {
					defer threadWg.Done()
					defer func() { <-threadSemaphore }()
					result := ArchiveSingleThread(ctx, client, siteAdapter, task, th, logger)
					if result.Error != nil {
						logger.Printf("ERROR: スレッド %s のアーカイブに失敗しました: %v", th.ID, result.Error)
					}

					// 統計情報の更新を送信 (ctx キャンセル時は送信せずに戻る)
					if result.Success {
						sendStatus(ctx, statusCh, AppStatus{
							TaskName: task.TaskName,
							State:    StateRunning,
							Stats: &SessionStats{
								ThreadsArchived:   1,
								FilesDownloaded:   result.FilesDownloaded,
								TotalBytesWritten: result.BytesWritten,
							},
							IsWatching: isWatchMode,
						})
					}
				}(th)
			}
		end_loop:

			threadWg.Wait()
			logger.Println("今回の実行サイクルが完了しました。")
		}

		if !isWatchMode {
			break
		}

		// 監視モードの場合、次のチェックまで待機
		interval := time.Duration(task.WatchIntervalMillis) * time.Millisecond
		if interval <= 0 {
			interval = 15 * time.Minute
		}
		nextRun := time.Now().Add(interval)
		logger.Printf("次のチェックまで %v 待機します... (予定: %s)", interval, nextRun.Format("15:04:05"))

		// NEXT_RUN:Timestamp 形式で通知 (ctx キャンセル時は送信せずに終了)
		if !sendStatus(ctx, statusCh, AppStatus{
			TaskName:   task.TaskName,
			State:      StateWatching,
			Detail:     fmt.Sprintf("NEXT_RUN:%d", nextRun.Unix()),
			IsWatching: true,
		}) {
			logger.Println("シャットダウンシグナルを受信しました。タスクを終了します。")
			return
		}

		if !sleepWithContext(ctx, interval) {
			logger.Println("シャットダウンシグナルを受信しました。タスクを終了します。")
			return
		}
	}

	logger.Println("タスクを終了します。")
}

// エラー再試行のバックオフ (P1)。
const (
	errorBackoffInitial = 5 * time.Second
	errorBackoffMax     = 30 * time.Second
)

// nextBackoff は次のバックオフ時間を返します (5s → 10s → 20s → 30s 上限)。
func nextBackoff(current time.Duration) time.Duration {
	if current <= 0 {
		return errorBackoffInitial
	}
	next := current * 2
	if next > errorBackoffMax {
		return errorBackoffMax
	}
	return next
}

// sendStatus は ctx を見ながら statusCh へ送信します (P1)。
// statusCh が nil の場合は何もしない。キャンセルで送信できなかった場合は false。
func sendStatus(ctx context.Context, statusCh chan<- AppStatus, status AppStatus) bool {
	if statusCh == nil {
		return true
	}
	select {
	case statusCh <- status:
		return true
	case <-ctx.Done():
		return false
	}
}

// sleepWithContext は d だけ待機し、ctx がキャンセルされたら false を返します。
func sleepWithContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func primaryFiltering(ctx context.Context, task config.Task, client *network.Client, siteAdapter adapter.SiteAdapter) ([]model.ThreadInfo, error) {
	catalogURL, err := siteAdapter.BuildCatalogURL(task.TargetBoardURL)
	if err != nil {
		return nil, fmt.Errorf("カタログURLの構築に失敗しました (base_url=%s, adapter=%s): %w", task.TargetBoardURL, task.SiteAdapter, err)
	}

	catalogHTMLString, err := client.Get(ctx, catalogURL)
	if err != nil {
		// 4chan の If-Modified-Since で 304 が返った場合は「更新なし = 候補ゼロ件」で
		// 正常終了する (エラーでもリトライ対象でもない)。
		if errors.Is(err, network.ErrNotModified) {
			return nil, nil
		}
		return nil, fmt.Errorf("カタログHTMLの取得に失敗しました (url=%s, task=%s): %w", catalogURL, task.TaskName, err)
	}
	catalogHTML := []byte(catalogHTMLString)

	// board を引数で受け取れるアダプタ (4chan) は専用経路、未実装 (ふたば) は従来経路。
	candidateThreads, err := adapter.ParseCatalogWithBoard(siteAdapter, catalogURL, catalogHTML)
	if err != nil {
		return nil, fmt.Errorf("カタログHTMLの解析に失敗しました (size=%d bytes, task=%s): %w", len(catalogHTML), task.TaskName, err)
	}

	// 履歴チェックは削除（増分アーカイブに対応するため、全スレッドを候補とする）
	// 更新が必要かどうかはArchiveSingleThread内でスナップショットを使って判定

	var targetThreads []model.ThreadInfo
	for _, thread := range candidateThreads {
		// デバッグログ: スレッドのタイトル確認
		// log.Printf("DEBUG: 候補スレッド ID=%s, Title='%s'", thread.ID, thread.Title)

		matchText := thread.Title
		if thread.SearchText != "" {
			matchText = thread.SearchText
		}
		matchKeyword := matchesSearchKeyword(matchText, task.SearchKeyword, task.SearchKeywords)
		exclude := containsAny(matchText, task.ExcludeKeywords)

		// カタログ時点でメディア数が分かる場合 (4chan) は、スレッド取得前に絞る。
		if task.MinimumMediaCount > 0 && thread.MediaCount > 0 && thread.MediaCount < task.MinimumMediaCount {
			continue
		}

		if matchKeyword && !exclude {
			// log.Printf("DEBUG: スレッド %s ('%s') は条件に一致しました。", thread.ID, thread.Title)
			targetThreads = append(targetThreads, thread)
		}
		// else {
		// 	log.Printf("DEBUG: スレッド %s ('%s') は除外されました (Match=%v, Exclude=%v)", thread.ID, thread.Title, matchKeyword, exclude)
		// }
	}

	return targetThreads, nil
}

// matchesSearchKeyword は、スレッドタイトルが検索条件に一致するかを判定します。
// SearchKeywords（複数指定によるOR検索）が設定されていればそちらを優先し、
// いずれか1つでもタイトルに含まれれば一致とみなします。
// SearchKeywordsが空の場合は、従来のSearchKeyword（単一キーワード、後方互換用）に
// フォールバックします。どちらも空文字列/空リストの場合は、全スレッドに一致します。
func matchesSearchKeyword(title string, single string, orKeywords []string) bool {
	if len(orKeywords) > 0 {
		return containsAny(title, orKeywords)
	}
	return single == "" || containsFold(title, single)
}

// containsAny は、sの中にsubstringsのいずれか1つでも含まれていればtrueを返します。
// exclude_keywords（除外）とsearch_keywords（OR検索）の両方がこの関数を通るため、
// ここを直せば両方に大文字小文字非区別が効きます。
func containsAny(s string, substrings []string) bool {
	for _, sub := range substrings {
		if containsFold(s, sub) {
			return true
		}
	}
	return false
}

// containsFold は、大文字小文字を区別せずにsがsubを含むかを判定します。
// 判定は部分一致（strings.Contains相当）なので、全体一致比較専用の
// strings.EqualFoldは使えません。タイトルとキーワードの双方をToLowerしてから
// 部分一致を取ります。ToLowerは日本語の文字を変化させないため、
// 日本語キーワードは従来通り一致します。
func containsFold(s string, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

func checkDiskSpace(_ string, _ float64) error {
	return nil
}
