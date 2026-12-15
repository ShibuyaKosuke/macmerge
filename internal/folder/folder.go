// Package folder は 2 つのフォルダを再帰的に走査して比較する。
package folder

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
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

type entry struct {
	size int64
	mod  time.Time
}

// listFiles はルート以下の通常ファイルを列挙する（隠しファイル・隠しフォルダは除外）。
func listFiles(root string) map[string]entry {
	out := map[string]entry{}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if path != root && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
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
		out[filepath.ToSlash(rel)] = entry{size: info.Size(), mod: info.ModTime()}
		return nil
	})
	return out
}

// Compare は left と right の両フォルダを比較する。
func Compare(left, right string) []Item {
	l, r := listFiles(left), listFiles(right)
	keys := make([]string, 0, len(l)+len(r))
	for k := range l {
		keys = append(keys, k)
	}
	for k := range r {
		if _, ok := l[k]; !ok {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return strings.ToLower(keys[i]) < strings.ToLower(keys[j]) })

	items := make([]Item, 0, len(keys))
	for _, k := range keys {
		le, hasL := l[k]
		re, hasR := r[k]
		it := Item{Rel: k, HasLeft: hasL, HasRight: hasR,
			LeftSize: le.size, RightSize: re.size, LeftTime: le.mod, RightTime: re.mod}
		switch {
		case !hasL:
			it.Status = RightOnly
		case !hasR:
			it.Status = LeftOnly
		case le.size == re.size && SameContents(filepath.Join(left, k), filepath.Join(right, k)):
			it.Status = Identical
		default:
			it.Status = Different
		}
		items = append(items, it)
	}
	return items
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

// CopyFile は src を dst へ上書きコピーする（必要ならフォルダも作る）。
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
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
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
