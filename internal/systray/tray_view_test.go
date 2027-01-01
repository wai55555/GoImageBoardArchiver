package systray

import (
	"testing"
	"time"
)

func TestTrayViewEqual(t *testing.T) {
	t.Parallel()
	base := trayView{
		iconState:    "実行中",
		tooltip:      "GIBA: 実行中",
		stateTitle:   "状態: 実行中",
		detailTitle:  "詳細: x",
		sessionTitle: "セッション: y",
		watchChecked: true,
		runDisabled:  true,
		pauseTitle:   "すべての活動を一時停止",
	}
	same := base
	if !base.equal(same) {
		t.Error("同一内容なのに equal が false")
	}
	diff := base
	diff.iconState = "監視中"
	if base.equal(diff) {
		t.Error("iconState が異なるのに equal が true")
	}
	diff2 := base
	diff2.detailTitle = "詳細: z"
	if base.equal(diff2) {
		t.Error("detailTitle が異なるのに equal が true")
	}
}

func TestShouldApplyTrayUpdate(t *testing.T) {
	t.Parallel()
	now := time.Now()
	min := 250 * time.Millisecond

	if ok, _ := shouldApplyTrayUpdate(now, time.Time{}, min); !ok {
		t.Error("初回 (last がゼロ値) は即時適用すべき")
	}
	if ok, wait := shouldApplyTrayUpdate(now, now.Add(-50*time.Millisecond), min); ok || wait != 200*time.Millisecond {
		t.Errorf("50ms 経過: ok=%v wait=%v, want false/200ms", ok, wait)
	}
	if ok, _ := shouldApplyTrayUpdate(now, now.Add(-min), min); !ok {
		t.Error("最小間隔ちょうど経過なら適用すべき")
	}
	if ok, _ := shouldApplyTrayUpdate(now, now.Add(-1*time.Second), min); !ok {
		t.Error("最小間隔超過なら適用すべき")
	}
}
