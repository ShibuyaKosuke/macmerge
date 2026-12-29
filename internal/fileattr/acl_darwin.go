//go:build cgo

package fileattr

/*
#include <errno.h>
#include <stdlib.h>
#include <sys/types.h>
#include <sys/acl.h>

// どちらの関数も、成功なら 0、失敗なら errno を返す。

static int macmerge_drop_acl(const char *path) {
	acl_t acl = acl_get_file(path, ACL_TYPE_EXTENDED);
	if (acl == NULL) {
		return errno == ENOENT ? 0 : errno; // ENOENT は、ACL が付いていないという意味
	}
	acl_free(acl);
	acl = acl_init(0);
	if (acl == NULL) {
		return errno;
	}
	int err = acl_set_file(path, ACL_TYPE_EXTENDED, acl) == 0 ? 0 : errno;
	acl_free(acl);
	return err;
}

static int macmerge_keep_acl(const char *from, const char *to) {
	acl_t acl = acl_get_file(from, ACL_TYPE_EXTENDED);
	if (acl == NULL) {
		// 新しいファイルには、フォルダの ACL が自動で付くことがある。元のファイルに無いなら外す
		return errno == ENOENT ? macmerge_drop_acl(to) : errno;
	}
	int err = acl_set_file(to, ACL_TYPE_EXTENDED, acl) == 0 ? 0 : errno;
	acl_free(acl);
	return err;
}
*/
import "C"

import (
	"syscall"
	"unsafe"
)

func keepACL(from, to string) error {
	cfrom, cto := C.CString(from), C.CString(to)
	defer C.free(unsafe.Pointer(cfrom))
	defer C.free(unsafe.Pointer(cto))
	return errno(C.macmerge_keep_acl(cfrom, cto))
}

func dropACL(path string) error {
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	return errno(C.macmerge_drop_acl(cpath))
}

func errno(code C.int) error {
	if code == 0 {
		return nil
	}
	return syscall.Errno(code)
}
