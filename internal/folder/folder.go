// Package folder は 2 つのフォルダを再帰的に走査して比較する。
package folder

import (
	"bytes"
	"errors"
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
)

func (s Status) String() string {
	switch s {
	case Identical:
		return "同一"
	case Different:
		return "相違"
	case LeftOnly:
		return "左のみ"
	default:
		return "右のみ"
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

// Kind は、一覧の項目の片側が何かを表す。リンクは、リンク先が何かで分ける。
type Kind int

const (
	File   Kind = iota // ファイル（またはファイルへのリンク）
	Folder             // フォルダへのリンク。反対側がそのリンクのときは、普通のフォルダも
	Broken             // 開けないリンク（リンク切れ、自分自身へ戻るリンク、特殊なファイルへのリンク）
)

// Entry は、項目の片側。
type Entry struct {
	Kind Kind
	Link string // リンクに書かれているリンク先（リンクでなければ空）
	Via  bool   // 途中のフォルダがリンクで、実際にはリンク先のフォルダの中にある

	size int64
	mod  time.Time
}

// tree は片側のフォルダを調べた結果。キーはルートからの相対パス（区切りは /）。
type tree struct {
	root    string
	entries map[string]Entry
	dirs    map[string]time.Time // 普通のフォルダ
}

// scan はルート以下のファイルとリンクを列挙する（隠しファイル・隠しフォルダは除外）。
//
// ルート自体はシンボリックリンクでもよい。その中にあるフォルダへのリンクは、一覧に出すが、たどらない。
// 親へ戻るリンクで終わらなくなったり、同じファイルが何度も並んだりするため。
func scan(root string) tree {
	t := tree{root: root, entries: map[string]Entry{}, dirs: map[string]time.Time{}}
	// WalkDir は、ルートがシンボリックリンクだと中をたどらないので、リンク先を調べる
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == root {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		key := filepath.ToSlash(rel)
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
func (t tree) lookup(key string, other Entry) (Entry, bool) {
	if e, ok := t.entries[key]; ok {
		return e, true
	}
	if mod, ok := t.dirs[key]; ok && other.Kind == Folder { // リンクと普通のフォルダ
		return Entry{Kind: Folder, mod: mod}, true
	}
	// 途中のフォルダがリンクなら、中は一覧に無いが、同じパスで開ける（コピーすると書き換わる）ファイルがある
	for dir := pathpkg.Dir(key); dir != "."; dir = pathpkg.Dir(dir) {
		if t.entries[dir].Kind == Folder {
			info, err := os.Stat(filepath.Join(t.root, filepath.FromSlash(key)))
			if err != nil || !info.Mode().IsRegular() {
				return Entry{}, false
			}
			return Entry{Via: true, size: info.Size(), mod: info.ModTime()}, true
		}
	}
	return Entry{}, false
}

// Compare は left と right の両フォルダを比較する。
func Compare(left, right string) []Item {
	l, r := scan(left), scan(right)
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
		case !hasL:
			it.Status = RightOnly
		case !hasR:
			it.Status = LeftOnly
		case same(le, re, filepath.Join(left, filepath.FromSlash(k)), filepath.Join(right, filepath.FromSlash(k))):
			it.Status = Identical
		default:
			it.Status = Different
		}
		items = append(items, it)
	}
	return items
}

// same は左右の項目が同じかを返す。ファイルは中身で比べる（リンクなら、リンク先の中身）。
// フォルダへのリンクと開けないリンクは、リンク先の場所だけで比べる。
func same(l, r Entry, left, right string) bool {
	switch {
	case l.Kind != r.Kind:
		return false
	case l.Kind == File:
		return l.size == r.size && SameContents(left, right)
	case l.Link == r.Link:
		return true
	}
	return l.Kind == Folder && SameFile(left, right)
}

// SameContents は 2 つのファイルの中身がバイト単位で同じかを調べる。
func SameContents(a, b string) bool {
	fa, err := os.Open(a)
	if err != nil {
		return false
	}
	defer fa.Close()
	fb, err := os.Open(b)
	if err != nil {
		return false
	}
	defer fb.Close()

	bufA := make([]byte, 64*1024)
	bufB := make([]byte, 64*1024)
	for {
		na, errA := io.ReadFull(fa, bufA)
		nb, errB := io.ReadFull(fb, bufB)
		if na != nb || !bytes.Equal(bufA[:na], bufB[:nb]) {
			return false
		}
		endA := errA == io.EOF || errA == io.ErrUnexpectedEOF
		endB := errB == io.EOF || errB == io.ErrUnexpectedEOF
		if endA || endB {
			return endA && endB
		}
		if errA != nil || errB != nil {
			return false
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
		return Dest{}, err
	}
	// まだ無いフォルダの下に作るときは、今あるところまでをたどる
	cur, rest := filepath.Join(root, rel), ""
	for {
		if _, err := os.Lstat(cur); err == nil {
			break
		} else if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) || cur == filepath.Dir(cur) {
			return Dest{}, err
		}
		cur, rest = filepath.Dir(cur), filepath.Join(filepath.Base(cur), rest)
	}
	real, err := filepath.EvalSymlinks(cur)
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

// CopyFile は src を dst へ上書きコピーする（必要ならフォルダも作る）。
// 両方が同じ実体を指すときは、何も変えずに ErrSameFile を返す。
// dst がリンクのときも、気づかないうちにリンク先を書き換えないように断る。書き込む場所は Resolve で調べる。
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
	if d, err := os.Lstat(dst); err == nil && !d.Mode().IsRegular() {
		switch {
		case SameFile(src, dst):
			return ErrSameFile
		case d.Mode()&fs.ModeSymlink != 0:
			return ErrLinkChanged
		}
		return ErrNotFile
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	// 開いた時点で空にすると、同じ実体だったときに中身が失われる。確かめてから空にする
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	dstInfo, err := out.Stat()
	if err == nil && os.SameFile(info, dstInfo) {
		err = ErrSameFile
	}
	if err == nil {
		err = out.Truncate(0)
	}
	if err != nil {
		out.Close()
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chtimes(dst, time.Now(), info.ModTime())
}
