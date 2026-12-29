package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ShibuyaKosuke/macmerge/internal/edit"
)

// findEntry は、検索、置換、行番号の入力欄。Fyne の Entry に、日本語入力の変換中の扱いとショートカットを足したもの。
type findEntry struct {
	widget.Entry
	composer
	fc      *fileCompare
	focused bool
	changed func()             // 文字列が変わったとき（変換中は呼ばない）
	submit  func(forward bool) // Enter（⇧Enter なら false）
	escape  func()             // Esc
	entered func()             // この欄に移ったとき（無ければ nil）
	undo    func() bool        // 欄の文字より先に元に戻すものがあれば、戻して true を返す（無ければ nil）
	redo    func() bool

	inserted bool   // 変換中の文字列を、欄に差し込んで見せているか
	base     string // 差し込む前の内容
	col      int    // base の中の、差し込んだ位置
}

var (
	_ fyne.Focusable    = (*findEntry)(nil)
	_ fyne.Shortcutable = (*findEntry)(nil)
	_ desktop.Keyable   = (*findEntry)(nil)
)

func newFindEntry(fc *fileCompare) *findEntry {
	e := &findEntry{fc: fc}
	e.ExtendBaseWidget(e)
	e.OnChanged = func(string) {
		if !e.inserted {
			e.changed()
		}
	}
	return e
}

// value は、変換中の文字列を除いた内容。
func (e *findEntry) value() string {
	if e.inserted {
		return e.base
	}
	return e.Text
}

func (e *findEntry) selectAll() { e.Entry.TypedShortcut(&fyne.ShortcutSelectAll{}) }

func (e *findEntry) FocusGained() {
	e.focused = true
	if e.entered != nil {
		e.entered()
	}
	e.Entry.FocusGained()
}

func (e *findEntry) FocusLost() {
	e.commitComposing()
	e.focused = false
	e.Entry.FocusLost()
}

func (e *findEntry) KeyDown(k *fyne.KeyEvent) {
	e.watchComposing()
	e.Entry.KeyDown(k)
}

func (e *findEntry) TypedRune(r rune) {
	ime.clear() // 確定した文字。変換中の表示と入れ替える（editor.TypedRune と同じ）
	e.showComposing("")
	e.Entry.TypedRune(r)
}

func (e *findEntry) TypedKey(k *fyne.KeyEvent) {
	if _, on := ime.marked(); on {
		e.watchComposing() // 変換のための操作。確定の Enter で検索や置換をしない
		return
	}
	e.showComposing("")
	switch k.Name {
	case fyne.KeyReturn, fyne.KeyEnter:
		e.submit(!shiftHeld())
	case fyne.KeyF3:
		e.fc.find.step(!shiftHeld())
	case fyne.KeyEscape:
		e.escape()
	default:
		e.Entry.TypedKey(k)
	}
}

func (e *findEntry) TypedShortcut(s fyne.Shortcut) {
	e.commitComposing()
	switch s.(type) {
	case *fyne.ShortcutUndo:
		if e.undo != nil && e.undo() {
			return
		}
	case *fyne.ShortcutRedo:
		if e.redo != nil && e.redo() {
			return
		}
	}
	if s.ShortcutName() == redoName && e.redo != nil && e.redo() {
		return
	}
	if f := e.fc.common[s.ShortcutName()]; f != nil {
		f()
		return
	}
	if s.ShortcutName() == redoName {
		s = &fyne.ShortcutRedo{}
	}
	before := e.Text
	e.Entry.TypedShortcut(s)
	switch s.(type) {
	case *fyne.ShortcutUndo, *fyne.ShortcutRedo: // Entry は、元に戻したことを OnChanged で知らせない
		if e.Text != before {
			e.changed()
		}
	}
}

// redoName は ⇧⌘Z。Fyne の Entry は ⌘Y しか受け付けない。
var redoName = (&desktop.CustomShortcut{KeyName: fyne.KeyZ, Modifier: fyne.KeyModifierShortcutDefault | fyne.KeyModifierShift}).ShortcutName()

// MARK: 日本語入力

// Entry は変換中の文字列を見せられないので、カーソルの位置に差し込んでおき、確定か取り消しのときに取り除く。
func (e *findEntry) showComposing(s string) {
	e.composing = s
	if s == "" && !e.inserted {
		return
	}
	if !e.inserted {
		if e.SelectedText() != "" {
			e.Entry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyBackspace}) // 選択していたら置き換える
		}
		e.inserted, e.base, e.col = true, e.Text, e.CursorColumn
	}
	r := []rune(e.base)
	e.SetText(string(r[:e.col]) + s + string(r[e.col:]))
	e.CursorColumn = e.col + edit.RuneLen(s)
	e.inserted = s != ""
	e.Refresh()
}

func (e *findEntry) watchComposing() {
	if !ime.available() {
		return
	}
	before, pad := string([]rune(e.Text)[:pick(e.inserted, e.col, e.CursorColumn)]), theme.InnerPadding()
	x := pad + fyne.MeasureText(before, textSize(), e.TextStyle).Width
	x = min(x, e.Size().Width-pad) // 長くて横にスクロールしているときは、右端とみなす
	at := fyne.CurrentApp().Driver().AbsolutePositionForObject(e).AddXY(x, pad)
	e.watch(e.fc.win.Canvas(), at, e.Size().Height-pad*2, func() bool { return e.focused }, e.showComposing)
}

// commitComposing は、変換中の文字列をそのまま確定する。
func (e *findEntry) commitComposing() {
	s, on := ime.marked()
	e.showComposing("")
	if e.focused && on {
		ime.discard()
		for _, r := range s {
			e.Entry.TypedRune(r)
		}
	}
}
