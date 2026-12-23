package ui

import (
	"math"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ShibuyaKosuke/macmerge/internal/edit"
)

// caret は文字カーソル。anchor が pos と違うときは、その間を選択している。
type caret struct {
	left        bool
	pos, anchor edit.Pos
}

func (c caret) selected() bool                   { return c.pos != c.anchor }
func (c caret) selection() (from, to edit.Pos)   { return edit.Order(c.anchor, c.pos) }
func caretAt(left bool, p edit.Pos) caret        { return caret{left: left, pos: p, anchor: p} }
func (c caret) moved(p edit.Pos, ext bool) caret { return caret{c.left, p, pick(ext, c.anchor, p)} }

func pick[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}

// editor は差分の一覧に、文字カーソルとキー入力を足したもの。
// 見えている行だけを描く List の上に作るので、大きなファイルでも入力が重くならない。
type editor struct {
	widget.List
	fc        *fileCompare
	shortcuts fyne.ShortcutHandler
	focused   bool
	goalX     float32 // ↑↓ で保つ横位置（負なら未定）
	hscroll   float32 // 横スクロール量（左右共通）
	layouts   layoutCache

	composing string // 日本語入力の変換中の文字列（まだファイルには入っていない）
	watching  bool   // 変換中の文字列の変化を見張っているか

	clicks    int // 続けてクリックした回数
	clickedAt time.Time
	clickPos  fyne.Position
}

var (
	_ fyne.Focusable    = (*editor)(nil)
	_ fyne.Tabbable     = (*editor)(nil)
	_ fyne.Shortcutable = (*editor)(nil)
	_ desktop.Keyable   = (*editor)(nil)
)

func newEditor(fc *fileCompare) *editor {
	e := &editor{fc: fc, goalX: -1}
	e.Length = fc.rowCount
	e.CreateItem = func() fyne.CanvasObject { return newRowWidget(fc) }
	e.UpdateItem = func(id widget.ListItemID, o fyne.CanvasObject) { o.(*rowWidget).setRow(id) }
	e.ExtendBaseWidget(e)
	return e
}

// MARK: キー入力

func (e *editor) FocusGained() {
	e.focused = true
	e.Refresh()
}

func (e *editor) FocusLost() {
	e.commitComposing()
	e.focused = false
	e.Refresh()
}

func (e *editor) AcceptsTab() bool { return true }

func (e *editor) KeyDown(*fyne.KeyEvent) { e.watchComposing() }
func (e *editor) KeyUp(*fyne.KeyEvent)   {}

func (e *editor) TypedShortcut(s fyne.Shortcut) {
	e.commitComposing()
	e.shortcuts.TypedShortcut(s)
}

func (e *editor) TypedRune(r rune) {
	// 確定した文字は 1 文字ずつここに届く。GLFW は確定しても変換中の文字列を消さないので、代わりに消す
	ime.clear()
	e.composing = ""
	e.insert(string(r), typeText)
}

// shiftHeld は Shift が押されているかを返す（テストで差し替える）。
var shiftHeld = func() bool {
	d, ok := fyne.CurrentApp().Driver().(desktop.Driver)
	return ok && d.CurrentKeyModifiers()&fyne.KeyModifierShift != 0
}

func (e *editor) TypedKey(k *fyne.KeyEvent) {
	if _, on := ime.marked(); on {
		// 変換中の Enter や矢印は、日本語入力のための操作。GLFW はアプリにも同じキーを送ってくるので無視する
		e.watchComposing()
		return
	}
	fc := e.fc
	if !fc.editable() {
		return
	}
	lines, c, ext := fc.lines(fc.caret.left), fc.caret, shiftHeld()
	line := c.pos.Line
	switch k.Name {
	case fyne.KeyLeft, fyne.KeyRight:
		from, to := c.selection()
		switch {
		case c.selected() && !ext:
			e.move(pick(k.Name == fyne.KeyLeft, from, to), false)
		case k.Name == fyne.KeyLeft:
			e.move(edit.Left(lines, c.pos), ext)
		default:
			e.move(edit.Right(lines, c.pos), ext)
		}
	case fyne.KeyUp:
		e.moveLines(-1, ext)
	case fyne.KeyDown:
		e.moveLines(1, ext)
	case fyne.KeyPageUp:
		e.moveLines(-e.pageRows(), ext)
	case fyne.KeyPageDown:
		e.moveLines(e.pageRows(), ext)
	case fyne.KeyHome:
		e.move(edit.Pos{Line: line}, ext)
	case fyne.KeyEnd:
		e.move(edit.Clamp(lines, edit.Pos{Line: line, Col: math.MaxInt}), ext)
	case fyne.KeyBackspace:
		e.deleteTo(edit.Left(lines, c.pos))
	case fyne.KeyDelete:
		e.deleteTo(edit.Right(lines, c.pos))
	case fyne.KeyReturn, fyne.KeyEnter:
		e.insert("\n", typeOther)
	case fyne.KeyTab:
		e.tab(ext)
	}
}

// addShortcuts は、テキスト編集のショートカットを登録する。
func (e *editor) addShortcuts() {
	on := func(s fyne.Shortcut, f func()) {
		e.shortcuts.AddShortcut(s, func(fyne.Shortcut) {
			if e.fc.editable() {
				f()
			}
		})
	}
	on(&fyne.ShortcutCopy{}, e.copySelection)
	on(&fyne.ShortcutCut{}, e.cut)
	on(&fyne.ShortcutPaste{}, e.paste)
	on(&fyne.ShortcutSelectAll{}, e.selectAll)

	cmd, alt, shift := fyne.KeyModifierShortcutDefault, fyne.KeyModifierAlt, fyne.KeyModifierShift
	key := func(k fyne.KeyName, m fyne.KeyModifier, f func()) {
		on(&desktop.CustomShortcut{KeyName: k, Modifier: m}, f)
	}
	for _, ext := range []bool{false, true} {
		m := pick(ext, cmd|shift, cmd)
		key(fyne.KeyLeft, m, func() { e.move(edit.Pos{Line: e.fc.caret.pos.Line}, ext) })
		key(fyne.KeyRight, m, func() {
			e.move(edit.Clamp(e.lines(), edit.Pos{Line: e.fc.caret.pos.Line, Col: math.MaxInt}), ext)
		})
		for _, k := range []fyne.KeyName{fyne.KeyUp, fyne.KeyHome} {
			key(k, m, func() { e.move(edit.Pos{}, ext) })
		}
		for _, k := range []fyne.KeyName{fyne.KeyDown, fyne.KeyEnd} {
			key(k, m, func() { e.move(edit.End(e.lines()), ext) })
		}
	}
	key(fyne.KeyBackspace, cmd, func() { e.deleteTo(edit.Pos{Line: e.fc.caret.pos.Line}) })
	key(fyne.KeyBackspace, alt, func() {
		p := e.fc.caret.pos
		if p.Col == 0 {
			e.deleteTo(edit.Left(e.lines(), p))
			return
		}
		s := e.lines()[p.Line]
		col := edit.RuneLen(strings.TrimRight(string([]rune(s)[:p.Col]), " \t　"))
		if col > 0 {
			col, _ = edit.WordAt(s, col-1)
		}
		e.deleteTo(edit.Pos{Line: p.Line, Col: col})
	})
}

func (e *editor) lines() []string { return e.fc.lines(e.fc.caret.left) }

// MARK: カーソル移動

func (e *editor) move(p edit.Pos, ext bool) {
	e.goalX = -1
	e.fc.setCaret(e.fc.caret.moved(p, ext))
}

func (e *editor) moveLines(n int, ext bool) {
	lines, p := e.lines(), e.fc.caret.pos
	if len(lines) == 0 {
		return
	}
	x := e.goalX
	if x < 0 {
		x = e.layouts.line(lines[p.Line]).colX(p.Col)
	}
	to := p.Line + n
	switch {
	case to < 0 && p.Line == 0:
		p = edit.Pos{}
	case to >= len(lines) && p.Line == len(lines)-1:
		p = edit.End(lines)
	default:
		to = clamp(to, len(lines)-1)
		p = edit.Pos{Line: to, Col: e.layouts.line(lines[to]).xCol(x)}
	}
	e.fc.setCaret(e.fc.caret.moved(p, ext))
	e.goalX = x
}

func (e *editor) rowPitch() float32 { return rowHeight() + theme.Padding() }

func (e *editor) pageRows() int { return max(int(e.Size().Height/e.rowPitch())-1, 1) }

func (e *editor) selectAll() {
	e.goalX = -1
	e.fc.setCaret(caret{left: e.fc.caret.left, pos: edit.End(e.lines())})
}

// scrollToCaret は、カーソルが見えるところまでスクロールする。
func (e *editor) scrollToCaret() {
	fc := e.fc
	if fc.selected >= 0 {
		e.ScrollTo(fc.selected)
	}
	lines, p := e.lines(), fc.caret.pos
	if p.Line >= len(lines) {
		e.hscroll = 0
		return
	}
	_, avail := e.textArea(fc.caret.left)
	if avail <= 0 {
		return // まだ配置されていない
	}
	l, margin := e.layouts.line(lines[p.Line]), measure("0").Width*2
	x := l.colX(p.Col)
	switch {
	case l.width()+margin <= avail, x < e.hscroll+margin && x+margin <= avail:
		e.hscroll = 0 // 行頭から見せても、カーソルまで見える
	case x < e.hscroll+margin:
		e.hscroll = x - margin*4
	case x > e.hscroll+avail-margin:
		e.hscroll = x - avail + margin*4
	}
}

// textArea は、左右どちらかの文字を描く範囲（左端の横位置と幅）を返す。
func (e *editor) textArea(left bool) (x, w float32) {
	pw := (e.Size().Width - gutterWidth) / 2
	x = numberWidth()
	if !left {
		x += pw + gutterWidth
	}
	return x, pw - numberWidth() - 4
}

// MARK: 編集

func (e *editor) insert(text string, k changeKind) {
	fc := e.fc
	if !fc.editable() {
		return
	}
	e.goalX = -1
	from, to := fc.caret.selection()
	text = fc.file(fc.caret.left).Normalize(text)
	fc.edit(edit.Replace(e.lines(), from, to, text), pick(from == to, k, typeOther))
}

// deleteTo は、選択していればそこを、していなければカーソルから p までを消す。
func (e *editor) deleteTo(p edit.Pos) {
	fc := e.fc
	k := typeOther
	from, to := fc.caret.selection()
	if from == to {
		from, to = edit.Order(fc.caret.pos, p)
		k = typeDelete
	}
	e.goalX = -1
	if from != to {
		fc.edit(edit.Replace(e.lines(), from, to, ""), k)
	}
}

// tab はタブを入れる。複数の行を選択しているときは、消さずに字下げする（Shift で戻す）。
func (e *editor) tab(back bool) {
	fc := e.fc
	from, to := fc.caret.selection()
	if from.Line == to.Line && !back {
		e.insert("\t", typeText)
		return
	}
	last := to.Line
	if to.Line > from.Line && to.Col == 0 {
		last-- // 行頭で終わる選択は、その行を含まない
	}
	src := e.lines()
	if last >= len(src) {
		return
	}
	r := edit.Replacement{Start: from.Line, End: last + 1}
	c, changed := fc.caret, false
	shift := func(p *edit.Pos, line, d int) {
		if p.Line == line && (p.Col > 0 || d < 0) {
			p.Col = max(p.Col+d, 0)
		}
	}
	for i := from.Line; i <= last; i++ {
		s, d := src[i], 0
		switch {
		case !back && s != "":
			s, d = "\t"+s, 1
		case back && strings.HasPrefix(s, "\t"):
			s, d = s[1:], -1
		case back:
			t := strings.TrimLeft(s, " ")
			n := min(len(s)-len(t), 4)
			s, d = s[n:], -n
		}
		changed = changed || d != 0
		shift(&c.pos, i, d)
		shift(&c.anchor, i, d)
		r.Lines = append(r.Lines, s)
	}
	if changed {
		fc.change(c.left, r.Start, r.End, r.Lines, c, typeOther)
	}
}

func (e *editor) copySelection() {
	if from, to := e.fc.caret.selection(); from != to {
		fyne.CurrentApp().Clipboard().SetContent(edit.Text(e.lines(), from, to))
	}
}

func (e *editor) cut() {
	if e.fc.caret.selected() {
		e.copySelection()
		e.insert("", typeOther)
	}
}

func (e *editor) paste() {
	if s := fyne.CurrentApp().Clipboard().Content(); s != "" {
		e.insert(s, typeOther)
	}
}

// MARK: マウス

// hit は、ウィンドウ上の位置にある行と、その行の中の横位置を返す。
func (e *editor) hit(abs fyne.Position, left bool) (row int, x float32) {
	p := abs.Subtract(fyne.CurrentApp().Driver().AbsolutePositionForObject(e))
	row = int(math.Floor(float64((p.Y + e.GetScrollOffset()) / e.rowPitch())))
	x0, _ := e.textArea(left)
	return row, p.X - x0 + e.hscroll
}

// posAt は、表示行 row の横位置 x にあたる、ファイルの中の位置を返す。
func (e *editor) posAt(left bool, row int, x float32) edit.Pos {
	lines, rows := e.fc.lines(left), e.fc.result.Rows
	if row < 0 {
		return edit.Pos{}
	}
	for i := row; i < len(rows); i++ {
		n := pick(left, rows[i].Left, rows[i].Right)
		if n < 0 {
			continue // この側に行が無いところは、次にある行の先頭とみなす
		}
		if i > row {
			return edit.Pos{Line: n}
		}
		return edit.Pos{Line: n, Col: e.layouts.line(lines[n]).xCol(x)}
	}
	return edit.End(lines)
}

func (e *editor) mouseDown(ev *desktop.MouseEvent) {
	fc := e.fc
	if !fc.editable() {
		return
	}
	e.commitComposing()
	fc.win.Canvas().Focus(e)

	mid := fyne.CurrentApp().Driver().AbsolutePositionForObject(e).X + e.Size().Width/2
	left := ev.AbsolutePosition.X < mid
	row, x := e.hit(ev.AbsolutePosition, left)
	p := e.posAt(left, row, x)

	if ev.Button == desktop.MouseButtonSecondary {
		e.showMenu(ev.AbsolutePosition, caretAt(left, p), row)
		return
	}

	d := ev.AbsolutePosition.Subtract(e.clickPos)
	if time.Since(e.clickedAt) < 400*time.Millisecond && math.Hypot(float64(d.X), float64(d.Y)) < 4 {
		e.clicks++
	} else {
		e.clicks = 1
	}
	e.clickedAt, e.clickPos = time.Now(), ev.AbsolutePosition

	c := caretAt(left, p)
	lines := fc.lines(left)
	switch {
	case ev.Modifier&fyne.KeyModifierShift != 0 && left == fc.caret.left:
		c.anchor = fc.caret.anchor
	case len(lines) == 0:
	case e.clicks == 2: // 単語を選ぶ
		c.anchor.Col, c.pos.Col = edit.WordAt(lines[p.Line], p.Col)
	case e.clicks == 3: // 行を選ぶ
		c.anchor.Col = 0
		c.pos = edit.Pos{Line: p.Line + 1}
		if c.pos.Line >= len(lines) {
			c.pos = edit.End(lines)
		}
	}
	e.goalX = -1
	fc.placeCaret(c)
	fc.selectRow(row)
}

func (e *editor) dragged(ev *fyne.DragEvent) {
	fc := e.fc
	if !fc.editable() || e.clicks > 1 {
		return
	}
	row, x := e.hit(ev.AbsolutePosition, fc.caret.left)
	fc.setCaret(fc.caret.moved(e.posAt(fc.caret.left, row, x), true))
}

func (e *editor) showMenu(at fyne.Position, c caret, row int) {
	fc := e.fc
	from, to := fc.caret.selection()
	inside := c.left == fc.caret.left && !c.pos.Before(from) && c.pos.Before(to)
	if !inside { // 選択の外で右クリックしたら、そこへカーソルを移す
		fc.placeCaret(c)
		fc.selectRow(row)
	}
	cut := fyne.NewMenuItem("カット", e.cut)
	cp := fyne.NewMenuItem("コピー", e.copySelection)
	cut.Disabled, cp.Disabled = !fc.caret.selected(), !fc.caret.selected()
	widget.ShowPopUpMenuAtPosition(fyne.NewMenu("", cut, cp,
		fyne.NewMenuItem("ペースト", e.paste),
		fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem("すべてを選択", e.selectAll),
	), fc.win.Canvas(), at)
}

func (e *editor) scrolled(ev *fyne.ScrollEvent) {
	if dx := ev.Scrolled.DX; dx != 0 {
		limit := float32(0) // 見えている行のうち、一番長い行の端まで
		first := int(e.GetScrollOffset() / e.rowPitch())
		for i := first; i <= first+e.pageRows()+1 && i < len(e.fc.result.Rows); i++ {
			lt, _, rt, _ := e.fc.texts(e.fc.result.Rows[i])
			limit = max(limit, e.layouts.line(lt).width(), e.layouts.line(rt).width())
		}
		_, avail := e.textArea(true)
		limit = max(limit-avail+measure("0").Width*2, 0)
		if h := min(max(e.hscroll-dx, 0), max(limit, 0)); h != e.hscroll {
			e.hscroll = h
			e.Refresh()
		}
	}
	if dy := ev.Scrolled.DY; dy != 0 {
		e.scrollBy(-dy)
	}
}

func (e *editor) scrollBy(d float32) {
	bottom := e.rowPitch()*float32(e.Length()) - theme.Padding() - e.Size().Height
	e.ScrollToOffset(min(max(e.GetScrollOffset()+d, 0), max(bottom, 0)))
}

// MARK: 日本語入力

// inputMethod は、OS の日本語入力とのやりとり。
type inputMethod interface {
	available() bool                // 変換の様子を確かめられるか
	marked() (text string, on bool) // 変換中の文字列と、変換中かどうか
	clear()                         // 変換中の文字列を、確定済みとして消す
	discard()                       // 日本語入力側にも、変換をやめるように伝える
	setCaret(x, y, h float32)       // 候補ウィンドウを出す位置（ウィンドウの左上から、ポイント単位）
}

// watchComposing は、変換中の文字列が変わったら描き直す。
// GLFW は変換の様子を知らせてくれないので、キーを押したあとと変換中だけ、こちらから確かめる。
func (e *editor) watchComposing() {
	if !ime.available() {
		return
	}
	scale := e.fc.win.Canvas().Scale()
	p, h := e.caretPosition()
	ime.setCaret(p.X*scale, p.Y*scale, h*scale)
	if e.watching {
		return
	}
	e.watching = true
	go e.pollComposing()
}

func (e *editor) pollComposing() {
	fyne.Do(func() { // キーの処理がすべて終わってから実行される
		s, on := ime.marked()
		if s != e.composing {
			e.composing = s
			e.Refresh()
		}
		if !on {
			e.watching = false
			return
		}
		time.AfterFunc(50*time.Millisecond, e.pollComposing) // ライブ変換はキーを押さなくても進む
	})
}

// commitComposing は、変換中の文字列をそのまま確定する。カーソルを動かす前や保存の前に呼ぶ。
func (e *editor) commitComposing() {
	s, on := ime.marked()
	e.composing = ""
	if on {
		ime.discard()
		e.insert(s, typeText)
	}
}

// caretPosition は、ウィンドウの中でのカーソルの左上の位置と高さを返す。
func (e *editor) caretPosition() (fyne.Position, float32) {
	p := fyne.CurrentApp().Driver().AbsolutePositionForObject(e)
	x, _ := e.textArea(e.fc.caret.left)
	if lines, c := e.lines(), e.fc.caret.pos; c.Line < len(lines) {
		x += e.layouts.line(lines[c.Line]).colX(c.Col) - e.hscroll
	}
	y := float32(max(e.fc.selected, 0))*e.rowPitch() - e.GetScrollOffset()
	return p.AddXY(x, y), rowHeight()
}
