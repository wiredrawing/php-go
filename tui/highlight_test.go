package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func assertTokenKind(t *testing.T, hl phpHighlightLines, lineIdx int, substr string, want phpTokenKind) {
	t.Helper()
	if lineIdx < 0 || lineIdx >= len(hl.runes) {
		t.Fatalf("lineIdx %d out of range (len=%d)", lineIdx, len(hl.runes))
	}
	lineStr := string(hl.runes[lineIdx])
	byteIdx := strings.Index(lineStr, substr)
	if byteIdx < 0 {
		t.Fatalf("line %d (%q) does not contain %q", lineIdx, lineStr, substr)
	}
	runeStart := len([]rune(lineStr[:byteIdx]))
	runeLen := len([]rune(substr))
	for i := 0; i < runeLen; i++ {
		got := hl.kinds[lineIdx][runeStart+i]
		if got != want {
			t.Fatalf("line %d %q rune[%d] (%q): got kind %d, want %d",
				lineIdx, substr, i, hl.runes[lineIdx][runeStart+i], got, want)
		}
	}
}

func TestTokenizePHPTokens(t *testing.T) {
	code := strings.Join([]string{
		`<?php`,
		`// 行コメント: 日本語テスト`,
		`# シャープコメント`,
		`#[Route('/users')]`,
		`class User extends Model implements Stringable {`,
		`    const MAX_AGE = 120;`,
		`    public function greet(string $name = 'it\'s $raw'): string {`,
		`        $msg = "Hello, {$name}!\n" . $this->default() . $this->string;`,
		`        $nums = [42, 3.14, 0xFF, 0b1010, 0o755, 1_000, 1.5e-3, .5];`,
		`        $meta = [__DIR__, PDO::FETCH_ASSOC, Status::active, User::class, true, null];`,
		`        var_dump(array_map(fn($x) => $x * 2, $nums));`,
		`        /* 複数行コメント開始`,
		`           2行目 $notVar "notStr" */`,
		`        return $msg;`,
		`    }`,
		`}`,
	}, "\n")

	hl := tokenizePHP(code)
	if len(hl.runes) != 16 {
		t.Fatalf("line count = %d, want 16", len(hl.runes))
	}

	assertTokenKind(t, hl, 0, "<?php", phpTokTag)
	assertTokenKind(t, hl, 1, "// 行コメント: 日本語テスト", phpTokComment)
	assertTokenKind(t, hl, 2, "# シャープコメント", phpTokComment)
	assertTokenKind(t, hl, 3, "#[", phpTokPunctuation)
	assertTokenKind(t, hl, 3, "Route", phpTokClass)
	assertTokenKind(t, hl, 3, "'/users'", phpTokString)

	assertTokenKind(t, hl, 4, "class", phpTokKeyword)
	assertTokenKind(t, hl, 4, "User", phpTokClass)
	assertTokenKind(t, hl, 4, "extends", phpTokKeyword)
	assertTokenKind(t, hl, 4, "Model", phpTokClass)
	assertTokenKind(t, hl, 4, "implements", phpTokKeyword)
	assertTokenKind(t, hl, 4, "Stringable", phpTokClass)

	assertTokenKind(t, hl, 5, "const", phpTokKeyword)
	assertTokenKind(t, hl, 5, "MAX_AGE", phpTokConstant)
	assertTokenKind(t, hl, 5, "120", phpTokNumber)

	assertTokenKind(t, hl, 6, "public", phpTokKeyword)
	assertTokenKind(t, hl, 6, "function", phpTokKeyword)
	assertTokenKind(t, hl, 6, "greet", phpTokFunction)
	assertTokenKind(t, hl, 6, "string", phpTokType)
	assertTokenKind(t, hl, 6, "$name", phpTokVariable)
	assertTokenKind(t, hl, 6, `\'`, phpTokEscape)
	assertTokenKind(t, hl, 6, "$raw", phpTokString) // シングルクォート内は展開されない

	assertTokenKind(t, hl, 7, "$msg", phpTokVariable)
	assertTokenKind(t, hl, 7, `"Hello, `, phpTokString)
	assertTokenKind(t, hl, 7, "{", phpTokEscape)
	assertTokenKind(t, hl, 7, "$name", phpTokVariable)
	assertTokenKind(t, hl, 7, `\n`, phpTokEscape)
	assertTokenKind(t, hl, 7, "$this", phpTokVariable)
	assertTokenKind(t, hl, 7, "->", phpTokOperator)
	assertTokenKind(t, hl, 7, "default", phpTokFunction) // キーワード名でもメソッド呼び出し
	assertTokenKind(t, hl, 7, "string", phpTokPlain)     // プロパティ名はキーワード扱いしない

	assertTokenKind(t, hl, 8, "42", phpTokNumber)
	assertTokenKind(t, hl, 8, "3.14", phpTokNumber)
	assertTokenKind(t, hl, 8, "0xFF", phpTokNumber)
	assertTokenKind(t, hl, 8, "0b1010", phpTokNumber)
	assertTokenKind(t, hl, 8, "0o755", phpTokNumber)
	assertTokenKind(t, hl, 8, "1_000", phpTokNumber)
	assertTokenKind(t, hl, 8, "1.5e-3", phpTokNumber)
	assertTokenKind(t, hl, 8, ".5", phpTokNumber)

	assertTokenKind(t, hl, 9, "__DIR__", phpTokConstant)
	assertTokenKind(t, hl, 9, "PDO", phpTokClass)
	assertTokenKind(t, hl, 9, "::", phpTokOperator)
	assertTokenKind(t, hl, 9, "FETCH_ASSOC", phpTokConstant)
	assertTokenKind(t, hl, 9, "Status", phpTokClass)
	assertTokenKind(t, hl, 9, "active", phpTokConstant)
	assertTokenKind(t, hl, 9, "class", phpTokKeyword)
	assertTokenKind(t, hl, 9, "true", phpTokType)
	assertTokenKind(t, hl, 9, "null", phpTokType)

	assertTokenKind(t, hl, 10, "var_dump", phpTokFunction)
	assertTokenKind(t, hl, 10, "array_map", phpTokFunction)
	assertTokenKind(t, hl, 10, "fn", phpTokKeyword)
	assertTokenKind(t, hl, 10, "$x", phpTokVariable)
	assertTokenKind(t, hl, 10, "=>", phpTokOperator)

	assertTokenKind(t, hl, 11, "/* 複数行コメント開始", phpTokComment)
	assertTokenKind(t, hl, 12, `2行目 $notVar "notStr" */`, phpTokComment)
	assertTokenKind(t, hl, 13, "return", phpTokKeyword)
}

func TestTokenizePHPHeredocNowdocAndTags(t *testing.T) {
	code := strings.Join([]string{
		`$a = <<<EOT`,
		`Hello $user\n`,
		`    EOT;`,
		`$b = <<<'NOW'`,
		`Literal $user\n`,
		`NOW;`,
		`?><div>html $raw</div><?= $out ?>`,
	}, "\n")

	hl := tokenizePHP(code)
	assertTokenKind(t, hl, 0, "<<<EOT", phpTokString)
	assertTokenKind(t, hl, 1, "Hello ", phpTokString)
	assertTokenKind(t, hl, 1, "$user", phpTokVariable)
	assertTokenKind(t, hl, 1, `\n`, phpTokEscape)
	assertTokenKind(t, hl, 2, "EOT", phpTokString)
	assertTokenKind(t, hl, 2, ";", phpTokPunctuation)

	assertTokenKind(t, hl, 3, "<<<'NOW'", phpTokString)
	assertTokenKind(t, hl, 4, `Literal $user\n`, phpTokString)
	assertTokenKind(t, hl, 5, "NOW", phpTokString)

	assertTokenKind(t, hl, 6, "?>", phpTokTag)
	assertTokenKind(t, hl, 6, "<div>html $raw</div>", phpTokPlain)
	assertTokenKind(t, hl, 6, "<?=", phpTokTag)
	assertTokenKind(t, hl, 6, "$out", phpTokVariable)
}

func TestTokenizePHPUnterminatedSafe(t *testing.T) {
	inputs := []string{
		`echo "unterminated $x`,
		`echo 'unterminated`,
		`/* unterminated comment`,
		"$a = <<<EOF\nhello $x",
		`echo "{$unclosed`,
		`<<<`,
	}
	for _, in := range inputs {
		hl := tokenizePHP(in)
		if len(hl.runes) == 0 {
			t.Fatalf("tokenizePHP(%q) returned empty", in)
		}
	}
}

func TestEditorViewSyntaxHighlightingInvariants(t *testing.T) {
	session := newTestSession(t)
	app := New(session, Options{})
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 32})

	// 空のときはプレースホルダーのまま（PHP トークン色を差し込まない）
	emptyView := app.renderEditorView()
	if strings.Contains(emptyView, phpTokenANSI(phpTokKeyword)) {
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
		kind phpTokenKind
	}{
		{"comment", phpTokComment},
		{"variable", phpTokVariable},
		{"number", phpTokNumber},
		{"keyword", phpTokKeyword},
		{"string", phpTokString},
		{"function", phpTokFunction},
	}
	for _, wt := range wantTokens {
		if !strings.Contains(hlView, phpTokenANSI(wt.kind)) {
			t.Fatalf("expected %s ANSI (%q) in highlighted editor view", wt.name, phpTokenANSI(wt.kind))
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
	if !strings.Contains(blurredHL, phpTokenANSI(phpTokKeyword)) || !strings.Contains(blurredHL, phpTokenANSI(phpTokVariable)) {
		t.Fatalf("expected syntax highlighting to remain visible when editor is blurred")
	}
	checkFrame("blurred")

	// クリアすると再びプレースホルダー表示へ戻ること
	app.handleCommand(":clear-code")
	if strings.Contains(app.renderEditorView(), phpTokenANSI(phpTokKeyword)) {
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
			if !strings.Contains(hl, phpTokenANSI(phpTokComment)) {
				t.Fatalf("expected comment color on scrolled multi-line comment, got:\n%q", hl)
			}
			if !strings.Contains(hl, phpTokenANSI(phpTokKeyword)+"echo") || !strings.Contains(hl, phpTokenANSI(phpTokVariable)+"$done") {
				t.Fatalf("expected keyword/variable colors on line after multi-line comment, got:\n%q", hl)
			}
		} else {
			// 折り返された継続行上の数値 12345 / 67890 が数値色になっていること
			if !strings.Contains(hl, phpTokenANSI(phpTokNumber)+"12345") {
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
