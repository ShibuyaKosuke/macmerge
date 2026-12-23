package ui

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ShibuyaKosuke/macmerge/internal/textfile"
)

// encBar は、左右の文字コードや BOM の違いを知らせる 1 行。違いがあるときだけ出す。
// 行ごとの違いではないので、改行（eolBar）と同じく、差異の数には入れない。
type encBar struct {
	fc    *fileCompare
	diff  textfile.EncodingDiff
	box   *fyne.Container
	label *widget.Label
}

func newEncBar(fc *fileCompare) *encBar {
	b := &encBar{fc: fc, label: widget.NewLabel("")}
	b.label.Truncation = fyne.TextTruncateEllipsis
	b.box = container.NewBorder(nil, nil, widget.NewIcon(theme.WarningIcon()), nil, b.label)
	b.box.Hide()
	return b
}

// sync は、今の内容に合わせて表示を更新する。
func (b *encBar) sync() {
	b.diff = textfile.EncodingDiff{}
	if b.fc.editable() {
		b.diff = textfile.CompareEncoding(b.fc.left, b.fc.right)
	}
	if b.diff.Any() {
		b.label.SetText(b.message())
	}
	b.fc.showNotice(b.box, b.diff.Any())
}

func (b *encBar) message() string {
	l, r := b.fc.left, b.fc.right
	if b.diff.BOM {
		return fmt.Sprintf("BOM は%sにだけあります（文字コードはどちらも %s）。", pick(l.BOM, "左", "右"), l.Enc)
	}
	return fmt.Sprintf("文字コードが違います（左は %s、右は %s）。", l.Format(), r.Format())
}

// showNotice は、一覧の上の知らせ box を出し入れする。
func (fc *fileCompare) showNotice(box *fyne.Container, on bool) {
	if box.Visible() == on {
		return
	}
	setVisible(box, on)
	// ウィンドウを開く前は、一覧がまだ最小の大きさで、縮める余地が無い。開くときに並ぶので何もしない
	if fc.list.Size().Height > fc.list.MinSize().Height+box.MinSize().Height {
		fc.win.Content().Refresh() // この 1 行の分だけ、一覧の位置を変える
		fc.list.scrollToCaret()
	}
}
