package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// outputPane は出力テキストを幅に合わせて増分折り返し・スクロール表示する軽量ビューポート。
// 従来の viewport.SetContent ではチャンク追記のたびに全行を再分割・再幅計測して O(N^2) に
// なっていたため、確定行を保持し新規チャンクの末尾行のみを O(len(chunk)) で折り返す。
type outputPane struct {
	width          int
	height         int
	yOffset        int
	hasContent     bool
	committed      []string
	partial        strings.Builder
	partialWrapped []string
}

func newOutputPane(width, height int) outputPane {
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	return outputPane{
		width:  width,
		height: height,
	}
}

func (o *outputPane) Width() int            { return o.width }
func (o *outputPane) Height() int           { return o.height }
func (o *outputPane) VisibleLineCount() int { return o.height }

func (o *outputPane) TotalLineCount() int {
	if !o.hasContent {
		return 0
	}
	return len(o.committed) + len(o.partialWrapped)
}

func (o *outputPane) maxYOffset() int {
	m := o.TotalLineCount() - o.height
	if m < 0 {
		return 0
	}
	return m
}

func (o *outputPane) clampYOffset() {
	if o.yOffset < 0 {
		o.yOffset = 0
	}
	if maxOff := o.maxYOffset(); o.yOffset > maxOff {
		o.yOffset = maxOff
	}
}

func (o *outputPane) AtBottom() bool {
	return o.yOffset >= o.maxYOffset()
}

func (o *outputPane) ScrollPercent() float64 {
	total := o.TotalLineCount()
	if total <= o.height {
		return 1.0
	}
	maxOff := o.maxYOffset()
	if maxOff <= 0 {
		return 1.0
	}
	p := float64(o.yOffset) / float64(maxOff)
	if p < 0 {
		return 0
	}
	if p > 1 {
		return 1
	}
	return p
}

func (o *outputPane) GotoTop() {
	o.yOffset = 0
}

func (o *outputPane) GotoBottom() {
	o.yOffset = o.maxYOffset()
}

func (o *outputPane) ScrollUp(n int) {
	if n <= 0 {
		return
	}
	o.yOffset -= n
	o.clampYOffset()
}

func (o *outputPane) ScrollDown(n int) {
	if n <= 0 {
		return
	}
	o.yOffset += n
	o.clampYOffset()
}

// Clear は表示中のすべての行を初期化する。
func (o *outputPane) Clear() {
	o.hasContent = false
	o.committed = o.committed[:0]
	o.partial.Reset()
	o.partialWrapped = o.partialWrapped[:0]
	o.yOffset = 0
}

// SetContent はテキスト全体を指定幅で折り返して置き換える。
func (o *outputPane) SetContent(s string) {
	o.Clear()
	if s == "" {
		return
	}
	o.Append(s, false)
}

// Append は増分チャンクのみを折り返して末尾へ追加する（既存行は再走査しない）。
func (o *outputPane) Append(chunk string, follow bool) {
	if chunk == "" {
		return
	}
	o.hasContent = true
	wrapW := o.width
	if wrapW < 1 {
		wrapW = 1
	}

	nl := strings.IndexByte(chunk, '\n')
	if nl < 0 {
		// 改行なし: 現在の末尾論理行だけを折り返し直す
		o.partial.WriteString(chunk)
		o.partialWrapped = appendWrappedLine(o.partialWrapped[:0], o.partial.String(), wrapW)
	} else {
		// 最初の改行までを既存 partial と結合して確定行へコミット
		o.partial.WriteString(chunk[:nl])
		o.committed = appendWrappedLine(o.committed, o.partial.String(), wrapW)
		o.partial.Reset()

		rest := chunk[nl+1:]
		for {
			nextNL := strings.IndexByte(rest, '\n')
			if nextNL < 0 {
				break
			}
			o.committed = appendWrappedLine(o.committed, rest[:nextNL], wrapW)
			rest = rest[nextNL+1:]
		}
		o.partial.WriteString(rest)
		o.partialWrapped = appendWrappedLine(o.partialWrapped[:0], rest, wrapW)
	}

	if follow {
		o.GotoBottom()
	} else {
		o.clampYOffset()
	}
}

// SetSize は幅・高さを更新する。幅が変わった場合のみ raw から再折り返しする。
func (o *outputPane) SetSize(width, height int, raw string) {
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	widthChanged := o.width != width
	wasBottom := o.AtBottom()
	o.width = width
	o.height = height
	if widthChanged {
		o.SetContent(raw)
		if wasBottom {
			o.GotoBottom()
		}
		return
	}
	o.clampYOffset()
}

// HandleKey は出力ペインフォーカス時の標準スクロールキーを処理する。
func (o *outputPane) HandleKey(msg tea.KeyPressMsg) {
	switch msg.String() {
	case "down", "j":
		o.ScrollDown(1)
	case "up", "k":
		o.ScrollUp(1)
	case "pgdown", "f", " ":
		o.ScrollDown(o.height)
	case "pgup", "b":
		o.ScrollUp(o.height)
	case "ctrl+d", "d":
		step := o.height / 2
		if step < 1 {
			step = 1
		}
		o.ScrollDown(step)
	case "ctrl+u", "u":
		step := o.height / 2
		if step < 1 {
			step = 1
		}
		o.ScrollUp(step)
	}
}

func (o *outputPane) lineAt(idx int) string {
	nCommitted := len(o.committed)
	if idx < nCommitted {
		return o.committed[idx]
	}
	pIdx := idx - nCommitted
	if pIdx < len(o.partialWrapped) {
		return o.partialWrapped[pIdx]
	}
	return ""
}

// View は現在のスクロール位置から可視 height 行だけを O(height) で描画する。
func (o *outputPane) View() string {
	if o.height <= 0 {
		return ""
	}
	total := o.TotalLineCount()
	var b strings.Builder
	b.Grow(o.height * 32)
	for row := 0; row < o.height; row++ {
		if row > 0 {
			b.WriteByte('\n')
		}
		idx := o.yOffset + row
		if idx < total {
			b.WriteString(o.lineAt(idx))
		}
	}
	return b.String()
}
