package ui

import (
	"time"

	"fyne.io/fyne/v2"
)

// inputMethod は、OS の日本語入力とのやりとり。
type inputMethod interface {
	available() bool                // 変換の様子を確かめられるか
	marked() (text string, on bool) // 変換中の文字列と、変換中かどうか
	clear()                         // 変換中の文字列を、確定済みとして消す
	discard()                       // 日本語入力側にも、変換をやめるように伝える
	setCaret(x, y, h float32)       // 候補ウィンドウを出す位置（ウィンドウの左上から、ポイント単位）
}

// ime は、今の OS の日本語入力（テストで差し替える）。
var ime = newInputMethod()

// composer は、変換中の文字列を見張る。文字を入力できる部品に埋め込む。
type composer struct {
	composing string // 日本語入力の変換中の文字列（まだ内容には入っていない）
	watching  bool   // 変換中の文字列の変化を見張っているか
}

// watch は、変換中の文字列が変わったら changed を呼ぶ。at と h は、候補ウィンドウを出すためのカーソルの位置と高さ。
// GLFW は変換の様子を知らせてくれないので、キーを押したあとと変換中だけ、こちらから確かめる。
func (c *composer) watch(cv fyne.Canvas, at fyne.Position, h float32, focused func() bool, changed func(string)) {
	if !ime.available() {
		return
	}
	scale := cv.Scale()
	ime.setCaret(at.X*scale, at.Y*scale, h*scale)
	if c.watching {
		return
	}
	c.watching = true
	go c.poll(focused, changed)
}

func (c *composer) poll(focused func() bool, changed func(string)) {
	fyne.Do(func() { // キーの処理がすべて終わってから実行される
		s, on := ime.marked()
		if !focused() { // 変換中の文字列は、入力先になったほかの部品のもの
			c.watching = false
			return
		}
		if s != c.composing {
			c.composing = s
			changed(s)
		}
		if !on {
			c.watching = false
			return
		}
		time.AfterFunc(50*time.Millisecond, func() { c.poll(focused, changed) }) // ライブ変換はキーを押さなくても進む
	})
}

// noInputMethod は、変換中の操作がアプリに届かない OS（Linux など）用。何もしなくてよい。
type noInputMethod struct{}

func (noInputMethod) available() bool        { return false }
func (noInputMethod) marked() (string, bool) { return "", false }
func (noInputMethod) clear()                 {}
func (noInputMethod) discard()               {}
func (noInputMethod) setCaret(_, _, _ float32) {
}
