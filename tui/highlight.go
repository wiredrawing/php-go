package tui

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/textarea"

	"phpgo/highlight"
)

// editorCursorPos はエディタビューポート内（0-based）でのカーソル表示座標を表す。
type editorCursorPos struct {
	X     int
	Y     int
	Valid bool
}

// highlightEditorView は textarea.Model.View() の描画結果に対し、
// 行番号・仮想カーソル・選択ハイライトを壊さず PHP トークン色を適用し、
// 同時にビューポート内のカーソル座標も算出して返す。
func highlightEditorView(rawView string, ed textarea.Model, hl highlight.Lines) (string, editorCursorPos) {
	if rawView == "" || len(hl.Runes) == 0 {
		return rawView, editorCursorPos{}
	}
	digits := len(strconv.Itoa(ed.MaxHeight))
	if digits < 1 {
		digits = 1
	}
	cursorRow := ed.Line()
	li := ed.LineInfo()
	var cpos editorCursorPos

	var b strings.Builder
	b.Grow(len(rawView) + len(rawView)/2)

	rest := rawView
	curRow := -1
	curNextCol := 0
	for y := 0; ; y++ {
		var rawLine string
		nl := strings.IndexByte(rest, '\n')
		if nl >= 0 {
			rawLine = rest[:nl]
			rest = rest[nl+1:]
		} else {
			rawLine = rest
		}
		if y > 0 {
			b.WriteByte('\n')
		}

		if lineNum, gutterW, ok := parseLineNumberPrefix(rawLine, digits, len(hl.Runes)); ok {
			// 論理行の先頭セグメント (wl == 0)
			curRow = lineNum - 1
			if curRow == cursorRow && li.StartColumn == 0 {
				cpos = editorCursorPos{X: gutterW + li.CharOffset, Y: y, Valid: true}
			}
			if curRow >= 0 && curRow < len(hl.Runes) && len(hl.Runes[curRow]) > 0 {
				var out string
				out, curNextCol = colorizeEditorRow(rawLine, gutterW, hl.Runes[curRow], hl.Kinds[curRow], 0)
				b.WriteString(out)
			} else {
				curNextCol = 0
				b.WriteString(rawLine)
			}
		} else if y == 0 || (curRow >= 0 && curRow < len(hl.Runes) && curNextCol < len(hl.Runes[curRow])) {
			// ソフトラップ継続行（または画面先頭が折り返し途中から始まっている場合）
			gutterW := digits + 2
			startCol := -1
			if y > 0 && curRow >= 0 && curRow < len(hl.Runes) {
				if col, resolved := inferWrappedStartCol(rawLine, gutterW, hl.Runes[curRow], curNextCol); resolved {
					startCol = col
				}
			}
			if startCol < 0 {
				pos := ed.PositionAt(0, y)
				curRow = pos.Row
				startCol = pos.Col
			}
			if curRow == cursorRow && startCol == li.StartColumn {
				cpos = editorCursorPos{X: gutterW + li.CharOffset, Y: y, Valid: true}
			}
			if curRow >= 0 && curRow < len(hl.Runes) && startCol < len(hl.Runes[curRow]) {
				var out string
				out, curNextCol = colorizeEditorRow(rawLine, gutterW, hl.Runes[curRow], hl.Kinds[curRow], startCol)
				b.WriteString(out)
			} else {
				if curRow >= 0 && curRow < len(hl.Runes) {
					curNextCol = len(hl.Runes[curRow])
				}
				b.WriteString(rawLine)
			}
		} else {
			// 末尾カーソル専用折り返し行（全文字が幅ちょうどで埋まった直後の行）の検出
			if !cpos.Valid && curRow == cursorRow && curRow >= 0 && curRow < len(hl.Runes) && li.StartColumn == len(hl.Runes[curRow]) {
				cpos = editorCursorPos{X: digits + 2 + li.CharOffset, Y: y, Valid: true}
			}
			// EndOfBuffer 行または空行の末尾カーソル専用行
			b.WriteString(rawLine)
		}

		if nl < 0 {
			break
		}
	}
	return b.String(), cpos
}

// parseLineNumberPrefix は textarea.lineNumberView が出力した行番号ガター（" <N> "）を検出する。
// ソフトラップ継続行は必ず digits+2 個以上の空白で始まるため、先頭空白数 <= digits で一意に区別できる。
func parseLineNumberPrefix(rawLine string, digits, maxLines int) (lineNum, gutterW int, ok bool) {
	i := 0
	n := len(rawLine)
	leadSpaces := 0

	// 先頭空白（ANSI CSI シーケンスをスキップしながら計測）
	for i < n {
		if next, isCSI := skipCSI(rawLine, i); isCSI {
			i = next
			continue
		}
		if rawLine[i] == ' ' {
			leadSpaces++
			i++
			if leadSpaces > digits {
				return 0, 0, false
			}
			continue
		}
		break
	}
	if leadSpaces == 0 || i >= n || rawLine[i] < '1' || rawLine[i] > '9' {
		return 0, 0, false
	}

	num := 0
	numDigits := 0
	for i < n {
		if next, isCSI := skipCSI(rawLine, i); isCSI {
			i = next
			continue
		}
		c := rawLine[i]
		if c >= '0' && c <= '9' {
			num = num*10 + int(c-'0')
			numDigits++
			i++
			if num > maxLines {
				return 0, 0, false
			}
			continue
		}
		break
	}
	if numDigits == 0 || num < 1 || num > maxLines {
		return 0, 0, false
	}

	// 行番号直後の区切り空白 1 文字を確認
	for i < n {
		if next, isCSI := skipCSI(rawLine, i); isCSI {
			i = next
			continue
		}
		if rawLine[i] != ' ' {
			return 0, 0, false
		}
		return num, leadSpaces + numDigits + 1, true
	}
	return 0, 0, false
}

// colorizeEditorRow は 1 表示行についてガター部分をそのまま保ち、
// 本文部分の非特殊文字（仮想カーソルや選択ハイライト以外）へ PHP トークン色を埋め込む。
func colorizeEditorRow(rawLine string, gutterW int, lineRunes []rune, lineKinds []highlight.TokenKind, startCol int) (string, int) {
	splitIdx := splitAfterGutter(rawLine, gutterW)
	gutter := rawLine[:splitIdx]
	content := rawLine[splitIdx:]

	var b strings.Builder
	b.Grow(len(rawLine) + 64)
	b.WriteString(gutter)

	runeIdx := startCol
	inSpecial := false
	activeColor := ""

	for i := 0; i < len(content); {
		if next, isCSI := skipCSI(content, i); isCSI {
			seq := content[i:next]
			if isSGRReset(seq) {
				b.WriteString(seq)
				inSpecial = false
				activeColor = ""
			} else {
				if activeColor != "" {
					b.WriteString(ansiReset)
					activeColor = ""
				}
				b.WriteString(seq)
				inSpecial = true
			}
			i = next
			continue
		}

		r, sz := utf8.DecodeRuneInString(content[i:])
		if runeIdx < len(lineRunes) && r == lineRunes[runeIdx] {
			kind := lineKinds[runeIdx]
			runeIdx++
			if !inSpecial {
				want := highlight.TokenANSI(kind)
				if want != activeColor {
					if want == "" {
						b.WriteString(ansiReset)
					} else {
						b.WriteString(want)
					}
					activeColor = want
				}
			}
			b.WriteString(content[i : i+sz])
		} else {
			if !inSpecial && activeColor != "" {
				b.WriteString(ansiReset)
				activeColor = ""
			}
			b.WriteString(content[i : i+sz])
		}
		i += sz
	}

	if activeColor != "" {
		b.WriteString(ansiReset)
	}
	return b.String(), runeIdx
}

// splitAfterGutter は表示幅 gutterW 文字分のガターと直後の SGR リセットまでを進めたバイト位置を返す。
// ガター直後に続く仮想カーソル等の非リセット SGR は本文側へ残す。
func splitAfterGutter(s string, gutterW int) int {
	i := 0
	cols := 0
	n := len(s)
	for i < n && cols < gutterW {
		if next, isCSI := skipCSI(s, i); isCSI {
			i = next
			continue
		}
		_, sz := utf8.DecodeRuneInString(s[i:])
		cols++
		i += sz
	}
	for i < n {
		next, isCSI := skipCSI(s, i)
		if !isCSI || !isSGRReset(s[i:next]) {
			break
		}
		i = next
	}
	return i
}

// skipCSI は s[i:] が ANSI CSI シーケンス（ESC [ ... <final>）で始まる場合に終端インデックスを返す。
func skipCSI(s string, i int) (int, bool) {
	n := len(s)
	if i+1 >= n || s[i] != '\x1b' || s[i+1] != '[' {
		return i, false
	}
	j := i + 2
	for j < n {
		c := s[j]
		j++
		if c >= 0x40 && c <= 0x7e {
			return j, true
		}
	}
	return j, true
}

func isSGRReset(seq string) bool {
	return seq == "\x1b[m" || seq == "\x1b[0m"
}

// inferWrappedStartCol は直前セグメントの終端位置 curNextCol から継続行の開始ルーン位置を O(1) で特定する。
// textarea は幅超過時に末尾の半角スペース1文字のみを切り落とすため、非スペース文字の照合で一意に確定できる。
// 連続スペース等で曖昧な場合のみ false を返し PositionAt へフォールバックする。
func inferWrappedStartCol(rawLine string, gutterW int, lineRunes []rune, curNextCol int) (int, bool) {
	if curNextCol < 0 || curNextCol >= len(lineRunes) {
		return 0, false
	}
	splitIdx := splitAfterGutter(rawLine, gutterW)
	content := rawLine[splitIdx:]
	i := 0
	for i < len(content) {
		if next, isCSI := skipCSI(content, i); isCSI {
			i = next
			continue
		}
		firstRune, _ := utf8.DecodeRuneInString(content[i:])
		if lineRunes[curNextCol] != ' ' && firstRune == lineRunes[curNextCol] {
			return curNextCol, true
		}
		if lineRunes[curNextCol] == ' ' &&
			curNextCol+1 < len(lineRunes) &&
			lineRunes[curNextCol+1] != ' ' &&
			firstRune == lineRunes[curNextCol+1] {
			return curNextCol + 1, true
		}
		return 0, false
	}
	return 0, false
}
