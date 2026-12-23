package tui

import (
	"fmt"
	"strings"
)

// LayoutMode は入力エディタと出力ペインの配置パターンを表す。
type LayoutMode int

const (
	// LayoutLeftRight は 左:入力エディタ / 右:出力ペイン（既定）。
	LayoutLeftRight LayoutMode = iota
	// LayoutRightLeft は 左:出力ペイン / 右:入力エディタ。
	LayoutRightLeft
	// LayoutTopBottom は 上:入力エディタ / 下:出力ペイン。
	LayoutTopBottom
	// LayoutBottomTop は 上:出力ペイン / 下:入力エディタ。
	LayoutBottomTop
)

const (
	DefaultRatioPct = 50
	MinRatioPct     = 20
	MaxRatioPct     = 80
	RatioStepPct    = 5
)

// ParseLayout は CLI フラグや :layout コマンドの文字列を LayoutMode へ変換する。
func ParseLayout(s string) (LayoutMode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "left-right", "lr", "horizontal", "h":
		return LayoutLeftRight, nil
	case "right-left", "rl":
		return LayoutRightLeft, nil
	case "top-bottom", "tb", "vertical", "v":
		return LayoutTopBottom, nil
	case "bottom-top", "bt":
		return LayoutBottomTop, nil
	default:
		return LayoutLeftRight, fmt.Errorf(
			"不正なレイアウト指定です: %q（left-right / right-left / top-bottom / bottom-top を指定してください）",
			s,
		)
	}
}

// String は設定値・CLI 向けの正規名を返す。
func (l LayoutMode) String() string {
	switch l {
	case LayoutRightLeft:
		return "right-left"
	case LayoutTopBottom:
		return "top-bottom"
	case LayoutBottomTop:
		return "bottom-top"
	default:
		return "left-right"
	}
}

// Label は日本語の分かりやすい表示名を返す。
func (l LayoutMode) Label() string {
	switch l {
	case LayoutRightLeft:
		return "左:出力 / 右:入力"
	case LayoutTopBottom:
		return "上:入力 / 下:出力"
	case LayoutBottomTop:
		return "上:出力 / 下:入力"
	default:
		return "左:入力 / 右:出力"
	}
}

// ShortLabel はヘッダー用の短縮ラベルを返す。
func (l LayoutMode) ShortLabel() string {
	switch l {
	case LayoutRightLeft:
		return "出力|入力"
	case LayoutTopBottom:
		return "入力/出力"
	case LayoutBottomTop:
		return "出力/入力"
	default:
		return "入力|出力"
	}
}

// IsHorizontal は左右分割なら true、上下分割なら false を返す。
func (l LayoutMode) IsHorizontal() bool {
	return l == LayoutLeftRight || l == LayoutRightLeft
}

// EditorFirst は入力エディタが左または上にある場合 true を返す。
func (l LayoutMode) EditorFirst() bool {
	return l == LayoutLeftRight || l == LayoutTopBottom
}

// Next は4パターンのレイアウトを順番に切り替える。
func (l LayoutMode) Next() LayoutMode {
	switch l {
	case LayoutLeftRight:
		return LayoutRightLeft
	case LayoutRightLeft:
		return LayoutTopBottom
	case LayoutTopBottom:
		return LayoutBottomTop
	default:
		return LayoutLeftRight
	}
}

// Swap は分割方向を維持したまま、入力と出力の位置を入れ替える。
func (l LayoutMode) Swap() LayoutMode {
	switch l {
	case LayoutLeftRight:
		return LayoutRightLeft
	case LayoutRightLeft:
		return LayoutLeftRight
	case LayoutTopBottom:
		return LayoutBottomTop
	case LayoutBottomTop:
		return LayoutTopBottom
	default:
		return LayoutRightLeft
	}
}

// ClampRatio はエディタ比率を MinRatioPct〜MaxRatioPct の範囲に収める。
func ClampRatio(pct int) int {
	if pct < MinRatioPct {
		return MinRatioPct
	}
	if pct > MaxRatioPct {
		return MaxRatioPct
	}
	return pct
}

// paneRect は端末座標系 (0-based) での矩形を表す。
type paneRect struct {
	X int
	Y int
	W int
	H int
}

// Contains は (x, y) が矩形内にあるか返す。
func (r paneRect) Contains(x, y int) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// layoutGeometry はヘッダー・ボディ・コマンドバー・フッターと両ペインの矩形を保持する。
type layoutGeometry struct {
	TotalW  int
	TotalH  int
	BodyY   int
	BodyH   int
	FooterH int
	Editor  paneRect
	Output  paneRect
}

// computeGeometry は端末サイズ・コマンドバー有無・レイアウト・比率から各ペイン矩形を計算する。
func computeGeometry(totalW, totalH int, cmdVisible bool, layout LayoutMode, ratioPct int) layoutGeometry {
	if totalW < 20 {
		totalW = 20
	}
	if totalH < 9 {
		totalH = 9
	}

	const (
		headerRows = 1
		minBodyH   = 6
	)
	cmdRows := 0
	if cmdVisible {
		cmdRows = 1
	}

	maxFooterRows := totalH - headerRows - cmdRows - minBodyH
	if maxFooterRows < 2 {
		maxFooterRows = 2
	}
	maxFooterTiers := maxFooterRows / 2
	footerTiers := footerTierCount(totalW)
	if footerTiers > maxFooterTiers {
		footerTiers = maxFooterTiers
	}
	if footerTiers < 1 {
		footerTiers = 1
	}
	footerH := footerTiers * 2

	bodyY := headerRows
	bodyH := totalH - headerRows - cmdRows - footerH
	if bodyH < minBodyH {
		bodyH = minBodyH
	}

	ratio := ClampRatio(ratioPct)
	g := layoutGeometry{
		TotalW:  totalW,
		TotalH:  totalH,
		BodyY:   bodyY,
		BodyH:   bodyH,
		FooterH: footerH,
	}

	if layout.IsHorizontal() {
		minW := 10
		if minW*2 > totalW {
			minW = totalW / 2
		}
		edW := (totalW * ratio) / 100
		if edW < minW {
			edW = minW
		}
		if edW > totalW-minW {
			edW = totalW - minW
		}
		outW := totalW - edW

		if layout.EditorFirst() {
			g.Editor = paneRect{X: 0, Y: bodyY, W: edW, H: bodyH}
			g.Output = paneRect{X: edW, Y: bodyY, W: outW, H: bodyH}
		} else {
			g.Output = paneRect{X: 0, Y: bodyY, W: outW, H: bodyH}
			g.Editor = paneRect{X: outW, Y: bodyY, W: edW, H: bodyH}
		}
		return g
	}

	// 上下分割
	minH := 3
	if minH*2 > bodyH {
		minH = bodyH / 2
	}
	edH := (bodyH * ratio) / 100
	if edH < minH {
		edH = minH
	}
	if edH > bodyH-minH {
		edH = bodyH - minH
	}
	outH := bodyH - edH

	if layout.EditorFirst() {
		g.Editor = paneRect{X: 0, Y: bodyY, W: totalW, H: edH}
		g.Output = paneRect{X: 0, Y: bodyY + edH, W: totalW, H: outH}
	} else {
		g.Output = paneRect{X: 0, Y: bodyY, W: totalW, H: outH}
		g.Editor = paneRect{X: 0, Y: bodyY + outH, W: totalW, H: edH}
	}
	return g
}
