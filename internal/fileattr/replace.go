package fileattr

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// ErrUndeletable は、削除を禁止する ACL を外せず（ほかの人のファイルなど）、入れ替えられないときのエラー。何も変えていない。
var ErrUndeletable = errors.New("削除を禁止するアクセス権（ACL）が付いていて、外す権限がないため、書き換えられません")

// ErrACLLost は、入れ替えたあとで、ACL を付け直せなかったときのエラー。中身は、新しいものになっている。
var ErrACLLost = errors.New("新しい中身は書き込めましたが、アクセス権（ACL）を元に戻せませんでした。\nFinder の「情報を見る」の「共有とアクセス権」を確かめてください")

// Replace は、書き終えた一時ファイル tmp を、dst と入れ替える。
// old は今の dst の情報（無ければ nil）。あれば、その作成日とアクセス権のリスト（ACL）を引き継ぐ。
// 作成日は、更新日を過去にすると一緒に変わる。tmp に手を加え終えてから呼ぶ。
//
// ErrACLLost のほかのエラーでは、dst の中身は元のまま残る。tmp の片付けは、呼んだ側が Remove でする。
func Replace(tmp, dst string, old fs.FileInfo) error {
	if old != nil {
		if err := keepCreated(old, tmp); NoSpace(err) {
			return err
		}
	}
	return replace(system, tmp, dst, old != nil)
}

// Remove は、一時ファイル tmp を消す。フォルダから、削除を禁止する ACL が自動で付いていることがあるので、先に外す。
func Remove(tmp string) {
	_ = system.setACL(tmp, nil)
	_ = os.Remove(tmp)
}

// acl は、読み取った ACL。付いていないときは nil。
type acl interface {
	deniesDelete() bool // だれかに削除を禁止しているか
	free()
}

// ops は、入れ替えに使う OS の操作。テストで差し替える。
type ops struct {
	getACL func(path string) (acl, error)
	setACL func(path string, a acl) error // nil なら外す
	rename func(from, to string) error
}

// replace は、dst の ACL（overwrite でないときは、フォルダから自動で tmp に付いた ACL）を残して、tmp を dst と入れ替える。
//
// ふつうは、先に tmp に ACL を付けるので、入れ替えは一度で終わる。
// 削除を禁止する ACL では、Mac は tmp の移動も dst の入れ替えも断る。そのときだけ、ACL を外して入れ替え、すぐに付け直す。
// dst に直接書き込めば ACL を外さずに済むが、途中で失敗すると元の中身を失うので、そうしない。
func replace(sys ops, tmp, dst string, overwrite bool) error {
	from := tmp
	if overwrite {
		from = dst
	}
	keep, err := sys.getACL(from)
	if err != nil {
		return sys.rename(tmp, dst) // ACL に対応していないディスクなど
	}
	if keep != nil {
		defer keep.free()
	}
	if keep == nil || !keep.deniesDelete() {
		if overwrite {
			if err := sys.setACL(tmp, keep); NoSpace(err) {
				return err
			}
		}
		return sys.rename(tmp, dst)
	}

	if err := sys.setACL(tmp, nil); err != nil {
		return fmt.Errorf("%w（%w）", ErrUndeletable, err)
	}
	if overwrite {
		if err := sys.setACL(dst, nil); err != nil {
			return fmt.Errorf("%w（%w）", ErrUndeletable, err)
		}
	}
	if err := sys.rename(tmp, dst); err != nil {
		if overwrite {
			if aclErr := sys.setACL(dst, keep); aclErr != nil {
				err = fmt.Errorf("%w\nアクセス権（ACL）も元に戻せませんでした（%w）", err, aclErr)
			}
		}
		return err
	}
	if err := sys.setACL(dst, keep); err != nil {
		return fmt.Errorf("%w（%w）", ErrACLLost, err)
	}
	return nil
}
