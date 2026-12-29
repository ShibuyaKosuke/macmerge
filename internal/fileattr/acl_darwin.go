//go:build cgo

package fileattr

/*
#include <errno.h>
#include <stdlib.h>
#include <sys/types.h>
#include <sys/acl.h>

// macmerge_get_acl と macmerge_set_acl は、成功なら 0、失敗なら errno を返す。

// ACL が付いていなければ、*out は NULL になる。
static int macmerge_get_acl(const char *path, acl_t *out) {
	*out = acl_get_file(path, ACL_TYPE_EXTENDED);
	return *out != NULL || errno == ENOENT ? 0 : errno; // ENOENT は、ACL が付いていないという意味
}

// acl が NULL なら、付いている ACL を外す。
static int macmerge_set_acl(const char *path, acl_t acl) {
	if (acl != NULL) {
		return acl_set_file(path, ACL_TYPE_EXTENDED, acl) == 0 ? 0 : errno;
	}
	int err = macmerge_get_acl(path, &acl);
	if (err != 0 || acl == NULL) {
		return err;
	}
	acl_free(acl);
	acl = acl_init(0);
	if (acl == NULL) {
		return errno;
	}
	err = acl_set_file(path, ACL_TYPE_EXTENDED, acl) == 0 ? 0 : errno;
	acl_free(acl);
	return err;
}

static int macmerge_denies_delete(acl_t acl) {
	acl_entry_t entry;
	// Mac の acl_get_entry は、項目があれば 0 を返す（Linux では 1）
	for (int id = ACL_FIRST_ENTRY; acl_get_entry(acl, id, &entry) == 0; id = ACL_NEXT_ENTRY) {
		acl_tag_t tag;
		acl_permset_t perms;
		if (acl_get_tag_type(entry, &tag) == 0 && tag == ACL_EXTENDED_DENY &&
			acl_get_permset(entry, &perms) == 0 && acl_get_perm_np(perms, ACL_DELETE) == 1) {
			return 1;
		}
	}
	return 0;
}
*/
import "C"

import (
	"os"
	"syscall"
	"unsafe"
)

var system = ops{getACL: getACL, setACL: setACL, rename: os.Rename}

type fileACL struct{ p C.acl_t }

func (a fileACL) deniesDelete() bool { return C.macmerge_denies_delete(a.p) != 0 }

func (a fileACL) free() { C.acl_free(unsafe.Pointer(a.p)) }

func getACL(path string) (acl, error) {
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	var p C.acl_t
	if err := errno(C.macmerge_get_acl(cpath, &p)); err != nil || p == nil {
		return nil, err
	}
	return fileACL{p}, nil
}

func setACL(path string, a acl) error {
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	var p C.acl_t
	if a != nil {
		p = a.(fileACL).p
	}
	return errno(C.macmerge_set_acl(cpath, p))
}

func errno(code C.int) error {
	if code == 0 {
		return nil
	}
	return syscall.Errno(code)
}
