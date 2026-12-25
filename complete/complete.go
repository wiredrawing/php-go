package complete

import (
	"regexp"
	"sort"
	"strings"
	"unicode"

	"phpgo/highlight"
	"phpgo/runner"
)

// Kind は補完候補の種別を表す。
type Kind uint8

const (
	KindModel Kind = iota
	KindController
	KindRequest
	KindResource
	KindService
	KindJob
	KindEvent
	KindListener
	KindPolicy
	KindMail
	KindNotify
	KindCommand
	KindMiddleware
	KindRule
	KindProvider
	KindFacade
	KindClass
	KindInterface
	KindTrait
	KindEnum
	KindNamespace
	KindMethod
	KindFunction
	KindVariable
	KindConstant
	KindProperty
	KindKeyword
	KindType

	numKinds = int(KindType) + 1
)

type kindMeta struct {
	badge string
	ansi  string
}

// 256色 ANSI 前景色（TUI の compKindStyles パレットと統一）。
var kindMetaTable = [numKinds]kindMeta{
	KindModel:      {badge: "Model", ansi: "\x1b[1;38;5;42m"},
	KindController: {badge: "Ctrl ", ansi: "\x1b[1;38;5;51m"},
	KindRequest:    {badge: "Req  ", ansi: "\x1b[1;38;5;214m"},
	KindResource:   {badge: "Res  ", ansi: "\x1b[38;5;75m"},
	KindService:    {badge: "Svc  ", ansi: "\x1b[38;5;141m"},
	KindJob:        {badge: "Job  ", ansi: "\x1b[38;5;215m"},
	KindEvent:      {badge: "Event", ansi: "\x1b[38;5;213m"},
	KindListener:   {badge: "Listn", ansi: "\x1b[38;5;213m"},
	KindPolicy:     {badge: "Pol  ", ansi: "\x1b[38;5;179m"},
	KindMail:       {badge: "Mail ", ansi: "\x1b[38;5;117m"},
	KindNotify:     {badge: "Notif", ansi: "\x1b[38;5;117m"},
	KindCommand:    {badge: "Cmd  ", ansi: "\x1b[38;5;114m"},
	KindMiddleware: {badge: "Mid  ", ansi: "\x1b[38;5;180m"},
	KindRule:       {badge: "Rule ", ansi: "\x1b[38;5;214m"},
	KindProvider:   {badge: "Prov ", ansi: "\x1b[38;5;244m"},
	KindFacade:     {badge: "Facad", ansi: "\x1b[1;38;5;220m"},
	KindClass:      {badge: "Class", ansi: "\x1b[38;5;80m"},
	KindInterface:  {badge: "Intf ", ansi: "\x1b[38;5;80m"},
	KindTrait:      {badge: "Trait", ansi: "\x1b[38;5;80m"},
	KindEnum:       {badge: "Enum ", ansi: "\x1b[38;5;81m"},
	KindNamespace:  {badge: "Ns   ", ansi: "\x1b[38;5;245m"},
	KindMethod:     {badge: "Mthd ", ansi: "\x1b[38;5;221m"},
	KindFunction:   {badge: "Func ", ansi: "\x1b[38;5;221m"},
	KindVariable:   {badge: "Var  ", ansi: "\x1b[38;5;117m"},
	KindConstant:   {badge: "Const", ansi: "\x1b[38;5;81m"},
	KindProperty:   {badge: "Prop ", ansi: "\x1b[38;5;117m"},
	KindKeyword:    {badge: "Kw   ", ansi: "\x1b[38;5;176m"},
	KindType:       {badge: "Type ", ansi: "\x1b[38;5;75m"},
}

// KindBadge は種別の固定幅（5桁）ラベルを返す。
func KindBadge(k Kind) string {
	if int(k) < len(kindMetaTable) {
		return kindMetaTable[k].badge
	}
	return kindMetaTable[KindClass].badge
}

// KindANSIColor は種別バッジ用の 256 色 ANSI SGR シーケンスを返す。
func KindANSIColor(k Kind) string {
	if int(k) < len(kindMetaTable) {
		return kindMetaTable[k].ansi
	}
	return kindMetaTable[KindClass].ansi
}

// KindFromCategory は runner.SymbolClass.Category を Kind へ変換する。
func KindFromCategory(cat string) Kind {
	switch cat {
	case "model":
		return KindModel
	case "controller":
		return KindController
	case "request":
		return KindRequest
	case "resource":
		return KindResource
	case "service":
		return KindService
	case "job":
		return KindJob
	case "event":
		return KindEvent
	case "listener":
		return KindListener
	case "policy":
		return KindPolicy
	case "mail":
		return KindMail
	case "notification":
		return KindNotify
	case "command":
		return KindCommand
	case "middleware":
		return KindMiddleware
	case "rule":
		return KindRule
	case "provider":
		return KindProvider
	case "facade":
		return KindFacade
	case "interface":
		return KindInterface
	case "trait":
		return KindTrait
	case "enum":
		return KindEnum
	default:
		return KindClass
	}
}

// Item は補完候補 1 件を表す。
type Item struct {
	Label      string
	InsertText string
	Detail     string
	Kind       Kind
	KeepOpen   bool
	score      int
}

const maxCompletionItems = 50

// CtxKind はカーソル位置の補完文脈種別を表す。
type CtxKind uint8

const (
	CtxNone CtxKind = iota
	CtxGeneral
	CtxVariable
	CtxClassName
	CtxUse
	CtxStaticMember
	CtxInstanceMember
	CtxMetaCommand
)

// Context はカーソル直前の補完文脈と置換範囲（行内ルーン位置）を表す。
type Context struct {
	Kind         CtxKind
	Prefix       string
	Receiver     string
	ReplaceStart int
	ReplaceEnd   int
	HasBackslash bool
}

// ExtractContext はカーソル直前の入力文脈を解析する。
func ExtractContext(hl highlight.Lines, row, col int, manual bool) Context {
	if row < 0 || row >= len(hl.Runes) {
		return Context{}
	}
	line := hl.Runes[row]
	if col < 0 {
		col = 0
	}
	if col > len(line) {
		col = len(line)
	}

	// コメントや通常文字列リテラル内では自動補完を出さない（"$var" 補間変数は許可）
	if !manual && col > 0 && row < len(hl.Kinds) && col-1 < len(hl.Kinds[row]) {
		k := hl.Kinds[row][col-1]
		if k == highlight.TokComment || k == highlight.TokString || k == highlight.TokEscape {
			return Context{}
		}
	}

	// カーソル直前の識別子部分を後方走査
	identStart := col
	for identStart > 0 && highlight.IsIdentPart(line[identStart-1]) {
		identStart--
	}

	// 変数補完: $prefix
	if identStart > 0 && line[identStart-1] == '$' {
		start := identStart - 1
		prefix := string(line[start:col])
		if !manual && len([]rune(prefix)) < 2 {
			return Context{}
		}
		return Context{
			Kind:         CtxVariable,
			Prefix:       prefix,
			ReplaceStart: start,
			ReplaceEnd:   col,
		}
	}

	// メンバ補完（:: / -> / ?->）の判定
	beforeIdent := skipHorizSpacesBackward(line, identStart)
	if beforeIdent >= 2 && line[beforeIdent-2] == ':' && line[beforeIdent-1] == ':' {
		recv := extractReceiverBefore(line, beforeIdent-2)
		if recv != "" {
			return Context{
				Kind:         CtxStaticMember,
				Prefix:       string(line[identStart:col]),
				Receiver:     recv,
				ReplaceStart: identStart,
				ReplaceEnd:   col,
			}
		}
	}
	if beforeIdent >= 2 && line[beforeIdent-2] == '-' && line[beforeIdent-1] == '>' {
		opStart := beforeIdent - 2
		if opStart > 0 && line[opStart-1] == '?' {
			opStart--
		}
		recv := extractReceiverBefore(line, opStart)
		return Context{
			Kind:         CtxInstanceMember,
			Prefix:       string(line[identStart:col]),
			Receiver:     recv,
			ReplaceStart: identStart,
			ReplaceEnd:   col,
		}
	}

	// 名前空間区切り '\' を含む完全修飾・部分修飾識別子を後方走査
	qualStart := identStart
	hasBackslash := false
	for qualStart > 0 {
		ch := line[qualStart-1]
		if highlight.IsIdentPart(ch) {
			qualStart--
			continue
		}
		if ch == '\\' {
			hasBackslash = true
			qualStart--
			continue
		}
		break
	}

	replaceStart := qualStart
	// 先頭に '\' が付いている場合は '\' を残してその後ろから置換する
	if replaceStart < col && line[replaceStart] == '\\' {
		replaceStart++
	}
	prefix := string(line[replaceStart:col])

	// 直前のキーワード / アトリビュート記号を確認
	prevWordEnd := skipHorizSpacesBackward(line, qualStart)
	if prevWordEnd >= 2 && line[prevWordEnd-2] == '#' && line[prevWordEnd-1] == '[' {
		if !manual && len(prefix) == 0 && !hasBackslash {
			return Context{}
		}
		return Context{
			Kind:         CtxClassName,
			Prefix:       prefix,
			ReplaceStart: replaceStart,
			ReplaceEnd:   col,
			HasBackslash: hasBackslash,
		}
	}

	prevWordStart := prevWordEnd
	for prevWordStart > 0 && highlight.IsIdentPart(line[prevWordStart-1]) {
		prevWordStart--
	}
	prevWord := strings.ToLower(string(line[prevWordStart:prevWordEnd]))
	// 直前が $var 等でない純粋なキーワードか確認
	if prevWordStart > 0 && (line[prevWordStart-1] == '$' || line[prevWordStart-1] == '\\') {
		prevWord = ""
	}

	switch prevWord {
	case "use":
		if !manual && len(prefix) < 1 && !hasBackslash {
			return Context{}
		}
		return Context{
			Kind:         CtxUse,
			Prefix:       prefix,
			ReplaceStart: replaceStart,
			ReplaceEnd:   col,
			HasBackslash: hasBackslash,
		}
	case "new", "extends", "implements", "instanceof":
		if !manual && len(prefix) < 1 && !hasBackslash {
			return Context{}
		}
		return Context{
			Kind:         CtxClassName,
			Prefix:       prefix,
			ReplaceStart: replaceStart,
			ReplaceEnd:   col,
			HasBackslash: hasBackslash,
		}
	}

	if hasBackslash {
		return Context{
			Kind:         CtxClassName,
			Prefix:       prefix,
			ReplaceStart: replaceStart,
			ReplaceEnd:   col,
			HasBackslash: true,
		}
	}

	if !manual && len([]rune(prefix)) < 2 {
		return Context{}
	}
	return Context{
		Kind:         CtxGeneral,
		Prefix:       prefix,
		ReplaceStart: replaceStart,
		ReplaceEnd:   col,
	}
}

func skipHorizSpacesBackward(line []rune, pos int) int {
	for pos > 0 && (line[pos-1] == ' ' || line[pos-1] == '\t') {
		pos--
	}
	return pos
}

// extractReceiverBefore は :: または -> の直前にあるレシーバ式（クラス名・変数名・チェーン呼出）を取り出す。
func extractReceiverBefore(line []rune, opPos int) string {
	end := skipHorizSpacesBackward(line, opPos)
	if end <= 0 {
		return ""
	}

	// メソッド／関数呼び出しチェーン: User::where(...)-> / collect(...)-> / request()->
	if line[end-1] == ')' {
		depth := 0
		i := end - 1
		for i >= 0 {
			switch line[i] {
			case ')':
				depth++
			case '(':
				depth--
				if depth == 0 {
					// 括弧直前の識別子列を辿る
					callEnd := skipHorizSpacesBackward(line, i)
					callStart := callEnd
					for callStart > 0 && (highlight.IsIdentPart(line[callStart-1]) || line[callStart-1] == '\\' || line[callStart-1] == ':' || line[callStart-1] == '-' || line[callStart-1] == '>' || line[callStart-1] == '$') {
						callStart--
					}
					return strings.TrimSpace(string(line[callStart:callEnd])) + "()"
				}
			}
			i--
		}
		return ""
	}

	// 変数名または修飾クラス名
	start := end
	for start > 0 {
		ch := line[start-1]
		if highlight.IsIdentPart(ch) || ch == '\\' {
			start--
			continue
		}
		if ch == '$' {
			start--
			break
		}
		break
	}
	return strings.TrimLeft(strings.TrimSpace(string(line[start:end])), `\`)
}

// bufferSymbols は現在のエディタコードから抽出したインポート・変数・型推論・ローカル定義。
type bufferSymbols struct {
	importsByAlias map[string]string // lower(alias) -> FQCN
	aliasByFQCN    map[string]string // lower(FQCN) -> local alias or short name
	vars           []string
	varTypes       map[string]string // "$var" -> inferred class / type name
	localClasses   []runner.SymbolClass
	localFuncs     []string
}

var (
	reBufUseStmt    = regexp.MustCompile(`(?m)^\s*use\s+\\?([A-Za-z_][A-Za-z0-9_\\]*)(?:\s+as\s+([A-Za-z_][A-Za-z0-9_]*))?\s*;`)
	reBufVar        = regexp.MustCompile(`\$[A-Za-z_][A-Za-z0-9_]*`)
	reBufNewAssign  = regexp.MustCompile(`(\$[A-Za-z_][A-Za-z0-9_]*)\s*=\s*new\s+\\?([A-Za-z_][A-Za-z0-9_\\]*)`)
	reBufStatAssign = regexp.MustCompile(`(\$[A-Za-z_][A-Za-z0-9_]*)\s*=\s*\\?([A-Za-z_][A-Za-z0-9_\\]*)::([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	reBufHelpAssign = regexp.MustCompile(`(\$[A-Za-z_][A-Za-z0-9_]*)\s*=\s*(collect|request|now|today|auth|cache|config|session|app)\s*\(`)
	reBufTypedParam = regexp.MustCompile(`(?:[?(,]\s*|\bpublic\s+|\bprotected\s+|\bprivate\s+|\breadonly\s+)\\?([A-Z][A-Za-z0-9_\\]*)\s+(\$[A-Za-z_][A-Za-z0-9_]*)`)
	reBufFuncDef    = regexp.MustCompile(`(?m)^\s*function\s+&?\s*([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	reBufClassDef   = regexp.MustCompile(`(?m)^\s*(?:(?:final|abstract|readonly)\s+)*(class|interface|trait|enum)\s+([A-Za-z_][A-Za-z0-9_]*)(?:\s+extends\s+([A-Za-z0-9_\\]+))?`)
)

func analyzeBufferSymbols(code string) bufferSymbols {
	bs := bufferSymbols{
		importsByAlias: make(map[string]string),
		aliasByFQCN:    make(map[string]string),
		varTypes:       make(map[string]string),
	}
	if code == "" {
		return bs
	}

	for _, m := range reBufUseStmt.FindAllStringSubmatch(code, -1) {
		fqcn := strings.Trim(m[1], `\`)
		alias := m[2]
		if alias == "" {
			if idx := strings.LastIndexByte(fqcn, '\\'); idx >= 0 {
				alias = fqcn[idx+1:]
			} else {
				alias = fqcn
			}
		}
		bs.importsByAlias[strings.ToLower(alias)] = fqcn
		bs.aliasByFQCN[strings.ToLower(fqcn)] = alias
	}

	varSeen := make(map[string]struct{})
	for _, v := range reBufVar.FindAllString(code, -1) {
		if _, ok := varSeen[v]; !ok {
			varSeen[v] = struct{}{}
			bs.vars = append(bs.vars, v)
		}
	}
	sort.Strings(bs.vars)

	for _, m := range reBufNewAssign.FindAllStringSubmatch(code, -1) {
		bs.varTypes[m[1]] = strings.Trim(m[2], `\`)
	}
	for _, m := range reBufStatAssign.FindAllStringSubmatch(code, -1) {
		vName := m[1]
		cls := strings.Trim(m[2], `\`)
		method := strings.ToLower(m[3])
		switch method {
		case "all", "get", "pluck":
			bs.varTypes[vName] = "Collection"
		default:
			bs.varTypes[vName] = cls
		}
	}
	for _, m := range reBufHelpAssign.FindAllStringSubmatch(code, -1) {
		vName := m[1]
		switch strings.ToLower(m[2]) {
		case "collect":
			bs.varTypes[vName] = "Collection"
		case "request":
			bs.varTypes[vName] = "Request"
		case "now", "today":
			bs.varTypes[vName] = "Carbon"
		case "auth":
			bs.varTypes[vName] = "Auth"
		case "cache":
			bs.varTypes[vName] = "Cache"
		}
	}
	for _, m := range reBufTypedParam.FindAllStringSubmatch(code, -1) {
		bs.varTypes[m[2]] = strings.Trim(m[1], `\`)
	}

	funcSeen := make(map[string]struct{})
	for _, m := range reBufFuncDef.FindAllStringSubmatch(code, -1) {
		name := m[1]
		if _, ok := funcSeen[name]; !ok {
			funcSeen[name] = struct{}{}
			bs.localFuncs = append(bs.localFuncs, name)
		}
	}

	clsSeen := make(map[string]struct{})
	for _, m := range reBufClassDef.FindAllStringSubmatch(code, -1) {
		name := m[2]
		if _, ok := clsSeen[name]; ok {
			continue
		}
		clsSeen[name] = struct{}{}
		kind := strings.ToLower(m[1])
		ext := strings.Trim(m[3], `\`)
		cat := "class"
		switch kind {
		case "interface", "trait", "enum":
			cat = kind
		default:
			if strings.HasSuffix(name, "Controller") || ext == "Controller" {
				cat = "controller"
			} else if strings.HasSuffix(name, "Request") || ext == "FormRequest" {
				cat = "request"
			} else if ext == "Model" || ext == "Authenticatable" {
				cat = "model"
			}
		}
		bs.localClasses = append(bs.localClasses, runner.SymbolClass{
			Name:     name,
			FQCN:     name,
			Category: cat,
			Extends:  ext,
		})
	}

	return bs
}

func maskCursorVariable(code string, hl highlight.Lines, row, startCol, endCol int) string {
	if row < 0 || row >= len(hl.Runes) || startCol < 0 || endCol <= startCol || endCol > len(hl.Runes[row]) {
		return code
	}
	var b strings.Builder
	b.Grow(len(code))
	for i, line := range hl.Runes {
		if i > 0 {
			b.WriteByte('\n')
		}
		if i != row {
			b.WriteString(string(line))
			continue
		}
		b.WriteString(string(line[:startCol]))
		for j := startCol; j < endCol; j++ {
			b.WriteByte(' ')
		}
		b.WriteString(string(line[endCol:]))
	}
	return b.String()
}

// Build は現在の文脈・バッファ・プロジェクトシンボルからランク付け済み候補一覧を生成する。
func Build(
	code string,
	hl highlight.Lines,
	row, col int,
	manual bool,
	isLaravel bool,
	proj runner.ProjectSymbols,
) (Context, []Item) {
	return BuildWithContext(code, "", hl, row, col, manual, isLaravel, proj)
}

// BuildWithContext は現在の入力バッファ code に加え、extraCode（CLI REPL の蓄積済みコード等）
// からも変数・型推論・use 文・ローカル定義クラス/関数を抽出して補完候補を生成する。
func BuildWithContext(
	code string,
	extraCode string,
	hl highlight.Lines,
	row, col int,
	manual bool,
	isLaravel bool,
	proj runner.ProjectSymbols,
) (Context, []Item) {
	ctx := ExtractContext(hl, row, col, manual)
	if ctx.Kind == CtxNone {
		return ctx, nil
	}

	symbolSrc := code
	if ctx.Kind == CtxVariable && ctx.ReplaceStart < ctx.ReplaceEnd {
		symbolSrc = maskCursorVariable(code, hl, row, ctx.ReplaceStart, ctx.ReplaceEnd)
	}
	if extraCode != "" {
		symbolSrc = extraCode + "\n" + symbolSrc
	}
	buf := analyzeBufferSymbols(symbolSrc)
	var raw []Item

	switch ctx.Kind {
	case CtxVariable:
		raw = collectVariableCompletions(ctx.Prefix, buf, manual)
	case CtxStaticMember:
		raw = collectStaticMemberCompletions(ctx.Receiver, ctx.Prefix, buf, proj, isLaravel)
	case CtxInstanceMember:
		raw = collectInstanceMemberCompletions(ctx.Receiver, ctx.Prefix, buf, proj, isLaravel)
	case CtxUse, CtxClassName:
		raw = collectClassCompletions(ctx, buf, proj, isLaravel)
	case CtxGeneral:
		raw = collectGeneralCompletions(ctx, buf, proj, isLaravel)
	}

	if len(raw) == 0 {
		return ctx, nil
	}

	// 重複排除（同一 Label + InsertText + Kind は最高スコアを採用）
	type dedupKey struct {
		label  string
		insert string
		kind   Kind
	}
	best := make(map[dedupKey]Item, len(raw))
	for _, it := range raw {
		k := dedupKey{label: it.Label, insert: it.InsertText, kind: it.Kind}
		if prev, ok := best[k]; !ok || it.score > prev.score {
			best[k] = it
		}
	}

	items := make([]Item, 0, len(best))
	for _, it := range best {
		items = append(items, it)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].score != items[j].score {
			return items[i].score > items[j].score
		}
		if len(items[i].Label) != len(items[j].Label) {
			return len(items[i].Label) < len(items[j].Label)
		}
		return items[i].Label < items[j].Label
	})

	if len(items) > maxCompletionItems {
		items = items[:maxCompletionItems]
	}

	// 自動補完で「候補が1件のみかつ入力済み文字列と完全一致」の場合はポップアップを抑止
	// （例: "return" や "true" を打ち終えた直後の Enter で改行できるようにする）
	if !manual && len(items) == 1 && !items[0].KeepOpen &&
		strings.EqualFold(items[0].InsertText, ctx.Prefix) {
		return ctx, nil
	}

	return ctx, items
}

// TrimDuplicateParen はカーソル直後にすでに '(' がある場合、
// 挿入文字列末尾の "()" または "(" を取り除いて二重括弧を防ぐ。
func TrimDuplicateParen(insertText string, lineRunes []rune, col int) string {
	if col >= 0 && col < len(lineRunes) && lineRunes[col] == '(' {
		insertText = strings.TrimSuffix(insertText, "()")
		insertText = strings.TrimSuffix(insertText, "(")
	}
	return insertText
}

// GhostPrediction はカーソルが行末にあるときに薄字インライン表示する予測候補と
// 残りサフィックス文字列を返す。入力済みプレフィックスと前方一致する候補が無い場合は false を返す。
func GhostPrediction(ctx Context, items []Item, lineRunes []rune, col int) (Item, string, bool) {
	if ctx.Kind == CtxNone || len(items) == 0 || col != len(lineRunes) {
		return Item{}, "", false
	}
	pRunes := []rune(ctx.Prefix)
	for _, it := range items {
		iRunes := []rune(it.InsertText)
		if len(iRunes) <= len(pRunes) {
			continue
		}
		if len(pRunes) == 0 || strings.EqualFold(string(iRunes[:len(pRunes)]), ctx.Prefix) {
			return it, string(iRunes[len(pRunes):]), true
		}
	}
	return Item{}, "", false
}

// BuildCLIMetaCommand は CLI の「:」始まり 1 行メタコマンド（:set / :mode / :symbols 等）用の
// 補完候補を返す。対象外の入力なら CtxNone を返す。
func BuildCLIMetaCommand(line string, col int, manual bool) (Context, []Item) {
	runes := []rune(line)
	if col < 0 {
		col = 0
	}
	if col > len(runes) {
		col = len(runes)
	}
	if len(runes) == 0 || runes[0] != ':' {
		return Context{}, nil
	}

	before := string(runes[:col])
	spaceIdx := strings.IndexAny(before, " \t")

	// コマンド名そのものの補完（:h, :co, :se など）
	if spaceIdx < 0 {
		if !manual && len(runes[:col]) < 2 {
			return Context{}, nil
		}
		prefix := before
		var items []Item
		for _, c := range cliMetaCommands {
			if sc, ok := matchScore(prefix, c.cmd); ok {
				items = append(items, Item{
					Label:      c.cmd,
					InsertText: c.insert,
					Detail:     c.detail,
					Kind:       KindCommand,
					score:      sc,
				})
			}
		}
		if len(items) == 0 {
			return Context{}, nil
		}
		sort.Slice(items, func(i, j int) bool {
			if items[i].score != items[j].score {
				return items[i].score > items[j].score
			}
			return items[i].Label < items[j].Label
		})
		if !manual && len(items) == 1 && strings.EqualFold(strings.TrimSpace(items[0].InsertText), prefix) {
			return Context{}, nil
		}
		return Context{
			Kind:         CtxMetaCommand,
			Prefix:       prefix,
			ReplaceStart: 0,
			ReplaceEnd:   col,
		}, items
	}

	// 引数補完（:set <key> / :mode <val> / :symbols reload）
	cmd := strings.ToLower(before[:spaceIdx])
	restRunes := runes[spaceIdx:col]
	argOffset := spaceIdx
	for argOffset < col && (runes[argOffset] == ' ' || runes[argOffset] == '\t') {
		argOffset++
	}
	// すでに第2引数以降に入っている場合は対象外
	if strings.ContainsAny(string(runes[argOffset:col]), " \t") {
		return Context{}, nil
	}
	_ = restRunes
	argPrefix := string(runes[argOffset:col])
	if !manual && len(argPrefix) == 0 {
		return Context{}, nil
	}

	var candidates []metaCmdSpec
	switch cmd {
	case ":set":
		candidates = cliSetKeys
	case ":mode":
		candidates = cliModeValues
	case ":symbols":
		candidates = cliSymbolActions
	default:
		return Context{}, nil
	}

	var items []Item
	for _, c := range candidates {
		if sc, ok := matchScore(argPrefix, c.cmd); ok {
			items = append(items, Item{
				Label:      c.cmd,
				InsertText: c.insert,
				Detail:     c.detail,
				Kind:       KindCommand,
				score:      sc,
			})
		}
	}
	if len(items) == 0 {
		return Context{}, nil
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].score != items[j].score {
			return items[i].score > items[j].score
		}
		return items[i].Label < items[j].Label
	})
	if !manual && len(items) == 1 && strings.EqualFold(strings.TrimSpace(items[0].InsertText), argPrefix) {
		return Context{}, nil
	}
	return Context{
		Kind:         CtxMetaCommand,
		Prefix:       argPrefix,
		ReplaceStart: argOffset,
		ReplaceEnd:   col,
	}, items
}

type metaCmdSpec struct {
	cmd    string
	insert string
	detail string
}

var cliMetaCommands = []metaCmdSpec{
	{cmd: ":help", insert: ":help", detail: "コマンド一覧を表示"},
	{cmd: ":config", insert: ":config", detail: "現在の設定を表示"},
	{cmd: ":set", insert: ":set ", detail: "設定を変更"},
	{cmd: ":mode", insert: ":mode ", detail: "実行方式を表示・変更"},
	{cmd: ":symbols", insert: ":symbols", detail: "補完シンボル一覧 / reload"},
	{cmd: ":containers", insert: ":containers", detail: "Docker コンテナ一覧"},
}

var cliSetKeys = []metaCmdSpec{
	{cmd: "target", insert: "target ", detail: "local / wsl / docker"},
	{cmd: "project", insert: "project ", detail: "プロジェクトパス"},
	{cmd: "runtime", insert: "runtime ", detail: "auto / php / laravel"},
	{cmd: "mode", insert: "mode ", detail: "auto / repl / once"},
	{cmd: "eval", insert: "eval ", detail: "code / expression"},
	{cmd: "bootstrap", insert: "bootstrap ", detail: "初期化ファイル"},
	{cmd: "autoload", insert: "autoload ", detail: "on / off"},
	{cmd: "timeout", insert: "timeout ", detail: "1〜300秒"},
	{cmd: "output-limit", insert: "output-limit ", detail: "MB (0=上限なし)"},
	{cmd: "php", insert: "php ", detail: "PHP 実行パス"},
	{cmd: "wsl-distro", insert: "wsl-distro ", detail: "WSL ディストリビューション"},
	{cmd: "wsl-php", insert: "wsl-php ", detail: "WSL 内 PHP パス"},
	{cmd: "docker-host", insert: "docker-host ", detail: "local / wsl"},
	{cmd: "docker-context", insert: "docker-context ", detail: "Docker コンテキスト"},
	{cmd: "docker-container", insert: "docker-container ", detail: "コンテナ名"},
	{cmd: "docker-php", insert: "docker-php ", detail: "コンテナ内 PHP パス"},
	{cmd: "docker-user", insert: "docker-user ", detail: "コンテナ実行ユーザー"},
	{cmd: "trust", insert: "trust ", detail: "on / off"},
}

var cliModeValues = []metaCmdSpec{
	{cmd: "auto", insert: "auto", detail: "自動判定"},
	{cmd: "repl", insert: "repl", detail: "入力を蓄積して実行"},
	{cmd: "once", insert: "once", detail: "入力ごとに1回実行"},
}

var cliSymbolActions = []metaCmdSpec{
	{cmd: "reload", insert: "reload", detail: "補完シンボルを再スキャン"},
	{cmd: "refresh", insert: "refresh", detail: "補完シンボルを再スキャン"},
}

func collectVariableCompletions(prefix string, buf bufferSymbols, manual bool) []Item {
	var out []Item
	query := strings.TrimPrefix(prefix, "$")

	for _, v := range buf.vars {
		if !manual && v == prefix {
			continue
		}
		if sc, ok := matchScore(query, strings.TrimPrefix(v, "$")); ok {
			detail := "local"
			if typ, has := buf.varTypes[v]; has {
				detail = typ
			}
			out = append(out, Item{
				Label:      v,
				InsertText: v,
				Detail:     detail,
				Kind:       KindVariable,
				score:      sc + 150,
			})
		}
	}

	for _, sg := range phpSuperglobals {
		if sc, ok := matchScore(query, strings.TrimPrefix(sg, "$")); ok {
			out = append(out, Item{
				Label:      sg,
				InsertText: sg,
				Detail:     "PHP",
				Kind:       KindVariable,
				score:      sc + 50,
			})
		}
	}
	return out
}

func collectStaticMemberCompletions(receiver, prefix string, buf bufferSymbols, proj runner.ProjectSymbols, isLaravel bool) []Item {
	var out []Item
	cls, foundProj := resolveSymbolClass(receiver, buf, proj)

	addMethod := func(name, detail string, bonus int) {
		clean := strings.TrimSuffix(strings.TrimSuffix(name, "()"), "(")
		if sc, ok := matchScore(prefix, clean); ok {
			out = append(out, Item{
				Label:      name,
				InsertText: name,
				Detail:     detail,
				Kind:       KindMethod,
				score:      sc + bonus,
			})
		}
	}
	addConst := func(name, detail string, bonus int) {
		if sc, ok := matchScore(prefix, name); ok {
			out = append(out, Item{
				Label:      name,
				InsertText: name,
				Detail:     detail,
				Kind:       KindConstant,
				score:      sc + bonus,
			})
		}
	}

	if foundProj {
		for _, m := range cls.StaticMethods {
			addMethod(m+"(", cls.Name, 160)
		}
		for _, c := range cls.Constants {
			addConst(c, cls.Name, 155)
		}
		if cls.Category == "model" {
			for _, m := range eloquentStaticMethods {
				addMethod(m, "Eloquent", 120)
			}
		}
	}

	// Laravel Facade / コアクラスの静的メソッド・定数
	shortRecv := shortClassName(resolveAlias(receiver, buf))
	if methods, ok := laravelStaticMembers[strings.ToLower(shortRecv)]; ok {
		for _, m := range methods {
			addMethod(m, shortRecv, 130)
		}
	}
	if consts, ok := phpClassConstants[strings.ToLower(shortRecv)]; ok {
		for _, c := range consts {
			addConst(c, shortRecv, 125)
		}
	}

	// Laravel モードで未解決クラスでも Model 系の可能性が高ければ Eloquent 静的候補を補助
	if !foundProj && isLaravel && len(out) == 0 && shortRecv != "" && unicode.IsUpper(rune(shortRecv[0])) {
		for _, m := range eloquentStaticMethods {
			addMethod(m, "Eloquent", 90)
		}
	}

	if sc, ok := matchScore(prefix, "class"); ok {
		out = append(out, Item{
			Label:      "class",
			InsertText: "class",
			Detail:     "PHP",
			Kind:       KindKeyword,
			score:      sc + 30,
		})
	}
	return out
}

func collectInstanceMemberCompletions(receiver, prefix string, buf bufferSymbols, proj runner.ProjectSymbols, isLaravel bool) []Item {
	var out []Item

	addMethod := func(name, detail string, bonus int) {
		clean := strings.TrimSuffix(strings.TrimSuffix(name, "()"), "(")
		if sc, ok := matchScore(prefix, clean); ok {
			out = append(out, Item{
				Label:      name,
				InsertText: name,
				Detail:     detail,
				Kind:       KindMethod,
				score:      sc + bonus,
			})
		}
	}
	addProp := func(name, detail string, bonus int) {
		if sc, ok := matchScore(prefix, name); ok {
			out = append(out, Item{
				Label:      name,
				InsertText: name,
				Detail:     detail,
				Kind:       KindProperty,
				score:      sc + bonus,
			})
		}
	}

	// レシーバの型を推論
	inferredType := inferReceiverType(receiver, buf)
	cls, foundProj := resolveSymbolClass(inferredType, buf, proj)

	if foundProj {
		for _, m := range cls.Methods {
			addMethod(m+"(", cls.Name, 160)
		}
		for _, p := range cls.Properties {
			addProp(p, cls.Name, 150)
		}
		switch cls.Category {
		case "model":
			for _, m := range eloquentInstanceMethods {
				addMethod(m, "Eloquent", 120)
			}
			for _, m := range eloquentBuilderMethods {
				addMethod(m, "Builder", 110)
			}
		case "request":
			for _, m := range laravelRequestMethods {
				addMethod(m, "Request", 130)
			}
		}
	}

	lowerType := strings.ToLower(shortClassName(inferredType))
	switch lowerType {
	case "collection":
		for _, m := range laravelCollectionMethods {
			addMethod(m, "Collection", 130)
		}
	case "request":
		for _, m := range laravelRequestMethods {
			addMethod(m, "Request", 130)
		}
	case "carbon", "datetime", "datetimeimmutable":
		for _, m := range carbonInstanceMethods {
			addMethod(m, "Carbon", 130)
		}
	case "builder", "query":
		for _, m := range eloquentBuilderMethods {
			addMethod(m, "Builder", 125)
		}
	}

	// Laravel モードで型が特定できない場合でも代表的な Fluent メソッドを補助表示
	if len(out) == 0 && isLaravel {
		for _, m := range eloquentBuilderMethods {
			addMethod(m, "Eloquent", 80)
		}
		for _, m := range eloquentInstanceMethods {
			addMethod(m, "Model", 75)
		}
		for _, m := range laravelCollectionMethods {
			addMethod(m, "Collection", 70)
		}
		for _, m := range laravelRequestMethods {
			addMethod(m, "Request", 65)
		}
	}

	return out
}

func inferReceiverType(receiver string, buf bufferSymbols) string {
	if receiver == "" {
		return ""
	}
	if strings.HasPrefix(receiver, "$") {
		if typ, ok := buf.varTypes[receiver]; ok {
			return typ
		}
		return ""
	}
	lower := strings.ToLower(receiver)
	switch {
	case strings.HasPrefix(lower, "collect("):
		return "Collection"
	case strings.HasPrefix(lower, "request("):
		return "Request"
	case strings.HasPrefix(lower, "now("), strings.HasPrefix(lower, "today("):
		return "Carbon"
	case strings.Contains(receiver, "::"):
		// 例: User::where()-> または App\Models\User::query()->
		clsName, rest, _ := strings.Cut(receiver, "::")
		mLower := strings.ToLower(strings.TrimSuffix(rest, "()"))
		if mLower == "all" || mLower == "get" || mLower == "pluck" {
			return "Collection"
		}
		return strings.TrimLeft(clsName, `\`)
	case strings.Contains(receiver, "->"):
		// 例: $user->posts()->
		head, _, _ := strings.Cut(receiver, "->")
		if strings.HasPrefix(head, "$") {
			if typ, ok := buf.varTypes[head]; ok {
				return typ
			}
		}
		return "Builder"
	}
	return receiver
}

func resolveAlias(name string, buf bufferSymbols) string {
	clean := strings.TrimLeft(name, `\`)
	if fqcn, ok := buf.importsByAlias[strings.ToLower(clean)]; ok {
		return fqcn
	}
	return clean
}

func resolveSymbolClass(name string, buf bufferSymbols, proj runner.ProjectSymbols) (runner.SymbolClass, bool) {
	if name == "" {
		return runner.SymbolClass{}, false
	}
	resolved := resolveAlias(name, buf)
	lowerRes := strings.ToLower(resolved)
	lowerShort := strings.ToLower(shortClassName(resolved))

	// 1. バッファ内定義クラス
	for _, cls := range buf.localClasses {
		if strings.EqualFold(cls.FQCN, resolved) || strings.EqualFold(cls.Name, resolved) {
			return cls, true
		}
	}
	// 2. プロジェクトクラスの FQCN 完全一致
	for _, cls := range proj.Classes {
		if strings.ToLower(cls.FQCN) == lowerRes {
			return cls, true
		}
	}
	// 3. プロジェクトクラスの短縮名一致（Model / Controller / Request 等）
	for _, cls := range proj.Classes {
		if strings.ToLower(cls.Name) == lowerShort {
			return cls, true
		}
	}
	return runner.SymbolClass{}, false
}

func shortClassName(fqcn string) string {
	if idx := strings.LastIndexByte(fqcn, '\\'); idx >= 0 {
		return fqcn[idx+1:]
	}
	return fqcn
}

func collectClassCompletions(ctx Context, buf bufferSymbols, proj runner.ProjectSymbols, isLaravel bool) []Item {
	var out []Item
	query := ctx.Prefix
	forceFQCN := ctx.Kind == CtxUse || ctx.HasBackslash

	addProjectClass := func(cls runner.SymbolClass, extraBonus int) {
		sc, ok := matchClassSymbol(query, cls.Name, cls.FQCN, ctx.HasBackslash)
		if !ok {
			return
		}
		insert := cls.FQCN
		if !forceFQCN {
			if alias, imported := buf.aliasByFQCN[strings.ToLower(cls.FQCN)]; imported {
				insert = alias
			}
		}
		detail := cls.FQCN
		if detail == cls.Name {
			detail = cls.Category
		}
		out = append(out, Item{
			Label:      cls.Name,
			InsertText: insert,
			Detail:     detail,
			Kind:       KindFromCategory(cls.Category),
			score:      sc + extraBonus,
		})
	}

	// バッファ内クラス
	for _, cls := range buf.localClasses {
		addProjectClass(cls, 150)
	}

	// プロジェクト内クラス（Model / Controller / Request / Service 等）
	nsSet := make(map[string]struct{})
	for _, cls := range proj.Classes {
		bonus := 120
		switch cls.Category {
		case "model":
			bonus = 135
		case "controller", "request":
			bonus = 130
		case "resource", "service":
			bonus = 125
		}
		addProjectClass(cls, bonus)
		if idx := strings.LastIndexByte(cls.FQCN, '\\'); idx > 0 {
			ns := cls.FQCN[:idx+1]
			nsSet[ns] = struct{}{}
			// 上位名前空間（例: App\, App\Http\）も補完対象に追加
			parts := strings.Split(cls.FQCN[:idx], `\`)
			acc := ""
			for _, p := range parts {
				acc += p + `\`
				nsSet[acc] = struct{}{}
			}
		}
	}

	// 名前空間プレフィックス候補（App\Models\, App\Http\Controllers\, App\Http\Requests\ 等）
	for ns := range nsSet {
		if strings.EqualFold(ns, query) {
			continue
		}
		if sc, ok := matchScore(query, ns); ok {
			out = append(out, Item{
				Label:      ns,
				InsertText: ns,
				Detail:     "namespace",
				Kind:       KindNamespace,
				KeepOpen:   true,
				score:      sc + 85,
			})
		}
	}

	// Laravel Facade / コアクラス
	if isLaravel {
		for _, fc := range laravelFacades {
			sc, ok := matchClassSymbol(query, fc.name, fc.fqcn, ctx.HasBackslash)
			if !ok {
				continue
			}
			insert := fc.name
			if forceFQCN {
				insert = fc.fqcn
			}
			out = append(out, Item{
				Label:      fc.name,
				InsertText: insert,
				Detail:     fc.fqcn,
				Kind:       KindFacade,
				score:      sc + 100,
			})
		}
	}

	// PHP 標準クラス
	for _, cls := range phpBuiltinClasses {
		if sc, ok := matchScore(query, cls); ok {
			out = append(out, Item{
				Label:      cls,
				InsertText: cls,
				Detail:     "PHP",
				Kind:       KindClass,
				score:      sc + 45,
			})
		}
	}

	return out
}

func collectGeneralCompletions(ctx Context, buf bufferSymbols, proj runner.ProjectSymbols, isLaravel bool) []Item {
	// 1. クラス・モデル・コントローラ・リクエスト・ファサード
	out := collectClassCompletions(ctx, buf, proj, isLaravel)
	query := ctx.Prefix

	// 2. バッファ内ローカル関数
	for _, fn := range buf.localFuncs {
		if sc, ok := matchScore(query, fn); ok {
			out = append(out, Item{
				Label:      fn + "()",
				InsertText: fn + "(",
				Detail:     "local",
				Kind:       KindFunction,
				score:      sc + 145,
			})
		}
	}

	// 3. Laravel グローバルヘルパ
	if isLaravel {
		for _, fn := range laravelHelperFunctions {
			clean := strings.TrimSuffix(strings.TrimSuffix(fn, "()"), "(")
			if sc, ok := matchScore(query, clean); ok {
				out = append(out, Item{
					Label:      fn,
					InsertText: fn,
					Detail:     "Laravel",
					Kind:       KindFunction,
					score:      sc + 95,
				})
			}
		}
	}

	// 4. PHP 標準関数
	for _, fn := range phpBuiltinFunctions {
		clean := strings.TrimSuffix(strings.TrimSuffix(fn, "()"), "(")
		if sc, ok := matchScore(query, clean); ok {
			out = append(out, Item{
				Label:      fn,
				InsertText: fn,
				Detail:     "PHP",
				Kind:       KindFunction,
				score:      sc + 50,
			})
		}
	}

	// 5. PHP マジック定数・代表的な定数
	for _, c := range phpBuiltinConstants {
		if sc, ok := matchScore(query, c); ok {
			out = append(out, Item{
				Label:      c,
				InsertText: c,
				Detail:     "PHP",
				Kind:       KindConstant,
				score:      sc + 35,
			})
		}
	}

	// 6. PHP 型・リテラル
	for typ := range highlight.TypesAndLiterals {
		if sc, ok := matchScore(query, typ); ok {
			out = append(out, Item{
				Label:      typ,
				InsertText: typ,
				Detail:     "type",
				Kind:       KindType,
				score:      sc + 25,
			})
		}
	}

	// 7. PHP キーワード
	for kw := range highlight.Keywords {
		if sc, ok := matchScore(query, kw); ok {
			out = append(out, Item{
				Label:      kw,
				InsertText: kw,
				Detail:     "keyword",
				Kind:       KindKeyword,
				score:      sc + 20,
			})
		}
	}

	return out
}

func matchClassSymbol(query, shortName, fqcn string, preferFQCN bool) (int, bool) {
	if query == "" {
		return 100, true
	}
	if preferFQCN {
		if sc, ok := matchScore(query, fqcn); ok {
			return sc + 20, true
		}
		return matchScore(query, shortName)
	}
	scShort, okShort := matchScore(query, shortName)
	scFQCN, okFQCN := matchScore(query, fqcn)
	if okShort && okFQCN {
		if scShort+15 >= scFQCN {
			return scShort + 15, true
		}
		return scFQCN, true
	}
	if okShort {
		return scShort + 15, true
	}
	if okFQCN {
		return scFQCN - 10, true
	}
	return 0, false
}

// matchScore はクエリと候補文字列の一致度を返す（完全一致 > 先頭一致 > 単語境界頭文字 > 部分一致）。
func matchScore(query, target string) (int, bool) {
	if query == "" {
		return 100, true
	}
	if target == "" {
		return 0, false
	}
	qLower := strings.ToLower(query)
	tLower := strings.ToLower(target)

	if tLower == qLower {
		return 1000, true
	}
	if strings.HasPrefix(target, query) {
		return 900 - minInt(len(target), 80), true
	}
	if strings.HasPrefix(tLower, qLower) {
		return 850 - minInt(len(target), 80), true
	}
	if matchAcronym(qLower, target) {
		return 700 - minInt(len(target), 80), true
	}
	if idx := strings.Index(tLower, qLower); idx >= 0 {
		return 500 - minInt(idx*2, 120) - minInt(len(target), 80), true
	}
	return 0, false
}

// matchAcronym は CamelCase / snake_case / Namespace\Segment の単語頭文字一致を判定する。
// 例: "sur" -> "StoreUserRequest", "uc" -> "UserController", "am" -> "array_map"
func matchAcronym(qLower, target string) bool {
	if len(qLower) < 2 {
		return false
	}
	var initials []byte
	prevSep := true
	for i := 0; i < len(target); i++ {
		c := target[i]
		if c == '_' || c == '\\' {
			prevSep = true
			continue
		}
		isUpper := c >= 'A' && c <= 'Z'
		if prevSep || isUpper {
			if isUpper {
				initials = append(initials, c+'a'-'A')
			} else {
				initials = append(initials, c)
			}
			prevSep = false
		}
	}
	if len(initials) < len(qLower) {
		return false
	}
	return strings.HasPrefix(string(initials), qLower)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ---- 内蔵補完カタログ（PHP 標準・Laravel Tinker） ----

type facadeEntry struct {
	name string
	fqcn string
}

var laravelFacades = []facadeEntry{
	{name: "DB", fqcn: `Illuminate\Support\Facades\DB`},
	{name: "Auth", fqcn: `Illuminate\Support\Facades\Auth`},
	{name: "Cache", fqcn: `Illuminate\Support\Facades\Cache`},
	{name: "Config", fqcn: `Illuminate\Support\Facades\Config`},
	{name: "Log", fqcn: `Illuminate\Support\Facades\Log`},
	{name: "Route", fqcn: `Illuminate\Support\Facades\Route`},
	{name: "Schema", fqcn: `Illuminate\Support\Facades\Schema`},
	{name: "Storage", fqcn: `Illuminate\Support\Facades\Storage`},
	{name: "Http", fqcn: `Illuminate\Support\Facades\Http`},
	{name: "Validator", fqcn: `Illuminate\Support\Facades\Validator`},
	{name: "View", fqcn: `Illuminate\Support\Facades\View`},
	{name: "Request", fqcn: `Illuminate\Http\Request`},
	{name: "Response", fqcn: `Illuminate\Support\Facades\Response`},
	{name: "Session", fqcn: `Illuminate\Support\Facades\Session`},
	{name: "Mail", fqcn: `Illuminate\Support\Facades\Mail`},
	{name: "Queue", fqcn: `Illuminate\Support\Facades\Queue`},
	{name: "Event", fqcn: `Illuminate\Support\Facades\Event`},
	{name: "Gate", fqcn: `Illuminate\Support\Facades\Gate`},
	{name: "Hash", fqcn: `Illuminate\Support\Facades\Hash`},
	{name: "Crypt", fqcn: `Illuminate\Support\Facades\Crypt`},
	{name: "Artisan", fqcn: `Illuminate\Support\Facades\Artisan`},
	{name: "App", fqcn: `Illuminate\Support\Facades\App`},
	{name: "Bus", fqcn: `Illuminate\Support\Facades\Bus`},
	{name: "File", fqcn: `Illuminate\Support\Facades\File`},
	{name: "URL", fqcn: `Illuminate\Support\Facades\URL`},
	{name: "Notification", fqcn: `Illuminate\Support\Facades\Notification`},
	{name: "RateLimiter", fqcn: `Illuminate\Support\Facades\RateLimiter`},
	{name: "Process", fqcn: `Illuminate\Support\Facades\Process`},
	{name: "Str", fqcn: `Illuminate\Support\Str`},
	{name: "Arr", fqcn: `Illuminate\Support\Arr`},
	{name: "Carbon", fqcn: `Illuminate\Support\Carbon`},
	{name: "Collection", fqcn: `Illuminate\Support\Collection`},
}

var laravelHelperFunctions = []string{
	"app(", "auth()", "back()", "bcrypt(", "blank(", "broadcast(", "cache(", "collect(",
	"config(", "cookie(", "csrf_token()", "dd(", "dispatch(", "dump(", "env(", "event(",
	"fake()", "filled(", "info(", "logger(", "now()", "old(", "optional(", "policy(",
	"redirect(", "report(", "request()", "rescue(", "resolve(", "response(", "retry(",
	"route(", "session(", "tap(", "throw_if(", "throw_unless(", "today()", "trans(",
	"url(", "validator(", "value(", "view(", "with(",
	"base_path(", "app_path(", "config_path(", "database_path(", "public_path(", "resource_path(", "storage_path(",
}

var eloquentStaticMethods = []string{
	"all()", "find(", "findOrFail(", "findMany(", "first()", "firstOrFail()",
	"firstOrCreate(", "firstOrNew(", "updateOrCreate(",
	"where(", "whereIn(", "whereNotIn(", "whereNull(", "whereNotNull(", "whereHas(", "whereBetween(", "whereDate(", "orWhere(",
	"with(", "withCount(", "has(", "doesntHave(", "select(",
	"orderBy(", "orderByDesc(", "latest()", "oldest()", "limit(", "take(", "skip(", "offset(",
	"count()", "exists()", "doesntExist()", "sum(", "avg(", "min(", "max(", "pluck(", "value(",
	"get()", "paginate(", "simplePaginate(", "cursorPaginate(", "chunk(", "lazy()", "cursor()",
	"create(", "insert(", "upsert(", "destroy(", "query()", "factory()",
	"withTrashed()", "onlyTrashed()", "withoutGlobalScopes()", "toSql()",
}

var eloquentInstanceMethods = []string{
	"save()", "update(", "fill(", "forceFill(", "delete()", "forceDelete()", "restore()",
	"refresh()", "fresh()", "load(", "loadMissing(", "toArray()", "toJson()",
	"only(", "except(", "is(", "isNot(", "isDirty()", "isClean()", "wasChanged()",
	"getAttributes()", "getOriginal()", "getKey()", "getTable()", "replicate()", "touch()",
}

var eloquentBuilderMethods = []string{
	"where(", "whereIn(", "whereNotIn(", "whereNull(", "whereNotNull(", "whereHas(", "whereBetween(", "orWhere(",
	"with(", "withCount(", "select(", "orderBy(", "orderByDesc(", "latest()", "oldest()",
	"limit(", "take(", "skip(", "offset(", "groupBy(", "having(",
	"get()", "first()", "firstOrFail()", "count()", "exists()", "pluck(", "value(",
	"paginate(", "chunk(", "update(", "delete()", "toSql()", "toRawSql()", "dd()", "dump()",
}

var laravelCollectionMethods = []string{
	"all()", "map(", "filter(", "reject(", "reduce(", "each(", "pluck(", "where(", "whereIn(",
	"first()", "last()", "count()", "isEmpty()", "isNotEmpty()", "sum(", "avg(", "min(", "max(",
	"sortBy(", "sortByDesc(", "groupBy(", "keyBy(", "unique(", "values()", "keys()",
	"flatten(", "collapse()", "chunk(", "take(", "skip(", "slice(", "merge(",
	"push(", "put(", "pull(", "forget(", "contains(", "only(", "except(",
	"toArray()", "toJson()", "pipe(", "tap(", "dd()", "dump()",
}

var laravelRequestMethods = []string{
	"all()", "input(", "query(", "post(", "only(", "except(", "has(", "filled(",
	"boolean(", "integer(", "string(", "date(", "file(", "hasFile(",
	"header(", "bearerToken()", "ip()", "url()", "fullUrl()", "path()", "method()", "isMethod(",
	"route(", "user()", "validated()", "validate(", "merge(",
}

var carbonInstanceMethods = []string{
	"format(", "toDateString()", "toDateTimeString()", "toIso8601String()", "diffForHumans()",
	"addDays(", "subDays(", "addHours(", "subHours(", "addMinutes(", "addMonths(", "addYears(",
	"startOfDay()", "endOfDay()", "startOfMonth()", "endOfMonth()", "isToday()", "isPast()", "isFuture()",
	"timestamp", "copy()",
}

var laravelStaticMembers = map[string][]string{
	"db":           {"table(", "select(", "insert(", "update(", "delete(", "statement(", "raw(", "transaction(", "beginTransaction()", "commit()", "rollBack()", "connection(", "enableQueryLog()", "getQueryLog()", "listen("},
	"str":          {"camel(", "snake(", "kebab(", "studly(", "slug(", "contains(", "startsWith(", "endsWith(", "replace(", "limit(", "lower(", "upper(", "title(", "uuid()", "ulid()", "random(", "of(", "plural(", "singular(", "before(", "after(", "between(", "is(", "match(", "squish(", "trim("},
	"arr":          {"get(", "set(", "has(", "forget(", "only(", "except(", "pluck(", "first(", "last(", "flatten(", "dot(", "undot(", "wrap(", "collapse(", "where(", "map(", "keyBy(", "exists(", "isAssoc(", "shuffle("},
	"carbon":       {"now()", "today()", "tomorrow()", "yesterday()", "parse(", "create(", "createFromFormat(", "fromTimestamp("},
	"cache":        {"get(", "put(", "remember(", "rememberForever(", "forever(", "has(", "forget(", "flush()", "pull(", "increment(", "decrement(", "tags(", "store("},
	"http":         {"get(", "post(", "put(", "patch(", "delete(", "withHeaders(", "withToken(", "withBasicAuth(", "asJson()", "asForm()", "timeout(", "retry(", "fake("},
	"route":        {"getRoutes()", "current()", "currentRouteName()", "has(", "get(", "post(", "put(", "delete("},
	"storage":      {"disk(", "get(", "put(", "exists(", "missing(", "delete(", "files(", "allFiles(", "directories(", "url(", "path(", "size("},
	"auth":         {"user()", "id()", "check()", "guest()", "login(", "loginUsingId(", "logout()", "guard("},
	"log":          {"info(", "debug(", "warning(", "error(", "critical(", "notice(", "channel("},
	"config":       {"get(", "set(", "has(", "all()"},
	"schema":       {"hasTable(", "hasColumn(", "getColumnListing(", "getTables()", "create(", "table(", "dropIfExists("},
	"mail":         {"to(", "cc(", "bcc(", "send(", "queue(", "fake()"},
	"queue":        {"push(", "later(", "size(", "fake()"},
	"event":        {"dispatch(", "listen(", "fake()"},
	"gate":         {"allows(", "denies(", "forUser(", "authorize(", "define("},
	"hash":         {"make(", "check(", "needsRehash("},
	"validator":    {"make("},
	"view":         {"make(", "exists(", "share("},
	"session":      {"get(", "put(", "has(", "forget(", "flush()", "all()"},
	"artisan":      {"call(", "output()", "all()"},
	"app":          {"make(", "bound(", "environment()", "isLocal()", "isProduction()", "version()"},
	"url":          {"to(", "route(", "current()", "full()", "previous()", "signedRoute("},
	"file":         {"get(", "put(", "exists(", "delete(", "files(", "allFiles(", "directories("},
	"crypt":        {"encrypt(", "decrypt(", "encryptString(", "decryptString("},
	"notification": {"send(", "route(", "fake()"},
}

var phpClassConstants = map[string][]string{
	"pdo": {"FETCH_ASSOC", "FETCH_OBJ", "FETCH_NUM", "FETCH_COLUMN", "ATTR_ERRMODE", "ERRMODE_EXCEPTION"},
}

var phpSuperglobals = []string{
	"$this", "$_GET", "$_POST", "$_SERVER", "$_ENV", "$_COOKIE", "$_SESSION", "$_FILES", "$_REQUEST", "$GLOBALS",
}

var phpBuiltinFunctions = []string{
	// Array
	"array_map(", "array_filter(", "array_reduce(", "array_sum(", "array_merge(",
	"array_keys(", "array_values(", "array_slice(", "array_splice(", "array_chunk(",
	"array_column(", "array_combine(", "array_diff(", "array_intersect(", "array_unique(",
	"array_search(", "array_key_exists(", "array_push(", "array_pop(", "array_shift(",
	"array_unshift(", "array_reverse(", "array_flip(", "array_fill(", "array_pad(",
	"array_walk(", "in_array(", "count(", "sort(", "rsort(", "usort(", "asort(", "ksort(",
	"range(", "compact(", "extract(", "implode(", "explode(",
	// String
	"strlen(", "mb_strlen(", "substr(", "mb_substr(", "strpos(", "mb_strpos(",
	"str_contains(", "str_starts_with(", "str_ends_with(", "str_replace(", "str_ireplace(",
	"preg_match(", "preg_match_all(", "preg_replace(", "preg_split(",
	"sprintf(", "printf(", "trim(", "ltrim(", "rtrim(",
	"strtolower(", "strtoupper(", "mb_strtolower(", "mb_strtoupper(",
	"ucfirst(", "ucwords(", "str_pad(", "str_repeat(", "str_split(",
	"nl2br(", "htmlspecialchars(", "urlencode(", "urldecode(",
	"base64_encode(", "base64_decode(", "md5(", "sha1(", "hash(", "hash_hmac(", "number_format(",
	// JSON / Debug / Type
	"var_dump(", "print_r(", "var_export(", "json_encode(", "json_decode(",
	"serialize(", "unserialize(", "is_array(", "is_string(", "is_int(", "is_float(",
	"is_bool(", "is_null(", "is_numeric(", "is_object(", "is_callable(",
	"gettype(", "get_class(", "class_exists(", "method_exists(", "property_exists(",
	"function_exists(", "defined(", "define(",
	// File / Date / Math / System
	"file_get_contents(", "file_put_contents(", "file_exists(", "is_file(", "is_dir(",
	"scandir(", "glob(", "basename(", "dirname(", "realpath(", "pathinfo(",
	"time()", "microtime(", "date(", "strtotime(", "mktime(",
	"abs(", "ceil(", "floor(", "round(", "max(", "min(", "pow(", "sqrt(",
	"rand(", "random_int(", "intdiv(", "fmod(", "sleep(", "usleep(",
	"getenv(", "phpversion()", "phpinfo()", "memory_get_usage(",
}

var phpBuiltinClasses = []string{
	"DateTime", "DateTimeImmutable", "DateTimeZone", "DateInterval", "DatePeriod",
	"Exception", "RuntimeException", "InvalidArgumentException", "LogicException",
	"Throwable", "Error", "stdClass", "Closure", "Generator", "PDO",
	"SplFileInfo", "SplFileObject", "ArrayObject", "WeakMap",
	"BackedEnum", "UnitEnum", "ReflectionClass", "ReflectionMethod", "ReflectionFunction",
	"Stringable", "JsonSerializable", "Countable", "Iterator", "IteratorAggregate", "Traversable",
}

var phpBuiltinConstants = []string{
	"__DIR__", "__FILE__", "__LINE__", "__CLASS__", "__METHOD__", "__FUNCTION__", "__NAMESPACE__", "__TRAIT__",
	"PHP_EOL", "PHP_VERSION", "PHP_INT_MAX", "PHP_INT_MIN",
	"JSON_PRETTY_PRINT", "JSON_UNESCAPED_UNICODE", "JSON_THROW_ON_ERROR", "JSON_UNESCAPED_SLASHES",
}
