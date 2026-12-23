package ui

/*
#cgo LDFLAGS: -framework AppKit
#include <stdlib.h>

char *macmergeMarkedText(void);
void macmergeClearMarkedText(void);
void macmergeDiscardMarkedText(void);
void macmergeSetCaret(double x, double y, double h);
*/
import "C"

import "unsafe"

// macInputMethod は、Fyne が使っている GLFW のウィンドウから、変換中の文字列を読む。
// GLFW 自身は、変換中の文字列の表示にも、候補ウィンドウの位置にも対応していない。
// どの関数も、画面の処理をしているスレッドから呼ぶこと。
type macInputMethod struct{}

func newInputMethod() inputMethod { return macInputMethod{} }

func (macInputMethod) available() bool { return true }

func (macInputMethod) marked() (string, bool) {
	s := C.macmergeMarkedText()
	if s == nil {
		return "", false
	}
	defer C.free(unsafe.Pointer(s))
	return C.GoString(s), true
}

func (macInputMethod) clear()   { C.macmergeClearMarkedText() }
func (macInputMethod) discard() { C.macmergeDiscardMarkedText() }

func (macInputMethod) setCaret(x, y, h float32) {
	C.macmergeSetCaret(C.double(x), C.double(y), C.double(h))
}
