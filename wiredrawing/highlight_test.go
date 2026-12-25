package wiredrawing

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/hymkor/go-multiline-ny"
	"github.com/nyaosorg/go-readline-ny/keys"
	"github.com/nyaosorg/go-readline-ny/simplehistory"
	"github.com/nyaosorg/go-ttyadapter/auto"

	"phpgo/highlight"
)

func TestPHPReadlineHighlightsAndMetaCommands(t *testing.T) {
	rules := NewPHPReadlineHighlights()
	if len(rules) == 0 {
		t.Fatal("expected non-empty PHP readline highlight rules")
	}

	findRule := func(kind highlight.TokenKind) func(string) [][]int {
		wantSeq := highlight.TokenANSI(kind)
		for _, r := range rules {
			if r.Sequence == wantSeq {
				return func(s string) [][]int {
					return r.Pattern.FindAllStringIndex(s, -1)
				}
			}
		}
		t.Fatalf("rule for kind %d (%q) not found", kind, wantSeq)
		return nil
	}

	// PHP コードに対してトークン範囲を返すこと（spanPattern が先頭 "\n" を付けた場合も含む）
	src := `echo $user->name . array_sum([1, 2]);`
	for _, input := range []string{src, "\n" + src} {
		kwSpans := findRule(highlight.TokKeyword)(input)
		if len(kwSpans) != 1 || input[kwSpans[0][0]:kwSpans[0][1]] != "echo" {
			t.Fatalf("input=%q: keyword spans = %v", input, kwSpans)
		}
		varSpans := findRule(highlight.TokVariable)(input)
		if len(varSpans) != 1 || input[varSpans[0][0]:varSpans[0][1]] != "$user" {
			t.Fatalf("input=%q: variable spans = %v", input, varSpans)
		}
		fnSpans := findRule(highlight.TokFunction)(input)
		if len(fnSpans) != 1 || input[fnSpans[0][0]:fnSpans[0][1]] != "array_sum" {
			t.Fatalf("input=%q: function spans = %v", input, fnSpans)
		}
	}

	// :config / :set 等の 1 行メタコマンド（Windows パス含む）は PHP として着色しないこと
	for _, meta := range []string{
		`:config`,
		"\n:config",
		`:set project C:\Users\new\class`,
		"\n:set project C:\\Users\\new\\class",
	} {
		for _, r := range rules {
			if got := r.Pattern.FindAllStringIndex(meta, -1); len(got) != 0 {
				t.Fatalf("meta command %q should not be highlighted (seq=%q, got=%v)", meta, r.Sequence, got)
			}
		}
	}

	// 複数行にまたがる三項演算子 (: 始まりの 2 行目) は通常通り PHP として着色すること
	ternary := "$a = true ? 1\n: 2;"
	if got := findRule(highlight.TokType)(ternary); len(got) != 1 || ternary[got[0][0]:got[0][1]] != "true" {
		t.Fatalf("expected multi-line ternary to be highlighted as PHP, got %v", got)
	}
}

func TestMultilineEditorCLISyntaxHighlightingEndToEnd(t *testing.T) {
	// 複数行の PHP コード（コメント・変数・文字列補間・複数行ブロックコメント・キーワード・関数・数値）を入力し、
	// Ctrl+J で確定したときに、入力内容の取得と 256 色 ANSI ハイライト描画の両方が成立することを検証する。
	inputLines := []string{
		`// 日本語コメント`,
		`$msg = "Hello {$name}\n";`,
		`/* ブロック開始`,
		`   2行目 $ignored */`,
		`echo array_sum([1, 2]);`,
	}
	var keyin []string
	for i, line := range inputLines {
		if i > 0 {
			keyin = append(keyin, keys.Enter)
		}
		for _, r := range line {
			keyin = append(keyin, string(r))
		}
	}
	keyin = append(keyin, keys.CtrlJ)

	var out bytes.Buffer
	var testEd multiline.Editor
	testEd.SetTty(&auto.Pilot{Text: keyin, Width: 100, Height: 25})
	if err := configureMultilineEditor(&testEd, &out, simplehistory.New(), newCLICompleter()); err != nil {
		t.Fatalf("configureMultilineEditor failed: %v", err)
	}

	gotLines, err := testEd.Read(context.Background())
	if err != nil {
		t.Fatalf("testEd.Read failed: %v", err)
	}
	if strings.Join(gotLines, "\n") != strings.Join(inputLines, "\n") {
		t.Fatalf("got lines:\n%q\nwant:\n%q", strings.Join(gotLines, "\n"), strings.Join(inputLines, "\n"))
	}

	rendered := out.String()
	wantANSI := []struct {
		name string
		kind highlight.TokenKind
	}{
		{"comment", highlight.TokComment},
		{"variable", highlight.TokVariable},
		{"string", highlight.TokString},
		{"escape", highlight.TokEscape},
		{"keyword", highlight.TokKeyword},
		{"function", highlight.TokFunction},
		{"number", highlight.TokNumber},
		{"operator", highlight.TokOperator},
		{"punctuation", highlight.TokPunctuation},
	}
	for _, w := range wantANSI {
		if !strings.Contains(rendered, highlight.TokenANSI(w.kind)) {
			t.Fatalf("expected %s ANSI (%q) in rendered CLI output", w.name, highlight.TokenANSI(w.kind))
		}
	}

	// 複数行ブロックコメントの 2 行目にある $ignored が変数色ではなくコメント色で描画されること
	if strings.Contains(rendered, highlight.TokenANSI(highlight.TokVariable)+"$ignored") {
		t.Fatalf("$ignored inside multi-line comment must not be colored as variable")
	}
	if !strings.Contains(rendered, highlight.TokenANSI(highlight.TokKeyword)+"echo") {
		t.Fatalf("expected keyword color before echo")
	}
	if !strings.Contains(rendered, highlight.TokenANSI(highlight.TokFunction)+"array_sum") {
		t.Fatalf("expected function color before array_sum")
	}
}

func TestMultilineEditorSubmitKeyBindingsPreserved(t *testing.T) {
	cases := []struct {
		name      string
		keys      []string
		wantLines []string
	}{
		{
			name:      "ctrl_x_mid_multiline",
			keys:      []string{"$", "a", "=", "1", ";", keys.Enter, "e", "c", "h", "o", " ", "$", "a", ";", keys.Up, keys.Left, keys.Left, keys.CtrlX},
			wantLines: []string{"$a=1;", "echo $a;"},
		},
		{
			name:      "ctrl_x_kitty",
			keys:      []string{"e", "c", "h", "o", " ", "4", ";", "\x1b[120;5u"},
			wantLines: []string{"echo 4;"},
		},
		{
			name:      "ctrl_enter_kitty",
			keys:      []string{"e", "c", "h", "o", " ", "1", ";", "\x1b[13;5u"},
			wantLines: []string{"echo 1;"},
		},
		{
			name:      "ctrl_enter_modifyOtherKeys",
			keys:      []string{"e", "c", "h", "o", " ", "2", ";", "\x1b[27;5;13~"},
			wantLines: []string{"echo 2;"},
		},
		{
			name:      "alt_enter",
			keys:      []string{"e", "c", "h", "o", " ", "3", ";", keys.Escape + "\r"},
			wantLines: []string{"echo 3;"},
		},
		{
			name:      "colon_command_enter",
			keys:      []string{":", "c", "o", "n", "f", "i", "g", keys.Enter},
			wantLines: []string{":config"},
		},
		{
			name:      "double_empty_line_submit",
			keys:      []string{"$", "a", "=", "1", ";", keys.Enter, keys.Enter, keys.Enter},
			wantLines: []string{"$a=1;", "", ""},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			var testEd multiline.Editor
			testEd.SetTty(&auto.Pilot{Text: tc.keys, Width: 80, Height: 24})
			if err := configureMultilineEditor(&testEd, &out, simplehistory.New(), newCLICompleter()); err != nil {
				t.Fatalf("configureMultilineEditor failed: %v", err)
			}
			got, err := testEd.Read(context.Background())
			if err != nil {
				t.Fatalf("Read failed: %v", err)
			}
			if strings.Join(got, "\n") != strings.Join(tc.wantLines, "\n") {
				t.Fatalf("got %q, want %q", got, tc.wantLines)
			}
		})
	}
}
