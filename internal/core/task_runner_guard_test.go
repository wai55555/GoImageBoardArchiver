package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"GoImageBoardArchiver/internal/config"
)

func probeConfigTask(baseURL string) config.Task {
	return config.Task{
		TaskName:              "probe",
		SiteAdapter:           "futaba",
		TargetBoardURL:        baseURL,
		SaveRootDirectory:     "downloads_probe_should_not_be_used",
		WatchIntervalMillis:   300000,
		FutabaCatalogSettings: &config.FutabaCatalogSettings{Cols: 9, Rows: 100, TitleLength: 20},
	}
}

// redirectStdout はテスト中のログ出力を /dev/null へ逃がします。
func redirectStdout(t *testing.T) {
	t.Helper()
	devnull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("devnull を開けませんでした: %v", err)
	}
	old := os.Stdout
	os.Stdout = devnull
	t.Cleanup(func() {
		os.Stdout = old
		_ = devnull.Close()
	})
}

// TestNextBackoffSequence は P1 のバックオフ (5s→10s→20s→30s 上限) を検証します。
func TestNextBackoffSequence(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   time.Duration
		want time.Duration
	}{
		{0, 5 * time.Second},
		{5 * time.Second, 10 * time.Second},
		{10 * time.Second, 20 * time.Second},
		{20 * time.Second, 30 * time.Second},
		{30 * time.Second, 30 * time.Second},
	}
	for _, c := range cases {
		if got := nextBackoff(c.in); got != c.want {
			t.Errorf("nextBackoff(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

// TestSendStatusUnblocksOnCancel は P1 の statusCh 送信がキャンセルで抜けられることを検証します。
func TestSendStatusUnblocksOnCancel(t *testing.T) {
	t.Parallel()
	ch := make(chan AppStatus) // 受信者なし (満杯扱い)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	done := make(chan bool, 1)
	go func() {
		done <- sendStatus(ctx, ch, AppStatus{})
	}()
	select {
	case ok := <-done:
		if ok {
			t.Fatal("キャンセル済み ctx なのに送信成功と報告された")
		}
	case <-time.After(1 * time.Second):
		t.Fatal("キャンセル済み ctx で sendStatus がブロックした")
	}

	if !sendStatus(ctx, nil, AppStatus{}) {
		t.Fatal("statusCh が nil のときは true を返すべき")
	}
}

// TestExecuteTaskStopsImmediatelyWhenCancelled は P1 の修正で、
// キャンセル済み ctx では密ループに入らず 1 秒以内に終了することを検証します。
func TestExecuteTaskStopsImmediatelyWhenCancelled(t *testing.T) {
	redirectStdout(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	statusCh := make(chan AppStatus, 8)
	var sent int64
	done := make(chan struct{})
	task := probeConfigTask("https://may.2chan.net/b/")
	netSettings := config.NetworkSettings{UserAgent: "probe", PerDomainIntervalMillis: map[string]int{"may.2chan.net": 1000}}

	go func() {
		defer close(done)
		ExecuteTask(ctx, task, netSettings, 10, true, statusCh)
	}()

	select {
	case <-done:
	case <-time.After(1 * time.Second):
		t.Fatal("キャンセル済み ctx で ExecuteTask が 1 秒以内に終了しなかった")
	}

	for {
		select {
		case <-statusCh:
			atomic.AddInt64(&sent, 1)
		default:
			if n := atomic.LoadInt64(&sent); n > 2 {
				t.Fatalf("キャンセル済みなのに status が %d 件送信された", n)
			}
			return
		}
	}
}

// TestExecuteTaskNextRunSendUnblocksOnCancel は NEXT_RUN 通知の送信が
// ctx キャンセルで抜けられること (raw 送信に戻っていないこと) を検証します。
func TestExecuteTaskNextRunSendUnblocksOnCancel(t *testing.T) {
	redirectStdout(t)

	// 空のカタログを返す → 対象スレッド 0 件 → 監視モードなので NEXT_RUN 通知へ進む。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(""))
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	task := probeConfigTask(srv.URL + "/b/")
	task.WatchIntervalMillis = 60000
	netSettings := config.NetworkSettings{UserAgent: "probe", PerDomainIntervalMillis: map[string]int{"127.0.0.1": 1}}

	// 1 件目 (StateRunning) だけ受け取り、その後は受信しない。
	// NEXT_RUN 通知は受信者不在でブロックするので、ctx キャンセルで抜けられるはず。
	statusCh := make(chan AppStatus)
	firstReceived := make(chan AppStatus, 1)
	go func() {
		firstReceived <- <-statusCh
	}()

	done := make(chan struct{})
	go func() {
		defer close(done)
		ExecuteTask(ctx, task, netSettings, 10, true, statusCh)
	}()

	select {
	case <-firstReceived:
	case <-time.After(2 * time.Second):
		t.Fatal("最初の status が届かなかった")
	}

	// NEXT_RUN 送信でブロックするまで少し待つ。
	time.Sleep(200 * time.Millisecond)
	cancel()

	select {
	case <-done:
	case <-time.After(1 * time.Second):
		t.Fatal("NEXT_RUN 通知の送信が ctx キャンセルで抜けられなかった")
	}
}

// TestExecuteTaskAbortsOnCancelDuringCatalogFetch は、カタログ取得中にキャンセルされたとき、
// 密ループに入らず速やかに終了し、status 送信数も定数以下であることを検証します。
func TestExecuteTaskAbortsOnCancelDuringCatalogFetch(t *testing.T) {
	redirectStdout(t)

	reqStarted := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case reqStarted <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	statusCh := make(chan AppStatus, 64)
	task := probeConfigTask(srv.URL + "/b/")
	netSettings := config.NetworkSettings{UserAgent: "probe", PerDomainIntervalMillis: map[string]int{"127.0.0.1": 1}}

	done := make(chan struct{})
	go func() {
		defer close(done)
		ExecuteTask(ctx, task, netSettings, 10, true, statusCh)
	}()

	select {
	case <-reqStarted:
	case <-time.After(1 * time.Second):
		t.Fatal("カタログ取得が開始されなかった")
	}

	cancel()
	cancelledAt := time.Now()
	select {
	case <-done:
	case <-time.After(1 * time.Second):
		t.Fatal("キャンセル後 1 秒以内に ExecuteTask が終了しなかった (密ループの疑い)")
	}
	if elapsed := time.Since(cancelledAt); elapsed > time.Second {
		t.Fatalf("終了まで %v かかった (want <= 1s)", elapsed)
	}

	var sent int
	for {
		select {
		case <-statusCh:
			sent++
		default:
			if sent > 10 {
				t.Fatalf("status 送信数が多すぎる: %d (want <= 10)", sent)
			}
			return
		}
	}
}
