package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var (
	stylePopupBorder = lipgloss.NewStyle().
				Foreground(lipgloss.Color("45")).
				Background(lipgloss.Color("235"))

	stylePopupTitle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("51")).
			Background(lipgloss.Color("235"))

	stylePopupHint = lipgloss.NewStyle().
			Foreground(lipgloss.Color("244")).
			Background(lipgloss.Color("235"))

	stylePopupRowBg = lipgloss.NewStyle().
			Background(lipgloss.Color("235"))

	stylePopupSelBg = lipgloss.NewStyle().
			Background(lipgloss.Color("238"))

	stylePopupLabel = lipgloss.NewStyle().
			Foreground(lipgloss.Color("255")).
			Background(lipgloss.Color("235"))

	stylePopupSelLabel = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("255")).
				Background(lipgloss.Color("238"))

	stylePopupDetail = lipgloss.NewStyle().
				Foreground(lipgloss.Color("244")).
				Background(lipgloss.Color("235"))

	stylePopupSelDetail = lipgloss.NewStyle().
				Foreground(lipgloss.Color("250")).
				Background(lipgloss.Color("238"))

	stylePopupArrow = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("51")).
			Background(lipgloss.Color("238"))
)

// overlayCompletionPopup は描画済みの画面全体（TotalW x TotalH）の上に、
// カーソル近傍へフローティング補完ポップアップを ANSI・全角幅を崩さずに重ね合わせる。
func overlayCompletionPopup(
	screen string,
	geom layoutGeometry,
	cursorPos editorCursorPos,
	comp *completionState,
	isLaravel bool,
) string {
	if comp == nil || !comp.open || len(comp.items) == 0 || !cursorPos.Valid {
		return screen
	}

	screenLines := strings.Split(screen, "\n")
	if len(screenLines) == 0 || geom.TotalW < 20 {
		return screen
	}

	// カーソルの端末画面座標（エディタボックス枠: 上辺1行・左辺 "│ " 2列）
	cursorScreenX := geom.Editor.X + 2 + cursorPos.X
	cursorScreenY := geom.Editor.Y + 1 + cursorPos.Y

	// ポップアップ表示可能高さ（ボディ領域内でカーソル上下の広い方を選ぶ）
	topLimit := geom.BodyY
	bottomLimit := geom.BodyY + geom.BodyH
	if bottomLimit > len(screenLines) {
		bottomLimit = len(screenLines)
	}
	spaceBelow := bottomLimit - (cursorScreenY + 1)
	spaceAbove := cursorScreenY - topLimit

	desiredItems := len(comp.items)
	if desiredItems > maxPopupVisibleItems {
		desiredItems = maxPopupVisibleItems
	}
	desiredH := desiredItems + 2 // 上下枠線

	placeBelow := true
	availH := spaceBelow
	if spaceBelow < desiredH && spaceAbove > spaceBelow {
		placeBelow = false
		availH = spaceAbove
	}
	if availH < 3 {
		// 最低1候補 + 上下枠線 = 3行が必要
		return screen
	}

	maxW := geom.TotalW - 2
	if maxW > 66 {
		maxW = 66
	}
	if maxW < 20 {
		return screen
	}

	popupLines, popupW := renderCompletionPopupBox(comp, isLaravel, maxW, availH)
	if len(popupLines) == 0 || popupW <= 0 {
		return screen
	}

	var popupY int
	if placeBelow {
		popupY = cursorScreenY + 1
	} else {
		popupY = cursorScreenY - len(popupLines)
	}
	if popupY < 0 {
		popupY = 0
	}
	if popupY+len(popupLines) > len(screenLines) {
		popupY = len(screenLines) - len(popupLines)
		if popupY < 0 {
			return screen
		}
	}

	// 入力中プレフィックスの先頭付近に左端を合わせる
	prefixW := displayWidth(comp.prefix)
	popupX := cursorScreenX - prefixW
	if popupX < 1 {
		popupX = 1
	}
	if popupX+popupW > geom.TotalW {
		popupX = geom.TotalW - popupW
	}
	if popupX < 0 {
		popupX = 0
	}

	for dy, pLine := range popupLines {
		sy := popupY + dy
		if sy < 0 || sy >= len(screenLines) {
			continue
		}
		screenLines[sy] = spliceOverlayLine(screenLines[sy], pLine, popupX, popupW, geom.TotalW)
	}

	return strings.Join(screenLines, "\n")
}

// renderCompletionPopupBox は exact (popupW x popupH) の補完ポップアップ枠を描画する。
func renderCompletionPopupBox(comp *completionState, isLaravel bool, maxW, maxH int) ([]string, int) {
	maxRows := maxH - 2
	if maxRows < 1 {
		return nil, 0
	}
	if maxRows > maxPopupVisibleItems {
		maxRows = maxPopupVisibleItems
	}

	// 表示範囲のスクロール位置を maxRows に合わせて調整
	scrollTop := comp.scrollTop
	if comp.selected < scrollTop {
		scrollTop = comp.selected
	}
	if comp.selected >= scrollTop+maxRows {
		scrollTop = comp.selected - maxRows + 1
	}
	if scrollTop+maxRows > len(comp.items) {
		scrollTop = len(comp.items) - maxRows
	}
	if scrollTop < 0 {
		scrollTop = 0
	}
	end := scrollTop + maxRows
	if end > len(comp.items) {
		end = len(comp.items)
	}
	visible := comp.items[scrollTop:end]

	// 必要幅の算出
	maxLabelW := 0
	maxDetailW := 0
	for _, it := range visible {
		if lw := displayWidth(it.Label); lw > maxLabelW {
			maxLabelW = lw
		}
		if dw := displayWidth(it.Detail); dw > maxDetailW {
			maxDetailW = dw
		}
	}
	if maxLabelW > 28 {
		maxLabelW = 28
	}
	if maxDetailW > 28 {
		maxDetailW = 28
	}

	// 枠(2) + 左右余白(2) + 矢印(2) + 種別バッジ(5) + 空白(1) + ラベル + 間隔(2) + 詳細
	popupW := 4 + 2 + 5 + 1 + maxLabelW
	if maxDetailW > 0 {
		popupW += 2 + maxDetailW
	}
	if popupW < 36 {
		popupW = 36
	}
	if popupW > maxW {
		popupW = maxW
	}
	if popupW < 18 {
		return nil, 0
	}

	innerW := popupW - 4
	lines := make([]string, 0, len(visible)+2)

	// 上辺: ╭─ 候補 (1/10) [Laravel] ──────╮
	title := fmt.Sprintf("候補 (%d/%d)", comp.selected+1, len(comp.items))
	if isLaravel {
		title += " · Laravel"
	}
	lines = append(lines, renderPopupBorderLine("╭", "╮", title, stylePopupTitle, popupW))

	// 各候補行
	for idx, it := range visible {
		selected := scrollTop+idx == comp.selected
		lines = append(lines, renderPopupItemRow(it, innerW, maxLabelW, selected))
	}

	// 下辺: ╰─ ↑↓選択 Tab/Enter確定 Esc閉 ─╯
	hint := "↑↓選択 Tab/Enter確定 Esc閉"
	if popupW < 34 {
		hint = "↑↓ Tab/Enter Esc"
	}
	lines = append(lines, renderPopupBorderLine("╰", "╯", hint, stylePopupHint, popupW))

	return lines, popupW
}

func renderPopupBorderLine(leftCorner, rightCorner, text string, textStyle lipgloss.Style, width int) string {
	maxTextW := width - 5 // corner(1) + ─(1) + " text "(w+2) + corner(1)
	if maxTextW < 1 {
		return stylePopupBorder.Render(leftCorner + repeatDashes(width-2) + rightCorner)
	}
	trimmed := text
	tw := displayWidth(trimmed)
	if tw > maxTextW {
		trimmed = ansi.Truncate(trimmed, maxTextW, "…")
		tw = displayWidth(trimmed)
	}
	rem := width - 5 - tw
	if rem < 0 {
		rem = 0
	}
	return stylePopupBorder.Render(leftCorner+"─") +
		textStyle.Render(" "+trimmed+" ") +
		stylePopupBorder.Render(repeatDashes(rem)+rightCorner)
}

func renderPopupItemRow(it completionItem, innerW, labelColW int, selected bool) string {
	rowBg := stylePopupRowBg
	labelStyle := stylePopupLabel
	detailStyle := stylePopupDetail
	bgColor := lipgloss.Color("235")
	arrow := rowBg.Render("  ")
	if selected {
		rowBg = stylePopupSelBg
		labelStyle = stylePopupSelLabel
		detailStyle = stylePopupSelDetail
		bgColor = lipgloss.Color("238")
		arrow = stylePopupArrow.Render("▸ ")
	}

	meta := compKindStyles[compClass]
	if int(it.Kind) < len(compKindStyles) {
		meta = compKindStyles[it.Kind]
	}
	badgeStyle := meta.style.Background(bgColor)

	// 矢印(2) + バッジ(5) + 空白(1) = 8列
	const prefixCols = 8
	remW := innerW - prefixCols
	if remW < 1 {
		remW = 1
	}

	label := it.Label
	detail := it.Detail

	// ラベルと詳細を残り幅へ収める
	var labelPart, detailPart string
	if detail != "" && remW >= 12 {
		targetLabelW := labelColW
		if targetLabelW > remW-6 {
			targetLabelW = remW - 6
		}
		if targetLabelW < 6 {
			targetLabelW = 6
		}
		lw := displayWidth(label)
		if lw > targetLabelW {
			label = ansi.Truncate(label, targetLabelW, "…")
			lw = displayWidth(label)
		}
		labelPad := targetLabelW - lw
		if labelPad < 0 {
			labelPad = 0
		}

		detailAvail := remW - targetLabelW - 2
		if detailAvail > 0 {
			dw := displayWidth(detail)
			if dw > detailAvail {
				detail = truncateMiddleOrTail(detail, detailAvail)
				dw = displayWidth(detail)
			}
			tailPad := detailAvail - dw
			if tailPad < 0 {
				tailPad = 0
			}
			labelPart = labelStyle.Render(label) + rowBg.Render(repeatSpaces(labelPad+2))
			detailPart = detailStyle.Render(detail) + rowBg.Render(repeatSpaces(tailPad))
		} else {
			tailPad := remW - lw
			if tailPad < 0 {
				tailPad = 0
			}
			labelPart = labelStyle.Render(label) + rowBg.Render(repeatSpaces(tailPad))
		}
	} else {
		lw := displayWidth(label)
		if lw > remW {
			label = ansi.Truncate(label, remW, "…")
			lw = displayWidth(label)
		}
		tailPad := remW - lw
		if tailPad < 0 {
			tailPad = 0
		}
		labelPart = labelStyle.Render(label) + rowBg.Render(repeatSpaces(tailPad))
	}

	return stylePopupBorder.Render("│") +
		rowBg.Render(" ") +
		arrow +
		badgeStyle.Render(meta.badge) +
		rowBg.Render(" ") +
		labelPart +
		detailPart +
		rowBg.Render(" ") +
		stylePopupBorder.Render("│")
}

// truncateMiddleOrTail は長い FQCN（App\Http\Controllers\...）を末尾のクラス名が読めるよう省略する。
func truncateMiddleOrTail(s string, maxW int) string {
	if displayWidth(s) <= maxW {
		return s
	}
	if maxW <= 2 {
		return ansi.Truncate(s, maxW, "…")
	}
	// バックスラッシュを含む名前空間は末尾側を優先表示（…\Controllers\UserController）
	if strings.Contains(s, `\`) {
		rs := []rune(s)
		keep := maxW - 1
		if keep < len(rs) {
			tail := string(rs[len(rs)-keep:])
			if displayWidth("…"+tail) <= maxW {
				return "…" + tail
			}
		}
	}
	return ansi.Truncate(s, maxW, "…")
}

// spliceOverlayLine は背景行 base（幅 totalW）の [x, x+overlayW) 範囲を overlay で置換し、
// 全角文字が左右の境界に掛かった場合も正確にパディングして exact totalW を保つ。
func spliceOverlayLine(base, overlay string, x, overlayW, totalW int) string {
	left := ""
	if x > 0 {
		left = ansi.Cut(base, 0, x)
		if lw := lipgloss.Width(left); lw < x {
			left += repeatSpaces(x - lw)
		}
	}

	rightStart := x + overlayW
	right := ""
	if rightStart < totalW {
		wantRightW := totalW - rightStart
		right = ansi.Cut(base, rightStart, totalW)
		// 全角文字が rightStart を跨ぐと ansi.Cut(TruncateLeft) がその全角文字を含めて
		// wantRightW より広くなるため、跨いだ文字をスキップして空白で埋める。
		for skip := 1; lipgloss.Width(right) > wantRightW && rightStart+skip <= totalW; skip++ {
			right = ansi.Cut(base, rightStart+skip, totalW)
		}
		if rw := lipgloss.Width(right); rw < wantRightW {
			right = repeatSpaces(wantRightW-rw) + right
		}
	}

	return left + ansiReset + overlay + ansiReset + right
}
