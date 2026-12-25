package highlight

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// ANSIReset は端末の文字装飾を初期状態に戻す ANSI SGR シーケンス。
const ANSIReset = "\x1b[0m"

// TokenKind は PHP ソースのシンタックスハイライト用トークン種別。
type TokenKind uint8

const (
	TokPlain TokenKind = iota
	TokTag
	TokKeyword
	TokType
	TokVariable
	TokString
	TokEscape
	TokNumber
	TokComment
	TokFunction
	TokClass
	TokConstant
	TokOperator
	TokPunctuation

	// NumTokenKinds は定義済みトークン種別の総数。
	NumTokenKinds = int(TokPunctuation) + 1
)

// 256色 ANSI 前景色テーブル（ダーク背景・既存 TUI パレットと調和する配色）。
var tokenANSITable = [NumTokenKinds]string{
	TokPlain:       "",
	TokTag:         "\x1b[38;5;203m", // コーラルレッド (<?php, <?= , ?>)
	TokKeyword:     "\x1b[38;5;176m", // パープル (function, class, if, return 等)
	TokType:        "\x1b[38;5;75m",  // スカイブルー (true, false, null, int, string 等)
	TokVariable:    "\x1b[38;5;117m", // ライトブルー ($var, $this 等)
	TokString:      "\x1b[38;5;114m", // グリーン ('...', "...", heredoc 等)
	TokEscape:      "\x1b[38;5;215m", // アンバー (\n, \", 補間ブレース等)
	TokNumber:      "\x1b[38;5;209m", // オレンジ (数値リテラル)
	TokComment:     "\x1b[38;5;244m", // グレー (//, #, /* */)
	TokFunction:    "\x1b[38;5;221m", // イエロー (関数・メソッド名)
	TokClass:       "\x1b[38;5;80m",  // ティール (クラス・型名)
	TokConstant:    "\x1b[38;5;81m",  // シアンブルー (__DIR__, PHP_EOL 等)
	TokOperator:    "\x1b[38;5;252m", // ブライトホワイト (=>, ->, ===, = 等)
	TokPunctuation: "\x1b[38;5;246m", // シルバー (括弧, ;, , 等)
}

// TokenANSI はトークン種別に対応する ANSI SGR シーケンスを返す。
func TokenANSI(k TokenKind) string {
	if int(k) < len(tokenANSITable) {
		return tokenANSITable[k]
	}
	return ""
}

// Keywords は PHP の予約語・キーワード一覧（小文字）。
var Keywords = map[string]struct{}{
	"abstract":     {},
	"and":          {},
	"as":           {},
	"break":        {},
	"case":         {},
	"catch":        {},
	"class":        {},
	"clone":        {},
	"const":        {},
	"continue":     {},
	"declare":      {},
	"default":      {},
	"die":          {},
	"do":           {},
	"echo":         {},
	"else":         {},
	"elseif":       {},
	"empty":        {},
	"enddeclare":   {},
	"endfor":       {},
	"endforeach":   {},
	"endif":        {},
	"endswitch":    {},
	"endwhile":     {},
	"enum":         {},
	"eval":         {},
	"exit":         {},
	"extends":      {},
	"final":        {},
	"finally":      {},
	"fn":           {},
	"for":          {},
	"foreach":      {},
	"from":         {},
	"function":     {},
	"global":       {},
	"goto":         {},
	"if":           {},
	"implements":   {},
	"include":      {},
	"include_once": {},
	"instanceof":   {},
	"insteadof":    {},
	"interface":    {},
	"isset":        {},
	"list":         {},
	"match":        {},
	"namespace":    {},
	"new":          {},
	"or":           {},
	"print":        {},
	"private":      {},
	"protected":    {},
	"public":       {},
	"readonly":     {},
	"require":      {},
	"require_once": {},
	"return":       {},
	"static":       {},
	"switch":       {},
	"throw":        {},
	"trait":        {},
	"try":          {},
	"unset":        {},
	"use":          {},
	"var":          {},
	"while":        {},
	"xor":          {},
	"yield":        {},
}

// TypesAndLiterals は PHP の組み込み型・真偽値・null 等の一覧（小文字）。
var TypesAndLiterals = map[string]struct{}{
	"array":    {},
	"bool":     {},
	"boolean":  {},
	"callable": {},
	"double":   {},
	"false":    {},
	"float":    {},
	"int":      {},
	"integer":  {},
	"iterable": {},
	"mixed":    {},
	"never":    {},
	"null":     {},
	"object":   {},
	"parent":   {},
	"self":     {},
	"string":   {},
	"true":     {},
	"void":     {},
}

// MagicConstants は PHP のマジック定数一覧（小文字）。
var MagicConstants = map[string]struct{}{
	"__class__":     {},
	"__dir__":       {},
	"__file__":      {},
	"__function__":  {},
	"__line__":      {},
	"__method__":    {},
	"__namespace__": {},
	"__trait__":     {},
}

// Lines は論理行ごとのルーン列と各ルーンのトークン種別を保持する。
type Lines struct {
	Runes [][]rune
	Kinds [][]TokenKind
}

// Tokenize は PHP ソース全体を行単位のルーン列・トークン種別列へ分解する。
// REPL / once モードでは <?php なしで入力されるため既定で PHP コードモードから開始し、
// ?> 以降は次の <?php / <?= までプレーンテキストとして扱う。
func Tokenize(code string) Lines {
	allRunes := []rune(code)
	allKinds := make([]TokenKind, len(allRunes))

	l := phpLexer{
		r: allRunes,
		k: allKinds,
	}
	l.lexAll()

	// 改行 '\n' で論理行ごとに分割（allRunes / allKinds のサブスライスを再利用）
	lineCount := 1
	for _, ch := range allRunes {
		if ch == '\n' {
			lineCount++
		}
	}
	res := Lines{
		Runes: make([][]rune, 0, lineCount),
		Kinds: make([][]TokenKind, 0, lineCount),
	}
	start := 0
	for i, ch := range allRunes {
		if ch == '\n' {
			res.Runes = append(res.Runes, allRunes[start:i])
			res.Kinds = append(res.Kinds, allKinds[start:i])
			start = i + 1
		}
	}
	res.Runes = append(res.Runes, allRunes[start:])
	res.Kinds = append(res.Kinds, allKinds[start:])
	return res
}

// ByteSpans は PHP ソース全体を字句解析し、各トークン種別ごとの UTF-8 バイト範囲
// ([startByte, endByte]) を返す。TokPlain は常に nil を返す。
func ByteSpans(code string) [NumTokenKinds][][]int {
	var spans [NumTokenKinds][][]int
	if len(code) == 0 {
		return spans
	}

	allRunes, offsets := decodeRunesWithOffsets(code)
	allKinds := make([]TokenKind, len(allRunes))

	l := phpLexer{
		r: allRunes,
		k: allKinds,
	}
	l.lexAll()

	n := len(allRunes)
	for i := 0; i < n; {
		kind := allKinds[i]
		startIdx := i
		for i < n && allKinds[i] == kind {
			i++
		}
		if kind != TokPlain && int(kind) < NumTokenKinds {
			spans[kind] = append(spans[kind], []int{offsets[startIdx], offsets[i]})
		}
	}
	return spans
}

// RenderLines は PHP ソース全体を字句解析し、複数行コメントや Heredoc をまたぐ状態を
// 保ったまま各論理行を ANSI 色付き文字列のスライスとして返す。
// 各行末で色が開いている場合は ANSIReset で閉じる。
func RenderLines(code string) []string {
	hl := Tokenize(code)
	out := make([]string, len(hl.Runes))
	for i := range hl.Runes {
		out[i] = renderLine(hl.Runes[i], hl.Kinds[i])
	}
	return out
}

// Render は PHP ソース全体を ANSI 色付き文字列として返す。
func Render(code string) string {
	return strings.Join(RenderLines(code), "\n")
}

func renderLine(lineRunes []rune, lineKinds []TokenKind) string {
	if len(lineRunes) == 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(len(lineRunes) * 2)
	activeColor := ""
	for i, r := range lineRunes {
		want := TokenANSI(lineKinds[i])
		if want != activeColor {
			if want == "" {
				b.WriteString(ANSIReset)
			} else {
				b.WriteString(want)
			}
			activeColor = want
		}
		b.WriteRune(r)
	}
	if activeColor != "" {
		b.WriteString(ANSIReset)
	}
	return b.String()
}

// decodeRunesWithOffsets は文字列をルーン列と各ルーンの開始バイト位置へ分解する。
// offsets の長さは len(runes)+1 となり、末尾には len(code) が格納される。
// 不正な UTF-8 バイト列が含まれてもバイト範囲は必ず [0, len(code)] に収まる。
func decodeRunesWithOffsets(code string) ([]rune, []int) {
	runes := make([]rune, 0, len(code))
	offsets := make([]int, 0, len(code)+1)
	for i := 0; i < len(code); {
		r, sz := utf8.DecodeRuneInString(code[i:])
		runes = append(runes, r)
		offsets = append(offsets, i)
		i += sz
	}
	offsets = append(offsets, len(code))
	return runes, offsets
}

type phpExpectIdent uint8

const (
	expectNone phpExpectIdent = iota
	expectFuncName
	expectClassName
	expectConstName
	expectMemberName
	expectStaticMember
)

type phpLexer struct {
	r      []rune
	k      []TokenKind
	pos    int
	inHTML bool
	expect phpExpectIdent
}

func (l *phpLexer) fill(start, end int, kind TokenKind) {
	if start < 0 {
		start = 0
	}
	if end > len(l.k) {
		end = len(l.k)
	}
	for i := start; i < end; i++ {
		l.k[i] = kind
	}
}

func (l *phpLexer) lexAll() {
	n := len(l.r)
	for l.pos < n {
		if l.inHTML {
			l.lexHTML()
			continue
		}
		l.lexCodeToken()
	}
}

func (l *phpLexer) lexHTML() {
	n := len(l.r)
	for l.pos < n {
		if l.r[l.pos] == '<' && l.pos+1 < n && l.r[l.pos+1] == '?' {
			if tagLen := l.matchOpenTag(l.pos); tagLen > 0 {
				l.fill(l.pos, l.pos+tagLen, TokTag)
				l.pos += tagLen
				l.inHTML = false
				l.expect = expectNone
				return
			}
		}
		l.pos++
	}
}

func (l *phpLexer) matchOpenTag(i int) int {
	n := len(l.r)
	if i+1 >= n || l.r[i] != '<' || l.r[i+1] != '?' {
		return 0
	}
	if i+2 < n && l.r[i+2] == '=' {
		return 3
	}
	if i+5 <= n &&
		(l.r[i+2] == 'p' || l.r[i+2] == 'P') &&
		(l.r[i+3] == 'h' || l.r[i+3] == 'H') &&
		(l.r[i+4] == 'p' || l.r[i+4] == 'P') {
		if i+5 == n || unicode.IsSpace(l.r[i+5]) {
			return 5
		}
	}
	return 0
}

func (l *phpLexer) lexCodeToken() {
	n := len(l.r)
	if l.pos >= n {
		return
	}
	ch := l.r[l.pos]

	// 空白
	if unicode.IsSpace(ch) {
		l.pos++
		return
	}

	// PHP 開始タグ (<?php, <?=)
	if ch == '<' && l.pos+1 < n && l.r[l.pos+1] == '?' {
		if tagLen := l.matchOpenTag(l.pos); tagLen > 0 {
			l.fill(l.pos, l.pos+tagLen, TokTag)
			l.pos += tagLen
			l.expect = expectNone
			return
		}
	}

	// PHP 終了タグ (?>)
	if ch == '?' && l.pos+1 < n && l.r[l.pos+1] == '>' {
		l.fill(l.pos, l.pos+2, TokTag)
		l.pos += 2
		l.inHTML = true
		l.expect = expectNone
		return
	}

	// 行コメント // ...
	if ch == '/' && l.pos+1 < n && l.r[l.pos+1] == '/' {
		start := l.pos
		l.pos += 2
		for l.pos < n && l.r[l.pos] != '\n' {
			l.pos++
		}
		l.fill(start, l.pos, TokComment)
		return
	}

	// ブロックコメント /* ... */
	if ch == '/' && l.pos+1 < n && l.r[l.pos+1] == '*' {
		start := l.pos
		l.pos += 2
		for l.pos < n {
			if l.r[l.pos] == '*' && l.pos+1 < n && l.r[l.pos+1] == '/' {
				l.pos += 2
				break
			}
			l.pos++
		}
		l.fill(start, l.pos, TokComment)
		return
	}

	// PHP 8 アトリビュート #[...] または # 行コメント
	if ch == '#' {
		if l.pos+1 < n && l.r[l.pos+1] == '[' {
			l.fill(l.pos, l.pos+2, TokPunctuation)
			l.pos += 2
			l.expect = expectClassName
			return
		}
		start := l.pos
		l.pos++
		for l.pos < n && l.r[l.pos] != '\n' {
			l.pos++
		}
		l.fill(start, l.pos, TokComment)
		return
	}

	// Heredoc / Nowdoc (<<<EOT, <<<'EOT', <<<"EOT")
	if ch == '<' && l.pos+2 < n && l.r[l.pos+1] == '<' && l.r[l.pos+2] == '<' {
		if l.tryLexHeredoc() {
			l.expect = expectNone
			return
		}
	}

	// シングルクォート文字列
	if ch == '\'' {
		l.lexSingleString()
		l.expect = expectNone
		return
	}

	// ダブルクォート文字列 / バッククォート実行演算子
	if ch == '"' || ch == '`' {
		l.lexInterpolatedString(ch)
		l.expect = expectNone
		return
	}

	// 変数 ($foo, $$foo)
	if ch == '$' {
		start := l.pos
		j := l.pos + 1
		for j < n && l.r[j] == '$' {
			j++
		}
		if j < n && IsIdentStart(l.r[j]) {
			j++
			for j < n && IsIdentPart(l.r[j]) {
				j++
			}
			l.fill(start, j, TokVariable)
			l.pos = j
			l.expect = expectNone
			return
		}
		l.fill(start, start+1, TokOperator)
		l.pos++
		l.expect = expectNone
		return
	}

	// 数値リテラル（先頭ドット小数 .5 を含む）
	if isASCIIDigit(ch) || (ch == '.' && l.pos+1 < n && isASCIIDigit(l.r[l.pos+1])) {
		l.lexNumber()
		l.expect = expectNone
		return
	}

	// 識別子・キーワード・型・関数名・クラス名・定数名
	if IsIdentStart(ch) {
		l.lexIdentifier()
		return
	}

	// 複数文字演算子（メンバアクセス演算子 -> / ?-> / :: を含む）
	if opLen, nextExpect := l.matchOperator(l.pos); opLen > 0 {
		if l.expect == expectFuncName && opLen == 1 && ch == '&' {
			// function &ref() の参照記号では expectFuncName を維持
			l.fill(l.pos, l.pos+1, TokOperator)
			l.pos++
			return
		}
		l.fill(l.pos, l.pos+opLen, TokOperator)
		l.pos += opLen
		l.expect = nextExpect
		return
	}

	// 名前空間区切り '\' は expectClassName を維持
	if ch == '\\' {
		l.fill(l.pos, l.pos+1, TokPunctuation)
		l.pos++
		return
	}

	// その他の区切り・括弧類
	if isPHPPunctuation(ch) {
		l.fill(l.pos, l.pos+1, TokPunctuation)
		l.pos++
		if l.expect == expectClassName && ch == ',' {
			// implements A, B や use A, B のカンマ後はクラス名期待を継続
			return
		}
		l.expect = expectNone
		return
	}

	// フォールバック
	l.pos++
	l.expect = expectNone
}

func (l *phpLexer) lexSingleString() {
	n := len(l.r)
	start := l.pos
	l.pos++ // 開始の '
	for l.pos < n {
		ch := l.r[l.pos]
		if ch == '\\' && l.pos+1 < n && (l.r[l.pos+1] == '\\' || l.r[l.pos+1] == '\'') {
			l.fill(start, l.pos, TokString)
			l.fill(l.pos, l.pos+2, TokEscape)
			l.pos += 2
			start = l.pos
			continue
		}
		l.pos++
		if ch == '\'' {
			break
		}
	}
	l.fill(start, l.pos, TokString)
}

func (l *phpLexer) lexInterpolatedString(quote rune) {
	n := len(l.r)
	l.fill(l.pos, l.pos+1, TokString)
	l.pos++ // 開始クォート

	for l.pos < n {
		ch := l.r[l.pos]
		if ch == quote {
			l.fill(l.pos, l.pos+1, TokString)
			l.pos++
			return
		}
		if ch == '\\' && l.pos+1 < n {
			escLen := l.matchDoubleEscape(l.pos)
			l.fill(l.pos, l.pos+escLen, TokEscape)
			l.pos += escLen
			continue
		}
		// 複合式補間 {$expr} / ${expr}
		if (ch == '{' && l.pos+1 < n && l.r[l.pos+1] == '$') ||
			(ch == '$' && l.pos+1 < n && l.r[l.pos+1] == '{') {
			l.lexBraceInterpolation()
			continue
		}
		// 単純変数補間 $var
		if ch == '$' && l.pos+1 < n && IsIdentStart(l.r[l.pos+1]) {
			l.lexSimpleInterpolation()
			continue
		}
		l.fill(l.pos, l.pos+1, TokString)
		l.pos++
	}
}

func (l *phpLexer) matchDoubleEscape(i int) int {
	n := len(l.r)
	if i+1 >= n {
		return 1
	}
	next := l.r[i+1]
	switch next {
	case 'x':
		j := i + 2
		for j < n && j < i+4 && isHexDigit(l.r[j]) {
			j++
		}
		return j - i
	case 'u':
		if i+2 < n && l.r[i+2] == '{' {
			j := i + 3
			for j < n && isHexDigit(l.r[j]) {
				j++
			}
			if j < n && l.r[j] == '}' {
				return j + 1 - i
			}
		}
		return 2
	default:
		if next >= '0' && next <= '7' {
			j := i + 2
			for j < n && j < i+4 && l.r[j] >= '0' && l.r[j] <= '7' {
				j++
			}
			return j - i
		}
		return 2
	}
}

func (l *phpLexer) lexSimpleInterpolation() {
	n := len(l.r)
	start := l.pos
	l.pos++ // '$'
	for l.pos < n && IsIdentPart(l.r[l.pos]) {
		l.pos++
	}
	l.fill(start, l.pos, TokVariable)

	// 単純補間に続く ->prop や [0]
	if l.pos+2 < n && l.r[l.pos] == '-' && l.r[l.pos+1] == '>' && IsIdentStart(l.r[l.pos+2]) {
		l.fill(l.pos, l.pos+2, TokOperator)
		l.pos += 2
		pStart := l.pos
		for l.pos < n && IsIdentPart(l.r[l.pos]) {
			l.pos++
		}
		l.fill(pStart, l.pos, TokPlain)
	}
}

func (l *phpLexer) lexBraceInterpolation() {
	n := len(l.r)
	// '{$' または '${' の開始記号をエスケープ色にする
	if l.r[l.pos] == '$' {
		l.fill(l.pos, l.pos+2, TokEscape)
		l.pos += 2
	} else {
		l.fill(l.pos, l.pos+1, TokEscape)
		l.pos++
	}

	depth := 1
	savedExpect := l.expect
	l.expect = expectNone
	for l.pos < n && depth > 0 {
		ch := l.r[l.pos]
		if ch == '{' {
			depth++
			l.fill(l.pos, l.pos+1, TokPunctuation)
			l.pos++
			continue
		}
		if ch == '}' {
			depth--
			if depth == 0 {
				l.fill(l.pos, l.pos+1, TokEscape)
				l.pos++
				break
			}
			l.fill(l.pos, l.pos+1, TokPunctuation)
			l.pos++
			continue
		}
		l.lexCodeToken()
	}
	l.expect = savedExpect
}

func (l *phpLexer) tryLexHeredoc() bool {
	n := len(l.r)
	j := l.pos + 3 // "<<<" の直後
	for j < n && (l.r[j] == ' ' || l.r[j] == '\t') {
		j++
	}
	if j >= n {
		return false
	}

	var quote rune
	if l.r[j] == '\'' || l.r[j] == '"' {
		quote = l.r[j]
		j++
	}
	if j >= n || !IsIdentStart(l.r[j]) {
		return false
	}
	labelStart := j
	j++
	for j < n && IsIdentPart(l.r[j]) {
		j++
	}
	label := l.r[labelStart:j]

	if quote != 0 {
		if j >= n || l.r[j] != quote {
			return false
		}
		j++
	}
	for j < n && (l.r[j] == ' ' || l.r[j] == '\t' || l.r[j] == '\r') {
		j++
	}
	if j >= n || l.r[j] != '\n' {
		return false
	}

	// 開始デリミタ行を文字列色にする
	l.fill(l.pos, j, TokString)
	l.pos = j + 1 // 本文開始（改行の直後）

	isNowdoc := quote == '\''
	for l.pos < n {
		// 行頭での閉じデリミタ判定（PHP 7.3+ のインデント付き閉じラベル対応）
		lineStart := l.pos
		k := lineStart
		for k < n && (l.r[k] == ' ' || l.r[k] == '\t') {
			k++
		}
		if k+len(label) <= n && runesEqual(l.r[k:k+len(label)], label) {
			after := k + len(label)
			if after == n || !IsIdentPart(l.r[after]) {
				l.fill(k, after, TokString)
				l.pos = after
				return true
			}
		}

		// この行の本文を末尾まで走査
		for l.pos < n && l.r[l.pos] != '\n' {
			if !isNowdoc {
				ch := l.r[l.pos]
				if ch == '\\' && l.pos+1 < n && l.r[l.pos+1] != '\n' {
					escLen := l.matchDoubleEscape(l.pos)
					l.fill(l.pos, l.pos+escLen, TokEscape)
					l.pos += escLen
					continue
				}
				if (ch == '{' && l.pos+1 < n && l.r[l.pos+1] == '$') ||
					(ch == '$' && l.pos+1 < n && l.r[l.pos+1] == '{') {
					l.lexBraceInterpolation()
					continue
				}
				if ch == '$' && l.pos+1 < n && IsIdentStart(l.r[l.pos+1]) {
					l.lexSimpleInterpolation()
					continue
				}
			}
			l.fill(l.pos, l.pos+1, TokString)
			l.pos++
		}
		if l.pos < n && l.r[l.pos] == '\n' {
			l.pos++
		}
	}
	return true
}

func (l *phpLexer) lexNumber() {
	n := len(l.r)
	start := l.pos

	if l.r[l.pos] == '0' && l.pos+1 < n {
		switch l.r[l.pos+1] {
		case 'x', 'X':
			l.pos += 2
			for l.pos < n && (isHexDigit(l.r[l.pos]) || l.r[l.pos] == '_') {
				l.pos++
			}
			l.fill(start, l.pos, TokNumber)
			return
		case 'b', 'B':
			l.pos += 2
			for l.pos < n && (l.r[l.pos] == '0' || l.r[l.pos] == '1' || l.r[l.pos] == '_') {
				l.pos++
			}
			l.fill(start, l.pos, TokNumber)
			return
		case 'o', 'O':
			l.pos += 2
			for l.pos < n && ((l.r[l.pos] >= '0' && l.r[l.pos] <= '7') || l.r[l.pos] == '_') {
				l.pos++
			}
			l.fill(start, l.pos, TokNumber)
			return
		}
	}

	if l.r[l.pos] == '.' {
		l.pos++
		for l.pos < n && (isASCIIDigit(l.r[l.pos]) || l.r[l.pos] == '_') {
			l.pos++
		}
	} else {
		for l.pos < n && (isASCIIDigit(l.r[l.pos]) || l.r[l.pos] == '_') {
			l.pos++
		}
		if l.pos+1 < n && l.r[l.pos] == '.' && isASCIIDigit(l.r[l.pos+1]) {
			l.pos++
			for l.pos < n && (isASCIIDigit(l.r[l.pos]) || l.r[l.pos] == '_') {
				l.pos++
			}
		}
	}

	// 指数部 (1e10, 1.5e-3)
	if l.pos < n && (l.r[l.pos] == 'e' || l.r[l.pos] == 'E') {
		j := l.pos + 1
		if j < n && (l.r[j] == '+' || l.r[j] == '-') {
			j++
		}
		if j < n && isASCIIDigit(l.r[j]) {
			l.pos = j
			for l.pos < n && (isASCIIDigit(l.r[l.pos]) || l.r[l.pos] == '_') {
				l.pos++
			}
		}
	}

	l.fill(start, l.pos, TokNumber)
}

func (l *phpLexer) lexIdentifier() {
	n := len(l.r)
	start := l.pos
	l.pos++
	for l.pos < n && IsIdentPart(l.r[l.pos]) {
		l.pos++
	}
	word := string(l.r[start:l.pos])
	lower := strings.ToLower(word)

	// 次の非空白文字を先読み
	nextIdx := l.pos
	for nextIdx < n && (l.r[nextIdx] == ' ' || l.r[nextIdx] == '\t') {
		nextIdx++
	}
	followedByLParen := nextIdx < n && l.r[nextIdx] == '('
	followedByDoubleColon := nextIdx+1 < n && l.r[nextIdx] == ':' && l.r[nextIdx+1] == ':'

	// 直前の文脈に基づく判定
	switch l.expect {
	case expectMemberName:
		if followedByLParen {
			l.fill(start, l.pos, TokFunction)
		} else {
			l.fill(start, l.pos, TokPlain)
		}
		l.expect = expectNone
		return

	case expectStaticMember:
		switch {
		case lower == "class" && !followedByLParen:
			l.fill(start, l.pos, TokKeyword)
		case followedByLParen:
			l.fill(start, l.pos, TokFunction)
		default:
			l.fill(start, l.pos, TokConstant)
		}
		l.expect = expectNone
		return

	case expectFuncName:
		l.fill(start, l.pos, TokFunction)
		l.expect = expectNone
		return

	case expectConstName:
		l.fill(start, l.pos, TokConstant)
		l.expect = expectNone
		return

	case expectClassName:
		if _, isKw := Keywords[lower]; !isKw {
			if _, isType := TypesAndLiterals[lower]; isType {
				l.fill(start, l.pos, TokType)
			} else {
				l.fill(start, l.pos, TokClass)
			}
			// 名前空間区切り '\' が続く場合はクラス名期待を継続
			if l.pos < n && l.r[l.pos] == '\\' {
				return
			}
			l.expect = expectNone
			return
		}
		l.expect = expectNone
	}

	if _, ok := MagicConstants[lower]; ok {
		l.fill(start, l.pos, TokConstant)
		l.expect = expectNone
		return
	}

	if _, ok := TypesAndLiterals[lower]; ok {
		l.fill(start, l.pos, TokType)
		l.expect = expectNone
		return
	}

	if _, ok := Keywords[lower]; ok {
		l.fill(start, l.pos, TokKeyword)
		switch lower {
		case "function":
			l.expect = expectFuncName
		case "class", "interface", "trait", "enum", "extends", "implements", "new", "instanceof", "use":
			l.expect = expectClassName
		case "const":
			l.expect = expectConstName
		default:
			l.expect = expectNone
		}
		return
	}

	if followedByLParen {
		l.fill(start, l.pos, TokFunction)
		l.expect = expectNone
		return
	}

	if followedByDoubleColon {
		l.fill(start, l.pos, TokClass)
		l.expect = expectNone
		return
	}

	if isAllCapsConstant(l.r[start:l.pos]) {
		l.fill(start, l.pos, TokConstant)
		l.expect = expectNone
		return
	}

	if l.r[start] >= 'A' && l.r[start] <= 'Z' {
		l.fill(start, l.pos, TokClass)
		l.expect = expectNone
		return
	}

	l.fill(start, l.pos, TokPlain)
	l.expect = expectNone
}

func (l *phpLexer) matchOperator(i int) (int, phpExpectIdent) {
	n := len(l.r)
	ch := l.r[i]

	// 3文字演算子
	if i+2 < n {
		c2, c3 := l.r[i+1], l.r[i+2]
		switch {
		case ch == '?' && c2 == '-' && c3 == '>':
			return 3, expectMemberName
		case ch == '<' && c2 == '=' && c3 == '>':
			return 3, expectNone
		case ch == '=' && c2 == '=' && c3 == '=':
			return 3, expectNone
		case ch == '!' && c2 == '=' && c3 == '=':
			return 3, expectNone
		case ch == '?' && c2 == '?' && c3 == '=':
			return 3, expectNone
		case ch == '*' && c2 == '*' && c3 == '=':
			return 3, expectNone
		case ch == '<' && c2 == '<' && c3 == '=':
			return 3, expectNone
		case ch == '>' && c2 == '>' && c3 == '=':
			return 3, expectNone
		case ch == '.' && c2 == '.' && c3 == '.':
			return 3, expectNone
		}
	}

	// 2文字演算子
	if i+1 < n {
		c2 := l.r[i+1]
		switch {
		case ch == '-' && c2 == '>':
			return 2, expectMemberName
		case ch == ':' && c2 == ':':
			return 2, expectStaticMember
		case ch == '=' && c2 == '>':
			return 2, expectNone
		case ch == '?' && c2 == '?':
			return 2, expectNone
		case ch == '=' && c2 == '=':
			return 2, expectNone
		case ch == '!' && c2 == '=':
			return 2, expectNone
		case ch == '<' && c2 == '>':
			return 2, expectNone
		case ch == '<' && c2 == '=':
			return 2, expectNone
		case ch == '>' && c2 == '=':
			return 2, expectNone
		case ch == '&' && c2 == '&':
			return 2, expectNone
		case ch == '|' && c2 == '|':
			return 2, expectNone
		case ch == '*' && c2 == '*':
			return 2, expectNone
		case ch == '+' && c2 == '+':
			return 2, expectNone
		case ch == '-' && c2 == '-':
			return 2, expectNone
		case ch == '<' && c2 == '<':
			return 2, expectNone
		case ch == '>' && c2 == '>':
			return 2, expectNone
		case (ch == '+' || ch == '-' || ch == '*' || ch == '/' || ch == '%' ||
			ch == '.' || ch == '&' || ch == '|' || ch == '^') && c2 == '=':
			return 2, expectNone
		}
	}

	// 1文字演算子
	switch ch {
	case '+', '-', '*', '/', '%', '.', '=', '!', '?', ':', '&', '|', '^', '~', '<', '>', '@':
		return 1, expectNone
	}
	return 0, expectNone
}

// IsIdentStart は PHP 識別子の先頭文字として有効か判定する。
func IsIdentStart(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_' || r >= 0x80
}

// IsIdentPart は PHP 識別子の2文字目以降として有効か判定する。
func IsIdentPart(r rune) bool {
	return IsIdentStart(r) || (r >= '0' && r <= '9')
}

func isASCIIDigit(r rune) bool {
	return r >= '0' && r <= '9'
}

func isHexDigit(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
}

func isPHPPunctuation(r rune) bool {
	switch r {
	case '(', ')', '[', ']', '{', '}', ';', ',':
		return true
	}
	return false
}

func isAllCapsConstant(rs []rune) bool {
	if len(rs) < 2 {
		return false
	}
	hasUpper := false
	for _, r := range rs {
		if r >= 'A' && r <= 'Z' {
			hasUpper = true
			continue
		}
		if (r >= '0' && r <= '9') || r == '_' {
			continue
		}
		return false
	}
	return hasUpper
}

func runesEqual(a, b []rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
