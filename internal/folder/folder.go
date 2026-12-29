// Package folder は 2 つのフォルダを再帰的に走査して比較する。
package folder

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Status はファイル 1 件の比較結果。
type Status int

const (
	Identical Status = iota
	Different
	LeftOnly
	RightOnly
	Unreadable // 読めないフォルダやファイルがあり、比べられなかった
)

func (s Status) String() string {
	switch s {
	case Identical:
		return "同一"
	case Different:
		return "相違"
	case LeftOnly:
		return "左のみ"
	case RightOnly:
		return "右のみ"
	default:
		return "比較不可"
	}
}

// Item はフォルダ比較の 1 行。
type Item struct {
	Rel                 string // ルートからの相対パス（区切りは /）
	HasLeft, HasRight   bool
	LeftSize, RightSize int64
	LeftTime, RightTime time.Time
	Left, Right         Entry // 中身の種類とリンク先（無い側はゼロ値）
	Status              Status
}

// Name はファイル名。
func (it Item) Name() string { return filepath.Base(it.Rel) }

// Dir は親フォルダの相対パス。
func (it Item) Dir() string {
	d := filepath.ToSlash(filepath.Dir(it.Rel))
	if d == "" {
		return "."
	}
	return d
}

// UnreadableReason は、比べられなかった理由を、左右それぞれ 1 文ずつで返す（比べられたなら空）。
func (it Item) UnreadableReason() string {
	var s []string
	for _, side := range []struct {
		name string
		e    Entry
	}{{"左", it.Left}, {"右", it.Right}} {
		switch side.e.Kind {
		case UnreadableFolder:
			s = append(s, fmt.Sprintf("%sのフォルダ %s を読めません（%s）。", side.name, side.e.Blocked, Reason(side.e.Err)))
		case UnreadableFile:
			reason := Reason(side.e.Err)
			if missing(side.e.Err) { // 比べている間に消えた
				reason = "ファイルが見つかりません"
			}
			s = append(s, fmt.Sprintf("%sの %s を読めません（%s）。", side.name, side.e.Blocked, reason))
		case Unknown:
			s = append(s, fmt.Sprintf("%sのフォルダ %s を読めないため、この項目が%sにあるか分かりません（%s）。",
				side.name, side.e.Blocked, side.name, Reason(side.e.Err)))
		}
	}
	return strings.Join(s, "")
}

// Kind は、一覧の項目の片側が何かを表す。リンクは、リンク先が何かで分ける。
type Kind int

const (
	File   Kind = iota // ファイル（またはファイルへのリンク）
	Folder             // フォルダへのリンク。反対側がそのリンクのときは、普通のフォルダも
	Broken             // 開けないリンク（リンク切れ、自分自身へ戻るリンク、特殊なファイルへのリンク）

	UnreadableFolder // フォルダはあるが、中を全部は読めない
	UnreadableFile   // ファイルはあるが、中身や大きさを調べられない
	Unknown          // 読めないフォルダの中なので、あるかどうかも分からない（HasLeft / HasRight は false）
)

// Unreadable は、読めなかったために、比べられないものか。
func (k Kind) Unreadable() bool {
	return k == UnreadableFolder || k == UnreadableFile || k == Unknown
}

// Entry は、項目の片側。
type Entry struct {
	Kind Kind
	Link string // リンクに書かれているリンク先（リンクでなければ空）
	Via  bool   // 途中のフォルダがリンクで、実際にはリンク先のフォルダの中にある

	// Kind が Unreadable のとき、どこを読めなかったか
	Blocked string // ルートからの相対パス。Unknown なら、読めなかった親フォルダ
	Err     error  // 読めなかった理由

	size int64
	mod  time.Time
}

// tree は片側のフォルダを調べた結果。キーはルートからの相対パス（区切りは /）。
type tree struct {
	root    string
	entries map[string]Entry
	dirs    map[string]time.Time // 普通のフォルダ
	err     error                // ルートを読めなかった理由（読めれば nil）
}

// scan はルート以下のファイルとリンクを列挙する（隠しファイル・隠しフォルダは除外）。
//
// ルート自体はシンボリックリンクでもよい。その中にあるフォルダへのリンクは、一覧に出すが、たどらない。
// 親へ戻るリンクで終わらなくなったり、同じファイルが何度も並んだりするため。
//
// 読めないものを黙って飛ばすと、空のフォルダや、片側に無いファイルと見分けがつかなくなる。
// 調べている間に消えたもののほかは、読めなかったことを記録する。
func scan(root string) tree {
	t := tree{root: root, entries: map[string]Entry{}, dirs: map[string]time.Time{}}
	// WalkDir は、ルートがシンボリックリンクだと中をたどらないので、リンク先を調べる
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		if _, e := os.Stat(root); e != nil {
			err = e // EvalSymlinks は、自分自身へ戻るリンクを、ほかと見分けられないエラーにする
		}
		t.err = err
		return t
	}
	root = real
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if path == root {
			if t.err = err; err == nil && !d.IsDir() {
				t.err = syscall.ENOTDIR
			}
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return nil
		}
		key := filepath.ToSlash(rel)
		if err != nil { // フォルダを開けない、または途中までしか読めない（2 回目の呼び出し）
			if !missing(err) {
				t.entries[key] = Entry{Kind: UnreadableFolder, Blocked: key, Err: err, mod: t.dirs[key]}
			}
			return nil
		}
		info, err := d.Info()
		if err != nil { // 名前の一覧だけを読めるフォルダの中では、大きさや日時が分からない
			kind := UnreadableFile
			if d.IsDir() {
				kind = UnreadableFolder
			}
			if !missing(err) && (d.IsDir() || d.Type().IsRegular() || d.Type()&fs.ModeSymlink != 0) {
				t.entries[key] = Entry{Kind: kind, Blocked: key, Err: err}
			}
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		switch {
		case d.IsDir():
			t.dirs[key] = info.ModTime()
		case d.Type().IsRegular():
			t.entries[key] = Entry{size: info.Size(), mod: info.ModTime()}
		case d.Type()&fs.ModeSymlink != 0:
			t.entries[key] = readLink(path, info)
		}
		return nil
	})
	return t
}

// missing は、err が「そこには何も無い」という意味かを返す。そうでなければ、あるかどうか分からない。
func missing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP)
}

// readLink はリンク 1 つを調べる。ファイルへのリンクの大きさと日時は、リンク先のもの。
func readLink(path string, link fs.FileInfo) Entry {
	e := Entry{Kind: Broken, mod: link.ModTime()}
	e.Link, _ = os.Readlink(path)
	switch info, err := os.Stat(path); {
	case err != nil:
	case info.IsDir():
		e.Kind = Folder
	case info.Mode().IsRegular():
		e.Kind, e.size, e.mod = File, info.Size(), info.ModTime()
	}
	return e
}

// lookup は、反対側にある項目 key が、この側に別の形であるかを調べる。
// あるかどうか分からないときは、Kind が Unknown の Entry と false を返す。
func (t tree) lookup(key string, other Entry) (Entry, bool) {
	if e, ok := t.entries[key]; ok {
		return e, true
	}
	if mod, ok := t.dirs[key]; ok && (other.Kind == Folder || other.Kind == UnreadableFolder) { // リンクか、読めないフォルダの反対側
		return Entry{Kind: Folder, mod: mod}, true
	}
	// 途中のフォルダがリンクなら、中は一覧に無いが、同じパスで開ける（コピーすると書き換わる）ファイルがある
	for dir := pathpkg.Dir(key); dir != "."; dir = pathpkg.Dir(dir) {
		parent, ok := t.entries[dir]
		switch {
		case !ok:
		case parent.Kind.Unreadable():
			return Entry{Kind: Unknown, Blocked: dir, Err: parent.Err}, false
		case parent.Kind == Folder || parent.Kind == Broken:
			info, err := os.Stat(filepath.Join(t.root, filepath.FromSlash(key)))
			if err != nil && !missing(err) {
				return Entry{Kind: Unknown, Blocked: dir, Err: err}, false
			}
			if err != nil || !info.Mode().IsRegular() {
				return Entry{}, false
			}
			return Entry{Via: true, size: info.Size(), mod: info.ModTime()}, true
		}
	}
	return Entry{}, false
}

// RootError は、比較するフォルダ自体を読めなかったときのエラー。
type RootError struct {
	Side string // "左" か "右"
	Path string
	Err  error
}

func (e *RootError) Error() string {
	return fmt.Sprintf("%sのフォルダを読めません（%s）: %s", e.Side, Reason(e.Err), e.Path)
}

func (e *RootError) Unwrap() error { return e.Err }

// Reason は、フォルダを読めなかった理由を、画面に出す短い言葉にする。
func Reason(err error) string {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return "読む権限がありません"
	case missing(err):
		return "フォルダが見つかりません"
	}
	if pe := (*fs.PathError)(nil); errors.As(err, &pe) {
		err = pe.Err // パスは別に見せる
	}
	return err.Error()
}

// Compare は left と right の両フォルダを比較する。
//
// left か right 自体を読めないときは、比べずに *RootError を返す（両方なら、まとめて返す）。
// 中のフォルダを読めないときは、その行と、反対側にしか見えないその中のファイルを Unreadable にする。
func Compare(left, right string) ([]Item, error) {
	l, r := scan(left), scan(right)
	var errs []error
	if l.err != nil {
		errs = append(errs, &RootError{"左", left, l.err})
	}
	if r.err != nil {
		errs = append(errs, &RootError{"右", right, r.err})
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	keys := slices.Collect(maps.Keys(l.entries))
	for k := range r.entries {
		if _, ok := l.entries[k]; !ok {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return strings.ToLower(keys[i]) < strings.ToLower(keys[j]) })

	items := make([]Item, 0, len(keys))
	for _, k := range keys {
		le, hasL := l.lookup(k, r.entries[k])
		re, hasR := r.lookup(k, l.entries[k])
		it := Item{Rel: k, HasLeft: hasL, HasRight: hasR, Left: le, Right: re,
			LeftSize: le.size, RightSize: re.size, LeftTime: le.mod, RightTime: re.mod}
		switch {
		case le.Kind.Unreadable() || re.Kind.Unreadable():
			it.Status = Unreadable
		case !hasL:
			it.Status = RightOnly
		case !hasR:
			it.Status = LeftOnly
		default:
			same, lerr, rerr := same(le, re, filepath.Join(left, filepath.FromSlash(k)), filepath.Join(right, filepath.FromSlash(k)))
			switch {
			case lerr != nil || rerr != nil:
				it.Status = Unreadable
				it.Left.block(k, lerr)
				it.Right.block(k, rerr)
			case same:
				it.Status = Identical
			default:
				it.Status = Different
			}
		}
		items = append(items, it)
	}
	return items, nil
}

// block は、中身を比べようとして err で読めなかったファイルに、その印を付ける（err が nil なら何もしない）。
func (e *Entry) block(key string, err error) {
	if err != nil {
		e.Kind, e.Blocked, e.Err = UnreadableFile, key, err
	}
}

// same は左右の項目が同じかを返す。ファイルは中身で比べる（リンクなら、リンク先の中身）。
// フォルダへのリンクと開けないリンクは、リンク先の場所だけで比べる。
// ファイルを読めず、同じか違うかを決められないときは、左右それぞれのエラーを返す。大きさが違えば、読めなくても違うと分かる。
func same(l, r Entry, left, right string) (same bool, lerr, rerr error) {
	switch {
	case l.Kind != r.Kind:
		return false, nil, nil
	case l.Kind == File:
		if l.size != r.size {
			return false, nil, nil
		}
		return CompareContents(left, right)
	case l.Link == r.Link:
		return true, nil, nil
	}
	return l.Kind == Folder && SameFile(left, right), nil, nil
}

// SameContents は 2 つのファイルの中身がバイト単位で同じかを調べる。読めないときも false を返す。
func SameContents(a, b string) bool {
	same, _, _ := CompareContents(a, b)
	return same
}

// CompareContents は 2 つのファイルの中身がバイト単位で同じかを調べる。
// 違いが見つかる前に読めなくなったときは、false と、a と b それぞれのエラーを返す（読めた側は nil）。
func CompareContents(a, b string) (same bool, aerr, berr error) {
	fa, aerr := os.Open(a)
	if aerr == nil {
		defer fa.Close()
	}
	fb, berr := os.Open(b)
	if berr == nil {
		defer fb.Close()
	}
	if aerr != nil || berr != nil {
		return false, aerr, berr
	}

	bufA := make([]byte, 64*1024)
	bufB := make([]byte, 64*1024)
	for {
		na, errA := io.ReadFull(fa, bufA)
		nb, errB := io.ReadFull(fb, bufB)
		endA := errA == io.EOF || errA == io.ErrUnexpectedEOF
		endB := errB == io.EOF || errB == io.ErrUnexpectedEOF
		if endA {
			errA = nil
		}
		if endB {
			errB = nil
		}
		if errA != nil || errB != nil { // 途中までしか読めていないので、長さの違いは中身の違いではない
			return false, errA, errB
		}
		if na != nb || !bytes.Equal(bufA[:na], bufB[:nb]) {
			return false, nil, nil
		}
		if endA || endB {
			return endA && endB, nil, nil
		}
	}
}

// ErrSameFile はコピー元とコピー先が同じファイルだったときのエラー。
var ErrSameFile = errors.New("コピー元とコピー先が同じファイルのため、コピーしませんでした")

// SameFile は 2 つのパスが同じ実体を指すかを調べる（シンボリックリンクやハードリンクも含む）。
func SameFile(a, b string) bool {
	ia, err := os.Stat(a)
	if err != nil {
		return false
	}
	ib, err := os.Stat(b)
	return err == nil && os.SameFile(ia, ib)
}

// ErrNotFile は、コピー先が、上書きしてよい普通のファイルではないときのエラー。
var ErrNotFile = errors.New("コピー先に、同じ名前のフォルダなど、ファイルではないものがあるため、コピーしませんでした")

// ErrNotFolder は、コピー先のフォルダと同じ名前のファイルがあるときのエラー。
var ErrNotFolder = errors.New("コピー先に、フォルダと同じ名前のファイルがあるため、コピーしませんでした")

// ErrBrokenLink は、コピー先が開けないリンクのときのエラー。
var ErrBrokenLink = errors.New("コピー先が開けないリンクのため、コピーしませんでした")

// ErrLinkChanged は、確かめたあとにコピー先がリンクに変わっていたときのエラー。
var ErrLinkChanged = errors.New("コピー先がリンクに変わったため、コピーしませんでした。再スキャンしてください")

// ErrNoAccess は、コピー先のフォルダの中を調べられないときのエラー。
var ErrNoAccess = errors.New("コピー先のフォルダの中を調べる権限がないため、コピーしませんでした")

// Dest は、コピーで実際に書き込まれる場所。
type Dest struct {
	Path     string // リンクをたどった、本当のパス
	Exists   bool   // そこにファイルがあり、上書きされる
	ViaLinks bool   // フォルダの中のリンクを通るので、見えているパスとは別の場所に書き込まれる
}

// Resolve は、フォルダ root の中の rel へコピーすると、実際にはどこに書き込まれるかを調べる（何も変えない）。
func Resolve(root, rel string) (Dest, error) {
	rel = filepath.FromSlash(rel)
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return Dest{}, destError(err)
	}
	// まだ無いフォルダの下に作るときは、今あるところまでをたどる
	cur, rest := filepath.Join(root, rel), ""
	for {
		if _, err := os.Lstat(cur); err == nil {
			break
		} else if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) || cur == filepath.Dir(cur) {
			return Dest{}, destError(err)
		}
		cur, rest = filepath.Dir(cur), filepath.Join(filepath.Base(cur), rest)
	}
	real, err := filepath.EvalSymlinks(cur)
	if errors.Is(err, fs.ErrPermission) {
		return Dest{}, ErrNoAccess
	}
	if err != nil {
		return Dest{}, ErrBrokenLink
	}
	info, err := os.Stat(real)
	if err != nil {
		return Dest{}, err
	}
	d := Dest{Path: filepath.Join(real, rest), Exists: rest == ""}
	d.ViaLinks = d.Path != filepath.Join(base, rel)
	switch {
	case d.Exists && !info.Mode().IsRegular():
		return Dest{}, ErrNotFile
	case !d.Exists && !info.IsDir():
		return Dest{}, ErrNotFolder
	}
	return d, nil
}

// destError は、権限がないために調べられなかったことが、画面で分かるようにする。
func destError(err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return ErrNoAccess
	}
	return err
}
