// Package instance は単一起動ロック (二重起動防止) を提供します。
//
// Windows では名前付き mutex、その他 OS ではロックファイル (flock) を使います。
// 二重起動時は既存プロセスへ影響を与えず、ErrAlreadyRunning を返して終了します。
package instance

import "errors"

// ErrAlreadyRunning は既に別インスタンスが起動していることを表します。
var ErrAlreadyRunning = errors.New("既に別の GIBA が起動しています")
