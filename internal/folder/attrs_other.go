//go:build !darwin && !linux

package folder

import (
	"errors"
	"io/fs"
	"syscall"
)

func noSpace(err error) bool { return errors.Is(err, syscall.ENOSPC) }

func keepAttrs(string, fs.FileInfo, string) error { return nil }
