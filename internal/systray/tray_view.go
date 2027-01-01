package systray

import "time"

// trayMinUpdateInterval は status 由来のトレイ UI 更新の最小間隔です (P4)。
// 密ループや高頻度 status でも systray ネイティブ呼び出しが暴走しないようにする。
const trayMinUpdateInterval = 250 * time.Millisecond

// trayView はトレイに反映する表示内容のスナップショットです。
// 同一内容の再適用をスキップするため、比較可能な値だけを持つ。
type trayView struct {
	iconState    string
	tooltip      string
	stateTitle   string
	detailTitle  string
	sessionTitle string
	watchChecked bool
	runDisabled  bool
	pauseTitle   string
}

// equal は表示内容が同一かを返します。
// アイコンデータは iconState ごとに固定なので iconState の一致で判定する。
func (v trayView) equal(o trayView) bool {
	return v.iconState == o.iconState &&
		v.tooltip == o.tooltip &&
		v.stateTitle == o.stateTitle &&
		v.detailTitle == o.detailTitle &&
		v.sessionTitle == o.sessionTitle &&
		v.watchChecked == o.watchChecked &&
		v.runDisabled == o.runDisabled &&
		v.pauseTitle == o.pauseTitle
}

// shouldApplyTrayUpdate は now 時点で適用してよいかと、適用不可の場合の残り待ち時間を返します。
func shouldApplyTrayUpdate(now, last time.Time, min time.Duration) (bool, time.Duration) {
	if last.IsZero() {
		return true, 0
	}
	elapsed := now.Sub(last)
	if elapsed >= min {
		return true, 0
	}
	return false, min - elapsed
}
