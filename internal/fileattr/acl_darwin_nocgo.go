//go:build darwin && !cgo

package fileattr

// ACL を扱う標準の関数は C からしか呼べない。cgo なしで作るのは、ファイルを保存しない macmerge-cli だけ。

func keepACL(string, string) error { return nil }

func dropACL(string) error { return nil }
