package ui

import (
	"fmt"
	"image/color"
	"regexp"
	"slices"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ShibuyaKosuke/macmerge/internal/edit"
)

// findBar は検索と置換の欄。カーソルのある側だけを対象にする（WinMerge と同じ）。
type findBar struct {
	fc          *fileCompare
	box         *fyne.Container
	query, with *findEntry // 検索する文字列と、置き換える文字列
	field       *findEntry // 最後に入力していた欄。ボタンを押したあとに戻る
	sideBtn     *widget.Button
	label       *widget.Label
	steps       []*widget.Button // 前へ・次へ・置換・すべて置換
	rangeBtn    *widget.Button   // 選択範囲を置換

	opts   edit.Query // 検索の条件（Text は使わない）
	search *edit.Searcher
	err    error // 正規表現として読めないとき
	left   bool  // search と counts が対象にしている側
	cache  map[string][]edit.Match
	at     caret    // 最後に見つけた場所
	origin edit.Pos // 文字を打つたびに、ここから探し直す

	counts   edit.Counts // nil なら数えている途中
	countGen int         // counts を数えたときの内容の番号
	slow     bool        // 数えるのに時間がかかるので、裏で数える
	job      atomic.Int64

	note       string // 直前の操作の結果
	noteAt     caret
	noteGen    int
	undos      int // この欄から置き換えたうち、続けて元に戻せる数
	redos      int
	restarting bool // 文字列を入れ替えている間は、検索しない
}

func newFindBar(fc *fileCompare) *findBar {
	b := &findBar{fc: fc, left: true}
	b.query, b.with = newFindEntry(fc), newFindEntry(fc)
	b.field = b.query
	for _, e := range []*findEntry{b.query, b.with} {
		e.entered = func() { b.field = e }
		e.escape, e.undo, e.redo = b.close, b.undo, b.redo
	}
	b.query.SetPlaceHolder("検索")
	b.with.SetPlaceHolder("置換後の文字列（空なら消す）")
	b.query.changed = b.restart
	b.with.changed = b.forgetSteps
	b.query.submit = b.step
	b.with.submit = func(bool) { b.replaceOne() }

	// ボタンを押しても、続けて入力できるように欄へ戻る
	do := func(f func()) func() {
		return func() {
			fc.commitComposing()
			f()
			if b.box.Visible() {
				fc.win.Canvas().Focus(b.field)
			}
		}
	}
	button := func(label string, icon fyne.Resource, f func()) *widget.Button {
		return widget.NewButtonWithIcon(label, icon, do(f))
	}
	check := func(label string, v *bool) *widget.Check {
		return widget.NewCheck(label, func(on bool) {
			do(func() { *v = on; b.restart() })()
		})
	}
	b.sideBtn = button("", nil, b.switchSide)
	b.label = widget.NewLabel("")
	b.label.Truncation = fyne.TextTruncateEllipsis
	b.steps = []*widget.Button{
		button("", theme.MoveUpIcon(), func() { b.step(false) }),
		button("", theme.MoveDownIcon(), func() { b.step(true) }),
		button("置換", nil, b.replaceOne),
		button("すべて置換", nil, func() { b.replaceAll(false) }),
	}
	room := canvas.NewRectangle(color.Transparent) // メッセージが途中で切れない幅を取る
	room.SetMinSize(fyne.NewSize(330, 0))
	b.rangeBtn = button("選択範囲を置換", nil, func() { b.replaceAll(true) })

	// Tab で、検索欄、置換欄、ボタンの順に移る（この並びの順になる）
	b.box = container.NewBorder(nil, nil,
		container.NewVBox(b.sideBtn, widget.NewLabelWithStyle("置換", fyne.TextAlignTrailing, fyne.TextStyle{})),
		container.NewVBox(
			container.NewHBox(b.steps[0], b.steps[1],
				check("大文字/小文字を区別", &b.opts.CaseSensitive),
				check("単語単位", &b.opts.Word),
				check("正規表現", &b.opts.Regexp),
				layout.NewSpacer(),
				widget.NewButtonWithIcon("", theme.CancelIcon(), b.close)),
			container.NewBorder(nil, nil, container.NewHBox(b.steps[2], b.steps[3], b.rangeBtn), nil, container.NewStack(room, b.label)),
		),
		container.NewVBox(b.query, b.with),
	)
	b.box.Hide()
	return b
}

// MARK: 開く・閉じる

// open は検索と置換の欄を出す。1 行の中を選択しているときは、それを検索する。
func (b *findBar) open(replace bool) {
	fc := b.fc
	if !fc.editable() {
		return
	}
	fc.commitComposing()
	shown := b.box.Visible()
	b.box.Show()
	from, to := fc.caret.selection()
	_, found := b.current()
	if from.Line == to.Line && from != to && !found {
		text := edit.Text(fc.lines(fc.caret.left), from, to)
		if b.opts.Regexp {
			text = regexp.QuoteMeta(text)
		}
		b.restarting = true
		b.query.SetText(text)
		b.restarting = false
	}
	b.restart()
	b.field = pick(replace, b.with, b.query)
	fc.win.Canvas().Focus(b.field)
	b.field.selectAll()
	if !shown {
		fc.win.Content().Refresh() // 欄の分だけ、一覧を下げる
		fc.setCaret(fc.caret)
	}
}

func (b *findBar) close() {
	if !b.box.Visible() {
		return
	}
	fc := b.fc
	fc.commitComposing()
	b.job.Add(1)
	b.box.Hide()
	fc.win.Content().Refresh()
	fc.win.Canvas().Focus(fc.list)
	fc.list.scrollToCaret()
	fc.list.Refresh()
}

func (b *findBar) switchSide() {
	fc := b.fc
	left := !fc.caret.left
	row, _ := fc.rowAt(fc.selected)
	n := pick(left, row.Left, row.Right)
	if n < 0 { // 反対側に行が無いときは、その次にある行
		n = fc.list.posAt(left, fc.selected, 0).Line
	}
	fc.setCaret(caretAt(left, edit.Pos{Line: n}))
}

// MARK: 検索

// prepare は、検索の条件か対象の側が変わったときに、検索の準備をやり直す。
func (b *findBar) prepare() {
	b.left = b.fc.caret.left
	q := b.opts
	q.Text = b.fc.file(b.left).Normalize(b.query.value()) // Shift_JIS のファイルにある「～」なども見つかるように
	b.search, b.err = nil, nil
	if q.Text != "" {
		b.search, b.err = edit.NewSearcher(q)
	}
	b.cache = map[string][]edit.Match{}
	b.counts, b.countGen, b.slow = nil, -1, false
}

// restart は、条件が変わったときに、今の場所から探し直す。
func (b *findBar) restart() {
	if b.restarting {
		return
	}
	b.forgetSteps()
	b.prepare()
	b.note = ""
	fc := b.fc
	from, to := fc.caret.selection()
	if fc.caret == b.at { // 打っている途中で先へ進んだ分を、打ち始めた場所から探し直す
		from, to = b.origin, b.origin
	}
	b.origin = from
	if b.search != nil && from.Line == to.Line { // 何行も選択しているときは、範囲を置き換えるために残す
		if m, _, ok := b.search.Next(fc.lines(b.left), from, false); ok {
			b.show(m)
			return
		}
	}
	fc.refreshAll()
}

// step は次（前）の一致へ移る。
func (b *findBar) step(forward bool) {
	if !b.fc.editable() {
		return
	}
	if b.query.value() == "" {
		b.open(false)
		return
	}
	if b.left != b.fc.caret.left || b.search == nil {
		b.prepare()
	}
	from, to := b.fc.caret.selection()
	_, found := b.current()
	if forward {
		b.jump(true, pick(found, to, from), found)
	} else {
		b.jump(false, from, found)
	}
}

func (b *findBar) jump(forward bool, from edit.Pos, skipEmpty bool) {
	if b.search == nil {
		b.sync()
		return
	}
	lines := b.fc.lines(b.left)
	find := pick(forward, b.search.Next, b.search.Prev)
	m, wrapped, ok := find(lines, from, skipEmpty)
	if !ok {
		b.fc.refreshAll()
		return
	}
	b.show(m)
	b.origin = m.From
	if wrapped {
		b.setNote(pick(forward, "末尾まで探し、先頭に戻りました", "先頭まで探し、末尾に戻りました"))
	}
}

// show は、見つかったところを選択して見せる。
func (b *findBar) show(m edit.Match) {
	b.at = caret{left: b.left, anchor: m.From, pos: m.To}
	b.fc.list.goalX = -1
	b.fc.setCaret(b.at)
}

// matches は、1 行の中で見つかったところを返す。欄を閉じているときは何も返さない。
func (b *findBar) matches(line string) []edit.Match {
	if !b.box.Visible() || b.left != b.fc.caret.left {
		return nil
	}
	return b.inLine(line)
}

func (b *findBar) inLine(line string) []edit.Match {
	if b.search == nil {
		return nil
	}
	ms, ok := b.cache[line]
	if !ok {
		if len(b.cache) > 1000 {
			clear(b.cache)
		}
		ms = b.search.Line(line, 0)
		b.cache[line] = ms
	}
	return ms
}

// current は、今の選択が一致のひとつなら、行の中で何番目かを返す。
func (b *findBar) current() (n int, ok bool) {
	c := b.fc.caret
	from, to := c.selection()
	lines := b.fc.lines(c.left)
	if c.left != b.left || from.Line != to.Line || from.Line >= len(lines) || from == to && c != b.at {
		return 0, false
	}
	n = slices.Index(b.inLine(lines[from.Line]), edit.Match{From: edit.Pos{Col: from.Col}, To: edit.Pos{Col: to.Col}})
	return n, n >= 0
}

// MARK: 置換

// replaceOne は、今の一致を置き換えて次へ移る。一致を選んでいないときは、先に探す。
func (b *findBar) replaceOne() {
	fc := b.fc
	if !fc.editable() {
		return
	}
	if _, ok := b.current(); !ok {
		b.step(true)
		return
	}
	from, to := fc.caret.selection()
	r, ok := b.replaced(from, to)
	if !ok || r.Count == 0 {
		return
	}
	b.apply(r, caretAt(b.left, r.Caret))
	b.jump(true, r.Caret, true)
}

// replaceAll は、全体（または選択範囲）の一致を置き換える。1 回で元に戻せる。
func (b *findBar) replaceAll(selection bool) {
	fc := b.fc
	if !fc.editable() || b.search == nil {
		return
	}
	lines := fc.lines(b.left)
	from, to := edit.Pos{}, edit.End(lines)
	if selection {
		from, to = fc.caret.selection()
	}
	r, ok := b.replaced(from, to)
	if !ok {
		return
	}
	if r.Count == 0 {
		b.setNote(pick(selection, "選択範囲には見つかりません", "見つかりません"))
		return
	}

	// 置き換えた行が増えても、同じ行にカーソル（選択範囲）が残るようにする
	moved := func(p edit.Pos, last bool) edit.Pos {
		switch {
		case p.Line < r.Start:
		case p.Line >= r.End:
			p.Line += len(r.Lines) - (r.End - r.Start)
		default:
			i := slices.Index(r.Origin, p.Line)
			if last { // 範囲の終わりは、行末からの距離を保つ
				rest := edit.RuneLen(lines[p.Line]) - p.Col
				for i+1 < len(r.Origin) && r.Origin[i+1] == p.Line {
					i++
				}
				p.Col = edit.RuneLen(r.Lines[i]) - rest
			}
			p.Line = r.Start + i
		}
		return p
	}
	after := caretAt(b.left, moved(fc.caret.pos, false))
	if selection {
		after = caret{left: b.left, anchor: moved(from, false), pos: moved(to, true)}
	}
	b.apply(r, after)
	b.setNote(fmt.Sprintf("%d か所を置き換えました（⌘Z で戻せます）", r.Count))
}

func (b *findBar) replaced(from, to edit.Pos) (edit.Replaced, bool) {
	f := b.fc.file(b.left)
	r, err := b.search.Replace(f.Lines, from, to, f.Normalize(b.with.value()))
	if err != nil {
		b.setNote(err.Error())
		return r, false
	}
	return r, true
}

func (b *findBar) apply(r edit.Replaced, after caret) {
	fc := b.fc
	f := fc.file(b.left)
	if slices.Equal(f.Lines[r.Start:r.End], r.Lines) {
		fc.setCaret(after) // 同じ文字列への置き換えでは、未保存の印を付けない
		return
	}
	fc.changeChunk(b.left, r.Start, r.End, f.ChunkFrom(r.Lines, r.Origin), after, typeOther)
	b.undos++
	b.redos = 0
}

// undo は、この欄から置き換えた直後なら、それを元に戻す。欄の文字を打ったあとは、欄の文字のほうを戻す。
func (b *findBar) undo() bool {
	if b.undos == 0 {
		return false
	}
	b.undos--
	b.redos++
	b.fc.undoLast()
	return true
}

func (b *findBar) redo() bool {
	if b.redos == 0 {
		return false
	}
	b.redos--
	b.undos++
	b.fc.redoLast()
	return true
}

func (b *findBar) forgetSteps() { b.undos, b.redos = 0, 0 }

// MARK: 件数の表示

func (b *findBar) setNote(s string) {
	b.note, b.noteAt, b.noteGen = s, b.fc.caret, b.fc.gen
	b.sync()
}

// sync は、カーソルや内容が変わったあとに、欄の表示を合わせる。
func (b *findBar) sync() {
	fc := b.fc
	if !b.box.Visible() {
		return
	}
	if !fc.editable() {
		b.close()
		return
	}
	if b.left != fc.caret.left {
		b.prepare()
		fc.list.Refresh()
	}
	b.sideBtn.SetText(pick(b.left, "左を検索", "右を検索"))
	if b.search != nil && b.countGen != fc.gen {
		b.countGen = fc.gen
		b.recount()
	}
	n, found := b.current()
	for _, s := range b.steps {
		setEnabled(s, b.search != nil)
	}
	setEnabled(b.rangeBtn, b.search != nil && fc.caret.selected() && !found)
	b.label.Importance = pick(b.err != nil, widget.DangerImportance, widget.MediumImportance)
	b.label.SetText(b.describe(n, found))
}

func (b *findBar) describe(n int, found bool) string {
	switch total := b.counts.Total(); {
	case b.err != nil:
		return b.err.Error()
	case b.search == nil:
		return ""
	case b.note != "" && b.noteAt == b.fc.caret && b.noteGen == b.fc.gen:
		return b.note
	case b.counts == nil:
		return "数えています…"
	case total == 0:
		return "見つかりません"
	case found:
		return fmt.Sprintf("%d / %d 件", b.counts[b.fc.caret.pos.Line]+n+1, total)
	default:
		return fmt.Sprintf("%d 件", total)
	}
}

// countBudget より長くかかる数え上げは、入力の邪魔にならないように裏で行う。
const countBudget = 15 * time.Millisecond

func (b *findBar) recount() {
	fc := b.fc
	job := b.job.Add(1) // 前の数え上げは、途中でやめる
	b.counts = nil
	if !b.slow {
		start := time.Now()
		b.counts = b.search.Count(fc.lines(b.left), func() bool { return time.Since(start) > countBudget })
		if b.counts != nil {
			return
		}
		b.slow = true
	}
	stale := func() bool { return b.job.Load() != job }
	inBackground(150*time.Millisecond, func() func() func() { // 続けて入力している間は待つ
		if stale() {
			return nil
		}
		search, lines := b.search, slices.Clone(fc.lines(b.left))
		return func() func() {
			start := time.Now()
			c := search.Count(lines, stale)
			slow := time.Since(start) > countBudget
			return func() {
				if c != nil && !stale() {
					b.counts, b.slow = c, slow
					b.sync()
				}
			}
		}
	})
}

// inBackground は、d だけ待ってから prepare を呼び、返ってきた処理を裏で行い、最後にその結果を反映する。
// prepare と結果の反映は、画面の処理をしているスレッドで行う（テストで差し替える）。
var inBackground = func(d time.Duration, prepare func() (work func() (done func()))) {
	time.AfterFunc(d, func() {
		fyne.Do(func() {
			if work := prepare(); work != nil {
				go func() { fyne.Do(work()) }()
			}
		})
	})
}
