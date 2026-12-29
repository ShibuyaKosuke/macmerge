package ui

import (
	"fmt"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/ShibuyaKosuke/macmerge/internal/edit"
)

// openGoto は ⌘L で欄を開き、行番号を打つ。
func openGoto(t *testing.T, fc *fileCompare, number string) {
	t.Helper()
	shortcut(fc, cmdKey(fyne.KeyL))
	if fc.win.Canvas().Focused() != fyne.Focusable(fc.jump.number) || !fc.jump.box.Visible() {
		t.Fatal("⌘L で行番号の欄に移らない")
	}
	typing(fc, number)
}

// wantAt は、カーソルが行（1 から数える）の先頭にあり、欄が閉じて一覧に入力できることを確かめる。
func wantAt(t *testing.T, fc *fileCompare, left bool, line int) {
	t.Helper()
	if want := caretAt(left, edit.Pos{Line: line - 1}); fc.caret != want {
		t.Errorf("カーソル = %+v, want %+v", fc.caret, want)
	}
	if fc.jump.box.Visible() || fc.win.Canvas().Focused() != fyne.Focusable(fc.list) {
		t.Error("移動したあと、一覧に戻らない")
	}
}

func wantHint(t *testing.T, fc *fileCompare, want string) {
	t.Helper()
	if got := fc.jump.label.Text; !strings.Contains(got, want) {
		t.Errorf("表示 = %q, want %q", got, want)
	}
}

func numbered(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "line %d\n", i+1)
	}
	return b.String()
}

func TestGotoLine(t *testing.T) {
	fc := openEdit(t, numbered(500), numbered(500))
	put(fc, true, 6, 2)
	openGoto(t, fc, "")
	if fc.jump.number.Text != "7" {
		t.Errorf("はじめの番号 = %q", fc.jump.number.Text)
	}
	wantHint(t, fc, "全 500 行")
	typing(fc, "300") // 全体が選ばれているので、打つと入れ替わる
	press(fc, fyne.KeyReturn)
	wantAt(t, fc, true, 300)
	rows := rowWidgets(fc)
	for _, r := range []int{294, 299, 304} { // 前後の行も見える
		if rows[r] == nil {
			t.Errorf("%d 行目が見えない", r+1)
		}
	}

	// 見えている行への移動では、画面を動かさない
	before := fc.list.GetScrollOffset()
	openGoto(t, fc, "303")
	press(fc, fyne.KeyEnter)
	wantAt(t, fc, true, 303)
	if got := fc.list.GetScrollOffset(); got != before {
		t.Errorf("スクロール = %v, want %v", got, before)
	}

	openGoto(t, fc, "1")
	test.Tap(fc.jump.goBtn)
	wantAt(t, fc, true, 1)
	typing(fc, "x") // そのまま入力できる
	if fc.lines(true)[0] != "xline 1" {
		t.Errorf("1 行目 = %q", fc.lines(true)[0])
	}
}

// 片側にしか無い行があって左右の番号がずれていても、選んだ側の行番号へ移ること
func TestGotoLineBySide(t *testing.T) {
	fc := openEdit(t, "a\nb\nc\nd\n", "x\ny\na\nb\nd\n")
	openGoto(t, fc, "2")
	press(fc, fyne.KeyReturn)
	wantAt(t, fc, true, 2)
	if fc.selected != 3 { // 左の 2 行目は、右にしか無い 2 行の下
		t.Errorf("表示行 = %d, want 3", fc.selected)
	}

	openGoto(t, fc, "5")
	wantHint(t, fc, "4 行目へ移ります")
	test.Tap(fc.jump.sideBtn)
	if fc.jump.sideBtn.Text != "右の行番号" || fc.win.Canvas().Focused() != fyne.Focusable(fc.jump.number) {
		t.Errorf("ボタン = %q", fc.jump.sideBtn.Text)
	}
	wantHint(t, fc, "全 5 行")
	if !fc.caret.left {
		t.Error("移動する前にカーソルが動いた")
	}
	press(fc, fyne.KeyReturn)
	wantAt(t, fc, false, 5)
	if fc.selected != 5 {
		t.Errorf("表示行 = %d", fc.selected)
	}

	// 左にしか無い行にも移れて、その差異が選ばれる
	put(fc, true, 0, 0)
	openGoto(t, fc, "3")
	press(fc, fyne.KeyReturn)
	wantAt(t, fc, true, 3)
	if b := fc.result.Rows[fc.selected].Block; b < 0 || b != fc.current {
		t.Errorf("差異 = %d, want %d", fc.current, b)
	}

	// 開いたまま反対側をクリックしたら、そちらの番号になる
	openGoto(t, fc, "")
	clickText(fc, false, 0, 0)
	if fc.jump.left {
		t.Error("クリックした側に変わらない")
	}
	press(fc, fyne.KeyEscape)
	if fc.jump.box.Visible() {
		t.Error("一覧で Esc を押しても閉じない")
	}
}

func TestGotoLineOutOfRange(t *testing.T) {
	for _, c := range []struct {
		number string
		line   int
		hint   string
	}{
		{"0", 1, "1 行目へ移ります"},
		{"000", 1, "1 行目へ移ります"},
		{"4", 3, "1 から 3 までなので、3 行目へ移ります"},
		{"99999999999999999999999", 3, "3 行目へ移ります"},
		{"03", 3, "全 3 行"},
		{"３", 3, "全 3 行"}, // 全角
		{" 3 ", 3, "全 3 行"},
	} {
		t.Run(c.number, func(t *testing.T) {
			fc := openEdit(t, "a\nb\nc\n", "a\n")
			put(fc, true, 1, 0)
			openGoto(t, fc, c.number)
			wantHint(t, fc, c.hint)
			press(fc, fyne.KeyReturn)
			wantAt(t, fc, true, c.line)
		})
	}
}

// 番号でないものを入れたときは動かず、打ち直せること
func TestGotoLineNotANumber(t *testing.T) {
	fc := openEdit(t, "a\nb\nc\n", "")
	sel := caret{left: true, anchor: edit.Pos{Line: 1}, pos: edit.Pos{Line: 1, Col: 1}}
	for _, s := range []string{"abc", "-1", "+2", "1.5", "2 3", "二"} {
		fc.setCaret(sel)
		openGoto(t, fc, s)
		wantHint(t, fc, "1 から 3 の数字")
		press(fc, fyne.KeyReturn)
		test.Tap(fc.jump.goBtn)
		if fc.caret != sel || !fc.jump.box.Visible() {
			t.Errorf("%q で動いた: %+v", s, fc.caret)
		}
	}
	press(fc, fyne.KeyBackspace) // 空
	press(fc, fyne.KeyReturn)
	if fc.caret != sel || !fc.jump.box.Visible() {
		t.Error("空のまま動いた")
	}
	typing(fc, "3")
	press(fc, fyne.KeyReturn)
	wantAt(t, fc, true, 3)

	// Esc では、選択もファイルも変わらない
	fc.setCaret(sel)
	openGoto(t, fc, "1")
	press(fc, fyne.KeyEscape)
	if fc.caret != sel || fc.jump.box.Visible() || fc.win.Canvas().Focused() != fyne.Focusable(fc.list) {
		t.Errorf("Esc のあと: %+v", fc.caret)
	}
	wantLines(t, fc, true, "a|b|c")
	if fc.dirty() {
		t.Error("未保存になった")
	}
}

func TestGotoLineInEmptySide(t *testing.T) {
	fc := openEdit(t, "a\nb\n", "")
	openGoto(t, fc, "1")
	test.Tap(fc.jump.sideBtn)
	wantHint(t, fc, "右には行がありません")
	press(fc, fyne.KeyReturn)
	if !fc.jump.box.Visible() || !fc.caret.left {
		t.Error("行の無い側へ動いた")
	}
}

func TestGotoLineUnreadable(t *testing.T) {
	fc := openEdit(t, "a\n", "a\n")
	openGoto(t, fc, "1")
	writeFile(t, fc.leftPath, binA)
	fc.reload()
	if fc.jump.box.Visible() {
		t.Error("比較できなくなっても欄が残っている")
	}
	fc.jump.open()
	fc.jump.jump()
	if fc.jump.box.Visible() {
		t.Error("比較できないファイルで欄が開いた")
	}
}

// 検索と一緒に使っても、互いの操作が混ざらないこと
func TestGotoLineWithFind(t *testing.T) {
	fc := openEdit(t, "a\nb\na\nb\na\n", "")
	openFind(t, fc, "a")
	fc.find.with.SetText("z")
	fc.find.replaceOne()
	wantLines(t, fc, true, "z|b|a|b|a")
	openGoto(t, fc, "4") // 検索欄からも開ける
	shortcut(fc, &fyne.ShortcutUndo{})
	wantLines(t, fc, true, "z|b|a|b|a") // 番号の欄の ⌘Z で、置き換えは戻らない
	shortcut(fc, cmdKey(fyne.KeyL))
	typing(fc, "4")
	press(fc, fyne.KeyReturn)
	wantAt(t, fc, true, 4)
	shortcut(fc, cmdKey(fyne.KeyG)) // 移った行から続けて探す
	wantSelected(t, fc, true, 4, 0, 1)

	openGoto(t, fc, "2")
	shortcut(fc, cmdKey(fyne.KeyS)) // 欄にいても保存できる
	wantFile(t, fc.leftPath, "z\nb\na\nb\na\n")
	press(fc, fyne.KeyEscape)
	if !fc.find.box.Visible() {
		t.Error("検索欄まで閉じた")
	}
	press(fc, fyne.KeyEscape)
	if fc.find.box.Visible() {
		t.Error("検索欄が閉じない")
	}
}

// 日本語入力の変換を確定する Enter では動かず、次の Enter で移ること
func TestGotoLineComposing(t *testing.T) {
	fc := openEdit(t, numbered(20), "")
	openGoto(t, fc, "")
	f := useFakeIME(t, fc)
	q := fc.jump.number
	q.watching = true
	f.text = "１２"
	q.showComposing("１２")
	press(fc, fyne.KeyReturn, fyne.KeyEscape)
	if fc.caret.pos.Line != 0 || !fc.jump.box.Visible() {
		t.Error("変換中の操作で動いた")
	}
	typing(fc, "１２") // 確定
	press(fc, fyne.KeyReturn)
	wantAt(t, fc, true, 12)

	// 変換中のまま「移動」を押しても、見えている番号へ移り、ファイルには入らない
	openGoto(t, fc, "")
	f.text = "５"
	q.showComposing("５")
	test.Tap(fc.jump.goBtn)
	wantAt(t, fc, true, 5)
	if fc.dirty() {
		t.Error("番号がファイルに入った")
	}
}
