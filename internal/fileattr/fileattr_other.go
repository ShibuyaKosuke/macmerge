//go:build !darwin && !linux

// Package fileattr は、ファイルを入れ替えるときに、中身のほかの情報（持ち主、Finder のタグなど）を引き継ぐ。
package fileattr

import (
	"errors"
	"io/fs"
	"syscall"
)

// NoSpace は、空き容量が足りないときのエラーかどうかを返す。
func NoSpace(err error) bool { return errors.Is(err, syscall.ENOSPC) }

// Keep は、この OS では何も引き継がない。
func Keep(string, fs.FileInfo, string) error { return nil }
