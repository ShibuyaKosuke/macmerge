//go:build darwin || linux

package folder

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func noSpace(err error) bool {
	return errors.Is(err, unix.ENOSPC) || errors.Is(err, unix.EDQUOT)
}

// keepAttrs は、上書きされるファイル from の持ち主と拡張属性（Finder のタグなど）を、入れ替えるファイル to に移す。
// 移せないもの（システムが管理する属性など）は飛ばし、空き容量が足りないときだけエラーにする。
func keepAttrs(from string, info fs.FileInfo, to string) error {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		if os.Chown(to, int(st.Uid), int(st.Gid)) != nil {
			_ = os.Chown(to, -1, int(st.Gid)) // 持ち主は管理者しか変えられない
		}
	}
	names, err := readAttr(func(buf []byte) (int, error) { return unix.Listxattr(from, buf) })
	if err != nil {
		return nil
	}
	for _, b := range bytes.Split(names, []byte{0}) {
		name := string(b)
		if name == "" {
			continue
		}
		value, err := readAttr(func(buf []byte) (int, error) { return unix.Getxattr(from, name, buf) })
		if err != nil {
			continue
		}
		if err := unix.Setxattr(to, name, value, 0); noSpace(err) {
			return err
		}
	}
	return nil
}

// readAttr は、長さを調べてから読む。
func readAttr(read func([]byte) (int, error)) ([]byte, error) {
	n, err := read(nil)
	if err != nil || n == 0 {
		return nil, err
	}
	buf := make([]byte, n)
	n, err = read(buf)
	if err != nil {
		return nil, err
	}
	return buf[:n], nil
}
