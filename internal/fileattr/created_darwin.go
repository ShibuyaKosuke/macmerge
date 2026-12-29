package fileattr

import (
	"io/fs"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// keepCreated は、上書きされるファイルの情報 old にある作成日を、入れ替えるファイル to に移す。
func keepCreated(old fs.FileInfo, to string) error {
	st, ok := old.Sys().(*syscall.Stat_t)
	if !ok || st.Birthtimespec.Sec <= 0 { // 作成日の無いディスクでは 0
		return nil
	}
	created := unix.Timespec{Sec: st.Birthtimespec.Sec, Nsec: st.Birthtimespec.Nsec}
	list := unix.Attrlist{Bitmapcount: unix.ATTR_BIT_MAP_COUNT, Commonattr: unix.ATTR_CMN_CRTIME}
	buf := unsafe.Slice((*byte)(unsafe.Pointer(&created)), unsafe.Sizeof(created))
	return unix.Setattrlist(to, &list, buf, unix.FSOPT_NOFOLLOW)
}
