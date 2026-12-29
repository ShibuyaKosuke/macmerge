//go:build !darwin

package fileattr

import "io/fs"

// keepCreated は、Mac だけの処理。Linux には、作成日を変える方法が無い。
func keepCreated(fs.FileInfo, string) error { return nil }
