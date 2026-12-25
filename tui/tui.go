package tui

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/atotto/clipboard"

	"phpgo/highlight"
	"phpgo/runner"
	"phpgo/wiredrawing/inputter"
)

const (
	defaultPlaceholder    = "// PHPコードを入力し、Ctrl+X（F5 / Ctrl+R / Alt+Enter）で実行\n// 例:\n// $items = [1, 2, 3];\n// var_dump(array_sum($items));"
	maxUndoEntries        = 100
	streamCoalesceWindow  = 16 * time.Millisecond
)

// ExecFunc は PHP 実行関数の差し替えポイント（テスト用）。
type ExecFunc func(s runner.Settings, code, mode string, out runner.Output, ctl *runner.Control) (runner.Result, error)

// ListContainersFunc は Docker コンテナ一覧取得関数の差し替えポイント（テスト用）。
type ListContainersFunc func(s runner.Settings) ([]runner.Container, string, error)

// ScanSymbolsFunc はプロジェクト／Laravel シンボル収集関数の差し替えポイント（テスト用）。
type ScanSymbolsFunc func(s runner.Settings) (runner.ProjectSymbols, error)

// Options は Bubble Tea TUI の起動オプション。
type Options struct {
	SaveFile string
	Layout   LayoutMode
	RatioPct int
}

type focusPane int

const (
	focusEditor focusPane = iota
	focusOutput
	focusCommand
)

// runStream はバックグラウンドで走る PHP プロセスの出力と完了を Bubble Tea へ橋渡しする。
type runStream struct {
	id      uint64
	mu      sync.Mutex
	pending strings.Builder
	notify  chan struct{}
	done    chan runFinishedMsg
}

func newRunStream(id uint64) *runStream {
	return &runStream{
		id:     id,
		notify: make(chan struct{}, 1),
		done:   make(chan runFinishedMsg, 1),
	}
}

func (s *runStream) append(chunk string) {
	if chunk == "" {
		return
	}
	s.mu.Lock()
	s.pending.WriteString(chunk)
	s.mu.Unlock()
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

func (s *runStream) drain() string {
	s.mu.Lock()
	select {
	case <-s.notify:
	default:
	}
	chunk := s.pending.String()
	s.pending.Reset()
	s.mu.Unlock()
	return chunk
}

func (s *runStream) finish(msg runFinishedMsg) {
	s.done <- msg
}

type runOutputMsg struct {
	runID  uint64
	chunk  string
	stream *runStream
}

type runFinishedMsg struct {
	runID       uint64
	tail        string
	statusColor string
	statusText  string
}

type containersMsg struct {
	containers []runner.Container
	ctx        string
	err        error
}

type symbolsLoadedMsg struct {
	key     string
	symbols runner.ProjectSymbols
	err     error
	manual  bool
}

// App は Bubble Tea v2 ベースの分割レイアウト TUI モデル。
// 既定は 左: PHP ソース入力エディタ / 右: 実行結果出力 で、
// 4パターン（左右・左右反転・上下・上下反転）の配置変更と分割比率の調整に対応する。
type App struct {
	session    *inputter.Session
	saveFile   string
	execFn     ExecFunc
	listDockFn ListContainersFunc
	scanSymFn  ScanSymbolsFunc

	layout   LayoutMode
	ratioPct int
	width    int
	height   int
	geom     layoutGeometry

	focus      focusPane
	cmdVisible bool

	editor   textarea.Model
	output   outputPane
	cmdInput textinput.Model

	outputRaw       strings.Builder
	statusText      string
	statusColor     string
	clipboardBuf    string
	undoStack       []string
	redoStack       []string
	lastEditorValue string

	footerCacheWidth   int
	footerCacheHeight  int
	footerCacheRunning bool
	footerCacheLine    string

	highlightSrc   string
	highlightLen   int
	highlightLines highlight.Lines

	projectSymbols runner.ProjectSymbols
	symbolsKey     string
	comp           completionState

	mu        sync.Mutex
	running   bool
	quitting  bool
	runID     uint64
	activeCtl *runner.Control
	runDone   chan struct{}
}

// Run は Bubble Tea v2 ベースの TUI を起動する。
func Run(session *inputter.Session, opts Options) error {
	app := New(session, opts)
	p := tea.NewProgram(app)
	_, err := p.Run()
	app.WaitStopOnExit()
	return err
}

// New は Bubble Tea TUI モデルを組み立てる。
func New(session *inputter.Session, opts Options) *App {
	saveFile := opts.SaveFile
	if saveFile == "" {
		saveFile = "save.php"
	}
	ratioPct := opts.RatioPct
	if ratioPct == 0 {
		ratioPct = DefaultRatioPct
	}
	ratioPct = ClampRatio(ratioPct)

	// TUI は once 方式で入力バッファ全体を実行する。
	session.Mode = "once"
	if session.Eval == "" {
		session.Eval = "code"
	}

	ed := textarea.New()
	ed.Placeholder = defaultPlaceholder
	ed.ShowLineNumbers = true
	ed.CharLimit = 0
	ed.MaxHeight = 0
	ed.MaxWidth = 0
	ed.Prompt = ""
	edStyles := textarea.DefaultDarkStyles()
	edStyles.Focused.Text = lipgloss.NewStyle()
	edStyles.Focused.CursorLine = lipgloss.NewStyle()
	edStyles.Focused.LineNumber = styleGray
	edStyles.Focused.CursorLineNumber = styleCyan
	edStyles.Blurred.Text = lipgloss.NewStyle()
	edStyles.Blurred.CursorLine = lipgloss.NewStyle()
	edStyles.Blurred.LineNumber = styleGray
	edStyles.Blurred.CursorLineNumber = styleGray
	edStyles.Focused.Placeholder = styleGray
	edStyles.Blurred.Placeholder = styleGray
	ed.SetStyles(edStyles)
	ed.Focus()

	ci := textinput.New()
	ci.Prompt = ""
	ci.Placeholder = ":help / :layout / :ratio / :set / :save / :load"
	ci.CharLimit = 512
	ciStyles := textinput.DefaultDarkStyles()
	ciStyles.Focused.Text = styleCmdBar
	ciStyles.Focused.Placeholder = styleGray.Background(lipgloss.Color("236"))
	ciStyles.Blurred.Text = styleCmdBar
	ci.SetStyles(ciStyles)

	a := &App{
		session:     session,
		saveFile:    saveFile,
		execFn:      runner.Execute,
		listDockFn:  runner.ListContainers,
		scanSymFn:   runner.ScanProjectSymbols,
		layout:      opts.Layout,
		ratioPct:    ratioPct,
		width:       120,
		height:      32,
		focus:       focusEditor,
		editor:      ed,
		output:      newOutputPane(40, 20),
		cmdInput:    ci,
		statusText:  "待機中",
		statusColor: "gray",
	}
	// ローカルプロジェクトは起動直後から即座に補完できるよう軽量スキャンを行う
	if session.Settings.Target == "local" {
		if sym, err := a.scanSymFn(session.Settings); err == nil {
			a.projectSymbols = sym
			a.symbolsKey = a.currentSymbolsKey()
		}
	}
	a.relayout()
	a.showWelcome()
	return a
}

// Init は Bubble Tea 起動時の初期コマンドを返す。
func (a *App) Init() tea.Cmd {
	if a.symbolsKey != a.currentSymbolsKey() {
		return tea.Batch(textarea.Blink, a.loadSymbolsCmd(false))
	}
	return textarea.Blink
}

// WaitStopOnExit は終了時に実行中の PHP プロセスを停止し、完了を最大2秒待つ。
func (a *App) WaitStopOnExit() {
	a.mu.Lock()
	a.quitting = true
	ctl := a.activeCtl
	done := a.runDone
	a.mu.Unlock()

	if ctl != nil {
		ctl.Stop(runner.ReasonStopped)
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
}

// Layout は現在のパネル配置を返す。
func (a *App) Layout() LayoutMode {
	return a.layout
}

// RatioPct は現在の入力パネル比率（%）を返す。
func (a *App) RatioPct() int {
	return a.ratioPct
}

// Geometry は現在計算されているペイン矩形を返す。
func (a *App) Geometry() layoutGeometry {
	return a.geom
}

// EditorText は現在の入力エディタ文字列を返す。
func (a *App) EditorText() string {
	return a.editor.Value()
}

// SetEditorText は入力エディタの文字列を置き換える。
func (a *App) SetEditorText(s string) {
	a.comp.close()
	a.pushUndoSnapshot()
	a.editor.SetValue(s)
	a.lastEditorValue = a.editor.Value()
}

// SetProjectSymbols はテスト等でプロジェクト補完シンボルを直接設定する。
func (a *App) SetProjectSymbols(sym runner.ProjectSymbols) {
	a.projectSymbols = sym
	a.symbolsKey = a.currentSymbolsKey()
}

// ProjectSymbols は現在読み込まれているプロジェクト補完シンボルを返す。
func (a *App) ProjectSymbols() runner.ProjectSymbols {
	return a.projectSymbols
}

// OutputText は現在の出力ペインの生文字列（ANSI 含む）を返す。
func (a *App) OutputText() string {
	return a.outputRaw.String()
}

// IsRunning は PHP が実行中かどうかを返す。
func (a *App) IsRunning() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.running
}

// Status は現在のステータス色とメッセージを返す（スレッドセーフ）。
func (a *App) Status() (string, string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.statusColor, a.statusText
}

// Update は Bubble Tea のイベント処理を行う。
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.comp.close()
		a.width = msg.Width
		a.height = msg.Height
		a.relayout()
		return a, nil

	case runOutputMsg:
		a.mu.Lock()
		match := a.runID == msg.runID
		a.mu.Unlock()
		if !match {
			return a, nil
		}
		if msg.chunk != "" {
			follow := a.focus != focusOutput || a.output.AtBottom()
			a.appendOutputChunk(msg.chunk, follow)
		}
		return a, waitStreamCmd(msg.stream)

	case runFinishedMsg:
		a.mu.Lock()
		if a.runID != msg.runID {
			a.mu.Unlock()
			return a, nil
		}
		a.running = false
		a.activeCtl = nil
		a.mu.Unlock()

		follow := a.focus != focusOutput || a.output.AtBottom()
		if msg.tail != "" {
			a.appendOutputChunk(msg.tail, follow)
		}
		a.setStatus(msg.statusColor, msg.statusText)
		return a, nil

	case containersMsg:
		if msg.err != nil {
			a.setOutputError(msg.err.Error())
			return a, nil
		}
		var b strings.Builder
		b.WriteString(styleCyan.Render("Docker context: "+msg.ctx) + "\n")
		if len(msg.containers) == 0 {
			b.WriteString("  起動中のコンテナはありません。\n")
		} else {
			for _, c := range msg.containers {
				b.WriteString(fmt.Sprintf("  %s %s %s\n",
					styleWhite.Render(fmt.Sprintf("%-32s", c.Name)),
					styleGray.Render(fmt.Sprintf("%-14s", c.ID)),
					c.Image,
				))
			}
		}
		b.WriteString("\n" + styleGray.Render(":set docker-container <名前> で実行先にできます。"))
		a.setOutputContent(b.String(), true)
		a.setStatus("cyan", fmt.Sprintf("コンテナ %d 件", len(msg.containers)))
		return a, nil

	case symbolsLoadedMsg:
		if msg.key != a.currentSymbolsKey() {
			return a, nil
		}
		if msg.err != nil {
			if msg.manual {
				a.setOutputError(fmt.Sprintf("シンボル取得に失敗しました: %v", msg.err))
			}
			return a, nil
		}
		a.projectSymbols = msg.symbols
		a.symbolsKey = msg.key
		if a.comp.open {
			a.refreshCompletion(a.comp.manual)
		}
		if msg.manual {
			a.showSymbols()
		}
		return a, nil

	case tea.PasteMsg:
		a.comp.close()
		if a.cmdVisible {
			var cmd tea.Cmd
			a.cmdInput, cmd = a.cmdInput.Update(msg)
			return a, cmd
		}
		if a.focus == focusEditor {
			before := a.lastEditorValue
			normalized := string(normalizeLineEndings([]byte(msg.Content)))
			a.editor.InsertString(normalized)
			after := a.editor.Value()
			if after != before {
				a.recordUndo(before, after)
			}
		}
		return a, nil

	case tea.MouseWheelMsg:
		m := msg.Mouse()
		if a.geom.Output.Contains(m.X, m.Y) || a.focus == focusOutput {
			switch m.Button {
			case tea.MouseWheelUp:
				a.output.ScrollUp(3)
			case tea.MouseWheelDown:
				a.output.ScrollDown(3)
			}
		}
		return a, nil

	case tea.MouseClickMsg:
		m := msg.Mouse()
		if m.Button != tea.MouseLeft {
			return a, nil
		}
		a.comp.close()
		if a.cmdVisible && m.Y == a.geom.BodyY+a.geom.BodyH {
			a.setFocus(focusCommand)
			return a, nil
		}
		if a.geom.Editor.Contains(m.X, m.Y) {
			if a.cmdVisible {
				a.hideCommandBar()
			}
			a.setFocus(focusEditor)
			return a, nil
		}
		if a.geom.Output.Contains(m.X, m.Y) {
			if a.cmdVisible {
				a.hideCommandBar()
			}
			a.setFocus(focusOutput)
			return a, nil
		}
		return a, nil

	case tea.KeyPressMsg:
		return a.handleKey(msg)
	}

	// カーソル点滅などの内部メッセージをアクティブな入力へ中継
	if a.cmdVisible {
		var cmd tea.Cmd
		a.cmdInput, cmd = a.cmdInput.Update(msg)
		return a, cmd
	}
	if a.focus == focusEditor {
		var cmd tea.Cmd
		a.editor, cmd = a.editor.Update(msg)
		return a, cmd
	}
	return a, nil
}

// isRunKey は Ctrl+X・F5・Ctrl+R・Ctrl+J・Alt+Enter（テンキー含む）を判定する。
func isRunKey(msg tea.KeyPressMsg) bool {
	k := msg.Key()
	noExtraMod := !k.Mod.Contains(tea.ModAlt) &&
		!k.Mod.Contains(tea.ModSuper) &&
		!k.Mod.Contains(tea.ModHyper) &&
		!k.Mod.Contains(tea.ModMeta)
	if (k.Code == 'x' || k.Code == 'X') && k.Mod.Contains(tea.ModCtrl) && !k.Mod.Contains(tea.ModShift) && noExtraMod {
		return true
	}
	if (k.Code == tea.KeyEnter || k.Code == tea.KeyKpEnter) &&
		k.Mod.Contains(tea.ModAlt) && !k.Mod.Contains(tea.ModCtrl) {
		return true
	}
	switch msg.String() {
	case "ctrl+x", "alt+enter", "alt+kpenter", "f5", "ctrl+r", "ctrl+j":
		return true
	}
	return false
}

// isCommandBarKey は F2・Ctrl+O および Ctrl+:（US 配列の Ctrl+Shift+; を含む）を判定する。
func isCommandBarKey(msg tea.KeyPressMsg) bool {
	k := msg.Key()
	noExtraMod := !k.Mod.Contains(tea.ModAlt) &&
		!k.Mod.Contains(tea.ModSuper) &&
		!k.Mod.Contains(tea.ModHyper) &&
		!k.Mod.Contains(tea.ModMeta)

	if k.Code == tea.KeyF2 && !k.Mod.Contains(tea.ModCtrl) && !k.Mod.Contains(tea.ModShift) && noExtraMod {
		return true
	}
	if k.Mod.Contains(tea.ModCtrl) && noExtraMod {
		// Ctrl+O: 古い端末・JIS/US 配列を問わず確実に届く F2 エイリアス
		if (k.Code == 'o' || k.Code == 'O') && !k.Mod.Contains(tea.ModShift) {
			return true
		}
		// Kitty 拡張プロトコル等で ShiftedCode=':' が通知される場合（US 配列の Ctrl+Shift+; 等）
		if k.ShiftedCode == ':' && k.Mod.Contains(tea.ModShift) {
			return true
		}
		// JIS 配列の Ctrl+: や ':' を直接 Code として送る端末（CSI 58;5u / CSI 27;5;58~ / CSI 27;6;58~ 等）
		if k.Code == ':' {
			// JIS 配列の Ctrl+Shift+:（Ctrl+*）で ShiftedCode='*' が通知されるケースは除外
			if !k.Mod.Contains(tea.ModShift) || k.ShiftedCode == 0 || k.ShiftedCode == ':' {
				return true
			}
		}
		// alternate key を送らない CSI-u / Win32 端末での US 配列 Ctrl+Shift+;（CSI 59;6u 等）
		if k.Code == ';' && k.Mod.Contains(tea.ModShift) && k.ShiftedCode == 0 {
			return true
		}
	}
	switch msg.String() {
	case "f2", "ctrl+o", "ctrl+:":
		return true
	}
	return false
}

// isEditorNavOnlyKey は textarea のテキスト内容を一切変更しない移動・選択キーか判定する。
// これらのキーでは a.editor.Value() による全行結合を省略し、不要なアロケーションを避ける。
func isEditorNavOnlyKey(keyStr string) bool {
	switch keyStr {
	case "up", "down", "left", "right",
		"home", "end", "pgup", "pgdown",
		"ctrl+f", "ctrl+b", "ctrl+n", "ctrl+p", "ctrl+a", "ctrl+e",
		"ctrl+home", "ctrl+end", "ctrl+left", "ctrl+right",
		"ctrl+g", "ctrl+shift+c",
		"alt+left", "alt+right", "alt+f", "alt+b", "alt+<", "alt+>",
		"shift+up", "shift+down", "shift+left", "shift+right",
		"ctrl+shift+left", "ctrl+shift+right",
		"alt+shift+left", "alt+shift+right", "alt+shift+f", "alt+shift+b":
		return true
	}
	return false
}

func (a *App) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	keyStr := msg.String()

	// どの状態でも終了できるショートカット
	switch keyStr {
	case "ctrl+q", "f10":
		return a, a.quitCmd()
	}

	// コマンドバー表示中
	if a.cmdVisible {
		switch keyStr {
		case "esc":
			a.hideCommandBar()
			return a, nil
		case "ctrl+c":
			if a.IsRunning() {
				a.stopRun()
			} else {
				a.hideCommandBar()
			}
			return a, nil
		case "enter", "kpenter":
			line := strings.TrimSpace(a.cmdInput.Value())
			a.hideCommandBar()
			if line != "" {
				return a, a.handleCommand(line)
			}
			return a, nil
		}
		if isCommandBarKey(msg) {
			return a, nil
		}
		var cmd tea.Cmd
		a.cmdInput, cmd = a.cmdInput.Update(msg)
		return a, cmd
	}

	// グローバルショートカット
	if isRunKey(msg) {
		a.comp.close()
		return a, a.startRunCmd()
	}
	if isCommandBarKey(msg) {
		a.comp.close()
		a.showCommandBar(":")
		return a, textinput.Blink
	}

	switch keyStr {
	case "ctrl+c":
		if a.IsRunning() {
			a.stopRun()
			return a, nil
		}
		if a.comp.open {
			a.comp.close()
			return a, nil
		}
		a.setStatus("yellow", "終了は Ctrl+Q / F10")
		return a, nil

	case "esc":
		if a.IsRunning() {
			a.stopRun()
			return a, nil
		}
		if a.focus == focusEditor && a.comp.open {
			a.comp.close()
			return a, nil
		}
		if a.focus == focusOutput {
			a.setFocus(focusEditor)
			return a, nil
		}
		return a, nil

	case "f6", "shift+tab":
		a.comp.close()
		a.toggleFocus()
		return a, nil

	case "f3":
		a.toggleEvalMode()
		return a, nil

	case "f4":
		a.comp.close()
		a.cycleLayout()
		return a, nil

	case "f7":
		a.comp.close()
		a.swapLayout()
		return a, nil

	case "f8":
		a.clearOutput()
		return a, nil

	case "f9", "alt+0":
		a.comp.close()
		a.setRatio(DefaultRatioPct)
		return a, nil

	case "alt+-", "alt+[":
		a.comp.close()
		a.adjustRatio(-RatioStepPct)
		return a, nil

	case "alt+=", "alt++", "alt+]":
		a.comp.close()
		a.adjustRatio(RatioStepPct)
		return a, nil
	}

	// 出力ペインにフォーカスがある場合
	if a.focus == focusOutput {
		switch keyStr {
		case ":":
			a.showCommandBar(":")
			return a, textinput.Blink
		case "tab":
			a.setFocus(focusEditor)
			return a, nil
		case "g", "home":
			a.output.GotoTop()
			return a, nil
		case "G", "end":
			a.output.GotoBottom()
			return a, nil
		case "-", "[":
			a.adjustRatio(-RatioStepPct)
			return a, nil
		case "+", "=", "]":
			a.adjustRatio(RatioStepPct)
			return a, nil
		case "0":
			a.setRatio(DefaultRatioPct)
			return a, nil
		}
		a.output.HandleKey(msg)
		return a, nil
	}

	// 入力エディタにフォーカスがある場合
	// Ctrl+Space（一部端末では ctrl+@）で手動補完ポップアップを開く
	if keyStr == "ctrl+space" || keyStr == "ctrl+@" || (msg.Key().Code == tea.KeySpace && msg.Key().Mod.Contains(tea.ModCtrl)) {
		a.refreshCompletion(true)
		if !a.comp.open {
			a.setStatus("gray", "補完候補が見つかりません")
		}
		return a, nil
	}

	// 補完ポップアップ表示中の選択・確定操作
	if a.comp.open {
		switch keyStr {
		case "down", "ctrl+n":
			a.comp.move(1)
			return a, nil
		case "up", "ctrl+p":
			a.comp.move(-1)
			return a, nil
		case "tab", "enter", "kpenter":
			a.acceptCompletion()
			return a, nil
		}
	}

	switch keyStr {
	case "tab":
		a.pushUndoSnapshot()
		a.editor.InsertString("    ")
		a.lastEditorValue = a.editor.Value()
		return a, nil
	case "ctrl+z":
		a.comp.close()
		a.undo()
		return a, nil
	case "ctrl+y":
		a.comp.close()
		a.redo()
		return a, nil
	case "ctrl+v":
		a.comp.close()
		if text := a.pasteClipboard(); text != "" {
			a.pushUndoSnapshot()
			normalized := string(normalizeLineEndings([]byte(text)))
			a.editor.InsertString(normalized)
			a.lastEditorValue = a.editor.Value()
			return a, nil
		}
		return a, nil
	}

	navOnly := isEditorNavOnlyKey(keyStr)
	if navOnly {
		a.comp.close()
	}

	var cmd tea.Cmd
	a.editor, cmd = a.editor.Update(msg)
	if !navOnly {
		after := a.editor.Value()
		if after != a.lastEditorValue {
			a.recordUndo(a.lastEditorValue, after)
			if a.editor.HasSelection() {
				a.comp.close()
			} else {
				a.refreshCompletion(false)
			}
		} else if a.comp.open {
			a.comp.close()
		}
	}
	return a, cmd
}

func (a *App) pushUndoSnapshot() {
	cur := a.lastEditorValue
	if len(a.undoStack) == 0 || a.undoStack[len(a.undoStack)-1] != cur {
		a.undoStack = append(a.undoStack, cur)
		if len(a.undoStack) > maxUndoEntries {
			a.undoStack = a.undoStack[len(a.undoStack)-maxUndoEntries:]
		}
	}
	a.redoStack = nil
}

func (a *App) recordUndo(before, after string) {
	if len(a.undoStack) == 0 || a.undoStack[len(a.undoStack)-1] != before {
		a.undoStack = append(a.undoStack, before)
		if len(a.undoStack) > maxUndoEntries {
			a.undoStack = a.undoStack[len(a.undoStack)-maxUndoEntries:]
		}
	}
	a.redoStack = nil
	a.lastEditorValue = after
}

func (a *App) undo() {
	if len(a.undoStack) == 0 {
		a.setStatus("gray", "これ以上戻せません")
		return
	}
	cur := a.lastEditorValue
	prev := a.undoStack[len(a.undoStack)-1]
	a.undoStack = a.undoStack[:len(a.undoStack)-1]
	a.redoStack = append(a.redoStack, cur)
	a.editor.SetValue(prev)
	a.lastEditorValue = prev
	a.setStatus("cyan", "元に戻しました")
}

func (a *App) redo() {
	if len(a.redoStack) == 0 {
		a.setStatus("gray", "やり直す履歴がありません")
		return
	}
	cur := a.lastEditorValue
	next := a.redoStack[len(a.redoStack)-1]
	a.redoStack = a.redoStack[:len(a.redoStack)-1]
	a.undoStack = append(a.undoStack, cur)
	a.editor.SetValue(next)
	a.lastEditorValue = next
	a.setStatus("cyan", "やり直しました")
}

func (a *App) copyClipboard(text string) {
	a.clipboardBuf = text
	_ = clipboard.WriteAll(text)
}

func (a *App) pasteClipboard() string {
	if text, err := clipboard.ReadAll(); err == nil && text != "" {
		return text
	}
	return a.clipboardBuf
}

func (a *App) setFocus(f focusPane) {
	a.focus = f
	switch f {
	case focusEditor:
		a.editor.Focus()
		a.cmdInput.Blur()
	case focusOutput:
		a.editor.Blur()
		a.cmdInput.Blur()
	case focusCommand:
		a.editor.Blur()
		a.cmdInput.Focus()
	}
}

func (a *App) toggleFocus() {
	if a.focus == focusEditor {
		a.setFocus(focusOutput)
	} else {
		a.setFocus(focusEditor)
	}
}

func (a *App) showCommandBar(initial string) {
	a.cmdVisible = true
	a.cmdInput.SetValue(initial)
	a.cmdInput.CursorEnd()
	a.setFocus(focusCommand)
	a.relayout()
}

func (a *App) hideCommandBar() {
	if !a.cmdVisible {
		return
	}
	a.cmdVisible = false
	a.cmdInput.SetValue("")
	a.setFocus(focusEditor)
	a.relayout()
}

func (a *App) toggleEvalMode() {
	if a.session.Eval == "code" {
		a.session.Eval = "expression"
	} else {
		a.session.Eval = "code"
	}
	a.setStatus("cyan", "eval → "+a.session.Eval)
}

func (a *App) setLayout(l LayoutMode) {
	a.layout = l
	a.relayout()
	a.setStatus("cyan", "配置 → "+l.Label())
}

func (a *App) cycleLayout() {
	a.setLayout(a.layout.Next())
}

func (a *App) swapLayout() {
	a.setLayout(a.layout.Swap())
}

func (a *App) setRatio(pct int) {
	a.ratioPct = ClampRatio(pct)
	a.relayout()
	a.setStatus("cyan", fmt.Sprintf("比率 → 入力 %d%% : 出力 %d%%", a.ratioPct, 100-a.ratioPct))
}

func (a *App) adjustRatio(delta int) {
	a.setRatio(a.ratioPct + delta)
}

func (a *App) relayout() {
	a.geom = computeGeometry(a.width, a.height, a.cmdVisible, a.layout, a.ratioPct)

	edInnerW := a.geom.Editor.W - 4
	edInnerH := a.geom.Editor.H - 2
	if edInnerW < 1 {
		edInnerW = 1
	}
	if edInnerH < 1 {
		edInnerH = 1
	}
	a.editor.SetWidth(edInnerW)
	a.editor.SetHeight(edInnerH)

	outInnerW := a.geom.Output.W - 4
	outInnerH := a.geom.Output.H - 2
	if outInnerW < 1 {
		outInnerW = 1
	}
	if outInnerH < 1 {
		outInnerH = 1
	}
	a.output.SetSize(outInnerW, outInnerH, a.outputRaw.String())

	cmdW := a.geom.TotalW - 10
	if cmdW < 10 {
		cmdW = 10
	}
	a.cmdInput.SetWidth(cmdW)
}

func (a *App) appendOutputChunk(chunk string, follow bool) {
	if chunk == "" {
		return
	}
	a.outputRaw.WriteString(chunk)
	a.output.Append(chunk, follow)
}

func (a *App) setOutputContent(text string, gotoTop bool) {
	a.outputRaw.Reset()
	a.outputRaw.WriteString(text)
	a.output.SetContent(text)
	if gotoTop {
		a.output.GotoTop()
	}
}

func (a *App) setOutputInfo(msg string) {
	a.setOutputContent(msg, true)
}

func (a *App) setOutputWarning(msg string) {
	a.setOutputContent(styleYellow.Render(msg), true)
	a.setStatus("yellow", "警告")
}

func (a *App) setOutputError(msg string) {
	a.setOutputContent(styleRed.Render(msg), true)
	a.setStatus("red", "エラー")
}

func (a *App) clearOutput() {
	a.outputRaw.Reset()
	a.output.Clear()
	a.setStatus("gray", "出力をクリアしました")
}

func (a *App) setStatus(color, text string) {
	a.mu.Lock()
	a.statusColor = color
	a.statusText = text
	a.mu.Unlock()
}

func (a *App) showWelcome() {
	lines := []string{
		styleBrand.Render("phpgo Bubble Tea TUI (once モード)"),
		"",
		fmt.Sprintf("  実行先:     %s", styleCyan.Render(a.session.TargetLabel())),
		fmt.Sprintf("  場所:       %s", a.session.ProjectLabel()),
		fmt.Sprintf("  環境:       %s  (eval: %s)", styleCyan.Render(a.session.RuntimeLabel()), styleYellow.Render(a.session.Eval)),
		fmt.Sprintf("  パネル配置: %s  (入力 %d%% : 出力 %d%%)", styleCyan.Render(a.layout.Label()), a.ratioPct, 100-a.ratioPct),
	}
	if len(a.projectSymbols.Classes) > 0 {
		lines = append(lines, fmt.Sprintf("  補完候補:   %s（:symbols で一覧表示 / 再読込）",
			styleGreen.Render(fmt.Sprintf("%d クラス検出", len(a.projectSymbols.Classes)))))
	}
	lines = append(lines,
		"",
		styleGray.Render("入力エディタに PHP コードを入力し、Ctrl+X（または F5 / Ctrl+R / Alt+Enter）で実行します。"),
		styleGray.Render("入力中に補完候補を自動表示します（Ctrl+Space で手動表示 / ↑↓選択・Tab or Enter 確定・Esc 閉じる）。"),
		styleGray.Render("F4 でパネル配置切替（左右/左右反転/上下/上下反転）、F7 で入替、Alt+- / Alt+= で比率調整できます。"),
		styleGray.Render("Ctrl+O / F2 / Ctrl+:（または出力ペインで :）で :layout / :ratio / :set / :config / :symbols / :containers / :save / :load を実行できます。"),
	)
	a.setOutputContent(strings.Join(lines, "\n"), true)
}

func (a *App) startRunCmd() tea.Cmd {
	code := a.editor.Value()
	if strings.TrimSpace(code) == "" {
		a.setOutputContent(styleYellow.Render("PHPコードを入力してください。"), true)
		a.setStatus("yellow", "コードが空です")
		return nil
	}

	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		a.setStatus("yellow", "実行中です（Ctrl+C / Esc で停止）")
		return nil
	}
	a.runID++
	currentID := a.runID
	ctl := runner.NewControl()
	done := make(chan struct{})
	a.running = true
	a.activeCtl = ctl
	a.runDone = done
	a.mu.Unlock()

	stream := newRunStream(currentID)
	settings := a.session.Settings
	evalMode := a.session.Eval
	targetLabel := a.session.TargetLabel()
	fallbackRuntime := a.session.RuntimeLabel()
	execFn := a.execFn

	a.outputRaw.Reset()
	a.output.Clear()
	a.setStatus("yellow", "実行中...")

	go func() {
		defer close(done)

		fmttr := &streamFormatter{}
		out := runner.Output{
			Stdout: func(b []byte) {
				if s := fmttr.Format(streamStdout, b); s != "" {
					stream.append(s)
				}
			},
			Stderr: func(b []byte) {
				if s := fmttr.Format(streamStderr, b); s != "" {
					stream.append(s)
				}
			},
		}

		res, err := execFn(settings, code, evalMode, out, ctl)

		var tail strings.Builder
		if rest := fmttr.Finish(); rest != "" {
			tail.WriteString(rest)
		}
		if fmttr.NeedsNewline() {
			tail.WriteByte('\n')
		}

		var sColor, sText string
		if err != nil {
			tail.WriteString(styleRed.Render(err.Error()) + "\n")
			sColor = "red"
			sText = "実行前エラー"
		} else {
			rt := res.Runtime
			if rt == "" {
				rt = fallbackRuntime
			}
			info := fmt.Sprintf("(%s · %s · %.2fs)", rt, targetLabel, res.Duration.Seconds())
			if msg := runner.Describe(res, settings); msg != "" {
				msgStyle := styleRed
				sColor = "red"
				sText = fmt.Sprintf("失敗 %.2fs", res.Duration.Seconds())
				if res.Reason == runner.ReasonStopped {
					msgStyle = styleYellow
					sColor = "yellow"
					sText = fmt.Sprintf("停止 %.2fs", res.Duration.Seconds())
				} else if res.Reason == runner.ReasonTimeout {
					sText = fmt.Sprintf("タイムアウト %.2fs", res.Duration.Seconds())
				} else if res.Reason == runner.ReasonOutputLimit {
					sText = fmt.Sprintf("出力上限 %.2fs", res.Duration.Seconds())
				}
				tail.WriteString(msgStyle.Render(msg) + " " + styleGray.Render(info) + "\n")
			} else {
				sColor = "green"
				sText = fmt.Sprintf("完了 %.2fs", res.Duration.Seconds())
				tail.WriteString(styleGray.Render(info) + "\n")
			}
		}

		stream.finish(runFinishedMsg{
			runID:       currentID,
			tail:        tail.String(),
			statusColor: sColor,
			statusText:  sText,
		})
	}()

	return waitStreamCmd(stream)
}

// waitStreamCmd は高頻度ストリーム出力を最大 1 フレーム分（16ms）まとめて取り出し、
// 完了イベント（stream.done）は遅延なく即座に返す。
func waitStreamCmd(stream *runStream) tea.Cmd {
	return func() tea.Msg {
		for {
			select {
			case <-stream.notify:
				timer := time.NewTimer(streamCoalesceWindow)
				select {
				case fin := <-stream.done:
					timer.Stop()
					fin.tail = stream.drain() + fin.tail
					return fin
				case <-timer.C:
					chunk := stream.drain()
					if chunk == "" {
						continue
					}
					return runOutputMsg{
						runID:  stream.id,
						chunk:  chunk,
						stream: stream,
					}
				}
			case fin := <-stream.done:
				fin.tail = stream.drain() + fin.tail
				return fin
			}
		}
	}
}

func (a *App) stopRun() {
	a.mu.Lock()
	ctl := a.activeCtl
	running := a.running
	a.mu.Unlock()

	if !running || ctl == nil {
		return
	}
	ctl.Stop(runner.ReasonStopped)
	a.setStatus("yellow", "停止中...")
	follow := a.focus != focusOutput || a.output.AtBottom()
	a.appendOutputChunk("\n"+styleYellow.Render("[実行中の処理を停止しています...]")+"\n", follow)
}

func (a *App) quitCmd() tea.Cmd {
	a.mu.Lock()
	a.quitting = true
	ctl := a.activeCtl
	a.mu.Unlock()

	if ctl != nil {
		ctl.Stop(runner.ReasonStopped)
	}
	return tea.Quit
}

func (a *App) handleCommand(line string) tea.Cmd {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, ":") {
		trimmed = ":" + trimmed
	}
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return nil
	}

	switch fields[0] {
	case ":help", ":h", ":?":
		a.showCommandHelp()
	case ":config", ":settings":
		a.showConfig()
	case ":set":
		return a.handleSetCommand(trimmed)
	case ":symbols":
		if len(fields) >= 2 && (strings.EqualFold(fields[1], "reload") || strings.EqualFold(fields[1], "refresh")) {
			a.setOutputContent(styleGray.Render("プロジェクトの補完シンボルを再スキャンしています..."), true)
			a.setStatus("yellow", "シンボル取得中...")
			return a.loadSymbolsCmd(true)
		}
		if a.symbolsKey != a.currentSymbolsKey() {
			a.setOutputContent(styleGray.Render("プロジェクトの補完シンボルをスキャンしています..."), true)
			a.setStatus("yellow", "シンボル取得中...")
			return a.loadSymbolsCmd(true)
		}
		a.showSymbols()
	case ":eval":
		if len(fields) == 1 {
			a.setOutputInfo(fmt.Sprintf("現在の eval モード: %s（code / expression）", styleYellow.Render(a.session.Eval)))
			return nil
		}
		return a.applySetting("eval", fields[1])
	case ":layout":
		if len(fields) == 1 {
			a.setOutputInfo(fmt.Sprintf(
				"現在のパネル配置: %s (%s)  比率: 入力 %d%% : 出力 %d%%\n%s",
				styleCyan.Render(a.layout.String()),
				a.layout.Label(),
				a.ratioPct,
				100-a.ratioPct,
				styleGray.Render("指定可能: left-right (lr) / right-left (rl) / top-bottom (tb) / bottom-top (bt) / next"),
			))
			return nil
		}
		if strings.EqualFold(fields[1], "next") {
			a.cycleLayout()
			return nil
		}
		l, err := ParseLayout(fields[1])
		if err != nil {
			a.setOutputError(err.Error())
			return nil
		}
		a.setLayout(l)
	case ":swap":
		a.swapLayout()
	case ":ratio":
		if len(fields) == 1 {
			a.setOutputInfo(fmt.Sprintf(
				"現在のパネル比率: 入力 %d%% : 出力 %d%%（指定範囲: %d〜%d、+10 / -10 / reset 可）",
				a.ratioPct, 100-a.ratioPct, MinRatioPct, MaxRatioPct,
			))
			return nil
		}
		a.handleRatioArg(fields[1])
	case ":containers":
		return a.showContainersCmd()
	case ":save", ":w":
		target := a.saveFile
		if len(fields) >= 2 {
			target = unquoteArg(strings.TrimSpace(strings.TrimPrefix(trimmed, fields[0])))
		}
		a.saveCode(target)
	case ":load", ":open", ":e":
		if len(fields) < 2 {
			a.setOutputError("読み込むファイルパスを指定してください（例: :load sample.php）。")
			return nil
		}
		path := unquoteArg(strings.TrimSpace(strings.TrimPrefix(trimmed, fields[0])))
		a.loadCode(path)
	case ":copy":
		if len(fields) >= 2 && strings.EqualFold(fields[1], "output") {
			a.copyClipboard(a.outputRaw.String())
			a.setStatus("cyan", "出力をクリップボードへコピーしました")
			return nil
		}
		a.copyClipboard(a.editor.Value())
		a.setStatus("cyan", "ソースをクリップボードへコピーしました")
	case ":clear":
		a.clearOutput()
	case ":clear-code", ":new":
		a.SetEditorText("")
		a.setStatus("gray", "ソースをクリアしました")
	case ":run":
		return a.startRunCmd()
	case ":stop":
		a.stopRun()
	case ":quit", ":q", ":exit":
		return a.quitCmd()
	default:
		a.setOutputError(fmt.Sprintf("不明なコマンドです: %s（:help で一覧を表示します）", fields[0]))
	}
	return nil
}

func (a *App) handleRatioArg(arg string) {
	lower := strings.ToLower(strings.TrimSpace(arg))
	if lower == "reset" || lower == "default" {
		a.setRatio(DefaultRatioPct)
		return
	}
	cleaned := strings.TrimSuffix(lower, "%")
	if strings.HasPrefix(cleaned, "+") || strings.HasPrefix(cleaned, "-") {
		delta, err := strconv.Atoi(cleaned)
		if err != nil {
			a.setOutputError("比率の増減には整数を指定してください（例: :ratio +10 / :ratio -10）。")
			return
		}
		a.adjustRatio(delta)
		return
	}
	val, err := strconv.Atoi(cleaned)
	if err != nil {
		a.setOutputError(fmt.Sprintf("比率には %d〜%d の整数、または +N / -N / reset を指定してください。", MinRatioPct, MaxRatioPct))
		return
	}
	if val < MinRatioPct || val > MaxRatioPct {
		a.setOutputError(fmt.Sprintf("比率は %d〜%d の範囲で指定してください。", MinRatioPct, MaxRatioPct))
		return
	}
	a.setRatio(val)
}

func (a *App) handleSetCommand(trimmed string) tea.Cmd {
	rest := strings.TrimSpace(strings.TrimPrefix(trimmed, ":set"))
	if rest == "" {
		a.showConfig()
		return nil
	}
	key, value, _ := strings.Cut(rest, " ")
	value = unquoteArg(strings.TrimSpace(value))
	switch key {
	case "mode":
		a.setOutputWarning("TUI モードでは実行方式は once に固定されています。")
		return nil
	case "layout":
		l, err := ParseLayout(value)
		if err != nil {
			a.setOutputError(err.Error())
			return nil
		}
		a.setLayout(l)
		a.showConfig()
		return nil
	case "ratio":
		a.handleRatioArg(value)
		return nil
	}
	return a.applySetting(key, value)
}

func (a *App) applySetting(key, value string) tea.Cmd {
	prevKey := a.currentSymbolsKey()
	notices, err := a.session.SetWithNotices(key, value)
	if err != nil {
		a.setOutputError(err.Error())
		return nil
	}
	a.session.Mode = "once"

	var b strings.Builder
	b.WriteString(styleGreen.Render("設定を更新しました。") + "\n\n")
	for _, n := range notices {
		st := styleGray
		if n.Warning {
			st = styleYellow
		}
		b.WriteString(st.Render(n.Text) + "\n")
	}
	if len(notices) > 0 {
		b.WriteByte('\n')
	}
	b.WriteString(a.formatConfigText())
	a.setOutputContent(b.String(), true)
	a.setStatus("green", fmt.Sprintf("%s を更新", key))

	if a.currentSymbolsKey() != prevKey {
		a.projectSymbols = runner.ProjectSymbols{}
		a.symbolsKey = ""
		if a.session.Settings.Target == "local" {
			if sym, scanErr := a.scanSymFn(a.session.Settings); scanErr == nil {
				a.projectSymbols = sym
				a.symbolsKey = a.currentSymbolsKey()
			}
			return nil
		}
		return a.loadSymbolsCmd(false)
	}
	return nil
}

func (a *App) formatConfigText() string {
	var b strings.Builder
	b.WriteString(styleBrand.Render("[現在の設定]") + "\n")
	b.WriteString(fmt.Sprintf("  %s %s (%s)\n", styleCyan.Render(fmt.Sprintf("%-17s", "layout")), a.layout.String(), a.layout.Label()))
	b.WriteString(fmt.Sprintf("  %s 入力 %d%% : 出力 %d%%\n", styleCyan.Render(fmt.Sprintf("%-17s", "ratio")), a.ratioPct, 100-a.ratioPct))
	for _, row := range a.session.ConfigRows() {
		if row[0] == "mode" {
			row[1] = "once（TUI固定）"
		}
		b.WriteString(fmt.Sprintf("  %s %s\n", styleCyan.Render(fmt.Sprintf("%-17s", row[0])), row[1]))
	}
	return b.String()
}

func (a *App) showConfig() {
	a.setOutputContent(a.formatConfigText(), true)
	a.setStatus("cyan", "設定を表示")
}

func (a *App) showCommandHelp() {
	lines := []string{
		styleBrand.Render("[ショートカットキー]"),
		"  " + styleYellow.Render("Ctrl+X / F5 / Ctrl+R / Alt+Enter") + "      ソース全体を実行（once モード）",
		"  " + styleYellow.Render("Ctrl+C / Esc") + "                          実行中の PHP を停止（未実行時の Ctrl+C は終了案内）",
		"  " + styleYellow.Render("F6 / Shift+Tab") + "                        入力ペインと出力ペインのフォーカス切替（マウスクリック可）",
		"  " + styleYellow.Render("F4") + "                                    パネル配置切替（左入力/右出力 → 左出力/右入力 → 上入力/下出力 → 上出力/下入力）",
		"  " + styleYellow.Render("F7") + "                                    入力ペインと出力ペインの位置を入れ替え",
		"  " + styleYellow.Render("Alt+- / Alt+=") + "                         入力パネルの比率を調整（-5% / +5%、出力ペインでは - / + も可）",
		"  " + styleYellow.Render("F9 / Alt+0") + "                            パネル比率を 50:50 にリセット",
		"  " + styleYellow.Render("Ctrl+O / F2 / Ctrl+:") + "                  コマンドバーを開く（出力ペインでは : でも開けます）",
		"  " + styleYellow.Render("F3") + "                                    eval モード切替（code ⇔ expression）",
		"  " + styleYellow.Render("F8") + "                                    実行結果ペインをクリア",
		"  " + styleYellow.Render("Ctrl+Q / F10") + "                          TUI を終了",
		"  " + styleYellow.Render("Ctrl+Z / Ctrl+Y / Ctrl+V") + "              元に戻す / やり直し / 貼り付け（ソース入力）",
		"  " + styleYellow.Render("Ctrl+Space") + "                            入力補完候補を表示（↑↓選択 / Tab・Enter確定 / Esc閉じる）",
		"",
		styleBrand.Render("[コマンド一覧 (Ctrl+O / F2)]"),
		"  " + styleCyan.Render(":layout [配置]") + "           パネル配置を表示・変更（left-right / right-left / top-bottom / bottom-top / next）",
		"  " + styleCyan.Render(":swap") + "                    入力と出力パネルの位置を入替",
		"  " + styleCyan.Render(":ratio [20-80|+N|-N|reset]") + " 入力パネルの比率を表示・変更",
		"  " + styleCyan.Render(":config") + "                  現在の設定を表示",
		"  " + styleCyan.Render(":symbols [reload]") + "        検出済みの補完シンボル（Model / Controller / Request 等）を表示・再読込",
		"  " + styleCyan.Render(":set <項目> <値>") + "         設定を変更（例: :set target docker / :set layout top-bottom）",
		"                           項目: layout, ratio, target, project, runtime, bootstrap, autoload,",
		"                                 timeout, output-limit, php, wsl-distro, wsl-php, docker-host,",
		"                                 docker-context, docker-container, docker-php, docker-user,",
		"                                 trust, eval（値省略で空）",
		"  " + styleCyan.Render(":eval [code|expression]") + "  実行モードを表示・変更",
		"  " + styleCyan.Render(":containers") + "              起動中の Docker コンテナ一覧を表示",
		"  " + styleCyan.Render(":save [ファイル名]") + "       入力中のコードをファイルへ保存（既定: " + a.saveFile + "）",
		"  " + styleCyan.Render(":load <ファイル名>") + "       ファイルから入力ペインへ読み込み",
		"  " + styleCyan.Render(":copy [output]") + "           入力コード（または出力）をクリップボードへコピー",
		"  " + styleCyan.Render(":clear / :clear-code") + "     出力ペイン / 入力ペインをクリア",
		"  " + styleCyan.Render(":run / :stop / :quit") + "     実行 / 停止 / 終了",
	}
	a.setOutputContent(strings.Join(lines, "\n"), true)
	a.setStatus("cyan", "ヘルプを表示")
}

func (a *App) showContainersCmd() tea.Cmd {
	settings := a.session.Settings
	listFn := a.listDockFn
	a.setOutputContent(styleGray.Render("Docker コンテナを取得しています..."), true)
	a.setStatus("yellow", "コンテナ取得中...")
	return func() tea.Msg {
		containers, ctx, err := listFn(settings)
		return containersMsg{
			containers: containers,
			ctx:        ctx,
			err:        err,
		}
	}
}

func (a *App) saveCode(path string) {
	if strings.TrimSpace(path) == "" {
		a.setOutputError("保存先のファイル名を指定してください。")
		return
	}
	content := a.editor.Value()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		a.setOutputError(fmt.Sprintf("保存できませんでした: %v", err))
		return
	}
	a.saveFile = path
	a.setOutputInfo(fmt.Sprintf("%s %s (%d bytes)", styleGreen.Render("保存しました:"), path, len(content)))
	a.setStatus("green", "保存完了")
}

func (a *App) loadCode(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		a.setOutputError(fmt.Sprintf("読み込めませんでした: %v", err))
		return
	}
	text := string(normalizeLineEndings(data))
	a.SetEditorText(text)
	a.setOutputInfo(fmt.Sprintf("%s %s (%d bytes)", styleGreen.Render("読み込みました:"), path, len(data)))
	a.setStatus("green", "読み込み完了")
}

// RenderContent は画面全体の描画文字列を返す。
func (a *App) RenderContent() string {
	header := a.renderHeader()

	edRow := a.editor.Line() + 1
	li := a.editor.LineInfo()
	edCol := li.StartColumn + li.CharOffset + 1
	edTitle := fmt.Sprintf("PHP ソース (Ln %d, Col %d)", edRow, edCol)

	outTitle := "実行結果"
	if a.IsRunning() {
		outTitle = "実行結果 [実行中...]"
	} else if a.output.TotalLineCount() > a.output.VisibleLineCount() {
		outTitle = fmt.Sprintf("実行結果 (%d%%)", int(a.output.ScrollPercent()*100))
	}

	edContent, cursorPos := a.renderEditorViewWithCursor()
	edBox := renderTitledBox(edTitle, edContent, a.geom.Editor.W, a.geom.Editor.H, a.focus == focusEditor)
	outBox := renderTitledBox(outTitle, a.output.View(), a.geom.Output.W, a.geom.Output.H, a.focus == focusOutput)

	var body string
	if a.layout.IsHorizontal() {
		if a.layout.EditorFirst() {
			body = joinSideBySide(edBox, outBox)
		} else {
			body = joinSideBySide(outBox, edBox)
		}
	} else {
		if a.layout.EditorFirst() {
			body = joinStacked(edBox, outBox)
		} else {
			body = joinStacked(outBox, edBox)
		}
	}

	footer := a.renderFooter()

	var screen string
	if a.cmdVisible {
		cmdBar := a.renderCommandBar()
		screen = joinStacked(header, body, cmdBar, footer)
	} else {
		screen = joinStacked(header, body, footer)
	}

	if a.focus == focusEditor && !a.cmdVisible && a.comp.open {
		screen = overlayCompletionPopup(screen, a.geom, cursorPos, &a.comp, a.isLaravelMode())
	}
	return screen
}

// View は現在の Bubble Tea v2 画面ビューを返す。
func (a *App) View() tea.View {
	v := tea.NewView(a.RenderContent())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "phpgo TUI"
	return v
}

func (a *App) isLaravelMode() bool {
	if runner.ResolveRuntime(a.session.Settings) == "laravel" {
		return true
	}
	if a.session.Settings.Runtime != "php" && a.projectSymbols.IsLaravel {
		return true
	}
	return false
}

func (a *App) currentSymbolsKey() string {
	return a.session.Settings.Key() + "|" + a.session.Settings.Runtime
}

func (a *App) loadSymbolsCmd(manual bool) tea.Cmd {
	settings := a.session.Settings
	key := a.currentSymbolsKey()
	scanFn := a.scanSymFn
	return func() tea.Msg {
		sym, err := scanFn(settings)
		return symbolsLoadedMsg{
			key:     key,
			symbols: sym,
			err:     err,
			manual:  manual,
		}
	}
}

func (a *App) showSymbols() {
	var b strings.Builder
	title := "[補完シンボル一覧]"
	if a.isLaravelMode() {
		title = "[Laravel 補完シンボル一覧]"
	}
	b.WriteString(styleBrand.Render(title) + "\n")
	if len(a.projectSymbols.Classes) == 0 {
		b.WriteString(styleGray.Render("  プロジェクト固有のクラスは見つかりませんでした（PHP 標準・Laravel 組み込み候補は利用できます）。\n"))
		b.WriteString(styleGray.Render("  :symbols reload で再スキャンできます。"))
		a.setOutputContent(b.String(), true)
		a.setStatus("gray", "プロジェクトシンボル 0 件")
		return
	}

	categoryOrder := []struct {
		key   string
		label string
	}{
		{"model", "Models"},
		{"controller", "Controllers"},
		{"request", "Requests"},
		{"resource", "Resources"},
		{"service", "Services"},
		{"job", "Jobs"},
		{"event", "Events"},
		{"listener", "Listeners"},
		{"policy", "Policies"},
		{"mail", "Mail"},
		{"notification", "Notifications"},
		{"command", "Commands"},
		{"middleware", "Middleware"},
		{"rule", "Rules"},
		{"provider", "Providers"},
		{"facade", "Facades"},
		{"enum", "Enums"},
		{"interface", "Interfaces"},
		{"trait", "Traits"},
		{"class", "Classes"},
	}

	grouped := make(map[string][]runner.SymbolClass)
	for _, cls := range a.projectSymbols.Classes {
		grouped[cls.Category] = append(grouped[cls.Category], cls)
	}
	for _, cat := range categoryOrder {
		list := grouped[cat.key]
		if len(list) == 0 {
			continue
		}
		b.WriteString("\n" + styleCyan.Render(fmt.Sprintf("%s (%d)", cat.label, len(list))) + "\n")
		for _, cls := range list {
			b.WriteString(fmt.Sprintf("  %s %s\n",
				styleWhite.Render(fmt.Sprintf("%-26s", cls.Name)),
				styleGray.Render(cls.FQCN),
			))
		}
	}
	b.WriteString("\n" + styleGray.Render(":symbols reload で再スキャン / Ctrl+Space で補完候補を手動表示できます。"))
	a.setOutputContent(b.String(), true)
	a.setStatus("cyan", fmt.Sprintf("シンボル %d 件", len(a.projectSymbols.Classes)))
}

func (a *App) ensureHighlightCache() {
	edLen := a.editor.Length()
	if edLen == 0 {
		a.highlightSrc = ""
		a.highlightLen = 0
		a.highlightLines = highlight.Tokenize("")
		return
	}
	if edLen != a.highlightLen {
		a.lastEditorValue = a.editor.Value()
	}
	if a.highlightSrc != a.lastEditorValue || a.highlightLen != edLen {
		a.highlightSrc = a.lastEditorValue
		a.highlightLen = edLen
		a.highlightLines = highlight.Tokenize(a.highlightSrc)
	}
}

func (a *App) refreshCompletion(manual bool) {
	if a.focus != focusEditor || a.cmdVisible {
		a.comp.close()
		return
	}
	a.ensureHighlightCache()
	row := a.editor.Line()
	col := a.editor.Column()
	ctx, items := buildCompletions(
		a.highlightSrc,
		a.highlightLines,
		row,
		col,
		manual,
		a.isLaravelMode(),
		a.projectSymbols,
	)
	if len(items) == 0 {
		a.comp.close()
		return
	}
	prevLabel := ""
	if prev, ok := a.comp.current(); ok {
		prevLabel = prev.Label
	}
	a.comp.open = true
	a.comp.manual = manual
	a.comp.items = items
	a.comp.replaceStart = ctx.replaceStart
	a.comp.replaceEnd = ctx.replaceEnd
	a.comp.prefix = ctx.prefix
	a.comp.selected = 0
	a.comp.scrollTop = 0
	if prevLabel != "" {
		for i, it := range items {
			if it.Label == prevLabel {
				a.comp.selected = i
				break
			}
		}
	}
	a.comp.ensureVisible()
}

func (a *App) acceptCompletion() {
	item, ok := a.comp.current()
	if !ok {
		a.comp.close()
		return
	}
	replaceLen := a.comp.replaceEnd - a.comp.replaceStart
	if replaceLen < 0 {
		replaceLen = 0
	}

	insertText := item.InsertText
	a.ensureHighlightCache()
	row := a.editor.Line()
	col := a.editor.Column()
	if row >= 0 && row < len(a.highlightLines.Runes) && col < len(a.highlightLines.Runes[row]) {
		if a.highlightLines.Runes[row][col] == '(' {
			insertText = strings.TrimSuffix(insertText, "()")
			insertText = strings.TrimSuffix(insertText, "(")
		}
	}

	a.pushUndoSnapshot()
	a.editor.ClearSelection()
	bs := tea.KeyPressMsg{Code: tea.KeyBackspace}
	for i := 0; i < replaceLen; i++ {
		a.editor, _ = a.editor.Update(bs)
	}
	a.editor.InsertString(insertText)
	a.editor, _ = a.editor.Update(nil)
	a.lastEditorValue = a.editor.Value()

	if item.KeepOpen {
		a.refreshCompletion(true)
	} else {
		a.comp.close()
	}
}

func (a *App) renderEditorView() string {
	v, _ := a.renderEditorViewWithCursor()
	return v
}

func (a *App) renderEditorViewWithCursor() (string, editorCursorPos) {
	edLen := a.editor.Length()
	if edLen == 0 {
		a.highlightSrc = ""
		a.highlightLen = 0
		a.highlightLines = highlight.Lines{}
		digits := len(strconv.Itoa(a.editor.MaxHeight))
		if digits < 1 {
			digits = 1
		}
		return a.editor.View(), editorCursorPos{X: digits + 2, Y: 0, Valid: true}
	}
	a.ensureHighlightCache()
	return highlightEditorView(a.editor.View(), a.editor, a.highlightLines)
}

func (a *App) renderHeader() string {
	st := a.session.Settings
	sColor, sText := a.Status()
	line := fmt.Sprintf(
		" %s | %s | %s | env:%s | eval:%s | %s %d%% | limit:%ds/%s | %s",
		styleBrand.Render("phpgo TUI"),
		styleCyan.Render(a.session.TargetLabel()),
		a.session.ProjectLabel(),
		styleCyan.Render(a.session.RuntimeLabel()),
		styleYellow.Render(a.session.Eval),
		styleCyan.Render(a.layout.ShortLabel()),
		a.ratioPct,
		st.ExecutionTimeout(),
		inputter.LimitLabel(st.OutputLimitMB),
		statusStyle(sColor).Render(sText),
	)
	return fitSingleLine(line, a.geom.TotalW)
}

func (a *App) renderCommandBar() string {
	bar := " " + styleCmdLabel.Render("コマンド ") + a.cmdInput.View()
	return fitSingleLine(bar, a.geom.TotalW)
}

func (a *App) renderFooter() string {
	running := a.IsRunning()
	if a.footerCacheLine != "" &&
		a.footerCacheWidth == a.geom.TotalW &&
		a.footerCacheHeight == a.geom.FooterH &&
		a.footerCacheRunning == running {
		return a.footerCacheLine
	}
	items := make([]footerItem, len(defaultFooterSpecs))
	for i, sp := range defaultFooterSpecs {
		st := styleBadgeNormal
		switch sp.role {
		case footerRolePrimary:
			st = styleBadgePrimary
		case footerRoleStop:
			if running {
				st = styleBadgeStopActive
			}
		}
		items[i] = footerItem{
			style: st,
			key:   sp.key,
			desc:  sp.desc,
		}
	}
	maxTiers := a.geom.FooterH / 2
	if maxTiers < 1 {
		maxTiers = 1
	}
	block := renderFooterBlock(items, a.geom.TotalW, maxTiers)
	a.footerCacheWidth = a.geom.TotalW
	a.footerCacheHeight = a.geom.FooterH
	a.footerCacheRunning = running
	a.footerCacheLine = block
	return block
}

func unquoteArg(v string) string {
	if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
		return v[1 : len(v)-1]
	}
	return v
}
