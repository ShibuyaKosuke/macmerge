package ui

import (
	"slices"
	"time"

	"github.com/ShibuyaKosuke/macmerge/internal/diff"
	"github.com/ShibuyaKosuke/macmerge/internal/edit"
	"github.com/ShibuyaKosuke/macmerge/internal/textfile"
)

const maxUndo = 1000

type changeKind int

const (
	typeOther  changeKind = iota // 1 回ごとに元に戻す操作（コピー、貼り付け、改行など）
	typeText                     // 続けて打った文字は、まとめて元に戻す
	typeDelete                   // 続けて消した文字は、まとめて元に戻す
)

// change は「元に戻す」1 回分。片側の行 [start, start+len(old)) を new に置き換えた、という記録。
type change struct {
	left          bool
	start         int
	old, new      textfile.Chunk
	oldNL, newNL  bool // ファイルの末尾に改行があるか
	oldRev        int
	newRev        int
	before, after caret
	kind          changeKind
	at            time.Time
}

// side は片側の内容の版。保存した版と同じかどうかで、未保存かを判断する。
type side struct{ rev, saved int }

func (fc *fileCompare) side(left bool) *side { return pick(left, &fc.sideL, &fc.sideR) }

func (fc *fileCompare) newRev() int {
	fc.lastRev++
	return fc.lastRev
}

func (fc *fileCompare) syncDirty() {
	fc.leftDirty = fc.sideL.rev != fc.sideL.saved
	fc.rightDirty = fc.sideR.rev != fc.sideR.saved
}

// edit は、キー入力による編集を反映する。
func (fc *fileCompare) edit(r edit.Replacement, k changeKind) {
	fc.change(fc.caret.left, r.Start, r.End, r.Lines, caretAt(fc.caret.left, r.Caret), k)
}

// change は片側の行 [start, end) を lines に置き換え、「元に戻す」に積む。内容の変更は必ずここか changeChunk を通す。
func (fc *fileCompare) change(left bool, start, end int, lines []string, after caret, k changeKind) {
	fc.changeChunk(left, start, end, textfile.Chunk{Lines: slices.Clone(lines)}, after, k)
}

// changeChunk は change と同じで、行ごとの改行コードも指定できる。
func (fc *fileCompare) changeChunk(left bool, start, end int, to textfile.Chunk, after caret, k changeKind) {
	f := fc.file(left)
	c := change{
		left: left, start: start, new: to,
		old:   f.Replace(start, end, to),
		oldNL: f.TrailingNewline, newNL: f.TrailingNewline,
		oldRev: fc.side(left).rev, newRev: fc.newRev(),
		before: fc.caret, after: after, kind: k, at: time.Now(),
	}
	fc.push(c)
	fc.updateDiff(left, diff.Range{Start: start, End: end}, len(to.Lines))
	fc.setCaret(after)
}

func (fc *fileCompare) push(c change) {
	fc.side(c.left).rev = c.newRev
	fc.redo = nil
	if n := len(fc.undo); n > 0 && fc.undo[n-1].absorb(c) {
		return
	}
	fc.undo = append(fc.undo, c)
	if len(fc.undo) > maxUndo {
		fc.undo = slices.Delete(fc.undo, 0, 1)
	}
}

// absorb は、同じ行で続けて打った（消した）ときに、次の変更 n を c にまとめる。
func (c *change) absorb(n change) bool {
	if c.kind == typeOther || c.kind != n.kind || c.left != n.left || c.start != n.start ||
		len(c.new.Lines) != 1 || len(n.old.Lines) != 1 || len(n.new.Lines) != 1 ||
		c.after != n.before || n.at.Sub(c.at) > time.Second {
		return false
	}
	c.new, c.newRev, c.after, c.at = n.new, n.newRev, n.after, n.at
	return true
}

func (fc *fileCompare) undoLast() {
	if len(fc.undo) == 0 {
		return
	}
	c := fc.undo[len(fc.undo)-1]
	fc.undo = fc.undo[:len(fc.undo)-1]
	fc.redo = append(fc.redo, c)
	fc.swap(c.left, c.start, len(c.new.Lines), c.old, c.oldNL, c.oldRev, c.before)
}

func (fc *fileCompare) redoLast() {
	if len(fc.redo) == 0 {
		return
	}
	c := fc.redo[len(fc.redo)-1]
	fc.redo = fc.redo[:len(fc.redo)-1]
	c.kind = typeOther // やり直した変更に、このあとの入力をまとめない
	fc.undo = append(fc.undo, c)
	fc.swap(c.left, c.start, len(c.old.Lines), c.new, c.newNL, c.newRev, c.after)
}

func (fc *fileCompare) swap(left bool, start, n int, to textfile.Chunk, nl bool, rev int, c caret) {
	f := fc.file(left)
	f.Replace(start, start+n, to)
	f.TrailingNewline = nl
	fc.side(left).rev = rev
	fc.updateDiff(left, diff.Range{Start: start, End: start + n}, len(to.Lines))
	fc.setCaret(c)
}

// markSynced は、その側の画面の内容とファイルが同じになったことを記録する。
// ほかの版に戻すとファイルと違う内容になるので、未保存の印が付く。
func (fc *fileCompare) markSynced(left bool) {
	fc.side(left).saved = fc.side(left).rev
	if n := len(fc.undo); n > 0 {
		fc.undo[n-1].kind = typeOther // 保存のあとの入力は、別に元に戻せるようにする
	}
	fc.syncDirty()
}
