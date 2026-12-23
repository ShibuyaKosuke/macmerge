package ui

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"

	"github.com/ShibuyaKosuke/macmerge/internal/diff"
	"github.com/ShibuyaKosuke/macmerge/internal/edit"
)

func init() { ime = noInputMethod{} } // Mac で実行しても、本物の日本語入力は使わない

// openEdit はファイル比較を開き、左の先頭にカーソルを置いて、入力できる状態にする。
func openEdit(t *testing.T, left, right string) *fileCompare {
	t.Helper()
	fc := openTest(t, left, right)
	fc.win.Resize(fyne.NewSize(1200, 800))
	fc.win.Canvas().Focus(fc.list)
	put(fc, true, 0, 0)
	return fc
}

func put(fc *fileCompare, left bool, line, col int) {
	fc.setCaret(caretAt(left, edit.Pos{Line: line, Col: col}))
}

// typing はウィンドウと同じように、フォーカスのある部品へ文字を送る。
func typing(fc *fileCompare, s string) {
	for _, r := range s {
		fc.win.Canvas().Focused().TypedRune(r)
	}
}

func press(fc *fileCompare, keys ...fyne.KeyName) {
	for _, k := range keys {
		fc.win.Canvas().Focused().(desktop.Keyable).KeyDown(&fyne.KeyEvent{Name: k})
		fc.win.Canvas().Focused().TypedKey(&fyne.KeyEvent{Name: k})
	}
}

func shortcut(fc *fileCompare, s fyne.Shortcut) {
	fc.win.Canvas().Focused().(fyne.Shortcutable).TypedShortcut(s)
}

func holdShift(t *testing.T, f func()) {
	t.Helper()
	old := shiftHeld
	shiftHeld = func() bool { return true }
	defer func() { shiftHeld = old }()
	f()
}

func wantLines(t *testing.T, fc *fileCompare, left bool, want string) {
	t.Helper()
	if got := strings.Join(fc.lines(left), "|"); got != want {
		t.Errorf("%s = %q, want %q", pick(left, "左", "右"), got, want)
	}
	// 画面の行の対応が、いつも今の内容と合っていること
	full := diff.Compute(fc.left.Lines, fc.right.Lines, fc.opts)
	if !fc.slow && fmt.Sprint(full) != fmt.Sprint(fc.result) {
		t.Errorf("比較結果が古い: %v, want %v", fc.result, full)
	}
}

func TestTypeAndSave(t *testing.T) {
	fc := openEdit(t, "a\nb\n", "a\nb\n")
	put(fc, false, 1, 1)
	typing(fc, "日本語")
	press(fc, fyne.KeyReturn)
	typing(fc, "c")
	wantLines(t, fc, false, "a|b日本語|c")
	wantLines(t, fc, true, "a|b")
	if fc.leftDirty || !fc.rightDirty || fc.saveR.Disabled() || !fc.saveL.Disabled() {
		t.Error("編集した側だけが未保存になっていない")
	}
	if !strings.Contains(fc.status.Text, "差異 1 / 1") {
		t.Errorf("status = %q", fc.status.Text)
	}
	shortcut(fc, &desktop.CustomShortcut{KeyName: fyne.KeyS, Modifier: fyne.KeyModifierShortcutDefault})
	wantFile(t, fc.rightPath, "a\nb日本語\nc\n")
	wantFile(t, fc.leftPath, "a\nb\n")
	if fc.dirty() {
		t.Error("保存したのに未保存の印が残っている")
	}
}

// 違いを手で直したら、差異が消えること
func TestTypingRemovesDifference(t *testing.T) {
	fc := openEdit(t, "x\nab\n", "x\nabc\n")
	put(fc, true, 1, 2)
	typing(fc, "c")
	if n := len(fc.result.Blocks); n != 0 || !strings.Contains(fc.status.Text, "差異はありません") {
		t.Errorf("差異 = %d, status = %q", n, fc.status.Text)
	}
}

func TestDeleteKeys(t *testing.T) {
	fc := openEdit(t, "ab\ncd\n", "")
	put(fc, true, 1, 0)
	press(fc, fyne.KeyBackspace)
	wantLines(t, fc, true, "abcd")
	press(fc, fyne.KeyDelete, fyne.KeyBackspace)
	wantLines(t, fc, true, "ad")
	put(fc, true, 0, 0)
	press(fc, fyne.KeyBackspace)
	put(fc, true, 0, 2)
	press(fc, fyne.KeyDelete)
	wantLines(t, fc, true, "ad")
}

func TestUndoRedoTyping(t *testing.T) {
	fc := openEdit(t, "a\nb\n", "a\nb\n")
	put(fc, true, 0, 1)
	typing(fc, "123")
	press(fc, fyne.KeyReturn)
	typing(fc, "45")
	press(fc, fyne.KeyBackspace, fyne.KeyBackspace)
	undo, redo := &fyne.ShortcutUndo{}, &fyne.ShortcutRedo{}
	states := []string{"a123||b", "a123|45|b", "a123||b", "a123|b", "a|b"}
	wantLines(t, fc, true, states[0])
	for _, s := range states[1:] { // 続けて打った文字、続けて消した文字は、まとめて戻る
		shortcut(fc, undo)
		wantLines(t, fc, true, s)
	}
	if fc.dirty() || !fc.undoBtn.Disabled() || fc.caret.pos != (edit.Pos{Line: 0, Col: 1}) {
		t.Errorf("最初の状態に戻っていない: dirty=%v caret=%v", fc.dirty(), fc.caret)
	}
	for i := len(states) - 2; i >= 0; i-- {
		shortcut(fc, redo)
		wantLines(t, fc, true, states[i])
	}
	if !fc.redoBtn.Disabled() || !fc.dirty() {
		t.Error("やり直しが終わっていない")
	}
	shortcut(fc, undo)
	typing(fc, "x") // 新しく入力したら、やり直しは消える
	if !fc.redoBtn.Disabled() {
		t.Error("やり直しが残っている")
	}
}

// 入力とコピーを混ぜても、逆の順に元へ戻ること
func TestUndoMixesTypingAndCopy(t *testing.T) {
	fc := openEdit(t, "L\nsame\n1\n", "R\nsame\n2\n")
	typing(fc, "x")
	fc.copyBlock(0, true)
	fc.copyAll(false)
	wantLines(t, fc, true, "xL|same|2")
	wantLines(t, fc, false, "xL|same|2")
	fc.undoLast()
	wantLines(t, fc, true, "xL|same|1")
	fc.undoLast()
	wantLines(t, fc, false, "R|same|2")
	fc.undoLast()
	wantLines(t, fc, true, "L|same|1")
	if fc.dirty() {
		t.Error("元の内容なのに未保存の印が残る")
	}
}

// 保存したあとに元へ戻し、やり直したら、保存した内容と同じなので未保存の印が消えること
func TestRedoToSavedState(t *testing.T) {
	fc := openEdit(t, "a\n", "a\n")
	typing(fc, "1")
	fc.saveAll()
	typing(fc, "2") // 保存をはさんだら、別の「元に戻す」になる
	fc.undoLast()
	wantLines(t, fc, true, "1a")
	if fc.dirty() {
		t.Error("保存した内容なのに未保存の印が付いている")
	}
	fc.undoLast()
	if !fc.dirty() {
		t.Error("ファイルと違うのに未保存の印が付かない")
	}
	fc.redoLast()
	if fc.dirty() {
		t.Error("保存した内容に戻したのに未保存の印が付いている")
	}
}

// 入力した内容も、ほかのアプリの変更を確認なしで上書きしないこと
func TestTypedTextAsksBeforeOverwriting(t *testing.T) {
	fc := openEdit(t, "a\n", "b\n")
	typing(fc, "mine")
	writeFile(t, fc.leftPath, "theirs\n")
	fc.saveAll()
	wantFile(t, fc.leftPath, "theirs\n")
	pressDialog(t, fc.win, "変更後の内容を読み込む")
	wantLines(t, fc, true, "theirs")
	fc.undoLast()
	wantLines(t, fc, true, "minea")
	if !fc.leftDirty {
		t.Error("未保存の印が付かない")
	}
}

func TestBinaryCannotBeEdited(t *testing.T) {
	fc := openTest(t, binA, "text\n")
	fc.win.Canvas().Overlays().Top().Hide() // 読み込めないというエラー
	fc.win.Canvas().Overlays().Remove(fc.win.Canvas().Overlays().Top())
	fc.win.Canvas().Focus(fc.list)
	typing(fc, "x")
	press(fc, fyne.KeyReturn, fyne.KeyBackspace, fyne.KeyDelete, fyne.KeyTab, fyne.KeyDown)
	fyne.CurrentApp().Clipboard().SetContent("paste")
	for _, s := range []fyne.Shortcut{&fyne.ShortcutPaste{}, &fyne.ShortcutSelectAll{}, &fyne.ShortcutCut{}} {
		shortcut(fc, s)
	}
	fc.saveAll()
	fc.save(true)
	if fc.dirty() {
		t.Error("編集できてしまった")
	}
	wantFile(t, fc.leftPath, binA)
	wantFile(t, fc.rightPath, "text\n")
}

func TestSelectionAndClipboard(t *testing.T) {
	fc := openEdit(t, "abc\ndef\n", "")
	put(fc, true, 0, 1)
	holdShift(t, func() { press(fc, fyne.KeyDown, fyne.KeyRight) })
	shortcut(fc, &fyne.ShortcutCopy{})
	if got := fyne.CurrentApp().Clipboard().Content(); got != "bc\nde" {
		t.Fatalf("コピー = %q", got)
	}
	shortcut(fc, &fyne.ShortcutCut{})
	wantLines(t, fc, true, "af")
	shortcut(fc, &fyne.ShortcutPaste{})
	shortcut(fc, &fyne.ShortcutPaste{})
	wantLines(t, fc, true, "abc|debc|def")
	shortcut(fc, &fyne.ShortcutSelectAll{})
	typing(fc, "x")
	wantLines(t, fc, true, "x")
	fc.undoLast()
	wantLines(t, fc, true, "abc|debc|def")

	// 選択中の矢印は、選択の端へ動く
	put(fc, true, 0, 0)
	holdShift(t, func() { press(fc, fyne.KeyEnd) })
	press(fc, fyne.KeyLeft)
	if fc.caret != caretAt(true, edit.Pos{}) {
		t.Errorf("caret = %+v", fc.caret)
	}
}

func TestTabIndents(t *testing.T) {
	fc := openEdit(t, "a\n\n    b\nc\n", "")
	typing(fc, "")
	press(fc, fyne.KeyTab)
	wantLines(t, fc, true, "\ta||    b|c")
	fc.setCaret(caret{left: true, anchor: edit.Pos{}, pos: edit.Pos{Line: 3}})
	press(fc, fyne.KeyTab) // 複数行の選択は消さずに字下げする。行頭で終わる行は含まない
	wantLines(t, fc, true, "\t\ta||\t    b|c")
	holdShift(t, func() { press(fc, fyne.KeyTab, fyne.KeyTab) })
	wantLines(t, fc, true, "a||b|c")
	fc.undoLast()
	wantLines(t, fc, true, "\ta||    b|c")
}

// 空のファイルどうしでも入力でき、消したら空に戻ること
func TestTypeIntoEmptyFile(t *testing.T) {
	fc := openEdit(t, "", "")
	if n := fc.list.Length(); n != 1 {
		t.Fatalf("行数 = %d, want 1", n)
	}
	press(fc, fyne.KeyDown, fyne.KeyUp, fyne.KeyEnd, fyne.KeyBackspace, fyne.KeyDelete)
	typing(fc, "あ")
	wantLines(t, fc, true, "あ")
	fc.saveAll()
	wantFile(t, fc.leftPath, "あ\n")
	press(fc, fyne.KeyBackspace)
	fc.saveAll()
	wantFile(t, fc.leftPath, "")
}

// 改行コードが混在したファイルを編集しても、触っていない行は変わらないこと
func TestEditMixedLineEndings(t *testing.T) {
	fc := openEdit(t, "a\r\nb\nc\r\n", "a\n")
	put(fc, true, 1, 1)
	typing(fc, "!")
	fc.saveAll()
	wantFile(t, fc.leftPath, "a\r\nb!\nc\r\n")
}

// MARK: 日本語入力

// fakeIME は、変換中のときの macOS の様子をまねる。
type fakeIME struct {
	text      string
	discarded int
	x, y      float32
}

func (f *fakeIME) available() bool          { return true }
func (f *fakeIME) marked() (string, bool)   { return f.text, f.text != "" }
func (f *fakeIME) clear()                   { f.text = "" }
func (f *fakeIME) discard()                 { f.text = ""; f.discarded++ }
func (f *fakeIME) setCaret(x, y, _ float32) { f.x, f.y = x, y }

func useFakeIME(t *testing.T, fc *fileCompare) *fakeIME {
	t.Helper()
	old := ime
	f := &fakeIME{}
	ime = f
	fc.list.watching = true // テストでは見張りを動かさず、表示を直接確かめる
	t.Cleanup(func() { ime = old })
	return f
}

// 変換中の Enter、Backspace、矢印などが、ファイルの内容やカーソルに影響しないこと
func TestKeysWhileComposing(t *testing.T) {
	fc := openEdit(t, "ab\ncd\n", "")
	f := useFakeIME(t, fc)
	put(fc, true, 1, 1)
	f.text = "へんかん"
	press(fc, fyne.KeyBackspace, fyne.KeyDelete, fyne.KeyLeft, fyne.KeyRight, fyne.KeyUp, fyne.KeyDown,
		fyne.KeyTab, fyne.KeySpace, fyne.KeyEscape, fyne.KeyReturn)
	wantLines(t, fc, true, "ab|cd")
	if fc.caret.pos != (edit.Pos{Line: 1, Col: 1}) || fc.dirty() {
		t.Errorf("変換中の操作で変わった: %+v dirty=%v", fc.caret, fc.dirty())
	}
	typing(fc, "変換") // Enter で確定すると、文字がここに届く
	wantLines(t, fc, true, "ab|c変換d")
	press(fc, fyne.KeyReturn) // 確定したあとの Enter は改行になる
	wantLines(t, fc, true, "ab|c変換|d")
	fc.undoLast()
	fc.undoLast()
	wantLines(t, fc, true, "ab|cd")
}

// 変換中に保存やクリックをしたら、見えている文字のまま確定すること
func TestCommitComposing(t *testing.T) {
	fc := openEdit(t, "a\nb\n", "")
	f := useFakeIME(t, fc)
	f.text = "かな"
	shortcut(fc, &desktop.CustomShortcut{KeyName: fyne.KeyS, Modifier: fyne.KeyModifierShortcutDefault})
	wantFile(t, fc.leftPath, "かなa\nb\n")
	f.text = "x"
	clickText(fc, true, 1, 0)
	wantLines(t, fc, true, "かなxa|b")
	if f.discarded != 2 || fc.caret.pos.Line != 1 {
		t.Errorf("discard = %d, caret = %+v", f.discarded, fc.caret)
	}
}

// 変換中の文字列が、カーソルの位置に見えること（ファイルの内容は変わらない）
func TestComposingIsShown(t *testing.T) {
	fc := openEdit(t, "abcd\n", "")
	put(fc, true, 0, 2)
	fc.list.composing = "にほん"
	fc.list.Refresh()
	if got := shownText(t, fc, 0, true); got != "abにほんcd" {
		t.Errorf("表示 = %q", got)
	}
	wantLines(t, fc, true, "abcd")
}

// MARK: マウスと表示

// rowWidgets は、画面に出ている行を番号ごとに返す。
func rowWidgets(fc *fileCompare) map[int]*rowWidget {
	rows := map[int]*rowWidget{}
	walk(fc.win.Content(), fyne.Position{}, func(o fyne.CanvasObject, _ fyne.Position) bool {
		if r, ok := o.(*rowWidget); ok {
			rows[r.row] = r
		}
		return true
	})
	return rows
}

func shownText(t *testing.T, fc *fileCompare, row int, left bool) string {
	t.Helper()
	r := rowWidgets(fc)[row]
	if r == nil {
		t.Fatalf("行 %d が画面に出ていない", row)
	}
	rr := test.WidgetRenderer(r).(*rowRenderer)
	return strings.TrimPrefix(pick(left, rr.left, rr.right).text.Text, blank)
}

// pointAt は、表示行 row の col 文字目の境目の、ウィンドウの中の位置を返す。
func pointAt(fc *fileCompare, left bool, row int, x float32) fyne.Position {
	p := fyne.CurrentApp().Driver().AbsolutePositionForObject(fc.list)
	x0, _ := fc.list.textArea(left)
	return p.AddXY(x0+x-fc.list.hscroll, (float32(row)+0.4)*fc.list.rowPitch()-fc.list.GetScrollOffset())
}

func clickText(fc *fileCompare, left bool, row int, x float32) {
	at := pointAt(fc, left, row, x)
	ev := &desktop.MouseEvent{Button: desktop.MouseButtonPrimary}
	ev.AbsolutePosition = at
	fc.list.clickedAt = time.Time{}
	for _, r := range rowWidgets(fc) {
		r.MouseDown(ev) // どの行に届いても、位置から行を決める
		return
	}
}

func TestClickPlacesCaret(t *testing.T) {
	fc := openEdit(t, "日本語abc\nx\n", "日本語abc\nonly right\nx\n")
	w := measure("日本").Width
	clickText(fc, true, 0, w+1)
	if fc.caret != caretAt(true, edit.Pos{Col: 2}) {
		t.Errorf("caret = %+v", fc.caret)
	}
	clickText(fc, false, 1, 9999)
	if fc.caret != caretAt(false, edit.Pos{Line: 1, Col: 10}) || fc.current != 0 {
		t.Errorf("caret = %+v current = %d", fc.caret, fc.current)
	}
	// 左に行が無いところでは、差異を選び、カーソルは次の行の先頭に置く
	clickText(fc, true, 1, 0)
	if fc.caret != caretAt(true, edit.Pos{Line: 1}) || fc.selected != 1 || fc.current != 0 {
		t.Errorf("caret = %+v selected = %d current = %d", fc.caret, fc.selected, fc.current)
	}
	fc.copyCurrent(false)
	wantLines(t, fc, true, "日本語abc|only right|x")
}

func TestDragAndDoubleClick(t *testing.T) {
	fc := openEdit(t, "foo bar\nbaz\n", "")
	clickText(fc, true, 0, 0)
	ev := &fyne.DragEvent{}
	ev.AbsolutePosition = pointAt(fc, true, 1, measure("ba").Width)
	for _, r := range rowWidgets(fc) {
		r.Dragged(ev)
		break
	}
	if from, to := fc.caret.selection(); from != (edit.Pos{}) || to != (edit.Pos{Line: 1, Col: 2}) {
		t.Errorf("ドラッグ: %v %v", from, to)
	}
	down := &desktop.MouseEvent{Button: desktop.MouseButtonPrimary}
	down.AbsolutePosition = pointAt(fc, true, 0, measure("foo b").Width)
	fc.list.clickedAt = time.Time{}
	for i, want := range []string{"", "bar", "foo bar\n"} {
		fc.list.mouseDown(down)
		from, to := fc.caret.selection()
		if got := edit.Text(fc.lines(true), from, to); got != want {
			t.Errorf("%d 回目のクリック: %q, want %q", i+1, got, want)
		}
	}
}

// 描く位置の計算と、実際に描かれる文字列の幅が合っていること
func TestLayoutMatchesMeasuredWidth(t *testing.T) {
	openTest(t, "", "")
	var c layoutCache
	for _, s := range []string{"", "hello, world", "\tif x {", "日本語とabcの混在。", "ｶﾅ 全角　空白 と 日本 語 の 空 白\tx", "(){}[]<>=!"} {
		l := c.line(s)
		if got, want := l.width(), measure(blank+expandTabs(s)).Width-measure(blank).Width; math.Abs(float64(got-want)) > 0.5 {
			t.Errorf("%q: 幅 = %v, want %v", s, got, want)
		}
		for i, col := range l.start {
			if got := l.xCol(l.x[i]); got != col {
				t.Errorf("%q: xCol(%v) = %d, want %d", s, l.x[i], got, col)
			}
		}
	}
}

// 長い行でカーソルを端へ動かすと、横にスクロールして見えること
func TestHorizontalScroll(t *testing.T) {
	long := strings.Repeat("0123456789", 100)
	fc := openEdit(t, long+"\nx\n", "")
	if got := shownText(t, fc, 0, true); !strings.HasPrefix(got, "0123") || !strings.HasSuffix(got, "…") {
		t.Errorf("最初の表示 = %q", got)
	}
	press(fc, fyne.KeyEnd)
	if got := shownText(t, fc, 0, true); fc.list.hscroll <= 0 || !strings.HasSuffix(got, "789") {
		t.Errorf("行末の表示 = %q (hscroll=%v)", got, fc.list.hscroll)
	}
	typing(fc, "END")
	if got := shownText(t, fc, 0, true); !strings.HasSuffix(got, "789END") {
		t.Errorf("入力後の表示 = %q", got)
	}
	press(fc, fyne.KeyHome)
	if fc.list.hscroll != 0 {
		t.Errorf("行頭に戻ったのに hscroll = %v", fc.list.hscroll)
	}
	press(fc, fyne.KeyEnd, fyne.KeyDown)
	if fc.list.hscroll != 0 || shownText(t, fc, 1, true) != "x" {
		t.Errorf("短い行に移っても横にずれたまま: hscroll = %v", fc.list.hscroll)
	}
}

// ↑↓ は同じ横位置を保ち、相手側にしか無い行は飛ばすこと
func TestVerticalMove(t *testing.T) {
	fc := openEdit(t, "abcdef\nx\nabcdef\n", "abcdef\n1\n2\n3\nx\nabcdef\n")
	put(fc, true, 0, 4)
	press(fc, fyne.KeyDown)
	if fc.caret.pos != (edit.Pos{Line: 1, Col: 1}) {
		t.Errorf("caret = %v", fc.caret.pos)
	}
	press(fc, fyne.KeyDown)
	if fc.caret.pos != (edit.Pos{Line: 2, Col: 4}) {
		t.Errorf("caret = %v", fc.caret.pos)
	}
	press(fc, fyne.KeyDown, fyne.KeyPageUp, fyne.KeyUp)
	if fc.caret.pos != (edit.Pos{}) {
		t.Errorf("caret = %v", fc.caret.pos)
	}
}

// 比較に時間がかかるファイルでも、入力のたびの結果が正しいこと
func TestEditSlowFile(t *testing.T) {
	var l, r []string
	for i := range 3000 {
		l = append(l, fmt.Sprint("line ", i))
		r = append(r, pick(i%50 == 0, "changed", fmt.Sprint("line ", i)))
	}
	fc := openEdit(t, strings.Join(l, "\n")+"\n", strings.Join(r, "\n")+"\n")
	fc.slow = true
	put(fc, true, 1500, 0)
	before := len(fc.result.Blocks)
	typing(fc, "x")
	press(fc, fyne.KeyReturn)
	typing(fc, "y")
	fc.rescan.Stop()
	if n := len(fc.result.Blocks); n != before {
		t.Errorf("差異 = %d, want %d（1500 行目は最初から違う行）", n, before)
	}
	if fc.selected != 1501 || fc.current < 0 {
		t.Errorf("selected = %d current = %d", fc.selected, fc.current)
	}
	for len(fc.undo) > 0 {
		fc.undoLast()
	}
	fc.rescan.Stop()
	fc.slow = false
	wantLines(t, fc, true, strings.Join(l, "|"))
}

func TestCloseAsksAfterTyping(t *testing.T) {
	fc := openEdit(t, "a\n", "b\n")
	typing(fc, "x")
	fc.tryClose()
	if fc.win.Canvas().Overlays().Top() == nil {
		t.Error("未保存なのに確認が出ない")
	}
	if got, _ := os.ReadFile(fc.leftPath); string(got) != "a\n" {
		t.Errorf("閉じる前に保存された: %q", got)
	}
}

// 裏で比較し直した結果が今より粗いときは、使わないこと
func TestCoarserRescanIsIgnored(t *testing.T) {
	fc := openEdit(t, "a\nx\nb\ny\n", "a\n1\nb\n2\n")
	fc.replaceResult(diff.Result{
		Rows:   []diff.Row{{Left: 0, Right: 0, Kind: diff.Changed}},
		Blocks: []diff.Block{{Left: diff.Range{End: 1}, Right: diff.Range{End: 1}, Rows: diff.Range{End: 1}}},
	})
	if n := len(fc.result.Blocks); n != 2 {
		t.Errorf("差異 = %d, want 2", n)
	}
}

// 詳細ペインは、とても長い行では違う部分のまわりだけを出すこと
func TestClipDetail(t *testing.T) {
	text, ok, hl := clipDetail(detail{"\tab", true, diff.Range{Start: 1, End: 2}})
	if text != "    ab" || !ok || hl != (diff.Range{Start: 4, End: 5}) {
		t.Errorf("短い行: %q %v", text, hl)
	}
	long := strings.Repeat("あ", 1000) + "違い" + strings.Repeat("い", 1000)
	text, _, hl = clipDetail(detail{long, true, diff.Range{Start: 1000, End: 1002}})
	if got := string([]rune(text)[hl.Start:hl.End]); got != "違い" || edit.RuneLen(text) > 402 {
		t.Errorf("長い行: 強調 = %q 長さ = %d", got, edit.RuneLen(text))
	}
	if text, _, _ = clipDetail(detail{long, true, diff.Range{Start: 0, End: 2002}}); edit.RuneLen(text) > 402 {
		t.Errorf("全体が違う長い行: 長さ = %d", edit.RuneLen(text))
	}
}
