//go:build !darwin || !cgo

package fileattr

import "os"

// Mac の ACL だけを扱う。Linux の ACL は拡張属性なので、Keep が引き継ぐ。
// Mac で ACL を扱う標準の関数は C からしか呼べない。cgo なしで作るのは、ファイルを保存しない macmerge-cli だけ。
var system = ops{
	getACL: func(string) (acl, error) { return nil, nil },
	setACL: func(string, acl) error { return nil },
	rename: os.Rename,
}
