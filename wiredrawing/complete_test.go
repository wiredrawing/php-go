package wiredrawing

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/hymkor/go-multiline-ny"
	"github.com/mattn/go-runewidth"
	"github.com/nyaosorg/go-readline-ny/keys"
	"github.com/nyaosorg/go-readline-ny/simplehistory"
	"github.com/nyaosorg/go-ttyadapter/auto"

	"phpgo/complete"
	"phpgo/runner"
)

func testLaravelProjectSymbols() runner.ProjectSymbols {
	return runner.ProjectSymbols{
		IsLaravel: true,
		Classes: []runner.SymbolClass{
			{
				Name:          "User",
				FQCN:          `App\Models\User`,
				Category:      "model",
				Extends:       "Model",
				Methods:       []string{"posts", "fullName"},
				StaticMethods: []string{"findByEmail"},
				Properties:    []string{"email", "name"},
				Constants:     []string{"STATUS_ACTIVE"},
			},
			{
				Name:     "UserController",
				FQCN:     `App\Http\Controllers\UserController`,
				Category: "controller",
				Extends:  "Controller",
				Methods:  []string{"index", "store"},
			},
			{
				Name:     "StoreUserRequest",
				FQCN:     `App\Http\Requests\StoreUserRequest`,
				Category: "request",
				Extends:  "FormRequest",
				Methods:  []string{"authorize", "rules"},
			},
		},
	}
}

func runCLITestSession(t *testing.T, keyin []string, prov CompletionProvider) ([]string, string) {
	t.Helper()
	comp := newCLICompleter()
	comp.setProvider(prov)
	comp.refreshTurnSnapshot()

	var out bytes.Buffer
	var testEd multiline.Editor
	testEd.SetTty(&auto.Pilot{Text: keyin, Width: 100, Height: 25})
	if err := configureMultilineEditor(&testEd, &out, simplehistory.New(), comp); err != nil {
		t.Fatalf("configureMultilineEditor failed: %v", err)
	}
	lines, err := testEd.Read(context.Background())
	if err != nil {
		t.Fatalf("testEd.Read failed: %v", err)
	}
	return lines, out.String()
}

func keysOf(s string) []string {
	var res []string
	for _, r := range s {
		res = append(res, string(r))
	}
	return res
}

func TestCLIGhostTextRenderAndAcceptWithRightArrow(t *testing.T) {
	// "array_m" 入力時に薄字ゴースト予測 "ap(" が描画され、→ キーで "array_map(" が確定すること
	keyin := keysOf("array_m")
	keyin = append(keyin, keys.Right)
	keyin = append(keyin, keysOf("fn($x) => $x, [1]);")...)
	keyin = append(keyin, keys.CtrlJ)

	lines, rendered := runCLITestSession(t, keyin, CompletionProvider{})
	want := "array_map(fn($x) => $x, [1]);"
	if strings.Join(lines, "\n") != want {
		t.Fatalf("lines = %q, want %q", lines, want)
	}
	if !strings.Contains(rendered, cliGhostColorANSI+"ap(") {
		t.Fatalf("expected ghost text %q in rendered output", cliGhostColorANSI+"ap(")
	}
}

func TestCLIGhostTextClearedOnNewLineAndSubmit(t *testing.T) {
	// ゴースト予測が表示された状態で Enter（改行）や Ctrl+J（確定）したときに
	// 行末消去（\x1b[0K）が送られ、薄字テキストが画面に残らないこと
	keyin := keysOf("array_m")
	keyin = append(keyin, keys.Enter)
	keyin = append(keyin, keysOf("$a = 1;")...)
	keyin = append(keyin, keys.CtrlJ)

	lines, rendered := runCLITestSession(t, keyin, CompletionProvider{})
	if strings.Join(lines, "\n") != "array_m\n$a = 1;" {
		t.Fatalf("lines = %q, want [\"array_m\", \"$a = 1;\"]", lines)
	}
	ghostIdx := strings.LastIndex(rendered, cliGhostColorANSI+"ap(")
	if ghostIdx < 0 {
		t.Fatal("expected ghost text before Enter")
	}
	if !strings.Contains(rendered[ghostIdx:], "\x1b[0K") {
		t.Fatal("expected ESC[0K erase sequence after ghost text on NewLine/Submit")
	}
}

func TestCLITabIndentAndUniqueCompletion(t *testing.T) {
	// 行頭の Tab は 4 スペースのインデントになり、その後の "var_du" + Tab は唯一候補 "var_dump(" を即確定すること
	keyin := []string{keys.CtrlI}
	keyin = append(keyin, keysOf("var_du")...)
	keyin = append(keyin, keys.CtrlI)
	keyin = append(keyin, keysOf("$x);")...)
	keyin = append(keyin, keys.CtrlJ)

	lines, _ := runCLITestSession(t, keyin, CompletionProvider{})
	want := "    var_dump($x);"
	if strings.Join(lines, "\n") != want {
		t.Fatalf("lines = %q, want %q", lines, want)
	}
}

func TestCLIInteractiveCompletionMenuSelectionCancelAndLiveNarrowing(t *testing.T) {
	proj := testLaravelProjectSymbols()
	prov := CompletionProvider{
		IsLaravel:      func() bool { return true },
		ProjectSymbols: func() runner.ProjectSymbols { return proj },
	}

	t.Run("select_second_candidate_with_down_and_enter", func(t *testing.T) {
		// "User" + Tab → 候補メニュー展開 → Down で 2 番目の UserController 選択 → Enter 確定
		keyin := keysOf("User")
		keyin = append(keyin, keys.CtrlI, keys.Down, keys.Enter, keys.CtrlJ)

		lines, rendered := runCLITestSession(t, keyin, prov)
		want := `App\Http\Controllers\UserController`
		if strings.Join(lines, "\n") != want {
			t.Fatalf("lines = %q, want %q", lines, want)
		}
		if !strings.Contains(rendered, "候補 (") || !strings.Contains(rendered, "Laravel") {
			t.Fatalf("expected interactive completion menu header in output")
		}
		if !strings.Contains(rendered, "\x1b[2K") {
			t.Fatalf("expected menu cleanup erase sequence ESC[2K in output")
		}
	})

	t.Run("cancel_menu_with_esc_keeps_input", func(t *testing.T) {
		keyin := keysOf("array_")
		keyin = append(keyin, keys.CtrlI, keys.Escape, keys.CtrlJ)

		lines, _ := runCLITestSession(t, keyin, prov)
		if strings.Join(lines, "\n") != "array_" {
			t.Fatalf("lines = %q, want %q", lines, "array_")
		}
	})

	t.Run("live_narrowing_inside_menu", func(t *testing.T) {
		// "array_" + Tab でメニューを開いたまま "s", "u" と続けて打ち込み、Enter で array_sum( を確定
		keyin := keysOf("array_")
		keyin = append(keyin, keys.CtrlI, "s", "u", keys.Enter)
		keyin = append(keyin, keysOf("[1,2]);")...)
		keyin = append(keyin, keys.CtrlJ)

		lines, _ := runCLITestSession(t, keyin, prov)
		want := "array_sum([1,2]);"
		if strings.Join(lines, "\n") != want {
			t.Fatalf("lines = %q, want %q", lines, want)
		}
	})

	t.Run("ctrl_space_manual_on_empty_line", func(t *testing.T) {
		keyin := []string{"\x00", keys.Escape}
		keyin = append(keyin, keysOf("echo 1;")...)
		keyin = append(keyin, keys.CtrlJ)

		lines, rendered := runCLITestSession(t, keyin, prov)
		if strings.Join(lines, "\n") != "echo 1;" {
			t.Fatalf("lines = %q, want %q", lines, "echo 1;")
		}
		if !strings.Contains(rendered, "候補 (") {
			t.Fatal("expected Ctrl+Space to open completion menu on empty line")
		}
	})

	t.Run("accumulated_repl_code_and_member_completion", func(t *testing.T) {
		replProv := CompletionProvider{
			IsLaravel:       func() bool { return true },
			ProjectSymbols:  func() runner.ProjectSymbols { return proj },
			AccumulatedCode: func() string { return "<?php\n$prevUser = App\\Models\\User::first();\n" },
		}
		// "$prev" + Tab で蓄積済み変数 "$prevUser" を確定し、さらに "->pos" + Tab で "posts(" を確定
		keyin := keysOf("$prev")
		keyin = append(keyin, keys.CtrlI)
		keyin = append(keyin, keysOf("->pos")...)
		keyin = append(keyin, keys.CtrlI)
		keyin = append(keyin, keysOf(");")...)
		keyin = append(keyin, keys.CtrlJ)

		lines, _ := runCLITestSession(t, keyin, replProv)
		want := "$prevUser->posts();"
		if strings.Join(lines, "\n") != want {
			t.Fatalf("lines = %q, want %q", lines, want)
		}
	})

	t.Run("ctrl_x_inside_menu_closes_and_submits", func(t *testing.T) {
		keyin := keysOf("echo 1;\narray_")
		keyin = append(keyin, keys.CtrlI, keys.CtrlX)
		// keysOf は "\n" をそのまま送ってしまうため Enter に変換
		var seq []string
		for _, k := range keyin {
			if k == "\n" {
				seq = append(seq, keys.Enter)
			} else {
				seq = append(seq, k)
			}
		}

		lines, rendered := runCLITestSession(t, seq, prov)
		if strings.Join(lines, "\n") != "echo 1;\narray_" {
			t.Fatalf("lines = %q, want %q", lines, "echo 1;\narray_")
		}
		if !strings.Contains(rendered, "\x1b[2K") {
			t.Fatal("expected completion menu to be erased before Ctrl+X submit")
		}
	})

	t.Run("meta_command_tab_completion", func(t *testing.T) {
		keyin := keysOf(":sy")
		keyin = append(keyin, keys.CtrlI, keys.Enter)

		lines, _ := runCLITestSession(t, keyin, prov)
		if strings.Join(lines, "\n") != ":symbols" {
			t.Fatalf("lines = %q, want %q", lines, ":symbols")
		}
	})
}

func TestCLIMenuRowWidthNeverOverflows(t *testing.T) {
	items := []complete.Item{
		{
			Label:      "StoreUserProfileSettingsFormRequest",
			InsertText: `App\Http\Requests\Admin\StoreUserProfileSettingsFormRequest`,
			Detail:     `App\Http\Requests\Admin\StoreUserProfileSettingsFormRequest`,
			Kind:       complete.KindRequest,
		},
		{
			Label:      "日本語メソッド名テスト()",
			InsertText: "日本語メソッド名テスト(",
			Detail:     "日本語の詳細説明テキストがとても長い場合の省略確認",
			Kind:       complete.KindMethod,
		},
	}

	for _, maxW := range []int{24, 40, 60, 76} {
		hdr := formatCLIMenuHeader(1, 20, true, maxW)
		if w := runewidth.StringWidth(ansi.Strip(hdr)); w > maxW {
			t.Fatalf("header width %d > maxW %d: %q", w, maxW, ansi.Strip(hdr))
		}
		for _, it := range items {
			for _, sel := range []bool{false, true} {
				row := formatCLIMenuRow(it, 20, maxW, sel)
				if w := runewidth.StringWidth(ansi.Strip(row)); w > maxW {
					t.Fatalf("row width %d > maxW %d (sel=%v): %q", w, maxW, sel, ansi.Strip(row))
				}
			}
		}
	}
}
