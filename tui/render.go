package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var (
	styleBrand = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("51"))

	styleCyan = lipgloss.NewStyle().
			Foreground(lipgloss.Color("45"))

	styleYellow = lipgloss.NewStyle().
			Foreground(lipgloss.Color("220"))

	styleGreen = lipgloss.NewStyle().
			Foreground(lipgloss.Color("42"))

	styleRed = lipgloss.NewStyle().
			Foreground(lipgloss.Color("196"))

	styleGray = lipgloss.NewStyle().
			Foreground(lipgloss.Color("244"))

	styleWhite = lipgloss.NewStyle().
			Foreground(lipgloss.Color("255"))

	styleBorderFocused = lipgloss.NewStyle().
				Foreground(lipgloss.Color("51"))

	styleBorderBlurred = lipgloss.NewStyle().
				Foreground(lipgloss.Color("240"))

	styleTitleFocused = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("51"))

	styleTitleBlurred = lipgloss.NewStyle().
				Foreground(lipgloss.Color("252"))

	styleBadgePrimary = lipgloss.NewStyle().
				Background(lipgloss.Color("51")).
				Foreground(lipgloss.Color("16")).
				Bold(true)

	styleBadgeStopActive = lipgloss.NewStyle().
				Background(lipgloss.Color("220")).
				Foreground(lipgloss.Color("16")).
				Bold(true)

	styleBadgeNormal = lipgloss.NewStyle().
				Background(lipgloss.Color("240")).
				Foreground(lipgloss.Color("255"))

	styleFooterDesc = lipgloss.NewStyle().
			Foreground(lipgloss.Color("248"))

	styleCmdLabel = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("51"))

	styleCmdBar = lipgloss.NewStyle().
			Background(lipgloss.Color("236")).
			Foreground(lipgloss.Color("255"))

	// 枠線パーツとパディング文字列を事前確保し、毎フレームのアロケーションを抑える。
	padSpaces = strings.Repeat(" ", 512)
	boxDashes = strings.Repeat("─", 512)

	leftBorderFocused  = styleBorderFocused.Render("│") + " "
	rightBorderFocused = " " + styleBorderFocused.Render("│")
	leftBorderBlurred  = styleBorderBlurred.Render("│") + " "
	rightBorderBlurred = " " + styleBorderBlurred.Render("│")

	topCornerFocused = styleBorderFocused.Render("╭─")
	topCornerBlurred = styleBorderBlurred.Render("╭─")
)

const dashByteLen = len("─")

func repeatSpaces(n int) string {
	if n <= 0 {
		return ""
	}
	if n <= len(padSpaces) {
		return padSpaces[:n]
	}
	return strings.Repeat(" ", n)
}

func repeatDashes(n int) string {
	if n <= 0 {
		return ""
	}
	if n <= 512 {
		return boxDashes[:n*dashByteLen]
	}
	return strings.Repeat("─", n)
}

// displayWidth は純粋な印字可能 ASCII 文字列に対して ANSI/grapheme 解析を省く高速幅計測。
// 制御文字・ESC・非 ASCII バイトを含む場合は lipgloss.Width へフォールバックする。
func displayWidth(s string) int {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c >= 0x7f {
			return lipgloss.Width(s)
		}
	}
	return len(s)
}

// statusStyle はステータス種別に応じた Lipgloss スタイルを返す。
func statusStyle(color string) lipgloss.Style {
	switch color {
	case "green":
		return styleGreen
	case "yellow":
		return styleYellow
	case "red":
		return styleRed
	case "cyan":
		return styleCyan
	default:
		return styleGray
	}
}

// renderTitledBox は上辺にタイトルを埋め込んだ exact (width x height) の枠線ボックスを描画する。
func renderTitledBox(title, body string, width, height int, focused bool) string {
	if width < 4 {
		width = 4
	}
	if height < 3 {
		height = 3
	}

	bStyle := styleBorderBlurred
	tStyle := styleTitleBlurred
	leftBorder := leftBorderBlurred
	rightBorder := rightBorderBlurred
	topCorner := topCornerBlurred
	if focused {
		bStyle = styleBorderFocused
		tStyle = styleTitleFocused
		leftBorder = leftBorderFocused
		rightBorder = rightBorderFocused
		topCorner = topCornerFocused
	}

	innerW := width - 4
	if innerW < 0 {
		innerW = 0
	}
	innerH := height - 2

	var b strings.Builder
	b.Grow(width*height + 256)

	// 上辺: ╭─ <title> ───────╮
	if width >= 6 && title != "" {
		maxTitleW := width - 5
		trimmed := title
		titleW := displayWidth(trimmed)
		if titleW > maxTitleW {
			trimmed = ansi.Truncate(trimmed, maxTitleW, "…")
			titleW = displayWidth(trimmed)
		}
		rem := width - 5 - titleW
		if rem < 0 {
			rem = 0
		}
		b.WriteString(topCorner)
		b.WriteString(tStyle.Render(" " + trimmed + " "))
		b.WriteString(bStyle.Render(repeatDashes(rem) + "╮"))
	} else {
		b.WriteString(bStyle.Render("╭" + repeatDashes(width-2) + "╮"))
	}
	b.WriteByte('\n')

	// 本文行（strings.Split の中間スライスを作らず 1 パスで書き込む）
	rest := body
	hasMore := true
	for i := 0; i < innerH; i++ {
		var line string
		if hasMore {
			if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
				line = rest[:nl]
				rest = rest[nl+1:]
			} else {
				line = rest
				rest = ""
				hasMore = false
			}
		}
		w := displayWidth(line)
		if w > innerW {
			line = ansi.Truncate(line, innerW, "")
			w = displayWidth(line)
		}
		b.WriteString(leftBorder)
		b.WriteString(line)
		if pad := innerW - w; pad > 0 {
			b.WriteString(repeatSpaces(pad))
		}
		b.WriteString(rightBorder)
		b.WriteByte('\n')
	}

	// 下辺
	b.WriteString(bStyle.Render("╰" + repeatDashes(width-2) + "╯"))
	return b.String()
}

// fitSingleLine は 1 行バーの描画結果を exact width に収める。
func fitSingleLine(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if strings.ContainsAny(s, "\r\n") {
		s = strings.ReplaceAll(s, "\r", "")
		s = strings.ReplaceAll(s, "\n", " ")
	}
	w := displayWidth(s)
	if w > width {
		s = ansi.Truncate(s, width, "…")
		w = displayWidth(s)
	}
	if pad := width - w; pad > 0 {
		return s + repeatSpaces(pad)
	}
	return s
}

// appendWrappedLine は 1 論理行（改行なし）を幅 width で折り返し、dst へ追記する。
func appendWrappedLine(dst []string, line string, width int) []string {
	if width <= 0 || len(line) == 0 || displayWidth(line) <= width {
		return append(dst, line)
	}
	wrapped := ansi.Hardwrap(line, width, true)
	for {
		nl := strings.IndexByte(wrapped, '\n')
		if nl < 0 {
			return append(dst, wrapped)
		}
		dst = append(dst, wrapped[:nl])
		wrapped = wrapped[nl+1:]
	}
}

// wrapOutputText は ANSI エスケープを保持しつつ指定幅で折り返す。
func wrapOutputText(s string, width int) string {
	if width <= 0 || s == "" {
		return s
	}
	var dst []string
	rest := s
	for {
		nl := strings.IndexByte(rest, '\n')
		if nl < 0 {
			dst = appendWrappedLine(dst, rest, width)
			break
		}
		dst = appendWrappedLine(dst, rest[:nl], width)
		rest = rest[nl+1:]
	}
	return strings.Join(dst, "\n")
}

const (
	footerLeftMargin   = 1
	footerWideGap      = 2
	footerCompactGap   = 1
	footerBadgePadding = 0 // コンパクト表示のためバッジ内パディングなし
)

type footerItemRole int

const (
	footerRoleNormal footerItemRole = iota
	footerRolePrimary
	footerRoleStop
)

type footerItemSpec struct {
	role footerItemRole
	key  string
	desc string
}

type footerItem struct {
	style lipgloss.Style
	key   string
	desc  string
}

var defaultFooterSpecs = []footerItemSpec{
	{role: footerRolePrimary, key: "Ctrl+X/F5", desc: "実行"},
	{role: footerRoleStop, key: "Ctrl+C/Esc", desc: "停止"},
	{role: footerRoleNormal, key: "F6/S+Tab", desc: "切替"},
	{role: footerRoleNormal, key: "F4", desc: "配置"},
	{role: footerRoleNormal, key: "F7", desc: "入替"},
	{role: footerRoleNormal, key: "Alt+-/=", desc: "比率"},
	{role: footerRoleNormal, key: "Ctrl+O/F2", desc: "Cmd"},
	{role: footerRoleNormal, key: "F3", desc: "eval"},
	{role: footerRoleNormal, key: "F8", desc: "消去"},
	{role: footerRoleNormal, key: "Ctrl+Q/F10", desc: "終了"},
}

var defaultFooterWidths = func() []int {
	ws := make([]int, len(defaultFooterSpecs))
	for i, sp := range defaultFooterSpecs {
		ws[i] = footerColumnWidth(sp.key, sp.desc)
	}
	return ws
}()

func footerColumnWidth(key, desc string) int {
	badgeW := displayWidth(key) + footerBadgePadding
	descW := displayWidth(desc)
	if descW > badgeW {
		return descW
	}
	return badgeW
}

// splitFooterTiers は各項目幅のスライスを端末幅 totalW に収まる段ごとのインデックス列へ分割する。
// 全項目が1段に収まる場合は 2スペース間隔 → 1スペース間隔 の順で採用し、
// 1段に収まらない場合は 2スペース間隔で複数段へ折り返す。
func splitFooterTiers(widths []int, totalW int) ([][]int, int) {
	if len(widths) == 0 {
		return nil, footerWideGap
	}
	usableW := totalW - footerLeftMargin
	if usableW < 1 {
		usableW = 1
	}

	sumW := 0
	for _, w := range widths {
		sumW += w
	}

	if sumW+footerWideGap*(len(widths)-1) <= usableW {
		tier := make([]int, len(widths))
		for i := range widths {
			tier[i] = i
		}
		return [][]int{tier}, footerWideGap
	}
	if sumW+footerCompactGap*(len(widths)-1) <= usableW {
		tier := make([]int, len(widths))
		for i := range widths {
			tier[i] = i
		}
		return [][]int{tier}, footerCompactGap
	}

	gap := footerWideGap
	var tiers [][]int
	var cur []int
	curW := 0
	for i, w := range widths {
		if len(cur) > 0 && curW+gap+w > usableW {
			tiers = append(tiers, cur)
			cur = nil
			curW = 0
		}
		if len(cur) > 0 {
			curW += gap
		}
		cur = append(cur, i)
		curW += w
	}
	if len(cur) > 0 {
		tiers = append(tiers, cur)
	}
	return tiers, gap
}

// footerTierCount は既定のフッター項目を幅 totalW で描画したときの段数（1段=2行）を返す。
func footerTierCount(totalW int) int {
	tiers, _ := splitFooterTiers(defaultFooterWidths, totalW)
	if len(tiers) == 0 {
		return 1
	}
	return len(tiers)
}

func centerCell(content string, contentW, colW int) string {
	pad := colW - contentW
	if pad <= 0 {
		return content
	}
	left := pad / 2
	right := pad - left
	return repeatSpaces(left) + content + repeatSpaces(right)
}

// renderFooterBlock はフッターの各コマンドを「上段: キー表記 / 下段: 意味（各列中央揃え）」の
// 2行1段構成で描画し、端末幅 totalW に収まらない場合は複数段へ折り返す。
// 端末高さの制約により maxTiers 段を超える場合は末尾段に省略記号を添えて収める。
func renderFooterBlock(items []footerItem, totalW, maxTiers int) string {
	if totalW <= 0 || len(items) == 0 {
		return ""
	}
	if maxTiers < 1 {
		maxTiers = 1
	}

	widths := make([]int, len(items))
	badges := make([]string, len(items))
	badgeWs := make([]int, len(items))
	descWs := make([]int, len(items))
	for i, it := range items {
		badges[i] = it.style.Render(it.key)
		badgeWs[i] = displayWidth(badges[i])
		descWs[i] = displayWidth(it.desc)
		colW := badgeWs[i]
		if descWs[i] > colW {
			colW = descWs[i]
		}
		widths[i] = colW
	}

	tiers, gap := splitFooterTiers(widths, totalW)
	truncated := false
	if len(tiers) > maxTiers {
		tiers = tiers[:maxTiers]
		truncated = true
	}

	usableW := totalW - footerLeftMargin
	if usableW < 1 {
		usableW = 1
	}
	margin := repeatSpaces(footerLeftMargin)
	sep := repeatSpaces(gap)
	lines := make([]string, 0, len(tiers)*2)

	for tIdx, tier := range tiers {
		var keyLine, descLine strings.Builder
		keyLine.WriteString(margin)
		descLine.WriteString(margin)

		tierW := 0
		for pos, idx := range tier {
			if pos > 0 {
				keyLine.WriteString(sep)
				descLine.WriteString(sep)
				tierW += gap
			}
			colW := widths[idx]
			keyLine.WriteString(centerCell(badges[idx], badgeWs[idx], colW))
			descLine.WriteString(centerCell(styleFooterDesc.Render(items[idx].desc), descWs[idx], colW))
			tierW += colW
		}
		if truncated && tIdx == len(tiers)-1 {
			if tierW+2 <= usableW {
				keyLine.WriteString(" …")
			} else if tierW+1 <= usableW {
				keyLine.WriteString("…")
			}
		}
		lines = append(lines,
			fitSingleLine(keyLine.String(), totalW),
			fitSingleLine(descLine.String(), totalW),
		)
	}
	return joinStacked(lines...)
}

// joinSideBySide は同じ高さ・厳密な幅で描画済みの2つのボックスを、
// lipgloss.JoinHorizontal の全行 ANSI 幅再計測を省いて1パスで左右結合する。
func joinSideBySide(left, right string) string {
	var b strings.Builder
	b.Grow(len(left) + len(right) + 32)

	for {
		lnl := strings.IndexByte(left, '\n')
		rnl := strings.IndexByte(right, '\n')
		if lnl < 0 && rnl < 0 {
			b.WriteString(left)
			b.WriteString(right)
			return b.String()
		}
		var lLine, rLine string
		if lnl >= 0 {
			lLine = left[:lnl]
			left = left[lnl+1:]
		} else {
			lLine = left
			left = ""
		}
		if rnl >= 0 {
			rLine = right[:rnl]
			right = right[rnl+1:]
		} else {
			rLine = right
			right = ""
		}
		b.WriteString(lLine)
		b.WriteString(rLine)
		b.WriteByte('\n')
	}
}

// joinStacked は同じ幅で描画済みのブロックを垂直に連結する。
func joinStacked(parts ...string) string {
	total := len(parts) - 1
	for _, p := range parts {
		total += len(p)
	}
	var b strings.Builder
	b.Grow(total)
	for i, p := range parts {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(p)
	}
	return b.String()
}
