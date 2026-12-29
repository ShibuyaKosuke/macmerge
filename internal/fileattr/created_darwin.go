package fileattr

import (
	"io/fs"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// KeepCreatedAndACL は、上書きされるファイル from の作成日とアクセス権のリスト（ACL）を、入れ替えるファイル to に移す。
// info は from の情報。移せないもの（対応していないディスクなど）は飛ばし、空き容量が足りないときだけエラーにする。
//
// ACL は、書き込みや削除を禁止していることもある。to に手を加え終えて、入れ替える直前に呼ぶ。
// そのあとで to を消すときは、先に DropACL を呼ぶ。
func KeepCreatedAndACL(from string, info fs.FileInfo, to string) error {
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Birthtimespec.Sec > 0 { // 作成日の無いディスクでは 0
		created := unix.Timespec{Sec: st.Birthtimespec.Sec, Nsec: st.Birthtimespec.Nsec}
		list := unix.Attrlist{Bitmapcount: unix.ATTR_BIT_MAP_COUNT, Commonattr: unix.ATTR_CMN_CRTIME}
		buf := unsafe.Slice((*byte)(unsafe.Pointer(&created)), unsafe.Sizeof(created))
		if err := unix.Setattrlist(to, &list, buf, unix.FSOPT_NOFOLLOW); NoSpace(err) {
			return err
		}
	}
	if err := keepACL(from, to); NoSpace(err) {
		return err
	}
	return nil
}

// DropACL は、path の ACL を外す。削除を禁止する ACL が付いていると、書き込みに失敗したあとの片付けができない。
func DropACL(path string) { _ = dropACL(path) }
