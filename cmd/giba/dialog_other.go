//go:build !windows

package main

// showErrorDialog は Windows 以外では何もしません (ログのみ)。
func showErrorDialog(title, message string) {
	_ = title
	_ = message
}
