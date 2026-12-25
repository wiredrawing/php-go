package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"phpgo/highlight"
)

func TestEditorViewSyntaxHighlightingInvariants(t *testing.T) {
	session := newTestSession(t)
	app := New(session, Options{})
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 32})

	// 空のときはプレースホルダーのまま（PHP トークン色を差し込まない）
	emptyView := app.renderEditorView()
	if strings.Contains(emptyView, highlight.TokenANSI(highlight.TokKeyword)) {
		t.Fatalf("empty placeholder should not be syntax highlighted: %q", emptyView)
	}

	// 標準的な PHP コード（<?php なし）
	code := strings.Join([]string{
		`// サンプル`,
		`$items = [1, 2, 3];`,
		`echo "合計: " . array_sum($items);`,
	}, "\n")
	app.SetEditorText(code)

	rawView := app.editor.View()
	hlView := app.renderEditorView()

	// プレーンテキストが完全一致すること
	if ansi.Strip(hlView) != ansi.Strip(rawView) {
		t.Fatalf("plain text mismatch:\ngot:\n%q\nwant:\n%q", ansi.Strip(hlView), ansi.Strip(rawView))
	}

	// 各トークン色が含まれていること（コメント・変数・数値・キーワード・文字列・関数）
	wantTokens := []struct {
		name string
		kind highlight.TokenKind
	}{
		{"comment", highlight.TokComment},
		{"variable", highlight.TokVariable},
		{"number", highlight.TokNumber},
		{"keyword", highlight.TokKeyword},
		{"string", highlight.TokString},
		{"function", highlight.TokFunction},
	}
	for _, wt := range wantTokens {
		if !strings.Contains(hlView, highlight.TokenANSI(wt.kind)) {
			t.Fatalf("expected %s ANSI (%q) in highlighted editor view", wt.name, highlight.TokenANSI(wt.kind))
		}
	}

	// フォーカス時・非フォーカス時・カーソル位置（行頭/途中/末尾）・選択中すべてで
	// 画面全体の行数・幅とプレーンテキスト一致を維持すること
	app.editor.MoveToBegin() // 行頭 (col 0) にカーソル
	checkFrame := func(label string) {
		t.Helper()
		raw := app.editor.View()
		hl := app.renderEditorView()
		if ansi.Strip(hl) != ansi.Strip(raw) {
			t.Fatalf("%s: stripped editor view mismatch", label)
		}
		lines := strings.Split(app.RenderContent(), "\n")
		if len(lines) != 32 {
			t.Fatalf("%s: total lines = %d, want 32", label, len(lines))
		}
		for i, line := range lines {
			if w := lipgloss.Width(line); w != 120 {
				t.Fatalf("%s line %d: width = %d, want 120 (line=%q)", label, i, w, ansi.Strip(line))
			}
		}
	}

	checkFrame("focused_col0")

	// 選択状態（Shift+Right を数回）
	for i := 0; i < 6; i++ {
		app.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift})
	}
	if !app.editor.HasSelection() {
		t.Fatal("expected active selection")
	}
	checkFrame("focused_selected")

	// 非フォーカス時（出力ペインへ切替）でもハイライトが維持されること
	app.Update(tea.KeyPressMsg{Code: tea.KeyF6})
	blurredHL := app.renderEditorView()
	if !strings.Contains(blurredHL, highlight.TokenANSI(highlight.TokKeyword)) || !strings.Contains(blurredHL, highlight.TokenANSI(highlight.TokVariable)) {
		t.Fatalf("expected syntax highlighting to remain visible when editor is blurred")
	}
	checkFrame("blurred")

	// クリアすると再びプレースホルダー表示へ戻ること
	app.handleCommand(":clear-code")
	if strings.Contains(app.renderEditorView(), highlight.TokenANSI(highlight.TokKeyword)) {
		t.Fatalf("cleared editor should restore plain placeholder")
	}
}

func TestEditorViewSyntaxHighlightingSoftWrapAndScroll(t *testing.T) {
	session := newTestSession(t)
	app := New(session, Options{})
	app.Update(tea.WindowSizeMsg{Width: 60, Height: 16})

	// 折り返し継続行の先頭が数値（12345）や日本語になる長い行と、
	// 2桁行番号（10行目以降）＋複数行コメントのスクロールを検証
	var lines []string
	lines = append(lines, `$long_value = "あいうえおかきくけこさしすせそ" . 12345 + 67890;`)
	lines = append(lines, `/* multi-line comment start`)
	for i := 1; i <= 18; i++ {
		lines = append(lines, fmt.Sprintf(`   comment line %02d $ignored`, i))
	}
	lines = append(lines, `*/`)
	lines = append(lines, `echo $done;`)
	app.SetEditorText(strings.Join(lines, "\n"))

	// Ctrl+End で末尾へスクロールした状態と Ctrl+Home で先頭へ戻した状態の両方を検証
	for _, posLabel := range []string{"end_scrolled", "top_wrapped"} {
		if posLabel == "end_scrolled" {
			app.Update(tea.KeyPressMsg{Code: tea.KeyEnd, Mod: tea.ModCtrl})
		} else {
			app.Update(tea.KeyPressMsg{Code: tea.KeyHome, Mod: tea.ModCtrl})
		}
		raw := app.editor.View()
		hl := app.renderEditorView()
		if ansi.Strip(hl) != ansi.Strip(raw) {
			t.Fatalf("%s: stripped mismatch:\ngot:\n%s\nwant:\n%s", posLabel, ansi.Strip(hl), ansi.Strip(raw))
		}
		if posLabel == "end_scrolled" {
			// スクロール先でもコメント行と末尾 echo $done が正しく着色されること
			if !strings.Contains(hl, highlight.TokenANSI(highlight.TokComment)) {
				t.Fatalf("expected comment color on scrolled multi-line comment, got:\n%q", hl)
			}
			if !strings.Contains(hl, highlight.TokenANSI(highlight.TokKeyword)+"echo") || !strings.Contains(hl, highlight.TokenANSI(highlight.TokVariable)+"$done") {
				t.Fatalf("expected keyword/variable colors on line after multi-line comment, got:\n%q", hl)
			}
		} else {
			// 折り返された継続行上の数値 12345 / 67890 が数値色になっていること
			if !strings.Contains(hl, highlight.TokenANSI(highlight.TokNumber)+"12345") {
				t.Fatalf("expected wrapped numeric token 12345 to be highlighted, got:\n%q", hl)
			}
		}
		screenLines := strings.Split(app.RenderContent(), "\n")
		if len(screenLines) != 16 {
			t.Fatalf("%s: screen lines = %d, want 16", posLabel, len(screenLines))
		}
		for i, sl := range screenLines {
			if w := lipgloss.Width(sl); w != 60 {
				t.Fatalf("%s line %d: width = %d, want 60", posLabel, i, w)
			}
		}
	}
}
