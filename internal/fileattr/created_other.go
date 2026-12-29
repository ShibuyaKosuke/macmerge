//go:build !darwin

package fileattr

import "io/fs"

// KeepCreatedAndACL は、Mac だけの処理。Linux の ACL は拡張属性なので、Keep が引き継ぐ。作成日は、変える方法が無い。
func KeepCreatedAndACL(string, fs.FileInfo, string) error { return nil }

// DropACL は、Mac だけの処理。
func DropACL(string) {}
