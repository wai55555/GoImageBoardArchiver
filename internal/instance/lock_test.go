package instance

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestAcquirePreventsDoubleStart(t *testing.T) {
	name := fmt.Sprintf("GIBA_test_%d_%d", os.Getpid(), time.Now().UnixNano())

	release, err := Acquire(name)
	if err != nil {
		t.Fatalf("1 回目の Acquire が失敗しました: %v", err)
	}

	// 2 回目は ErrAlreadyRunning で失敗し、既存ロックに影響しない。
	if _, err := Acquire(name); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("2 回目の Acquire: got %v, want ErrAlreadyRunning", err)
	}

	// 1 回目を解放すれば再取得できる。
	release()
	release2, err := Acquire(name)
	if err != nil {
		t.Fatalf("解放後の Acquire が失敗しました: %v", err)
	}
	release2()
}
