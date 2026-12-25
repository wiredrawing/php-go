package highlight

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func assertTokenKind(t *testing.T, hl Lines, lineIdx int, substr string, want TokenKind) {
	t.Helper()
	if lineIdx < 0 || lineIdx >= len(hl.Runes) {
		t.Fatalf("lineIdx %d out of range (len=%d)", lineIdx, len(hl.Runes))
	}
	lineStr := string(hl.Runes[lineIdx])
	byteIdx := strings.Index(lineStr, substr)
	if byteIdx < 0 {
		t.Fatalf("line %d (%q) does not contain %q", lineIdx, lineStr, substr)
	}
	runeStart := len([]rune(lineStr[:byteIdx]))
	runeLen := len([]rune(substr))
	for i := 0; i < runeLen; i++ {
		got := hl.Kinds[lineIdx][runeStart+i]
		if got != want {
			t.Fatalf("line %d %q rune[%d] (%q): got kind %d, want %d",
				lineIdx, substr, i, hl.Runes[lineIdx][runeStart+i], got, want)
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

	hl := Tokenize(code)
	if len(hl.Runes) != 16 {
		t.Fatalf("line count = %d, want 16", len(hl.Runes))
	}

	assertTokenKind(t, hl, 0, "<?php", TokTag)
	assertTokenKind(t, hl, 1, "// 行コメント: 日本語テスト", TokComment)
	assertTokenKind(t, hl, 2, "# シャープコメント", TokComment)
	assertTokenKind(t, hl, 3, "#[", TokPunctuation)
	assertTokenKind(t, hl, 3, "Route", TokClass)
	assertTokenKind(t, hl, 3, "'/users'", TokString)

	assertTokenKind(t, hl, 4, "class", TokKeyword)
	assertTokenKind(t, hl, 4, "User", TokClass)
	assertTokenKind(t, hl, 4, "extends", TokKeyword)
	assertTokenKind(t, hl, 4, "Model", TokClass)
	assertTokenKind(t, hl, 4, "implements", TokKeyword)
	assertTokenKind(t, hl, 4, "Stringable", TokClass)

	assertTokenKind(t, hl, 5, "const", TokKeyword)
	assertTokenKind(t, hl, 5, "MAX_AGE", TokConstant)
	assertTokenKind(t, hl, 5, "120", TokNumber)

	assertTokenKind(t, hl, 6, "public", TokKeyword)
	assertTokenKind(t, hl, 6, "function", TokKeyword)
	assertTokenKind(t, hl, 6, "greet", TokFunction)
	assertTokenKind(t, hl, 6, "string", TokType)
	assertTokenKind(t, hl, 6, "$name", TokVariable)
	assertTokenKind(t, hl, 6, `\'`, TokEscape)
	assertTokenKind(t, hl, 6, "$raw", TokString) // シングルクォート内は展開されない

	assertTokenKind(t, hl, 7, "$msg", TokVariable)
	assertTokenKind(t, hl, 7, `"Hello, `, TokString)
	assertTokenKind(t, hl, 7, "{", TokEscape)
	assertTokenKind(t, hl, 7, "$name", TokVariable)
	assertTokenKind(t, hl, 7, `\n`, TokEscape)
	assertTokenKind(t, hl, 7, "$this", TokVariable)
	assertTokenKind(t, hl, 7, "->", TokOperator)
	assertTokenKind(t, hl, 7, "default", TokFunction) // キーワード名でもメソッド呼び出し
	assertTokenKind(t, hl, 7, "string", TokPlain)     // プロパティ名はキーワード扱いしない

	assertTokenKind(t, hl, 8, "42", TokNumber)
	assertTokenKind(t, hl, 8, "3.14", TokNumber)
	assertTokenKind(t, hl, 8, "0xFF", TokNumber)
	assertTokenKind(t, hl, 8, "0b1010", TokNumber)
	assertTokenKind(t, hl, 8, "0o755", TokNumber)
	assertTokenKind(t, hl, 8, "1_000", TokNumber)
	assertTokenKind(t, hl, 8, "1.5e-3", TokNumber)
	assertTokenKind(t, hl, 8, ".5", TokNumber)

	assertTokenKind(t, hl, 9, "__DIR__", TokConstant)
	assertTokenKind(t, hl, 9, "PDO", TokClass)
	assertTokenKind(t, hl, 9, "::", TokOperator)
	assertTokenKind(t, hl, 9, "FETCH_ASSOC", TokConstant)
	assertTokenKind(t, hl, 9, "Status", TokClass)
	assertTokenKind(t, hl, 9, "active", TokConstant)
	assertTokenKind(t, hl, 9, "class", TokKeyword)
	assertTokenKind(t, hl, 9, "true", TokType)
	assertTokenKind(t, hl, 9, "null", TokType)

	assertTokenKind(t, hl, 10, "var_dump", TokFunction)
	assertTokenKind(t, hl, 10, "array_map", TokFunction)
	assertTokenKind(t, hl, 10, "fn", TokKeyword)
	assertTokenKind(t, hl, 10, "$x", TokVariable)
	assertTokenKind(t, hl, 10, "=>", TokOperator)

	assertTokenKind(t, hl, 11, "/* 複数行コメント開始", TokComment)
	assertTokenKind(t, hl, 12, `2行目 $notVar "notStr" */`, TokComment)
	assertTokenKind(t, hl, 13, "return", TokKeyword)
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

	hl := Tokenize(code)
	assertTokenKind(t, hl, 0, "<<<EOT", TokString)
	assertTokenKind(t, hl, 1, "Hello ", TokString)
	assertTokenKind(t, hl, 1, "$user", TokVariable)
	assertTokenKind(t, hl, 1, `\n`, TokEscape)
	assertTokenKind(t, hl, 2, "EOT", TokString)
	assertTokenKind(t, hl, 2, ";", TokPunctuation)

	assertTokenKind(t, hl, 3, "<<<'NOW'", TokString)
	assertTokenKind(t, hl, 4, `Literal $user\n`, TokString)
	assertTokenKind(t, hl, 5, "NOW", TokString)

	assertTokenKind(t, hl, 6, "?>", TokTag)
	assertTokenKind(t, hl, 6, "<div>html $raw</div>", TokPlain)
	assertTokenKind(t, hl, 6, "<?=", TokTag)
	assertTokenKind(t, hl, 6, "$out", TokVariable)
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
		hl := Tokenize(in)
		if len(hl.Runes) == 0 {
			t.Fatalf("Tokenize(%q) returned empty", in)
		}
	}
}

func TestByteSpansUTF8AndInvalidBytes(t *testing.T) {
	code := strings.Join([]string{
		`// 日本語コメント`,
		`echo "こんにちは {$名前}\n" . array_sum([1, 2]);`,
	}, "\n")

	spans := ByteSpans(code)
	if spans[TokPlain] != nil {
		t.Fatalf("TokPlain spans must be nil, got %v", spans[TokPlain])
	}

	assertContainsSpan := func(kind TokenKind, want string) {
		t.Helper()
		for _, p := range spans[kind] {
			if p[0] < 0 || p[1] > len(code) || p[0] >= p[1] {
				t.Fatalf("invalid byte span %v for len=%d", p, len(code))
			}
			if code[p[0]:p[1]] == want {
				return
			}
		}
		var got []string
		for _, p := range spans[kind] {
			got = append(got, code[p[0]:p[1]])
		}
		t.Fatalf("kind %d: expected span %q, got %q", kind, want, got)
	}

	assertContainsSpan(TokComment, "// 日本語コメント")
	assertContainsSpan(TokKeyword, "echo")
	assertContainsSpan(TokString, `"こんにちは `)
	assertContainsSpan(TokEscape, "{")
	assertContainsSpan(TokVariable, "$名前")
	assertContainsSpan(TokEscape, `}\n`) // 隣接する同一トークン種別（} と \n）は 1 スパンへ統合される
	assertContainsSpan(TokFunction, "array_sum")
	assertContainsSpan(TokNumber, "1")
	assertContainsSpan(TokNumber, "2")

	// 全スパンが互いに重複しないことを検証
	seen := make([]bool, len(code))
	for k := TokenKind(1); int(k) < NumTokenKinds; k++ {
		for _, p := range spans[k] {
			for i := p[0]; i < p[1]; i++ {
				if seen[i] {
					t.Fatalf("overlapping byte span at offset %d (kind=%d)", i, k)
				}
				seen[i] = true
			}
		}
	}

	// 不正な UTF-8 バイト列を含んでも len(bad) の範囲外にアクセスしないこと
	bad := "echo '\xff\xfe'; // \x80"
	badSpans := ByteSpans(bad)
	for k := TokenKind(1); int(k) < NumTokenKinds; k++ {
		for _, p := range badSpans[k] {
			if p[0] < 0 || p[1] > len(bad) || p[0] >= p[1] {
				t.Fatalf("invalid UTF-8 produced out-of-range span %v (len=%d)", p, len(bad))
			}
		}
	}
}

func TestRenderLinesMultiLineStateAndReset(t *testing.T) {
	code := strings.Join([]string{
		`<?php`,
		`/* ブロックコメント開始`,
		`   $notVar 2行目 */`,
		`echo $ok;`,
	}, "\n")

	lines := RenderLines(code)
	if len(lines) != 4 {
		t.Fatalf("len(lines) = %d, want 4", len(lines))
	}

	wantPlain := strings.Split(code, "\n")
	for i, got := range lines {
		if ansi.Strip(got) != wantPlain[i] {
			t.Fatalf("line %d plain = %q, want %q", i, ansi.Strip(got), wantPlain[i])
		}
		if !strings.HasSuffix(got, ANSIReset) {
			t.Fatalf("line %d should end with ANSIReset: %q", i, got)
		}
	}

	if !strings.Contains(lines[0], TokenANSI(TokTag)+"<?php") {
		t.Fatalf("line 0 missing tag color: %q", lines[0])
	}
	if !strings.Contains(lines[2], TokenANSI(TokComment)) || strings.Contains(lines[2], TokenANSI(TokVariable)) {
		t.Fatalf("line 2 should stay in multi-line comment color: %q", lines[2])
	}
	if !strings.Contains(lines[3], TokenANSI(TokKeyword)+"echo") || !strings.Contains(lines[3], TokenANSI(TokVariable)+"$ok") {
		t.Fatalf("line 3 missing keyword/variable colors: %q", lines[3])
	}

	if Render(code) != strings.Join(lines, "\n") {
		t.Fatal("Render(code) should equal strings.Join(RenderLines(code), \"\\n\")")
	}
}
