package folder

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/ShibuyaKosuke/macmerge/internal/fileattr"
)

// ErrDestChanged は、コピーしている間に、ほかのアプリがコピー先を変えていたときのエラー。
var ErrDestChanged = errors.New("コピー中に、ほかのアプリがコピー先を変更しました。再スキャンしてください")

// CopyFile は src を dst へ上書きコピーする（必要ならフォルダも作る）。
// 両方が同じ実体を指すときは、何も変えずに ErrSameFile を返す。
// dst がリンクのときも、気づかないうちにリンク先を書き換えないように断る。書き込む場所は Resolve で調べる。
//
// 中身は、同じフォルダに作った一時ファイルに全部書けてから、dst と入れ替える。
// ディスクがいっぱいになるなど、途中で失敗したときは、dst は元のまま残る（fileattr.ErrACLLost だけは、入れ替えたあとの失敗）。
// 上書きでは、dst の持ち主、権限、拡張属性（Finder のタグなど）、作成日、ACL を残す。更新日時は src に合わせる。
func CopyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return ErrNotFile
	}
	old, err := checkDest(info, dst)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := replace(in, info, dst, old); err != nil {
		return copyError(err, old != nil)
	}
	return nil
}

// checkDest は、dst に書き込んでよいかを、何も変えずに確かめる。今あるファイルの情報を返す（無ければ nil）。
func checkDest(src fs.FileInfo, dst string) (fs.FileInfo, error) {
	old, err := os.Lstat(dst)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if real, err := os.Stat(dst); err == nil && os.SameFile(src, real) {
		return nil, ErrSameFile
	}
	switch {
	case old.Mode()&fs.ModeSymlink != 0:
		return nil, ErrLinkChanged
	case !old.Mode().IsRegular():
		return nil, ErrNotFile
	}
	// 入れ替えは、書き込みを禁止したファイルでもできてしまう。上書きしてよいかは、開いて確かめる
	f, err := os.OpenFile(dst, os.O_WRONLY, 0)
	if err != nil {
		return nil, err
	}
	return old, f.Close()
}

// replace は、in の中身を一時ファイルに書き終えてから、dst と入れ替える。old は今の dst の情報（無ければ nil）。
func replace(in io.Reader, info fs.FileInfo, dst string, old fs.FileInfo) (err error) {
	perm := info.Mode().Perm()
	if old != nil {
		perm = 0o600 // 書いている間は、ほかの人に見せない。あとで dst に合わせる
	}
	out, err := createTemp(filepath.Dir(dst), perm)
	if err != nil {
		return err
	}
	tmp := out.Name()
	defer func() {
		if err != nil {
			out.Close() // 閉じたあとなら、何も起きない
			fileattr.Remove(tmp)
		}
	}()
	if old != nil {
		if err := fileattr.Keep(dst, old, tmp); err != nil {
			return err
		}
		if err := out.Chmod(old.Mode().Perm()); err != nil {
			return err
		}
	}
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	// ネットワーク上のディスクなどでは、空きが足りないことが、書き終えてから分かる。入れ替える前に確かめる
	if err := out.Sync(); err != nil && !errors.Is(err, errors.ErrUnsupported) && !errors.Is(err, syscall.EINVAL) && !errors.Is(err, syscall.ENOTTY) {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := os.Chtimes(tmp, time.Now(), info.ModTime()); err != nil {
		return err
	}
	if !unchanged(dst, old) {
		return ErrDestChanged
	}
	return fileattr.Replace(tmp, dst, old)
}

// createTemp は、dir に書き込み用の一時ファイルを作る。
// 名前を「.」で始めるのは、アプリが途中で終わって残っても、比較の一覧に出ないようにするため。
// os.CreateTemp は権限を選べず、新しく作るファイルの権限が変わってしまうので使わない。
func createTemp(dir string, perm fs.FileMode) (*os.File, error) {
	for {
		path := filepath.Join(dir, fmt.Sprintf(".macmerge-%016x.tmp", rand.Uint64()))
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
		if !errors.Is(err, fs.ErrExist) {
			return f, err
		}
	}
}

// unchanged は、dst が、調べたときの old のままかを確かめる。
func unchanged(dst string, old fs.FileInfo) bool {
	now, err := os.Lstat(dst)
	if old == nil {
		return errors.Is(err, fs.ErrNotExist)
	}
	return err == nil && os.SameFile(old, now) && old.Size() == now.Size() && old.ModTime().Equal(now.ModTime())
}

// copyError は、途中で失敗したときのエラーを、理由とコピー先の状態が分かる文にする。
func copyError(err error, overwrite bool) error {
	if errors.Is(err, ErrDestChanged) || errors.Is(err, fileattr.ErrACLLost) {
		return err
	}
	state := "コピー先にファイルは作っていません"
	if overwrite {
		state = "コピー先のファイルは元のままです"
	}
	if fileattr.NoSpace(err) {
		if pe := (*fs.PathError)(nil); errors.As(err, &pe) {
			err = pe.Err // 一時ファイルの名前は見せない
		}
		return fmt.Errorf("コピー先の空き容量が足りないため、コピーしませんでした。\n%s。\n\n（%w）", state, err)
	}
	return fmt.Errorf("コピーできませんでした。\n%s。\n\n（%w）", state, err)
}
