package complete

import (
	"testing"

	"phpgo/highlight"
	"phpgo/runner"
)

func findItem(items []Item, label string) (Item, bool) {
	for _, it := range items {
		if it.Label == label {
			return it, true
		}
	}
	return Item{}, false
}

func TestBuildWithContextAccumulatedREPLVariablesAndTypes(t *testing.T) {
	proj := runner.ProjectSymbols{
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
		},
	}

	extraCode := "<?php\nuse App\\Models\\User;\n$prevUser = User::first();\nfunction calcTax($v) { return $v; }\n"

	// 前ターンで定義した変数 $prevUser が補完されること
	code1 := `$pr`
	hl1 := highlight.Tokenize(code1)
	ctx1, items1 := BuildWithContext(code1, extraCode, hl1, 0, len([]rune(code1)), false, true, proj)
	if ctx1.Kind != CtxVariable {
		t.Fatalf("ctx1.Kind = %d, want CtxVariable", ctx1.Kind)
	}
	if it, ok := findItem(items1, "$prevUser"); !ok || it.Detail != "User" {
		t.Fatalf("expected $prevUser (User) from extraCode, got %+v (found=%v)", it, ok)
	}

	// 前ターンで代入された変数の型推論でインスタンスメンバ補完できること
	code2 := `$prevUser->`
	hl2 := highlight.Tokenize(code2)
	_, items2 := BuildWithContext(code2, extraCode, hl2, 0, len([]rune(code2)), false, true, proj)
	for _, want := range []string{"posts(", "fullName(", "email", "save()"} {
		if _, ok := findItem(items2, want); !ok {
			t.Fatalf("expected %q in $prevUser-> completions, got %+v", want, items2)
		}
	}

	// 前ターンで定義したローカル関数も補完されること
	code3 := `calc`
	hl3 := highlight.Tokenize(code3)
	_, items3 := BuildWithContext(code3, extraCode, hl3, 0, len([]rune(code3)), false, true, proj)
	if _, ok := findItem(items3, "calcTax()"); !ok {
		t.Fatalf("expected calcTax() from extraCode, got %+v", items3)
	}

	// 前ターンの use により短縮名 User が InsertText になること
	code4 := `Us`
	hl4 := highlight.Tokenize(code4)
	_, items4 := BuildWithContext(code4, extraCode, hl4, 0, len([]rune(code4)), false, true, proj)
	if it, ok := findItem(items4, "User"); !ok || it.InsertText != "User" {
		t.Fatalf("expected short name InsertText 'User', got %+v (found=%v)", it, ok)
	}
}

func TestGhostPredictionPrefixAndEdgeCases(t *testing.T) {
	// 前方一致する標準関数で残りサフィックスを返すこと
	code := `array_m`
	hl := highlight.Tokenize(code)
	ctx, items := Build(code, hl, 0, len([]rune(code)), false, false, runner.ProjectSymbols{})
	item, suffix, ok := GhostPrediction(ctx, items, hl.Runes[0], len(hl.Runes[0]))
	if !ok || item.InsertText != "array_map(" || suffix != "ap(" {
		t.Fatalf("GhostPrediction(array_m) = (%+v, %q, %v), want (array_map(, \"ap(\", true)", item, suffix, ok)
	}

	// カーソルが行末でないときはゴースト予測を出さないこと
	if _, _, ok := GhostPrediction(ctx, items, hl.Runes[0], len(hl.Runes[0])-1); ok {
		t.Fatal("expected no ghost prediction when cursor is not at end of line")
	}

	// 頭文字省略一致（am -> array_map）や FQCN（User -> App\Models\User）など、
	// InsertText が Prefix で始まらない候補は誤表示を避けるためゴースト予測を出さないこと
	if _, suffix, ok := GhostPrediction(
		Context{Kind: CtxClassName, Prefix: "User", ReplaceStart: 0, ReplaceEnd: 4},
		[]Item{{Label: "User", InsertText: `App\Models\User`, Kind: KindModel}},
		[]rune("User"),
		4,
	); ok {
		t.Fatalf("expected no ghost prediction for non-prefix FQCN InsertText, got %q", suffix)
	}

	// "->" 直後（Prefix 空）では最上位メソッドのゴースト予測を返すこと
	if item, suffix, ok := GhostPrediction(
		Context{Kind: CtxInstanceMember, Prefix: "", ReplaceStart: 7, ReplaceEnd: 7},
		[]Item{{Label: "save()", InsertText: "save()", Kind: KindMethod}},
		[]rune("$user->"),
		7,
	); !ok || item.InsertText != "save()" || suffix != "save()" {
		t.Fatalf("expected member ghost prediction 'save()', got (%+v, %q, %v)", item, suffix, ok)
	}
}

func TestBuildCLIMetaCommandAndTrimDuplicateParen(t *testing.T) {
	// 単一 ":" は自動では出ず、手動なら全コマンド候補を返すこと
	if _, items := BuildCLIMetaCommand(":", 1, false); len(items) != 0 {
		t.Fatalf("expected empty auto completions for bare ':', got %+v", items)
	}
	if ctx, items := BuildCLIMetaCommand(":", 1, true); ctx.Kind != CtxMetaCommand || len(items) < 5 {
		t.Fatalf("expected manual meta commands for ':', got ctx=%+v items=%+v", ctx, items)
	}

	// ":set ta" -> "target "
	ctx, items := BuildCLIMetaCommand(":set ta", 7, true)
	if ctx.Kind != CtxMetaCommand || ctx.ReplaceStart != 5 || ctx.ReplaceEnd != 7 {
		t.Fatalf("unexpected :set arg context: %+v", ctx)
	}
	if it, ok := findItem(items, "target"); !ok || it.InsertText != "target " {
		t.Fatalf("expected target candidate, got %+v", items)
	}

	// ":mode o" -> "once"
	_, modeItems := BuildCLIMetaCommand(":mode o", 7, true)
	if _, ok := findItem(modeItems, "once"); !ok {
		t.Fatalf("expected once in :mode completions, got %+v", modeItems)
	}

	// ":symbols r" -> "reload"
	_, symItems := BuildCLIMetaCommand(":symbols r", 10, true)
	if _, ok := findItem(symItems, "reload"); !ok {
		t.Fatalf("expected reload in :symbols completions, got %+v", symItems)
	}

	// TrimDuplicateParen
	if got := TrimDuplicateParen("array_map(", []rune("arr(1)"), 3); got != "array_map" {
		t.Fatalf("TrimDuplicateParen before '(' = %q, want %q", got, "array_map")
	}
	if got := TrimDuplicateParen("save()", []rune("$u->s()"), 5); got != "save" {
		t.Fatalf("TrimDuplicateParen '()' before '(' = %q, want %q", got, "save")
	}
	if got := TrimDuplicateParen("array_map(", []rune("arr"), 3); got != "array_map(" {
		t.Fatalf("TrimDuplicateParen at end = %q, want %q", got, "array_map(")
	}
}
