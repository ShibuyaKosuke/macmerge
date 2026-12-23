package ui

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ShibuyaKosuke/macmerge/internal/textfile"
)

// doubtBar は、片側の文字コードを決めきれないときに、もう一方の読み方と一緒に知らせる 1 行。
type doubtBar struct {
	fc    *fileCompare
	left  bool
	box   *fyne.Container
	label *widget.Label
	other *widget.Button
}

func newDoubtBar(fc *fileCompare, left bool, do func(func()) func()) *doubtBar {
	b := &doubtBar{fc: fc, left: left, label: widget.NewLabel("")}
	b.label.Truncation = fyne.TextTruncateEllipsis
	b.other = widget.NewButton("", do(func() {
		if d := fc.file(left).Doubt(); d != nil {
			fc.confirmReread(left, d.Other)
		}
	}))
	keep := widget.NewButton("このままでよい", do(func() { fc.keepEncoding(left) }))
	b.box = container.NewBorder(nil, nil, widget.NewIcon(theme.WarningIcon()), container.NewHBox(b.other, keep), b.label)
	b.box.Hide()
	return b
}

func (b *doubtBar) sync() {
	f := b.fc.file(b.left)
	d := f.Doubt()
	on := d != nil && b.fc.editable()
	if on {
		b.label.SetText(fmt.Sprintf("%sは %s で「%s」と読んでいますが、%s の「%s」かもしれません。",
			pick(b.left, "左", "右"), f.Enc, d.Sample, d.Other, d.OtherSample))
		b.other.SetText(fmt.Sprintf("%s で読み直す", d.Other))
	}
	b.fc.showNotice(b.box, on)
}

// chosen は、その側で使うと決めた文字コード（自動で判別するときは nil）。
func (fc *fileCompare) chosen(left bool) **textfile.Encoding {
	return pick(left, &fc.chosenL, &fc.chosenR)
}

// load は、その側のファイルを読み込む。文字コードが選んであれば、それで読む。
func (fc *fileCompare) load(left bool) (*textfile.File, error) {
	path, chosen := pick(left, fc.leftPath, fc.rightPath), fc.chosen(left)
	if *chosen != nil {
		f, err := textfile.LoadAs(path, **chosen)
		if !errors.Is(err, textfile.ErrWrongEncoding) {
			return f, err
		}
		*chosen = nil // 中身が変わって、選んだ文字コードでは読めなくなった
	}
	return textfile.Load(path)
}

// keepEncoding は、今の文字コードで正しいと決める。
func (fc *fileCompare) keepEncoding(left bool) {
	f := fc.file(left)
	f.Confirm()
	enc := f.Enc
	*fc.chosen(left) = &enc
	fc.refreshAll()
}

// showEncodings は、その側を読み直す文字コードの一覧を出す。中身が変わってしまうものは出さない。
func (fc *fileCompare) showEncodings(left bool, at *widget.Button) {
	f := fc.file(left)
	encs, err := textfile.Encodings(f.Path)
	if err != nil {
		dialog.ShowError(err, fc.win)
		return
	}
	items := make([]*fyne.MenuItem, len(encs))
	for i, enc := range encs {
		items[i] = fyne.NewMenuItem(enc.String()+" で読み直す", func() {
			fc.confirmReread(left, enc)
			fc.win.Canvas().Focus(fc.list)
		})
		items[i].Checked = enc == f.Enc
	}
	widget.ShowPopUpMenuAtRelativePosition(fyne.NewMenu("", items...), fc.win.Canvas(), fyne.NewPos(0, at.Size().Height), at)
}

// confirmReread は、その側に未保存の変更があれば確かめてから、enc で読み直す。
func (fc *fileCompare) confirmReread(left bool, enc textfile.Encoding) {
	if !pick(left, fc.leftDirty, fc.rightDirty) {
		fc.reread(left, enc)
		return
	}
	msg := fmt.Sprintf("%sの未保存の変更は失われます。よろしいですか？", pick(left, "左", "右"))
	dialog.ShowConfirm(enc.String()+" で読み直す", msg, func(ok bool) {
		if ok {
			fc.reread(left, enc)
		}
	}, fc.win)
}

// reread は、片側だけを enc で読み直す。反対側の未保存の変更と、その「元に戻す」は残す。
func (fc *fileCompare) reread(left bool, enc textfile.Encoding) {
	f, err := textfile.LoadAs(fc.file(left).Path, enc)
	if err != nil {
		dialog.ShowError(err, fc.win) // 読めないときは、画面の内容を残す
		return
	}
	*fc.chosen(left) = &enc
	*pick(left, &fc.left, &fc.right) = f
	// 前の読み方の文字に「元に戻す」と、読み違えた文字がファイルに入ってしまう
	mine := func(c change) bool { return c.left == left }
	fc.undo, fc.redo = slices.DeleteFunc(fc.undo, mine), slices.DeleteFunc(fc.redo, mine)
	fc.side(left).rev = fc.newRev()
	fc.markSynced(left)
	fc.recompute()
	fc.current = -1
	fc.setCaret(fc.caret)
}

// askEncoding は、文字コードを決めきれないファイルに日本語を足して保存しようとしたときに、確かめてもらう。
func (fc *fileCompare) askEncoding(left bool) {
	f := fc.file(left)
	d := f.Doubt()
	msg := widget.NewLabel(fmt.Sprintf("%s（%s）は、%s とも %s とも読めます。まだ保存していません。\n\n"+
		"・%s なら: %s\n・%s なら: %s\n\n"+
		"違うほうで保存すると、1 つのファイルに 2 つの文字コードが混ざるなどして、文字化けします。\n"+
		"%s で読み直すと、%sの未保存の変更は失われます。",
		filepath.Base(f.Path), pick(left, "左", "右"), f.Enc, d.Other,
		f.Enc, d.Sample, d.Other, d.OtherSample, d.Other, pick(left, "左", "右")))
	fc.choose("文字コードを確かめてください", msg, left,
		choice{"キャンセル", widget.MediumImportance, func() {}},
		choice{fmt.Sprintf("%s で読み直す", d.Other), widget.MediumImportance, func() { fc.reread(left, d.Other) }},
		choice{fmt.Sprintf("%s のまま保存", f.Enc), widget.MediumImportance, func() {
			fc.keepEncoding(left)
			fc.save(left)
		}},
	)
}

// choice は、確認の画面のボタン 1 つ。
type choice struct {
	label      string
	importance widget.Importance
	do         func()
}

// choose は、保存する前の確認を出し、どうするかを選んでもらう。
func (fc *fileCompare) choose(title string, msg fyne.CanvasObject, left bool, choices ...choice) {
	asking := pick(left, &fc.askingL, &fc.askingR)
	if *asking {
		return // ⌘S を続けて押しても、同じ確認を重ねない
	}
	*asking = true
	d := dialog.NewCustomWithoutButtons(title, msg, fc.win)
	var buttons []fyne.CanvasObject
	for _, c := range choices {
		b := widget.NewButton(c.label, func() {
			d.Hide()
			c.do()
		})
		b.Importance = c.importance
		buttons = append(buttons, b)
	}
	d.SetButtons(buttons)
	d.SetOnClosed(func() { *asking = false })
	d.Show()
}
