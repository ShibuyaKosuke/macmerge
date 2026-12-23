package ui

// ime は、今の OS の日本語入力（テストで差し替える）。
var ime = newInputMethod()

// noInputMethod は、変換中の操作がアプリに届かない OS（Linux など）用。何もしなくてよい。
type noInputMethod struct{}

func (noInputMethod) available() bool        { return false }
func (noInputMethod) marked() (string, bool) { return "", false }
func (noInputMethod) clear()                 {}
func (noInputMethod) discard()               {}
func (noInputMethod) setCaret(_, _, _ float32) {
}
