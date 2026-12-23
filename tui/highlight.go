package tui

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/textarea"
)

// phpTokenKind は PHP ソースのシンタックスハイライト用トークン種別。
type phpTokenKind uint8

const (
	phpTokPlain phpTokenKind = iota
	phpTokTag
	phpTokKeyword
	phpTokType
	phpTokVariable
	phpTokString
	phpTokEscape
	phpTokNumber
	phpTokComment
	phpTokFunction
	phpTokClass
	phpTokConstant
	phpTokOperator
	phpTokPunctuation
)

// 256色 ANSI 前景色テーブル（ダーク背景・既存 TUI パレットと調和する配色）。
var phpTokenANSITable = [...]string{
	phpTokPlain:       "",
	phpTokTag:         "\x1b[38;5;203m", // コーラルレッド (<?php, <?= , ?>)
	phpTokKeyword:     "\x1b[38;5;176m", // パープル (function, class, if, return 等)
	phpTokType:        "\x1b[38;5;75m",  // スカイブルー (true, false, null, int, string 等)
	phpTokVariable:    "\x1b[38;5;117m", // ライトブルー ($var, $this 等)
	phpTokString:      "\x1b[38;5;114m", // グリーン ('...', "...", heredoc 等)
	phpTokEscape:      "\x1b[38;5;215m", // アンバー (\n, \", 補間ブレース等)
	phpTokNumber:      "\x1b[38;5;209m", // オレンジ (数値リテラル)
	phpTokComment:     "\x1b[38;5;244m", // グレー (//, #, /* */)
	phpTokFunction:    "\x1b[38;5;221m", // イエロー (関数・メソッド名)
	phpTokClass:       "\x1b[38;5;80m",  // ティール (クラス・型名)
	phpTokConstant:    "\x1b[38;5;81m",  // シアンブルー (__DIR__, PHP_EOL 等)
	phpTokOperator:    "\x1b[38;5;252m", // ブライトホワイト (=>, ->, ===, = 等)
	phpTokPunctuation: "\x1b[38;5;246m", // シルバー (括弧, ;, , 等)
}

func phpTokenANSI(k phpTokenKind) string {
	if int(k) < len(phpTokenANSITable) {
		return phpTokenANSITable[k]
	}
	return ""
}

var phpKeywords = map[string]struct{}{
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

var phpTypesAndLiterals = map[string]struct{}{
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

var phpMagicConstants = map[string]struct{}{
	"__class__":     {},
	"__dir__":       {},
	"__file__":      {},
	"__function__":  {},
	"__line__":      {},
	"__method__":    {},
	"__namespace__": {},
	"__trait__":     {},
}

// phpHighlightLines は論理行ごとのルーン列と各ルーンのトークン種別を保持する。
type phpHighlightLines struct {
	runes [][]rune
	kinds [][]phpTokenKind
}

// tokenizePHP は PHP ソース全体を行単位のルーン列・トークン種別列へ分解する。
// REPL / once モードでは <?php なしで入力されるため既定で PHP コードモードから開始し、
// ?> 以降は次の <?php / <?= までプレーンテキストとして扱う。
func tokenizePHP(code string) phpHighlightLines {
	allRunes := []rune(code)
	allKinds := make([]phpTokenKind, len(allRunes))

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
	res := phpHighlightLines{
		runes: make([][]rune, 0, lineCount),
		kinds: make([][]phpTokenKind, 0, lineCount),
	}
	start := 0
	for i, ch := range allRunes {
		if ch == '\n' {
			res.runes = append(res.runes, allRunes[start:i])
			res.kinds = append(res.kinds, allKinds[start:i])
			start = i + 1
		}
	}
	res.runes = append(res.runes, allRunes[start:])
	res.kinds = append(res.kinds, allKinds[start:])
	return res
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
	k      []phpTokenKind
	pos    int
	inHTML bool
	expect phpExpectIdent
}

func (l *phpLexer) fill(start, end int, kind phpTokenKind) {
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
				l.fill(l.pos, l.pos+tagLen, phpTokTag)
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
			l.fill(l.pos, l.pos+tagLen, phpTokTag)
			l.pos += tagLen
			l.expect = expectNone
			return
		}
	}

	// PHP 終了タグ (?>)
	if ch == '?' && l.pos+1 < n && l.r[l.pos+1] == '>' {
		l.fill(l.pos, l.pos+2, phpTokTag)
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
		l.fill(start, l.pos, phpTokComment)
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
		l.fill(start, l.pos, phpTokComment)
		return
	}

	// PHP 8 アトリビュート #[...] または # 行コメント
	if ch == '#' {
		if l.pos+1 < n && l.r[l.pos+1] == '[' {
			l.fill(l.pos, l.pos+2, phpTokPunctuation)
			l.pos += 2
			l.expect = expectClassName
			return
		}
		start := l.pos
		l.pos++
		for l.pos < n && l.r[l.pos] != '\n' {
			l.pos++
		}
		l.fill(start, l.pos, phpTokComment)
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
		if j < n && isPHPIdentStart(l.r[j]) {
			j++
			for j < n && isPHPIdentPart(l.r[j]) {
				j++
			}
			l.fill(start, j, phpTokVariable)
			l.pos = j
			l.expect = expectNone
			return
		}
		l.fill(start, start+1, phpTokOperator)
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
	if isPHPIdentStart(ch) {
		l.lexIdentifier()
		return
	}

	// 複数文字演算子（メンバアクセス演算子 -> / ?-> / :: を含む）
	if opLen, nextExpect := l.matchOperator(l.pos); opLen > 0 {
		if l.expect == expectFuncName && opLen == 1 && ch == '&' {
			// function &ref() の参照記号では expectFuncName を維持
			l.fill(l.pos, l.pos+1, phpTokOperator)
			l.pos++
			return
		}
		l.fill(l.pos, l.pos+opLen, phpTokOperator)
		l.pos += opLen
		l.expect = nextExpect
		return
	}

	// 名前空間区切り '\' は expectClassName を維持
	if ch == '\\' {
		l.fill(l.pos, l.pos+1, phpTokPunctuation)
		l.pos++
		return
	}

	// その他の区切り・括弧類
	if isPHPPunctuation(ch) {
		l.fill(l.pos, l.pos+1, phpTokPunctuation)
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
			l.fill(start, l.pos, phpTokString)
			l.fill(l.pos, l.pos+2, phpTokEscape)
			l.pos += 2
			start = l.pos
			continue
		}
		l.pos++
		if ch == '\'' {
			break
		}
	}
	l.fill(start, l.pos, phpTokString)
}

func (l *phpLexer) lexInterpolatedString(quote rune) {
	n := len(l.r)
	l.fill(l.pos, l.pos+1, phpTokString)
	l.pos++ // 開始クォート

	for l.pos < n {
		ch := l.r[l.pos]
		if ch == quote {
			l.fill(l.pos, l.pos+1, phpTokString)
			l.pos++
			return
		}
		if ch == '\\' && l.pos+1 < n {
			escLen := l.matchDoubleEscape(l.pos)
			l.fill(l.pos, l.pos+escLen, phpTokEscape)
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
		if ch == '$' && l.pos+1 < n && isPHPIdentStart(l.r[l.pos+1]) {
			l.lexSimpleInterpolation()
			continue
		}
		l.fill(l.pos, l.pos+1, phpTokString)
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
	for l.pos < n && isPHPIdentPart(l.r[l.pos]) {
		l.pos++
	}
	l.fill(start, l.pos, phpTokVariable)

	// 単純補間に続く ->prop や [0]
	if l.pos+2 < n && l.r[l.pos] == '-' && l.r[l.pos+1] == '>' && isPHPIdentStart(l.r[l.pos+2]) {
		l.fill(l.pos, l.pos+2, phpTokOperator)
		l.pos += 2
		pStart := l.pos
		for l.pos < n && isPHPIdentPart(l.r[l.pos]) {
			l.pos++
		}
		l.fill(pStart, l.pos, phpTokPlain)
	}
}

func (l *phpLexer) lexBraceInterpolation() {
	n := len(l.r)
	// '{$' または '${' の開始記号をエスケープ色にする
	if l.r[l.pos] == '$' {
		l.fill(l.pos, l.pos+2, phpTokEscape)
		l.pos += 2
	} else {
		l.fill(l.pos, l.pos+1, phpTokEscape)
		l.pos++
	}

	depth := 1
	savedExpect := l.expect
	l.expect = expectNone
	for l.pos < n && depth > 0 {
		ch := l.r[l.pos]
		if ch == '{' {
			depth++
			l.fill(l.pos, l.pos+1, phpTokPunctuation)
			l.pos++
			continue
		}
		if ch == '}' {
			depth--
			if depth == 0 {
				l.fill(l.pos, l.pos+1, phpTokEscape)
				l.pos++
				break
			}
			l.fill(l.pos, l.pos+1, phpTokPunctuation)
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
	if j >= n || !isPHPIdentStart(l.r[j]) {
		return false
	}
	labelStart := j
	j++
	for j < n && isPHPIdentPart(l.r[j]) {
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
	l.fill(l.pos, j, phpTokString)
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
			if after == n || !isPHPIdentPart(l.r[after]) {
				l.fill(k, after, phpTokString)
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
					l.fill(l.pos, l.pos+escLen, phpTokEscape)
					l.pos += escLen
					continue
				}
				if (ch == '{' && l.pos+1 < n && l.r[l.pos+1] == '$') ||
					(ch == '$' && l.pos+1 < n && l.r[l.pos+1] == '{') {
					l.lexBraceInterpolation()
					continue
				}
				if ch == '$' && l.pos+1 < n && isPHPIdentStart(l.r[l.pos+1]) {
					l.lexSimpleInterpolation()
					continue
				}
			}
			l.fill(l.pos, l.pos+1, phpTokString)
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
			l.fill(start, l.pos, phpTokNumber)
			return
		case 'b', 'B':
			l.pos += 2
			for l.pos < n && (l.r[l.pos] == '0' || l.r[l.pos] == '1' || l.r[l.pos] == '_') {
				l.pos++
			}
			l.fill(start, l.pos, phpTokNumber)
			return
		case 'o', 'O':
			l.pos += 2
			for l.pos < n && ((l.r[l.pos] >= '0' && l.r[l.pos] <= '7') || l.r[l.pos] == '_') {
				l.pos++
			}
			l.fill(start, l.pos, phpTokNumber)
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

	l.fill(start, l.pos, phpTokNumber)
}

func (l *phpLexer) lexIdentifier() {
	n := len(l.r)
	start := l.pos
	l.pos++
	for l.pos < n && isPHPIdentPart(l.r[l.pos]) {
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
			l.fill(start, l.pos, phpTokFunction)
		} else {
			l.fill(start, l.pos, phpTokPlain)
		}
		l.expect = expectNone
		return

	case expectStaticMember:
		switch {
		case lower == "class" && !followedByLParen:
			l.fill(start, l.pos, phpTokKeyword)
		case followedByLParen:
			l.fill(start, l.pos, phpTokFunction)
		default:
			l.fill(start, l.pos, phpTokConstant)
		}
		l.expect = expectNone
		return

	case expectFuncName:
		l.fill(start, l.pos, phpTokFunction)
		l.expect = expectNone
		return

	case expectConstName:
		l.fill(start, l.pos, phpTokConstant)
		l.expect = expectNone
		return

	case expectClassName:
		if _, isKw := phpKeywords[lower]; !isKw {
			if _, isType := phpTypesAndLiterals[lower]; isType {
				l.fill(start, l.pos, phpTokType)
			} else {
				l.fill(start, l.pos, phpTokClass)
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

	if _, ok := phpMagicConstants[lower]; ok {
		l.fill(start, l.pos, phpTokConstant)
		l.expect = expectNone
		return
	}

	if _, ok := phpTypesAndLiterals[lower]; ok {
		l.fill(start, l.pos, phpTokType)
		l.expect = expectNone
		return
	}

	if _, ok := phpKeywords[lower]; ok {
		l.fill(start, l.pos, phpTokKeyword)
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
		l.fill(start, l.pos, phpTokFunction)
		l.expect = expectNone
		return
	}

	if followedByDoubleColon {
		l.fill(start, l.pos, phpTokClass)
		l.expect = expectNone
		return
	}

	if isAllCapsConstant(l.r[start:l.pos]) {
		l.fill(start, l.pos, phpTokConstant)
		l.expect = expectNone
		return
	}

	if l.r[start] >= 'A' && l.r[start] <= 'Z' {
		l.fill(start, l.pos, phpTokClass)
		l.expect = expectNone
		return
	}

	l.fill(start, l.pos, phpTokPlain)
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

func isPHPIdentStart(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_' || r >= 0x80
}

func isPHPIdentPart(r rune) bool {
	return isPHPIdentStart(r) || (r >= '0' && r <= '9')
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

// editorCursorPos はエディタビューポート内（0-based）でのカーソル表示座標を表す。
type editorCursorPos struct {
	X     int
	Y     int
	Valid bool
}

// highlightEditorView は textarea.Model.View() の描画結果に対し、
// 行番号・仮想カーソル・選択ハイライトを壊さず PHP トークン色を適用し、
// 同時にビューポート内のカーソル座標も算出して返す。
func highlightEditorView(rawView string, ed textarea.Model, hl phpHighlightLines) (string, editorCursorPos) {
	if rawView == "" || len(hl.runes) == 0 {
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

		if lineNum, gutterW, ok := parseLineNumberPrefix(rawLine, digits, len(hl.runes)); ok {
			// 論理行の先頭セグメント (wl == 0)
			curRow = lineNum - 1
			if curRow == cursorRow && li.StartColumn == 0 {
				cpos = editorCursorPos{X: gutterW + li.CharOffset, Y: y, Valid: true}
			}
			if curRow >= 0 && curRow < len(hl.runes) && len(hl.runes[curRow]) > 0 {
				var out string
				out, curNextCol = colorizeEditorRow(rawLine, gutterW, hl.runes[curRow], hl.kinds[curRow], 0)
				b.WriteString(out)
			} else {
				curNextCol = 0
				b.WriteString(rawLine)
			}
		} else if y == 0 || (curRow >= 0 && curRow < len(hl.runes) && curNextCol < len(hl.runes[curRow])) {
			// ソフトラップ継続行（または画面先頭が折り返し途中から始まっている場合）
			gutterW := digits + 2
			startCol := -1
			if y > 0 && curRow >= 0 && curRow < len(hl.runes) {
				if col, resolved := inferWrappedStartCol(rawLine, gutterW, hl.runes[curRow], curNextCol); resolved {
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
			if curRow >= 0 && curRow < len(hl.runes) && startCol < len(hl.runes[curRow]) {
				var out string
				out, curNextCol = colorizeEditorRow(rawLine, gutterW, hl.runes[curRow], hl.kinds[curRow], startCol)
				b.WriteString(out)
			} else {
				if curRow >= 0 && curRow < len(hl.runes) {
					curNextCol = len(hl.runes[curRow])
				}
				b.WriteString(rawLine)
			}
		} else {
			// 末尾カーソル専用折り返し行（全文字が幅ちょうどで埋まった直後の行）の検出
			if !cpos.Valid && curRow == cursorRow && curRow >= 0 && curRow < len(hl.runes) && li.StartColumn == len(hl.runes[curRow]) {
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
func colorizeEditorRow(rawLine string, gutterW int, lineRunes []rune, lineKinds []phpTokenKind, startCol int) (string, int) {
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
				want := phpTokenANSI(kind)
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
