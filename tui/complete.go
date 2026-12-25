package tui

import (
	"regexp"
	"sort"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"

	"phpgo/highlight"
	"phpgo/runner"
)

type completionKind uint8

const (
	compModel completionKind = iota
	compController
	compRequest
	compResource
	compService
	compJob
	compEvent
	compListener
	compPolicy
	compMail
	compNotify
	compCommand
	compMiddleware
	compRule
	compProvider
	compFacade
	compClass
	compInterface
	compTrait
	compEnum
	compNamespace
	compMethod
	compFunction
	compVariable
	compConstant
	compProperty
	compKeyword
	compType
)

type compKindMeta struct {
	badge string
	style lipgloss.Style
}

var compKindStyles = [...]compKindMeta{
	compModel:      {badge: "Model", style: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("42"))},
	compController: {badge: "Ctrl ", style: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("51"))},
	compRequest:    {badge: "Req  ", style: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("214"))},
	compResource:   {badge: "Res  ", style: lipgloss.NewStyle().Foreground(lipgloss.Color("75"))},
	compService:    {badge: "Svc  ", style: lipgloss.NewStyle().Foreground(lipgloss.Color("141"))},
	compJob:        {badge: "Job  ", style: lipgloss.NewStyle().Foreground(lipgloss.Color("215"))},
	compEvent:      {badge: "Event", style: lipgloss.NewStyle().Foreground(lipgloss.Color("213"))},
	compListener:   {badge: "Listn", style: lipgloss.NewStyle().Foreground(lipgloss.Color("213"))},
	compPolicy:     {badge: "Pol  ", style: lipgloss.NewStyle().Foreground(lipgloss.Color("179"))},
	compMail:       {badge: "Mail ", style: lipgloss.NewStyle().Foreground(lipgloss.Color("117"))},
	compNotify:     {badge: "Notif", style: lipgloss.NewStyle().Foreground(lipgloss.Color("117"))},
	compCommand:    {badge: "Cmd  ", style: lipgloss.NewStyle().Foreground(lipgloss.Color("114"))},
	compMiddleware: {badge: "Mid  ", style: lipgloss.NewStyle().Foreground(lipgloss.Color("180"))},
	compRule:       {badge: "Rule ", style: lipgloss.NewStyle().Foreground(lipgloss.Color("214"))},
	compProvider:   {badge: "Prov ", style: lipgloss.NewStyle().Foreground(lipgloss.Color("244"))},
	compFacade:     {badge: "Facad", style: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220"))},
	compClass:      {badge: "Class", style: lipgloss.NewStyle().Foreground(lipgloss.Color("80"))},
	compInterface:  {badge: "Intf ", style: lipgloss.NewStyle().Foreground(lipgloss.Color("80"))},
	compTrait:      {badge: "Trait", style: lipgloss.NewStyle().Foreground(lipgloss.Color("80"))},
	compEnum:       {badge: "Enum ", style: lipgloss.NewStyle().Foreground(lipgloss.Color("81"))},
	compNamespace:  {badge: "Ns   ", style: lipgloss.NewStyle().Foreground(lipgloss.Color("245"))},
	compMethod:     {badge: "Mthd ", style: lipgloss.NewStyle().Foreground(lipgloss.Color("221"))},
	compFunction:   {badge: "Func ", style: lipgloss.NewStyle().Foreground(lipgloss.Color("221"))},
	compVariable:   {badge: "Var  ", style: lipgloss.NewStyle().Foreground(lipgloss.Color("117"))},
	compConstant:   {badge: "Const", style: lipgloss.NewStyle().Foreground(lipgloss.Color("81"))},
	compProperty:   {badge: "Prop ", style: lipgloss.NewStyle().Foreground(lipgloss.Color("117"))},
	compKeyword:    {badge: "Kw   ", style: lipgloss.NewStyle().Foreground(lipgloss.Color("176"))},
	compType:       {badge: "Type ", style: lipgloss.NewStyle().Foreground(lipgloss.Color("75"))},
}

func completionKindFromCategory(cat string) completionKind {
	switch cat {
	case "model":
		return compModel
	case "controller":
		return compController
	case "request":
		return compRequest
	case "resource":
		return compResource
	case "service":
		return compService
	case "job":
		return compJob
	case "event":
		return compEvent
	case "listener":
		return compListener
	case "policy":
		return compPolicy
	case "mail":
		return compMail
	case "notification":
		return compNotify
	case "command":
		return compCommand
	case "middleware":
		return compMiddleware
	case "rule":
		return compRule
	case "provider":
		return compProvider
	case "facade":
		return compFacade
	case "interface":
		return compInterface
	case "trait":
		return compTrait
	case "enum":
		return compEnum
	default:
		return compClass
	}
}

// completionItem はポップアップに表示する 1 候補。
type completionItem struct {
	Label      string
	InsertText string
	Detail     string
	Kind       completionKind
	KeepOpen   bool
	score      int
}

const (
	maxCompletionItems   = 50
	maxPopupVisibleItems = 8
)

// completionState はエディタ入力中の補完ポップアップ状態を保持する。
type completionState struct {
	open         bool
	manual       bool
	items        []completionItem
	selected     int
	scrollTop    int
	replaceStart int
	replaceEnd   int
	prefix       string
}

func (c *completionState) close() {
	c.open = false
	c.manual = false
	c.items = nil
	c.selected = 0
	c.scrollTop = 0
	c.replaceStart = 0
	c.replaceEnd = 0
	c.prefix = ""
}

func (c *completionState) move(delta int) {
	if !c.open || len(c.items) == 0 {
		return
	}
	n := len(c.items)
	c.selected = (c.selected + delta) % n
	if c.selected < 0 {
		c.selected += n
	}
	c.ensureVisible()
}

func (c *completionState) ensureVisible() {
	if c.selected < c.scrollTop {
		c.scrollTop = c.selected
	}
	if c.selected >= c.scrollTop+maxPopupVisibleItems {
		c.scrollTop = c.selected - maxPopupVisibleItems + 1
	}
	maxTop := len(c.items) - maxPopupVisibleItems
	if maxTop < 0 {
		maxTop = 0
	}
	if c.scrollTop > maxTop {
		c.scrollTop = maxTop
	}
	if c.scrollTop < 0 {
		c.scrollTop = 0
	}
}

func (c *completionState) current() (completionItem, bool) {
	if !c.open || len(c.items) == 0 || c.selected < 0 || c.selected >= len(c.items) {
		return completionItem{}, false
	}
	return c.items[c.selected], true
}

type completionCtxKind uint8

const (
	ctxNone completionCtxKind = iota
	ctxGeneral
	ctxVariable
	ctxClassName
	ctxUse
	ctxStaticMember
	ctxInstanceMember
)

type completionContext struct {
	kind         completionCtxKind
	prefix       string
	receiver     string
	replaceStart int
	replaceEnd   int
	hasBackslash bool
}

// extractCompletionContext はカーソル直前の入力文脈を解析する。
func extractCompletionContext(hl highlight.Lines, row, col int, manual bool) completionContext {
	if row < 0 || row >= len(hl.Runes) {
		return completionContext{}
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
			return completionContext{}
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
			return completionContext{}
		}
		return completionContext{
			kind:         ctxVariable,
			prefix:       prefix,
			replaceStart: start,
			replaceEnd:   col,
		}
	}

	// メンバ補完（:: / -> / ?->）の判定
	beforeIdent := skipHorizSpacesBackward(line, identStart)
	if beforeIdent >= 2 && line[beforeIdent-2] == ':' && line[beforeIdent-1] == ':' {
		recv := extractReceiverBefore(line, beforeIdent-2)
		if recv != "" {
			return completionContext{
				kind:         ctxStaticMember,
				prefix:       string(line[identStart:col]),
				receiver:     recv,
				replaceStart: identStart,
				replaceEnd:   col,
			}
		}
	}
	if beforeIdent >= 2 && line[beforeIdent-2] == '-' && line[beforeIdent-1] == '>' {
		opStart := beforeIdent - 2
		if opStart > 0 && line[opStart-1] == '?' {
			opStart--
		}
		recv := extractReceiverBefore(line, opStart)
		return completionContext{
			kind:         ctxInstanceMember,
			prefix:       string(line[identStart:col]),
			receiver:     recv,
			replaceStart: identStart,
			replaceEnd:   col,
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
			return completionContext{}
		}
		return completionContext{
			kind:         ctxClassName,
			prefix:       prefix,
			replaceStart: replaceStart,
			replaceEnd:   col,
			hasBackslash: hasBackslash,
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
			return completionContext{}
		}
		return completionContext{
			kind:         ctxUse,
			prefix:       prefix,
			replaceStart: replaceStart,
			replaceEnd:   col,
			hasBackslash: hasBackslash,
		}
	case "new", "extends", "implements", "instanceof":
		if !manual && len(prefix) < 1 && !hasBackslash {
			return completionContext{}
		}
		return completionContext{
			kind:         ctxClassName,
			prefix:       prefix,
			replaceStart: replaceStart,
			replaceEnd:   col,
			hasBackslash: hasBackslash,
		}
	}

	if hasBackslash {
		return completionContext{
			kind:         ctxClassName,
			prefix:       prefix,
			replaceStart: replaceStart,
			replaceEnd:   col,
			hasBackslash: true,
		}
	}

	if !manual && len([]rune(prefix)) < 2 {
		return completionContext{}
	}
	return completionContext{
		kind:         ctxGeneral,
		prefix:       prefix,
		replaceStart: replaceStart,
		replaceEnd:   col,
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

// buildCompletions は現在の文脈・バッファ・プロジェクトシンボルからランク付け済み候補一覧を生成する。
func buildCompletions(
	code string,
	hl highlight.Lines,
	row, col int,
	manual bool,
	isLaravel bool,
	proj runner.ProjectSymbols,
) (completionContext, []completionItem) {
	ctx := extractCompletionContext(hl, row, col, manual)
	if ctx.kind == ctxNone {
		return ctx, nil
	}

	buf := analyzeBufferSymbols(code)
	var raw []completionItem

	switch ctx.kind {
	case ctxVariable:
		raw = collectVariableCompletions(ctx.prefix, buf, manual)
	case ctxStaticMember:
		raw = collectStaticMemberCompletions(ctx.receiver, ctx.prefix, buf, proj, isLaravel)
	case ctxInstanceMember:
		raw = collectInstanceMemberCompletions(ctx.receiver, ctx.prefix, buf, proj, isLaravel)
	case ctxUse, ctxClassName:
		raw = collectClassCompletions(ctx, buf, proj, isLaravel)
	case ctxGeneral:
		raw = collectGeneralCompletions(ctx, buf, proj, isLaravel)
	}

	if len(raw) == 0 {
		return ctx, nil
	}

	// 重複排除（同一 Label + InsertText + Kind は最高スコアを採用）
	type dedupKey struct {
		label  string
		insert string
		kind   completionKind
	}
	best := make(map[dedupKey]completionItem, len(raw))
	for _, it := range raw {
		k := dedupKey{label: it.Label, insert: it.InsertText, kind: it.Kind}
		if prev, ok := best[k]; !ok || it.score > prev.score {
			best[k] = it
		}
	}

	items := make([]completionItem, 0, len(best))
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
		strings.EqualFold(items[0].InsertText, ctx.prefix) {
		return ctx, nil
	}

	return ctx, items
}

func collectVariableCompletions(prefix string, buf bufferSymbols, manual bool) []completionItem {
	var out []completionItem
	query := strings.TrimPrefix(prefix, "$")

	for _, v := range buf.vars {
		// いま入力中の未確定変数そのものだけは（他に同じ名前が無ければ）ノイズになりやすいが、
		// 既存変数に一致するものは候補へ残す
		if !manual && v == prefix {
			continue
		}
		if sc, ok := matchScore(query, strings.TrimPrefix(v, "$")); ok {
			detail := "local"
			if typ, has := buf.varTypes[v]; has {
				detail = typ
			}
			out = append(out, completionItem{
				Label:      v,
				InsertText: v,
				Detail:     detail,
				Kind:       compVariable,
				score:      sc + 150,
			})
		}
	}

	for _, sg := range phpSuperglobals {
		if sc, ok := matchScore(query, strings.TrimPrefix(sg, "$")); ok {
			out = append(out, completionItem{
				Label:      sg,
				InsertText: sg,
				Detail:     "PHP",
				Kind:       compVariable,
				score:      sc + 50,
			})
		}
	}
	return out
}

func collectStaticMemberCompletions(receiver, prefix string, buf bufferSymbols, proj runner.ProjectSymbols, isLaravel bool) []completionItem {
	var out []completionItem
	cls, foundProj := resolveSymbolClass(receiver, buf, proj)

	addMethod := func(name, detail string, bonus int) {
		clean := strings.TrimSuffix(strings.TrimSuffix(name, "()"), "(")
		if sc, ok := matchScore(prefix, clean); ok {
			out = append(out, completionItem{
				Label:      name,
				InsertText: name,
				Detail:     detail,
				Kind:       compMethod,
				score:      sc + bonus,
			})
		}
	}
	addConst := func(name, detail string, bonus int) {
		if sc, ok := matchScore(prefix, name); ok {
			out = append(out, completionItem{
				Label:      name,
				InsertText: name,
				Detail:     detail,
				Kind:       compConstant,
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
		out = append(out, completionItem{
			Label:      "class",
			InsertText: "class",
			Detail:     "PHP",
			Kind:       compKeyword,
			score:      sc + 30,
		})
	}
	return out
}

func collectInstanceMemberCompletions(receiver, prefix string, buf bufferSymbols, proj runner.ProjectSymbols, isLaravel bool) []completionItem {
	var out []completionItem

	addMethod := func(name, detail string, bonus int) {
		clean := strings.TrimSuffix(strings.TrimSuffix(name, "()"), "(")
		if sc, ok := matchScore(prefix, clean); ok {
			out = append(out, completionItem{
				Label:      name,
				InsertText: name,
				Detail:     detail,
				Kind:       compMethod,
				score:      sc + bonus,
			})
		}
	}
	addProp := func(name, detail string, bonus int) {
		if sc, ok := matchScore(prefix, name); ok {
			out = append(out, completionItem{
				Label:      name,
				InsertText: name,
				Detail:     detail,
				Kind:       compProperty,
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

func collectClassCompletions(ctx completionContext, buf bufferSymbols, proj runner.ProjectSymbols, isLaravel bool) []completionItem {
	var out []completionItem
	query := ctx.prefix
	forceFQCN := ctx.kind == ctxUse || ctx.hasBackslash

	addProjectClass := func(cls runner.SymbolClass, extraBonus int) {
		sc, ok := matchClassSymbol(query, cls.Name, cls.FQCN, ctx.hasBackslash)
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
		out = append(out, completionItem{
			Label:      cls.Name,
			InsertText: insert,
			Detail:     detail,
			Kind:       completionKindFromCategory(cls.Category),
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
			out = append(out, completionItem{
				Label:      ns,
				InsertText: ns,
				Detail:     "namespace",
				Kind:       compNamespace,
				KeepOpen:   true,
				score:      sc + 85,
			})
		}
	}

	// Laravel Facade / コアクラス
	if isLaravel {
		for _, fc := range laravelFacades {
			sc, ok := matchClassSymbol(query, fc.name, fc.fqcn, ctx.hasBackslash)
			if !ok {
				continue
			}
			insert := fc.name
			if forceFQCN {
				insert = fc.fqcn
			}
			out = append(out, completionItem{
				Label:      fc.name,
				InsertText: insert,
				Detail:     fc.fqcn,
				Kind:       compFacade,
				score:      sc + 100,
			})
		}
	}

	// PHP 標準クラス
	for _, cls := range phpBuiltinClasses {
		if sc, ok := matchScore(query, cls); ok {
			out = append(out, completionItem{
				Label:      cls,
				InsertText: cls,
				Detail:     "PHP",
				Kind:       compClass,
				score:      sc + 45,
			})
		}
	}

	return out
}

func collectGeneralCompletions(ctx completionContext, buf bufferSymbols, proj runner.ProjectSymbols, isLaravel bool) []completionItem {
	// 1. クラス・モデル・コントローラ・リクエスト・ファサード
	out := collectClassCompletions(ctx, buf, proj, isLaravel)
	query := ctx.prefix

	// 2. バッファ内ローカル関数
	for _, fn := range buf.localFuncs {
		if sc, ok := matchScore(query, fn); ok {
			out = append(out, completionItem{
				Label:      fn + "()",
				InsertText: fn + "(",
				Detail:     "local",
				Kind:       compFunction,
				score:      sc + 145,
			})
		}
	}

	// 3. Laravel グローバルヘルパ
	if isLaravel {
		for _, fn := range laravelHelperFunctions {
			clean := strings.TrimSuffix(strings.TrimSuffix(fn, "()"), "(")
			if sc, ok := matchScore(query, clean); ok {
				out = append(out, completionItem{
					Label:      fn,
					InsertText: fn,
					Detail:     "Laravel",
					Kind:       compFunction,
					score:      sc + 95,
				})
			}
		}
	}

	// 4. PHP 標準関数
	for _, fn := range phpBuiltinFunctions {
		clean := strings.TrimSuffix(strings.TrimSuffix(fn, "()"), "(")
		if sc, ok := matchScore(query, clean); ok {
			out = append(out, completionItem{
				Label:      fn,
				InsertText: fn,
				Detail:     "PHP",
				Kind:       compFunction,
				score:      sc + 50,
			})
		}
	}

	// 5. PHP マジック定数・代表的な定数
	for _, c := range phpBuiltinConstants {
		if sc, ok := matchScore(query, c); ok {
			out = append(out, completionItem{
				Label:      c,
				InsertText: c,
				Detail:     "PHP",
				Kind:       compConstant,
				score:      sc + 35,
			})
		}
	}

	// 6. PHP 型・リテラル
	for typ := range highlight.TypesAndLiterals {
		if sc, ok := matchScore(query, typ); ok {
			out = append(out, completionItem{
				Label:      typ,
				InsertText: typ,
				Detail:     "type",
				Kind:       compType,
				score:      sc + 25,
			})
		}
	}

	// 7. PHP キーワード
	for kw := range highlight.Keywords {
		if sc, ok := matchScore(query, kw); ok {
			out = append(out, completionItem{
				Label:      kw,
				InsertText: kw,
				Detail:     "keyword",
				Kind:       compKeyword,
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
