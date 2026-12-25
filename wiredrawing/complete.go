package wiredrawing

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/hymkor/go-multiline-ny"
	"github.com/mattn/go-runewidth"
	"github.com/nyaosorg/go-readline-ny"
	"github.com/nyaosorg/go-readline-ny/keys"

	"phpgo/complete"
	"phpgo/highlight"
	"phpgo/runner"
)

// CompletionProvider は CLI 入力中のコード補完に必要なコンテキスト
// （Laravel モード判定・プロジェクトシンボル・REPL 蓄積コード）を提供する。
type CompletionProvider struct {
	IsLaravel       func() bool
	ProjectSymbols  func() runner.ProjectSymbols
	AccumulatedCode func() string
}

const (
	cliGhostColorANSI = "\x1b[38;5;242m"
	cliMenuHeaderANSI = "\x1b[1;38;5;45m"
	cliMenuHintANSI   = "\x1b[38;5;244m"
	cliMenuSelBgANSI  = "\x1b[48;5;238m"
	cliMenuArrowANSI  = "\x1b[1;38;5;51m"
	cliMenuLabelSel   = "\x1b[1;38;5;255m"
	cliMenuLabelNorm  = "\x1b[38;5;252m"
	cliMenuDetailSel  = "\x1b[38;5;250m"
	cliMenuDetailNorm = "\x1b[38;5;244m"
	cliMenuMaxRows    = 8
)

// cliCompleter は go-multiline-ny 向けのインライン予測（ゴーストテキスト）と
// Tab / Ctrl+Space による対話的候補選択メニューを管理する。
type cliCompleter struct {
	mu              sync.RWMutex
	provider        CompletionProvider
	turnAccumulated string

	// 直近の highlight.Tokenize 結果キャッシュ
	lastHLCode string
	lastHL     highlight.Lines

	// 直近のゴーストテキスト描画状態（行末 Right 確定・終了時消去に使用）
	ghostShown  bool
	ghostValid  bool
	ghostCtx    complete.Context
	ghostItem   complete.Item
	ghostLine   string
	ghostCursor int
	ghostRow    int
}

func newCLICompleter() *cliCompleter {
	return &cliCompleter{}
}

func (c *cliCompleter) setProvider(p CompletionProvider) {
	c.mu.Lock()
	c.provider = p
	c.turnAccumulated = ""
	c.mu.Unlock()
}

// refreshTurnSnapshot は 1 入力ターンの開始時に蓄積コード（repl モード）を 1 回だけ読み込み、
// キー入力ごとのディスク I/O を避ける。
func (c *cliCompleter) refreshTurnSnapshot() {
	c.mu.RLock()
	accFn := c.provider.AccumulatedCode
	c.mu.RUnlock()

	acc := ""
	if accFn != nil {
		acc = accFn()
	}
	c.mu.Lock()
	c.turnAccumulated = acc
	c.mu.Unlock()
}

func (c *cliCompleter) contextData() (isLaravel bool, proj runner.ProjectSymbols, extraCode string) {
	c.mu.RLock()
	p := c.provider
	extraCode = c.turnAccumulated
	c.mu.RUnlock()

	if p.IsLaravel != nil {
		isLaravel = p.IsLaravel()
	}
	if p.ProjectSymbols != nil {
		proj = p.ProjectSymbols()
	}
	return isLaravel, proj, extraCode
}

func (c *cliCompleter) tokenizeCached(code string) highlight.Lines {
	if code == c.lastHLCode && len(c.lastHL.Runes) > 0 {
		return c.lastHL
	}
	hl := highlight.Tokenize(code)
	c.lastHLCode = code
	c.lastHL = hl
	return hl
}

func currentEditorSnapshot(ed *multiline.Editor, b *readline.Buffer) (code string, lineStr string, lineRunes []rune, row int, col int) {
	lineStr = b.String()
	lineRunes = []rune(lineStr)
	col = len([]rune(b.SubString(0, b.Cursor)))
	row = ed.CursorLine()

	origLines := ed.Lines()
	n := len(origLines)
	if row >= n {
		n = row + 1
	}
	lines := make([]string, n)
	copy(lines, origLines)
	lines[row] = lineStr
	code = strings.Join(lines, "\n")
	return code, lineStr, lineRunes, row, col
}

func (c *cliCompleter) buildForBuffer(ed *multiline.Editor, b *readline.Buffer, manual bool) (complete.Context, []complete.Item, []rune, int, bool) {
	code, lineStr, lineRunes, row, col := currentEditorSnapshot(ed, b)
	isLaravel, proj, extraCode := c.contextData()

	// 「:」で始まる単一行メタコマンド（:set / :mode / :symbols 等）
	if row == 0 && len(ed.Lines()) <= 1 && strings.HasPrefix(lineStr, ":") {
		ctx, items := complete.BuildCLIMetaCommand(lineStr, col, manual)
		return ctx, items, lineRunes, col, false
	}

	hl := c.tokenizeCached(code)
	ctx, items := complete.BuildWithContext(code, extraCode, hl, row, col, manual, isLaravel, proj)
	return ctx, items, lineRunes, col, isLaravel
}

func (c *cliCompleter) computeGhost(ed *multiline.Editor, b *readline.Buffer) (complete.Context, complete.Item, string, bool) {
	if b.Cursor != len(b.Buffer) {
		return complete.Context{}, complete.Item{}, "", false
	}
	ctx, items, lineRunes, col, _ := c.buildForBuffer(ed, b, false)
	item, suffix, ok := complete.GhostPrediction(ctx, items, lineRunes, col)
	if !ok {
		return complete.Context{}, complete.Item{}, "", false
	}
	return ctx, item, suffix, true
}

// onAfterRender はアクティブ編集行の描画直後に、行末の空き領域へ最上位候補の残りを薄字表示する。
func (c *cliCompleter) onAfterRender(ed *multiline.Editor, b *readline.Buffer, availWidth int) {
	c.ghostShown = false
	c.ghostValid = false
	if availWidth <= 0 || b.Cursor != len(b.Buffer) {
		return
	}
	ctx, item, suffix, ok := c.computeGhost(ed, b)
	if !ok || suffix == "" {
		return
	}
	var out strings.Builder
	rem := availWidth
	for _, r := range suffix {
		w := runewidth.RuneWidth(r)
		if w > rem {
			break
		}
		out.WriteRune(r)
		rem -= w
	}
	if out.Len() == 0 {
		return
	}
	_, _ = io.WriteString(b.Out, cliGhostColorANSI)
	_, _ = io.WriteString(b.Out, out.String())
	_, _ = io.WriteString(b.Out, highlight.ANSIReset)
	c.ghostShown = true
	c.ghostValid = true
	c.ghostCtx = ctx
	c.ghostItem = item
	c.ghostLine = b.String()
	c.ghostCursor = b.Cursor
	c.ghostRow = ed.CursorLine()
}

// clearGhost は ReadLine 終了（Submit / NewLine / 上下移動 / Ctrl+C 等）やメニュー展開前に
// 行末のゴーストテキストを消去し、確定後の画面に薄字が残らないようにする。
func (c *cliCompleter) clearGhost(w io.Writer) {
	if c.ghostShown {
		_, _ = io.WriteString(w, "\x1b[0K")
		c.ghostShown = false
		c.ghostValid = false
	}
}

func runeOffsetToCellIndex(b *readline.Buffer, runeOffset int) int {
	if runeOffset <= 0 {
		return 0
	}
	runesSeen := 0
	for i := 0; i < len(b.Buffer) && i < b.Cursor; i++ {
		if runesSeen >= runeOffset {
			return i
		}
		runesSeen += len([]rune(b.Buffer[i].String()))
	}
	return b.Cursor
}

func (c *cliCompleter) applyItem(ed *multiline.Editor, b *readline.Buffer, ctx complete.Context, item complete.Item) {
	lineRunes := []rune(b.String())
	col := len([]rune(b.SubString(0, b.Cursor)))
	insertText := complete.TrimDuplicateParen(item.InsertText, lineRunes, col)
	cellStart := runeOffsetToCellIndex(b, ctx.ReplaceStart)
	c.ghostShown = false
	c.ghostValid = false
	b.ReplaceAndRepaint(cellStart, insertText)
	ed.Sync(b.String())
}

// cmdForwardOrAcceptGhost は行末にゴースト予測が表示されているときに → / Ctrl+F で予測を確定し、
// それ以外は通常のカーソル右移動（次行先頭への移動を含む）を行う。
func (c *cliCompleter) cmdForwardOrAcceptGhost(ed *multiline.Editor) func(context.Context, *readline.Buffer) readline.Result {
	return func(ctx context.Context, b *readline.Buffer) readline.Result {
		if b.Cursor == len(b.Buffer) {
			if c.ghostValid && b.String() == c.ghostLine && b.Cursor == c.ghostCursor && ed.CursorLine() == c.ghostRow {
				c.applyItem(ed, b, c.ghostCtx, c.ghostItem)
				return readline.CONTINUE
			}
			if compCtx, item, _, ok := c.computeGhost(ed, b); ok {
				c.applyItem(ed, b, compCtx, item)
				return readline.CONTINUE
			}
		}
		return ed.CmdForwardChar(ctx, b)
	}
}

// cmdTabComplete は行頭・空白のみの行ではインデント（4 スペース）を挿入し、
// コード入力中は補完を実行する。
func (c *cliCompleter) cmdTabComplete(ed *multiline.Editor) func(context.Context, *readline.Buffer) readline.Result {
	return func(ctx context.Context, b *readline.Buffer) readline.Result {
		before := b.SubString(0, b.Cursor)
		if strings.TrimSpace(before) == "" {
			c.ghostShown = false
			c.ghostValid = false
			b.InsertAndRepaint("    ")
			ed.Sync(b.String())
			return readline.CONTINUE
		}
		return c.triggerCompletion(ed, b)
	}
}

// cmdManualComplete は Ctrl+Space 等から任意位置で補完メニューを起動する。
func (c *cliCompleter) cmdManualComplete(ed *multiline.Editor) func(context.Context, *readline.Buffer) readline.Result {
	return func(ctx context.Context, b *readline.Buffer) readline.Result {
		return c.triggerCompletion(ed, b)
	}
}

func (c *cliCompleter) triggerCompletion(ed *multiline.Editor, b *readline.Buffer) readline.Result {
	compCtx, items, _, _, isLaravel := c.buildForBuffer(ed, b, true)
	if len(items) == 0 {
		return readline.CONTINUE
	}
	// 候補が 1 件のみならそのまま確定（KeepOpen 名前空間なら続けて中を展開）
	if len(items) == 1 {
		chosen := items[0]
		c.applyItem(ed, b, compCtx, chosen)
		if !chosen.KeepOpen {
			return readline.CONTINUE
		}
		compCtx, items, _, _, isLaravel = c.buildForBuffer(ed, b, true)
		if len(items) == 0 {
			return readline.CONTINUE
		}
	}
	return c.runInteractiveMenu(ed, b, compCtx, items, isLaravel)
}

func (c *cliCompleter) runInteractiveMenu(
	ed *multiline.Editor,
	b *readline.Buffer,
	compCtx complete.Context,
	items []complete.Item,
	isLaravel bool,
) readline.Result {
	termW, termH := 80, 24
	if ed.LineEditor.Tty != nil {
		if w, h, err := ed.LineEditor.Tty.Size(); err == nil {
			if w > 0 {
				termW = w
			}
			if h > 0 {
				termH = h
			}
		}
	}
	maxRowW := termW - 1
	if maxRowW > 76 {
		maxRowW = 76
	}
	if maxRowW < 24 {
		maxRowW = 24
	}
	maxVisible := cliMenuMaxRows
	if termH > 4 && termH-4 < maxVisible {
		maxVisible = termH - 4
	}
	if maxVisible < 1 {
		maxVisible = 1
	}

	selected := 0
	scrollTop := 0
	drawnLFs := 0

	enterMenu := func() func() {
		ed.Sync(b.String())
		c.clearGhost(b.Out)
		return ed.GotoEndLine()
	}

	eraseMenuLines := func(lfs int) {
		for i := 0; i < lfs; i++ {
			_, _ = io.WriteString(b.Out, "\r\x1b[2K\x1b[1F")
		}
		_, _ = io.WriteString(b.Out, "\r\x1b[2K")
	}

	closeMenu := func(rewind func()) {
		eraseMenuLines(drawnLFs)
		drawnLFs = 0
		rewind()
		b.Out.Flush()
	}

	adjustScroll := func() {
		vis := len(items)
		if vis > maxVisible {
			vis = maxVisible
		}
		if selected < scrollTop {
			scrollTop = selected
		}
		if selected >= scrollTop+vis {
			scrollTop = selected - vis + 1
		}
		maxTop := len(items) - vis
		if maxTop < 0 {
			maxTop = 0
		}
		if scrollTop > maxTop {
			scrollTop = maxTop
		}
		if scrollTop < 0 {
			scrollTop = 0
		}
	}

	drawMenu := func() {
		adjustScroll()
		vis := len(items)
		if vis > maxVisible {
			vis = maxVisible
		}
		newLFs := vis // ヘッダ1行 + 候補 vis 行 → 改行は vis 回

		if drawnLFs > 0 {
			if newLFs < drawnLFs {
				eraseMenuLines(drawnLFs)
			} else {
				_, _ = fmt.Fprintf(b.Out, "\x1b[%dF", drawnLFs)
			}
		}

		visible := items[scrollTop : scrollTop+vis]
		maxLabelW := 0
		for _, it := range visible {
			if lw := runewidth.StringWidth(it.Label); lw > maxLabelW {
				maxLabelW = lw
			}
		}
		if maxLabelW > 28 {
			maxLabelW = 28
		}
		if maxLabelW < 8 {
			maxLabelW = 8
		}

		// ヘッダ行
		header := formatCLIMenuHeader(selected+1, len(items), isLaravel, maxRowW)
		_, _ = io.WriteString(b.Out, "\r"+header+"\x1b[0m\x1b[K")

		// 候補行
		for i, it := range visible {
			isSel := scrollTop+i == selected
			rowStr := formatCLIMenuRow(it, maxLabelW, maxRowW, isSel)
			_, _ = io.WriteString(b.Out, "\n\r"+rowStr+"\x1b[0m\x1b[K")
		}
		drawnLFs = newLFs
		b.Out.Flush()
	}

	rewind := enterMenu()
	drawMenu()

	for {
		key, err := b.GetKey()
		if err != nil {
			closeMenu(rewind)
			b.RepaintLastLine()
			return readline.CONTINUE
		}

		switch key {
		case keys.Down, keys.CtrlN, keys.CtrlI, "\x00", "\x1b[32;5u":
			selected = (selected + 1) % len(items)
			drawMenu()

		case keys.Up, keys.CtrlP, keys.ShiftTab:
			selected = (selected - 1 + len(items)) % len(items)
			drawMenu()

		case keys.Enter, keys.CtrlJ, keys.Right:
			chosen := items[selected]
			closeMenu(rewind)
			c.applyItem(ed, b, compCtx, chosen)
			if chosen.KeepOpen {
				nextCtx, nextItems, _, _, nextLaravel := c.buildForBuffer(ed, b, true)
				if len(nextItems) > 0 {
					compCtx = nextCtx
					items = nextItems
					isLaravel = nextLaravel
					selected = 0
					scrollTop = 0
					rewind = enterMenu()
					drawMenu()
					continue
				}
			}
			return readline.CONTINUE

		case keys.CtrlX, "\x1b[120;5u", "\x1b[27;5;120~":
			closeMenu(rewind)
			return ed.Submit(context.Background(), b)

		case keys.Escape, keys.CtrlC, keys.CtrlG:
			closeMenu(rewind)
			b.RepaintLastLine()
			return readline.CONTINUE

		case keys.Backspace, keys.CtrlH:
			closeMenu(rewind)
			if b.Cursor > 0 {
				b.Delete(b.Cursor-1, 1)
				b.Cursor--
				b.ResetViewStart()
				b.RepaintLastLine()
				ed.Sync(b.String())
			}
			nextCtx, nextItems, _, _, nextLaravel := c.buildForBuffer(ed, b, true)
			if len(nextItems) == 0 {
				return readline.CONTINUE
			}
			compCtx = nextCtx
			items = nextItems
			isLaravel = nextLaravel
			selected = 0
			scrollTop = 0
			rewind = enterMenu()
			drawMenu()

		default:
			r, sz := utf8.DecodeRuneInString(key)
			if sz == len(key) && sz > 0 && !unicode.IsControl(r) {
				closeMenu(rewind)
				b.InsertAndRepaint(key)
				ed.Sync(b.String())
				nextCtx, nextItems, _, _, nextLaravel := c.buildForBuffer(ed, b, true)
				if len(nextItems) == 0 {
					return readline.CONTINUE
				}
				compCtx = nextCtx
				items = nextItems
				isLaravel = nextLaravel
				selected = 0
				scrollTop = 0
				rewind = enterMenu()
				drawMenu()
				continue
			}
			closeMenu(rewind)
			b.RepaintLastLine()
			return readline.CONTINUE
		}
	}
}

func formatCLIMenuHeader(pos, total int, isLaravel bool, maxW int) string {
	title := fmt.Sprintf("  候補 (%d/%d)", pos, total)
	if isLaravel {
		title += " · Laravel"
	}
	hint := "  ↑↓/Tab:選択  Enter:確定  Esc:閉"
	titleW := runewidth.StringWidth(title)
	if titleW >= maxW {
		return cliMenuHeaderANSI + ansi.Truncate(title, maxW, "…")
	}
	rem := maxW - titleW
	if runewidth.StringWidth(hint) <= rem {
		return cliMenuHeaderANSI + title + highlight.ANSIReset + cliMenuHintANSI + hint
	}
	shortHint := "  ↑↓/Tab Enter Esc"
	if runewidth.StringWidth(shortHint) <= rem {
		return cliMenuHeaderANSI + title + highlight.ANSIReset + cliMenuHintANSI + shortHint
	}
	return cliMenuHeaderANSI + title
}

func formatCLIMenuRow(it complete.Item, labelColW, maxW int, selected bool) string {
	// 日本語端末（East Asian Ambiguous 幅=2）でも折り返し・列ズレを起こさないよう
	// 矢印の表示幅を実行時の runewidth から計算する。
	const arrowGlyph = "▸ "
	arrowW := runewidth.StringWidth(arrowGlyph)
	// プレフィックス: "  " (2) + arrow (arrowW) + badge (5) + " " (1)
	prefixCols := 2 + arrowW + 5 + 1
	remW := maxW - prefixCols
	if remW < 4 {
		remW = 4
	}

	bg := ""
	arrow := strings.Repeat(" ", arrowW)
	labelColor := cliMenuLabelNorm
	detailColor := cliMenuDetailNorm
	if selected {
		bg = cliMenuSelBgANSI
		arrow = cliMenuArrowANSI + arrowGlyph
		labelColor = cliMenuLabelSel
		detailColor = cliMenuDetailSel
	}

	badge := complete.KindANSIColor(it.Kind) + complete.KindBadge(it.Kind)

	label := it.Label
	detail := it.Detail
	if detail != "" && remW >= 14 {
		targetLabelW := labelColW
		if targetLabelW > remW-6 {
			targetLabelW = remW - 6
		}
		if targetLabelW < 6 {
			targetLabelW = 6
		}
		if runewidth.StringWidth(label) > targetLabelW {
			label = ansi.Truncate(label, targetLabelW, "…")
		}
		lw := runewidth.StringWidth(label)
		pad := targetLabelW - lw
		if pad < 0 {
			pad = 0
		}
		detailAvail := remW - targetLabelW - 2
		if detailAvail > 0 {
			if runewidth.StringWidth(detail) > detailAvail {
				detail = truncateCLIDetail(detail, detailAvail)
			}
			return "  " + bg + arrow + highlight.ANSIReset + bg + badge + highlight.ANSIReset + bg + " " +
				labelColor + label + strings.Repeat(" ", pad+2) +
				highlight.ANSIReset + bg + detailColor + detail
		}
	}

	if runewidth.StringWidth(label) > remW {
		label = ansi.Truncate(label, remW, "…")
	}
	return "  " + bg + arrow + highlight.ANSIReset + bg + badge + highlight.ANSIReset + bg + " " +
		labelColor + label
}

func truncateCLIDetail(s string, maxW int) string {
	if runewidth.StringWidth(s) <= maxW {
		return s
	}
	if maxW <= 2 {
		return ansi.Truncate(s, maxW, "…")
	}
	// FQCN は末尾のクラス名が読めるように先頭側を省略する
	if strings.Contains(s, `\`) {
		rs := []rune(s)
		for cut := 1; cut < len(rs); cut++ {
			cand := "…" + string(rs[cut:])
			if runewidth.StringWidth(cand) <= maxW {
				return cand
			}
		}
	}
	return ansi.Truncate(s, maxW, "…")
}
