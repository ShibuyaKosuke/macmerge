package ui

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"

	"github.com/ShibuyaKosuke/macmerge/internal/edit"
)

func cmdKey(k fyne.KeyName, more ...fyne.KeyModifier) fyne.Shortcut {
	m := fyne.KeyModifierShortcutDefault
	for _, x := range more {
		m |= x
	}
	return &desktop.CustomShortcut{KeyName: k, Modifier: m}
}

// openFind は ⌘F で欄を開き、検索する文字列を打つ。
func openFind(t *testing.T, fc *fileCompare, text string) {
	t.Helper()
	shortcut(fc, cmdKey(fyne.KeyF))
	if fc.win.Canvas().Focused() != fyne.Focusable(fc.find.query) || !fc.find.box.Visible() {
		t.Fatal("⌘F で検索欄に移らない")
	}
	typing(fc, text)
}

func wantSelected(t *testing.T, fc *fileCompare, left bool, line, from, to int) {
	t.Helper()
	want := caret{left: left, anchor: edit.Pos{Line: line, Col: from}, pos: edit.Pos{Line: line, Col: to}}
	if fc.caret != want {
		t.Errorf("選択 = %+v, want %+v", fc.caret, want)
	}
}

func wantLabel(t *testing.T, fc *fileCompare, want string) {
	t.Helper()
	if got := fc.find.label.Text; !strings.Contains(got, want) {
		t.Errorf("表示 = %q, want %q", got, want)
	}
}

func TestFindWhileTyping(t *testing.T) {
	fc := openEdit(t, "xx\nabc ab\nAB\n", "ab\n")
	openFind(t, fc, "a")
	wantSelected(t, fc, true, 1, 0, 1)
	wantLabel(t, fc, "1 / 3 件")
	press(fc, fyne.KeyBackspace)
	typing(fc, "b") // 打ち直したら、先へ進まずに最初の場所から探す
	wantSelected(t, fc, true, 1, 1, 2)
	press(fc, fyne.KeyHome)
	typing(fc, "a")
	wantSelected(t, fc, true, 1, 0, 2)
	press(fc, fyne.KeyReturn)
	wantSelected(t, fc, true, 1, 4, 6)
	press(fc, fyne.KeyF3)
	wantSelected(t, fc, true, 2, 0, 2)
	wantLabel(t, fc, "3 / 3 件")
	press(fc, fyne.KeyReturn)
	wantSelected(t, fc, true, 1, 0, 2)
	wantLabel(t, fc, "先頭に戻りました")
	holdShift(t, func() { press(fc, fyne.KeyReturn) })
	wantSelected(t, fc, true, 2, 0, 2)
	wantLabel(t, fc, "末尾に戻りました")
	typing(fc, "zz")
	wantLabel(t, fc, "見つかりません")
	wantSelected(t, fc, true, 2, 0, 2)
	wantLines(t, fc, true, "xx|abc ab|AB")
	if fc.dirty() {
		t.Error("検索しただけで未保存になった")
	}

	// Esc で閉じたあとも、⌘G と F3 で続けられる
	press(fc, fyne.KeyBackspace, fyne.KeyBackspace, fyne.KeyEscape)
	if fc.find.box.Visible() || fc.win.Canvas().Focused() != fyne.Focusable(fc.list) {
		t.Fatal("Esc で一覧に戻らない")
	}
	shortcut(fc, cmdKey(fyne.KeyG))
	wantSelected(t, fc, true, 1, 0, 2)
	press(fc, fyne.KeyF3)
	wantSelected(t, fc, true, 1, 4, 6)
	shortcut(fc, cmdKey(fyne.KeyG, fyne.KeyModifierShift))
	wantSelected(t, fc, true, 1, 0, 2)
}

func TestFindOptions(t *testing.T) {
	fc := openEdit(t, "ABC abc ab\n", "")
	openFind(t, fc, "ab")
	wantLabel(t, fc, "/ 3 件")
	b := fc.find
	b.opts.CaseSensitive = true
	b.restart()
	wantLabel(t, fc, "/ 2 件")
	b.opts.Word = true
	b.restart()
	wantLabel(t, fc, "1 / 1 件")
	wantSelected(t, fc, true, 0, 8, 10)
	b.opts = edit.Query{Regexp: true}
	b.query.SetText("(")
	wantLabel(t, fc, "数が合っていません")
	press(fc, fyne.KeyReturn) // 読めない正規表現で押しても、何も起きない
	b.replaceOne()
	b.replaceAll(false)
	wantLines(t, fc, true, "ABC abc ab")
	if !b.steps[3].Disabled() {
		t.Error("置換ボタンが押せる")
	}
	b.query.SetText("b.?")
	wantLabel(t, fc, "/ 3 件")
}

// 検索と置換は、カーソルのある側だけに行うこと
func TestFindFollowsSide(t *testing.T) {
	fc := openEdit(t, "a\na\n", "x\na\nb\n")
	openFind(t, fc, "a")
	wantLabel(t, fc, "1 / 2 件")
	clickText(fc, false, 0, 0)
	if fc.find.sideBtn.Text != "右を検索" {
		t.Errorf("対象 = %q", fc.find.sideBtn.Text)
	}
	wantLabel(t, fc, "1 件")
	fc.find.replaceAll(false)
	wantLines(t, fc, true, "a|a")
	wantLines(t, fc, false, "x||b")
	test.Tap(fc.find.sideBtn)
	if !fc.caret.left || fc.find.sideBtn.Text != "左を検索" {
		t.Error("ボタンで左に戻らない")
	}
	wantLabel(t, fc, "2 件")
}

// 選択している言葉が検索欄に入り、開き直したときは前の言葉が残ること
func TestFindUsesSelection(t *testing.T) {
	fc := openEdit(t, "a.b axb a.b\n", "")
	fc.setCaret(caret{left: true, pos: edit.Pos{Col: 3}})
	shortcut(fc, cmdKey(fyne.KeyF))
	if fc.find.query.Text != "a.b" {
		t.Errorf("検索欄 = %q", fc.find.query.Text)
	}
	wantLabel(t, fc, "1 / 2 件")
	typing(fc, "x") // 全体が選ばれているので、打つと入れ替わる
	if fc.find.query.Text != "x" {
		t.Errorf("検索欄 = %q", fc.find.query.Text)
	}
	press(fc, fyne.KeyEscape)
	fc.setCaret(caret{left: true, pos: edit.Pos{Col: 3}})
	fc.find.opts.Regexp = true
	shortcut(fc, cmdKey(fyne.KeyF, fyne.KeyModifierAlt))
	if fc.find.query.Text != `a\.b` || fc.win.Canvas().Focused() != fyne.Focusable(fc.find.with) {
		t.Errorf("検索欄 = %q", fc.find.query.Text)
	}
	shortcut(fc, cmdKey(fyne.KeyF)) // 見つけたところの選択では、検索欄を書き換えない
	if fc.find.query.Text != `a\.b` {
		t.Errorf("検索欄 = %q", fc.find.query.Text)
	}
}

func TestReplaceOneByOne(t *testing.T) {
	fc := openEdit(t, "a a\na\n", "a a\na\n")
	openFind(t, fc, "a")
	shortcut(fc, cmdKey(fyne.KeyF, fyne.KeyModifierAlt))
	typing(fc, "aa")
	press(fc, fyne.KeyReturn)
	wantLines(t, fc, true, "aa a|a")
	wantSelected(t, fc, true, 0, 3, 4) // 置き換えたところではなく、次へ移る
	press(fc, fyne.KeyF3)              // 置き換えずに飛ばす
	press(fc, fyne.KeyReturn)
	wantLines(t, fc, true, "aa a|aa")
	wantLines(t, fc, false, "a a|a")
	if len(fc.result.Blocks) == 0 || !fc.leftDirty {
		t.Error("差異と未保存の印が付かない")
	}

	// 置き換えた直後の ⌘Z は、欄の文字ではなく置き換えを戻す
	shortcut(fc, &fyne.ShortcutUndo{})
	wantLines(t, fc, true, "aa a|a")
	shortcut(fc, &fyne.ShortcutUndo{})
	wantLines(t, fc, true, "a a|a")
	shortcut(fc, cmdKey(fyne.KeyZ, fyne.KeyModifierShift))
	wantLines(t, fc, true, "aa a|a")
	shortcut(fc, &fyne.ShortcutUndo{})
	if fc.dirty() || fc.find.with.Text != "aa" {
		t.Errorf("dirty = %v 置換欄 = %q", fc.dirty(), fc.find.with.Text)
	}
	shortcut(fc, &fyne.ShortcutUndo{}) // もう戻す置き換えが無いので、欄の文字を戻す
	wantLines(t, fc, true, "a a|a")
	if fc.find.with.Text == "aa" {
		t.Error("欄の文字が戻らない")
	}
}

// 一致を選んでいないときの「置換」は、まず見つけるだけで、知らない間に置き換えないこと
func TestReplaceFindsFirst(t *testing.T) {
	fc := openEdit(t, "a\nb\na\n", "")
	openFind(t, fc, "a")
	fc.find.with.SetText("X")
	put(fc, true, 1, 0)
	fc.find.replaceOne()
	wantLines(t, fc, true, "a|b|a")
	wantSelected(t, fc, true, 2, 0, 1)
	fc.find.replaceOne()
	wantLines(t, fc, true, "a|b|X")
}

func TestReplaceAllIsOneUndo(t *testing.T) {
	fc := openEdit(t, "a1\nb\na2 a3\n", "a1\nb\nA2 A3\n")
	put(fc, true, 1, 1)
	shortcut(fc, cmdKey(fyne.KeyF))
	fc.find.query.SetText("A")
	fc.find.with.SetText("日本")
	put(fc, true, 1, 1)
	test.Tap(fc.find.steps[3])
	wantLines(t, fc, true, "日本1|b|日本2 日本3")
	wantLabel(t, fc, "3 か所を置き換えました")
	if fc.caret != caretAt(true, edit.Pos{Line: 1, Col: 1}) || len(fc.undo) != 1 {
		t.Errorf("caret = %+v undo = %d", fc.caret, len(fc.undo))
	}
	shortcut(fc, &fyne.ShortcutUndo{})
	wantLines(t, fc, true, "a1|b|a2 a3")
	wantLabel(t, fc, "3 件")
	fc.saveAll()
	wantFile(t, fc.leftPath, "a1\nb\na2 a3\n")
	fc.redoLast()
	fc.saveAll()
	wantFile(t, fc.leftPath, "日本1\nb\n日本2 日本3\n")
	wantFile(t, fc.rightPath, "a1\nb\nA2 A3\n")
}

func TestReplaceInSelection(t *testing.T) {
	fc := openEdit(t, "a a\na\na a\na\n", "")
	openFind(t, fc, "a")
	fc.find.with.SetText("long")
	sel := caret{left: true, anchor: edit.Pos{Col: 1}, pos: edit.Pos{Line: 2, Col: 1}}
	fc.setCaret(sel)
	fc.find.restart() // 何行もの選択は、検索し直しても残る
	if fc.caret != sel || fc.find.rangeBtn.Disabled() {
		t.Fatalf("選択が消えた: %+v", fc.caret)
	}
	test.Tap(fc.find.rangeBtn)
	wantLines(t, fc, true, "a long|long|long a|a")
	want := caret{left: true, anchor: edit.Pos{Col: 1}, pos: edit.Pos{Line: 2, Col: 4}}
	if fc.caret != want {
		t.Errorf("選択 = %+v, want %+v", fc.caret, want)
	}
	test.Tap(fc.find.rangeBtn)
	wantLabel(t, fc, "選択範囲には見つかりません")
}

// 改行を入れる置き換えでも、ほかの行の改行コードが変わらないこと
func TestReplaceKeepsLineEndings(t *testing.T) {
	fc := openEdit(t, "a,b\r\nc,d\ne\r\nf\n", "")
	fc.find.opts.Regexp = true
	openFind(t, fc, ",")
	fc.find.with.SetText(`;\n`)
	put(fc, true, 2, 1)
	fc.find.replaceAll(false)
	wantLines(t, fc, true, "a;|b|c;|d|e|f")
	if fc.caret.pos != (edit.Pos{Line: 4, Col: 1}) {
		t.Errorf("caret = %+v", fc.caret)
	}
	fc.saveAll()
	wantFile(t, fc.leftPath, "a;\r\nb\r\nc;\nd\ne\r\nf\n")
	fc.undoLast()
	fc.saveAll()
	wantFile(t, fc.leftPath, "a,b\r\nc,d\ne\r\nf\n")
}

// 幅の無い一致（行頭）を順に置き換えても、同じ場所で繰り返さないこと
func TestReplaceEmptyMatches(t *testing.T) {
	for _, c := range []struct{ re, want string }{{"^", "> a|> b"}, {"$", "a> |b> "}} {
		fc := openEdit(t, "a\nb\n", "")
		fc.find.opts.Regexp = true
		openFind(t, fc, c.re)
		fc.find.with.SetText("> ")
		fc.find.replaceOne()
		fc.find.replaceOne()
		wantLines(t, fc, true, c.want)
	}
}

func TestReplaceNoChange(t *testing.T) {
	fc := openEdit(t, "abc\n", "abc\n")
	openFind(t, fc, "b")
	fc.find.with.SetText("b")
	fc.find.replaceAll(false)
	fc.find.replaceOne()
	if fc.dirty() || len(fc.undo) != 0 {
		t.Error("同じ文字列への置き換えで未保存になった")
	}
	fc.find.opts.Regexp = true
	fc.find.with.SetText("$1")
	fc.find.restart()
	fc.find.replaceAll(false)
	wantLabel(t, fc, "$1 にあたるかっこ")
	wantLines(t, fc, true, "abc")
}

// Shift_JIS のファイルにある「～」は、Mac で打つ「〜」と番号が違っても見つかり、保存もできること
func TestFindInShiftJIS(t *testing.T) {
	const sjis = "1\x81\x602\n" // 1～2
	fc := openEdit(t, sjis, "")
	openFind(t, fc, "\u301C")
	wantLabel(t, fc, "1 / 1 件")
	fc.find.with.SetText("\u2212")
	fc.find.replaceAll(false)
	fc.saveAll()
	wantFile(t, fc.leftPath, "1\x81\x7c2\n")
}

func TestFindDoesNotTouchBinary(t *testing.T) {
	fc := openTest(t, "text\n", binB)
	fc.win.Canvas().Overlays().Remove(fc.win.Canvas().Overlays().Top())
	fc.win.Canvas().Focus(fc.list)
	fc.find.open(false)
	fc.find.query.SetText("t")
	fc.find.with.SetText("X")
	fc.find.step(true)
	fc.find.replaceOne()
	fc.find.replaceAll(false)
	fc.find.replaceAll(true)
	fc.saveAll()
	if fc.find.box.Visible() || fc.dirty() {
		t.Error("比較できないファイルで検索欄が開いた")
	}
	wantFile(t, fc.leftPath, "text\n")
	wantFile(t, fc.rightPath, binB)
}

// 開いている間にバイナリへ変わったら、欄を閉じて何もしないこと
func TestFindClosesWhenUnreadable(t *testing.T) {
	fc := openEdit(t, "a\n", "a\n")
	openFind(t, fc, "a")
	writeFile(t, fc.leftPath, binA)
	fc.reload()
	if fc.find.box.Visible() {
		t.Error("欄が残っている")
	}
	fc.find.replaceAll(false)
	fc.saveAll()
	wantFile(t, fc.leftPath, binA)
}

// 検索欄に入力していても、保存や差異の移動が使え、差異のコピーは起きないこと
func TestShortcutsInFindField(t *testing.T) {
	fc := openEdit(t, "a\nL\nb\nM\n", "a\nR\nb\nN\n")
	openFind(t, fc, "a")
	fc.find.with.SetText("z")
	fc.find.replaceAll(false)
	shortcut(fc, cmdKey(fyne.KeyS))
	wantFile(t, fc.leftPath, "z\nL\nb\nM\n")
	shortcut(fc, &desktop.CustomShortcut{KeyName: fyne.KeyDown, Modifier: fyne.KeyModifierAlt})
	shortcut(fc, &desktop.CustomShortcut{KeyName: fyne.KeyRight, Modifier: fyne.KeyModifierAlt})
	shortcut(fc, cmdKey(fyne.KeyBackspace))
	wantLines(t, fc, false, "a|R|b|N")
	wantLines(t, fc, true, "z|L|b|M")
}

// 入力欄の文字を打ったあとの ⌘Z は、前の置き換えではなく欄の文字を戻すこと
func TestUndoInFieldAfterTyping(t *testing.T) {
	fc := openEdit(t, "a\n", "")
	openFind(t, fc, "a")
	fc.find.with.SetText("b")
	fc.find.replaceAll(false)
	typing(fc, "q")
	shortcut(fc, &fyne.ShortcutUndo{})
	wantLines(t, fc, true, "b")
	if strings.Contains(fc.find.query.Text, "q") {
		t.Errorf("検索欄 = %q", fc.find.query.Text)
	}
}

// 編集したら、件数と印が今の内容に合うこと
func TestFindTracksEdits(t *testing.T) {
	fc := openEdit(t, "a\n", "")
	openFind(t, fc, "a")
	put(fc, true, 0, 1)
	fc.win.Canvas().Focus(fc.list)
	typing(fc, "aa")
	wantLabel(t, fc, "3 件")
	if n := visibleMarks(fc, 0, true); n != 3 {
		t.Errorf("印 = %d, want 3", n)
	}
	if n := visibleMarks(fc, 0, false); n != 0 {
		t.Errorf("反対側の印 = %d", n)
	}
	press(fc, fyne.KeyEscape)
	if n := visibleMarks(fc, 0, true); n != 0 || fc.find.box.Visible() {
		t.Errorf("閉じたあとの印 = %d", n)
	}
}

func visibleMarks(fc *fileCompare, row int, left bool) int {
	n := 0
	rr := test.WidgetRenderer(rowWidgets(fc)[row]).(*rowRenderer)
	for _, m := range pick(left, rr.left, rr.right).marks {
		if m.Visible() {
			n++
		}
	}
	return n
}

// 長い行では、見えているところの印だけを置くこと
func TestMarksInLongLine(t *testing.T) {
	fc := openEdit(t, strings.Repeat("ab", 50_000)+"\n", "")
	openFind(t, fc, "a")
	n := visibleMarks(fc, 0, true)
	if n == 0 || n > 200 {
		t.Errorf("印 = %d", n)
	}
	wantLabel(t, fc, "1 / 50000 件")
	holdShift(t, func() { press(fc, fyne.KeyReturn) })
	if visibleMarks(fc, 0, true) == 0 || fc.list.hscroll == 0 {
		t.Error("行末の一致が見えない")
	}
}

// 大きなファイルでは裏で数え、数えている途中でも次へ移れること
func TestCountInBackground(t *testing.T) {
	var b strings.Builder
	for i := range 20_000 {
		fmt.Fprintf(&b, "line %d x\n", i)
	}
	fc := openEdit(t, b.String(), b.String())
	var jobs []func() func() func()
	old := inBackground
	inBackground = func(_ time.Duration, prepare func() func() func()) { jobs = append(jobs, prepare) }
	defer func() { inBackground = old }()
	openFind(t, fc, "")
	fc.find.query.SetText("x")
	fc.find.prepare()
	fc.find.slow = true
	fc.refreshAll()
	wantLabel(t, fc, "数えています")
	fc.find.step(true)
	wantSelected(t, fc, true, 1, 7, 8)
	work := jobs[len(jobs)-1]()
	typing(fc, "zz") // 数えている間に条件が変わったら、その結果は使わない
	work()()
	wantLabel(t, fc, "見つかりません")
	press(fc, fyne.KeyBackspace, fyne.KeyBackspace)
	fc.find.slow = true
	fc.find.countGen = -1
	fc.find.sync()
	jobs[len(jobs)-1]()()()
	fc.find.step(true)
	wantLabel(t, fc, "3 / 20000 件")
}

// MARK: 日本語入力

// 検索欄で変換を確定する Enter や、変換中の Backspace が、検索や置換、欄の文字に影響しないこと
func TestComposeInFindField(t *testing.T) {
	fc := openEdit(t, "日本\n日本語\n", "")
	openFind(t, fc, "本")
	f := useFakeIME(t, fc)
	q := fc.find.query
	q.watching = true
	press(fc, fyne.KeyHome)
	f.text = "にほ"
	q.showComposing("にほ")
	if q.Text != "にほ本" || q.value() != "本" {
		t.Errorf("表示 = %q 値 = %q", q.Text, q.value())
	}
	before := fc.caret
	press(fc, fyne.KeyBackspace, fyne.KeyLeft, fyne.KeyReturn, fyne.KeyEscape, fyne.KeyF3)
	if fc.caret != before || !fc.find.box.Visible() || q.value() != "本" {
		t.Error("変換中の操作で動いた")
	}
	typing(fc, "日") // 確定
	if q.Text != "日本" || q.value() != "日本" {
		t.Errorf("確定後 = %q", q.Text)
	}
	wantLabel(t, fc, "1 / 2 件")
	press(fc, fyne.KeyReturn)
	wantSelected(t, fc, true, 1, 0, 2)
	wantLines(t, fc, true, "日本|日本語")
}

// 検索欄で変換している文字が、保存やボタン、クリックのときにファイルへ入らないこと
func TestComposingNeverLeaksIntoFile(t *testing.T) {
	fc := openEdit(t, "かな\nb\n", "")
	openFind(t, fc, "")
	f := useFakeIME(t, fc)
	q := fc.find.query
	q.watching = true
	f.text = "か"
	q.showComposing("か")
	shortcut(fc, cmdKey(fyne.KeyS))
	if q.value() != "か" {
		t.Errorf("検索欄 = %q", q.value())
	}
	f.text = "な"
	q.showComposing("な")
	fc.redoBtn.OnTapped() // ツールバーのボタン。押しても検索欄にあるうちに確定する
	if q.value() != "かな" {
		t.Errorf("検索欄 = %q", q.value())
	}
	fc.win.Canvas().Focus(q)
	f.text = "x"
	q.showComposing("x")
	clickText(fc, true, 1, 0)
	if q.value() != "かなx" {
		t.Errorf("検索欄 = %q", q.value())
	}
	wantLines(t, fc, true, "かな|b")
	if got, _ := os.ReadFile(fc.leftPath); string(got) != "かな\nb\n" {
		t.Errorf("ファイル = %q", got)
	}
}
