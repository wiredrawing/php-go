package tui

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"phpgo/runner"
	"phpgo/wiredrawing/inputter"
)

func TestStreamFormatterUTF8CRLFAndBrackets(t *testing.T) {
	f := &streamFormatter{}
	var out strings.Builder

	// UTF-8 マルチバイト文字・CRLF・各種ブラケットをバイト単位で分割して流す
	input := []byte("日本語[0][red][\"key\"][日本語][][red[][a[b]]\r\n次の行")
	for _, b := range input {
		out.WriteString(f.Format(streamStdout, []byte{b}))
	}
	out.WriteString(f.Format(streamStderr, []byte("Warning: oops\r\n")))
	out.WriteString(f.Format(streamStderr, []byte("Fatal error: boom")))
	out.WriteString(f.Finish())

	if !f.NeedsNewline() {
		t.Fatal("expected NeedsNewline() == true")
	}

	raw := out.String()
	plain := ansi.Strip(raw)
	want := "日本語[0][red][\"key\"][日本語][][red[][a[b]]\n次の行Warning: oops\nFatal error: boom"
	if plain != want {
		t.Fatalf("plain text = %q, want %q (raw = %q)", plain, want, raw)
	}
	if !strings.Contains(raw, ansiYellow) || !strings.Contains(raw, ansiRed) {
		t.Fatalf("expected stderr ANSI color codes in raw output: %q", raw)
	}
}

func newTestSession(t *testing.T) *inputter.Session {
	t.Helper()
	s := runner.DefaultSettings()
	s.Project = t.TempDir()
	normalized, err := s.Normalized()
	if err != nil {
		t.Fatal(err)
	}
	session := &inputter.Session{
		Settings: normalized,
		Mode:     "once",
		Eval:     "code",
	}
	if err := session.Validate(); err != nil {
		t.Fatal(err)
	}
	return session
}

func TestLayoutModesGeometryAndViewDimensions(t *testing.T) {
	// ParseLayout の検証
	validCases := map[string]LayoutMode{
		"":           LayoutLeftRight,
		"left-right": LayoutLeftRight,
		"lr":         LayoutLeftRight,
		"horizontal": LayoutLeftRight,
		"right-left": LayoutRightLeft,
		"rl":         LayoutRightLeft,
		"top-bottom": LayoutTopBottom,
		"tb":         LayoutTopBottom,
		"vertical":   LayoutTopBottom,
		"bottom-top": LayoutBottomTop,
		"bt":         LayoutBottomTop,
	}
	for input, want := range validCases {
		got, err := ParseLayout(input)
		if err != nil || got != want {
			t.Fatalf("ParseLayout(%q) = (%v, %v), want (%v, nil)", input, got, err, want)
		}
	}
	if _, err := ParseLayout("diagonal"); err == nil {
		t.Fatal("expected error for invalid layout")
	}

	// 4パターンすべての幾何配置と View() の正確な幅・高さを検証
	session := newTestSession(t)
	layouts := []LayoutMode{LayoutLeftRight, LayoutRightLeft, LayoutTopBottom, LayoutBottomTop}
	for _, layout := range layouts {
		for _, cmdVisible := range []bool{false, true} {
			app := New(session, Options{Layout: layout, RatioPct: 60})
			app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
			if cmdVisible {
				app.showCommandBar(":")
			}
			g := app.Geometry()

			switch layout {
			case LayoutLeftRight:
				if g.Editor.Y != g.Output.Y || g.Editor.X >= g.Output.X {
					t.Fatalf("left-right invalid rects: ed=%+v out=%+v", g.Editor, g.Output)
				}
				if g.Editor.W != 60 || g.Output.W != 40 {
					t.Fatalf("left-right 60%% ratio widths = (%d, %d), want (60, 40)", g.Editor.W, g.Output.W)
				}
			case LayoutRightLeft:
				if g.Editor.Y != g.Output.Y || g.Output.X >= g.Editor.X {
					t.Fatalf("right-left invalid rects: ed=%+v out=%+v", g.Editor, g.Output)
				}
				if g.Editor.W != 60 || g.Output.W != 40 {
					t.Fatalf("right-left 60%% ratio widths = (%d, %d), want (60, 40)", g.Editor.W, g.Output.W)
				}
			case LayoutTopBottom:
				if g.Editor.X != g.Output.X || g.Editor.Y >= g.Output.Y {
					t.Fatalf("top-bottom invalid rects: ed=%+v out=%+v", g.Editor, g.Output)
				}
				if g.Editor.H+g.Output.H != g.BodyH {
					t.Fatalf("top-bottom heights %d+%d != %d", g.Editor.H, g.Output.H, g.BodyH)
				}
			case LayoutBottomTop:
				if g.Editor.X != g.Output.X || g.Output.Y >= g.Editor.Y {
					t.Fatalf("bottom-top invalid rects: ed=%+v out=%+v", g.Editor, g.Output)
				}
				if g.Editor.H+g.Output.H != g.BodyH {
					t.Fatalf("bottom-top heights %d+%d != %d", g.Editor.H, g.Output.H, g.BodyH)
				}
			}

			view := app.View()
			if !view.AltScreen || view.MouseMode != tea.MouseModeCellMotion {
				t.Fatalf("expected AltScreen and MouseModeCellMotion, got %+v", view)
			}
			lines := strings.Split(view.Content, "\n")
			if len(lines) != 30 {
				t.Fatalf("layout=%s cmd=%v: line count = %d, want 30", layout, cmdVisible, len(lines))
			}
			for i, line := range lines {
				if w := lipgloss.Width(line); w != 100 {
					t.Fatalf("layout=%s cmd=%v line %d: visual width = %d, want 100 (line=%q)", layout, cmdVisible, i, w, ansi.Strip(line))
				}
			}
		}
	}
}

func TestTUILayoutAndRatioShortcutsAndCommands(t *testing.T) {
	session := newTestSession(t)
	app := New(session, Options{})
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 32})

	if app.Layout() != LayoutLeftRight || app.RatioPct() != 50 {
		t.Fatalf("initial layout=%v ratio=%d", app.Layout(), app.RatioPct())
	}

	// F4 で4パターン循環
	expectedCycle := []LayoutMode{LayoutRightLeft, LayoutTopBottom, LayoutBottomTop, LayoutLeftRight}
	for _, want := range expectedCycle {
		app.Update(tea.KeyPressMsg{Code: tea.KeyF4})
		if app.Layout() != want {
			t.Fatalf("after F4: layout = %v, want %v", app.Layout(), want)
		}
	}

	// 描画上も right-left で出力が左、入力が右に来ることを確認
	app.Update(tea.KeyPressMsg{Code: tea.KeyF7}) // left-right -> right-left
	if app.Layout() != LayoutRightLeft {
		t.Fatalf("after F7: layout = %v, want right-left", app.Layout())
	}
	viewPlain := ansi.Strip(app.RenderContent())
	lines := strings.Split(viewPlain, "\n")
	topBorder := lines[1] // header は lines[0]
	outIdx := strings.Index(topBorder, "実行結果")
	edIdx := strings.Index(topBorder, "PHP ソース")
	if outIdx < 0 || edIdx < 0 || outIdx >= edIdx {
		t.Fatalf("expected output title left of editor title in right-left layout, got line: %q", topBorder)
	}

	// 比率調整ショートカット: Alt+= (+5%), Alt+- (-5%), F9 (reset 50%)
	app.Update(tea.KeyPressMsg{Code: '=', Mod: tea.ModAlt})
	if app.RatioPct() != 55 {
		t.Fatalf("after Alt+=: ratio = %d, want 55", app.RatioPct())
	}
	app.Update(tea.KeyPressMsg{Code: '-', Mod: tea.ModAlt})
	app.Update(tea.KeyPressMsg{Code: '-', Mod: tea.ModAlt})
	if app.RatioPct() != 45 {
		t.Fatalf("after Alt+- twice: ratio = %d, want 45", app.RatioPct())
	}
	app.Update(tea.KeyPressMsg{Code: tea.KeyF9})
	if app.RatioPct() != 50 {
		t.Fatalf("after F9: ratio = %d, want 50", app.RatioPct())
	}

	// コマンドによる配置・比率変更
	app.handleCommand(":layout tb")
	if app.Layout() != LayoutTopBottom {
		t.Fatalf("after :layout tb: layout = %v", app.Layout())
	}
	app.handleCommand(":swap")
	if app.Layout() != LayoutBottomTop {
		t.Fatalf("after :swap: layout = %v", app.Layout())
	}
	app.handleCommand(":ratio 70")
	if app.RatioPct() != 70 {
		t.Fatalf("after :ratio 70: ratio = %d", app.RatioPct())
	}
	app.handleCommand(":ratio -15")
	if app.RatioPct() != 55 {
		t.Fatalf("after :ratio -15: ratio = %d", app.RatioPct())
	}
	app.handleCommand(":ratio reset")
	if app.RatioPct() != 50 {
		t.Fatalf("after :ratio reset: ratio = %d", app.RatioPct())
	}
	app.handleCommand(":set layout lr")
	if app.Layout() != LayoutLeftRight {
		t.Fatalf("after :set layout lr: layout = %v", app.Layout())
	}

	// 範囲外の比率指定はエラー表示になり変更されない
	app.handleCommand(":ratio 95")
	if app.RatioPct() != 50 {
		t.Fatalf("invalid ratio should not mutate ratioPct, got %d", app.RatioPct())
	}
	if !strings.Contains(ansi.Strip(app.OutputText()), "20〜80") {
		t.Fatalf("expected range error message, got %q", ansi.Strip(app.OutputText()))
	}

	// マウスクリックで配置に応じたペインへフォーカスが移ることを確認
	app.handleCommand(":layout bt") // 上:出力 / 下:入力
	g := app.Geometry()
	app.Update(tea.MouseClickMsg{X: g.Output.X + 2, Y: g.Output.Y + 1, Button: tea.MouseLeft})
	if app.focus != focusOutput {
		t.Fatalf("expected focusOutput after clicking output pane in bottom-top layout")
	}
	app.Update(tea.MouseClickMsg{X: g.Editor.X + 2, Y: g.Editor.Y + 1, Button: tea.MouseLeft})
	if app.focus != focusEditor {
		t.Fatalf("expected focusEditor after clicking editor pane in bottom-top layout")
	}
}

func TestCtrlXExecutesWhilePlainEnterAndCtrlEnterDoNot(t *testing.T) {
	session := newTestSession(t)
	app := New(session, Options{})
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 32})

	var mu sync.Mutex
	var execCount int
	var gotCode string
	app.execFn = func(s runner.Settings, code, mode string, out runner.Output, ctl *runner.Control) (runner.Result, error) {
		mu.Lock()
		execCount++
		gotCode = code
		mu.Unlock()
		out.Stdout([]byte("ok\n"))
		return runner.Result{ExitCode: 0, Runtime: "php", Target: s.Target, Duration: 10 * time.Millisecond}, nil
	}

	// 通常 Enter は改行挿入のみ（実行されない）
	app.SetEditorText("echo 1;")
	app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if app.IsRunning() {
		t.Fatal("plain Enter should not execute code")
	}
	if !strings.Contains(app.EditorText(), "\n") {
		t.Fatalf("plain Enter should insert newline, got %q", app.EditorText())
	}

	// Ctrl+Enter / Ctrl+KpEnter は Ctrl+X に置き換え済みのため実行されない
	app.SetEditorText("echo 2;")
	app.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModCtrl})
	app.Update(tea.KeyPressMsg{Code: tea.KeyKpEnter, Mod: tea.ModCtrl})
	if app.IsRunning() {
		t.Fatal("Ctrl+Enter should not execute code after replacing with Ctrl+X")
	}

	// Alt+Enter は引き続き実行キーとして認識される
	if !isRunKey(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt}) {
		t.Fatal("Alt+Enter should remain a run key")
	}
	if isRunKey(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl | tea.ModShift}) ||
		isRunKey(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl | tea.ModAlt}) {
		t.Fatal("Ctrl+Shift+X / Ctrl+Alt+X should not be treated as run key")
	}

	// Ctrl+X（ModCtrl + 'x'）は実行コマンドを返す
	p, errCh := startHeadlessProgram(t, app)
	p.Send(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})

	waitForCondition(t, 3*time.Second, func() bool {
		_, st := app.Status()
		return !app.IsRunning() && strings.Contains(st, "完了")
	})

	p.Send(tea.KeyPressMsg{Code: 'q', Mod: tea.ModCtrl})
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Program.Run returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for Bubble Tea program to exit")
	}

	mu.Lock()
	defer mu.Unlock()
	if execCount != 1 || gotCode != "echo 2;" {
		t.Fatalf("execCount=%d gotCode=%q, want 1 and %q", execCount, gotCode, "echo 2;")
	}
}

func startHeadlessProgram(t *testing.T, app *App) (*tea.Program, <-chan error) {
	t.Helper()
	p := tea.NewProgram(
		app,
		tea.WithInput(nil),
		tea.WithOutput(io.Discard),
		tea.WithoutSignalHandler(),
	)
	errCh := make(chan error, 1)
	go func() {
		_, err := p.Run()
		app.WaitStopOnExit()
		errCh <- err
	}()
	p.Send(tea.WindowSizeMsg{Width: 120, Height: 32})
	return p, errCh
}

func waitForCondition(t *testing.T, timeout time.Duration, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out waiting for condition")
}

func TestTUISplitLayoutExecutionFocusAndCommands(t *testing.T) {
	session := newTestSession(t)
	tmpSave := filepath.Join(t.TempDir(), "snippet.php")
	app := New(session, Options{SaveFile: tmpSave})

	var mu sync.Mutex
	var gotCode, gotMode string
	app.execFn = func(s runner.Settings, code, mode string, out runner.Output, ctl *runner.Control) (runner.Result, error) {
		mu.Lock()
		gotCode = code
		gotMode = mode
		mu.Unlock()
		out.Stdout([]byte("結果: [0] => 日本語\r\n"))
		out.Stderr([]byte("Notice: minor\n"))
		return runner.Result{
			ExitCode: 0,
			Runtime:  "php",
			Target:   s.Target,
			Duration: 50 * time.Millisecond,
		}, nil
	}

	// 左:エディタ / 右:出力の初期配置
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 32})
	g := app.Geometry()
	if g.Editor.W == 0 || g.Output.W == 0 || g.Editor.Y != g.Output.Y || g.Output.X <= g.Editor.X {
		t.Fatalf("expected left-right split, got editor=%+v output=%+v", g.Editor, g.Output)
	}

	// Undo / Redo
	app.SetEditorText("first")
	app.SetEditorText(`echo "hello";`)
	app.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
	if app.EditorText() != "first" {
		t.Fatalf("after undo: got %q, want %q", app.EditorText(), "first")
	}
	app.Update(tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})
	if app.EditorText() != `echo "hello";` {
		t.Fatalf("after redo: got %q, want %q", app.EditorText(), `echo "hello";`)
	}

	// F6 でフォーカス切替（editor -> output -> editor）
	app.Update(tea.KeyPressMsg{Code: tea.KeyF6})
	if app.focus != focusOutput {
		t.Fatalf("after F6: focus = %v, want focusOutput", app.focus)
	}
	app.Update(tea.KeyPressMsg{Code: tea.KeyF6})
	if app.focus != focusEditor {
		t.Fatalf("after second F6: focus = %v, want focusEditor", app.focus)
	}

	// F3 で eval モード切替
	app.Update(tea.KeyPressMsg{Code: tea.KeyF3})
	if app.session.Eval != "expression" {
		t.Fatalf("after F3: eval = %q, want expression", app.session.Eval)
	}
	app.Update(tea.KeyPressMsg{Code: tea.KeyF3})
	if app.session.Eval != "code" {
		t.Fatalf("after second F3: eval = %q, want code", app.session.Eval)
	}

	// コマンドバー経由で :set timeout 45、:save、:clear-code、:load を実行
	app.handleCommand(":set timeout 45")
	if app.session.Settings.Timeout != 45 {
		t.Fatalf("timeout = %d, want 45", app.session.Settings.Timeout)
	}
	app.handleCommand(":save")
	app.handleCommand(":clear-code")
	if app.EditorText() != "" {
		t.Fatalf("editor should be empty after :clear-code, got %q", app.EditorText())
	}
	app.handleCommand(":load " + tmpSave)
	if app.EditorText() != `echo "hello";` {
		t.Fatalf("reloaded code = %q", app.EditorText())
	}

	// 未実行時の Ctrl+C では終了せずステータスに Ctrl+Q 案内を表示
	_, cmd := app.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd != nil {
		t.Fatal("idle Ctrl+C should not return quit cmd")
	}
	if _, st := app.Status(); !strings.Contains(st, "Ctrl+Q") {
		t.Fatalf("expected Ctrl+Q hint in status, got %q", st)
	}

	// Bubble Tea プログラム上で F5 実行と Ctrl+Q 終了を確認
	p, errCh := startHeadlessProgram(t, app)
	p.Send(tea.KeyPressMsg{Code: tea.KeyF5})

	waitForCondition(t, 3*time.Second, func() bool {
		_, st := app.Status()
		return !app.IsRunning() && strings.Contains(st, "完了")
	})

	// 出力が反映されるのを待って終了
	p.Send(tea.KeyPressMsg{Code: 'q', Mod: tea.ModCtrl})
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Program.Run returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for Bubble Tea program to exit")
	}

	plainOut := ansi.Strip(app.OutputText())
	if !strings.Contains(plainOut, "結果: [0] => 日本語") || !strings.Contains(plainOut, "(php · local · 0.05s)") {
		t.Fatalf("unexpected output text: %q", plainOut)
	}
	mu.Lock()
	if gotCode != `echo "hello";` || gotMode != "code" {
		t.Fatalf("exec args = (%q, %q)", gotCode, gotMode)
	}
	mu.Unlock()
}

func TestTUIStopRunningWithCtrlC(t *testing.T) {
	session := newTestSession(t)
	app := New(session, Options{})
	app.SetEditorText(`sleep(30);`)

	started := make(chan struct{})
	app.execFn = func(s runner.Settings, code, mode string, out runner.Output, ctl *runner.Control) (runner.Result, error) {
		close(started)
		out.Stdout([]byte("working...\n"))
		<-ctl.Done()
		return runner.Result{
			ExitCode: -1,
			Reason:   ctl.Reason(),
			Runtime:  "php",
			Target:   s.Target,
			Duration: 100 * time.Millisecond,
		}, nil
	}

	p, errCh := startHeadlessProgram(t, app)
	p.Send(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("execFn did not start")
	}

	// 実行中に Ctrl+C を押すと PHP だけが停止し、TUI は終了しない
	time.Sleep(50 * time.Millisecond)
	p.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})

	waitForCondition(t, 3*time.Second, func() bool {
		_, st := app.Status()
		return !app.IsRunning() && strings.Contains(st, "停止")
	})

	select {
	case err := <-errCh:
		t.Fatalf("Ctrl+C while running should only stop execution, not exit (err=%v)", err)
	default:
	}

	p.Send(tea.KeyPressMsg{Code: 'q', Mod: tea.ModCtrl})
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Program.Run returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for Bubble Tea program to exit")
	}

	plainOut := ansi.Strip(app.OutputText())
	if !strings.Contains(plainOut, "working...") || !strings.Contains(plainOut, "[停止しました]") {
		t.Fatalf("unexpected stopped output: %q", plainOut)
	}
}

func TestTUILocalRealPHPExecution(t *testing.T) {
	phpBin := os.Getenv("PHP_BINARY")
	if phpBin == "" {
		p, err := exec.LookPath("php")
		if err != nil {
			t.Skip("PHP が見つからないためスキップ（PHP_BINARY で指定できます）")
		}
		phpBin = p
	}

	session := newTestSession(t)
	session.Settings.PhpPath = phpBin
	app := New(session, Options{})
	app.SetEditorText("echo \"こんにちは\\n\";\nvar_dump(['key' => 42]);")

	p, errCh := startHeadlessProgram(t, app)
	p.Send(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})

	waitForCondition(t, 5*time.Second, func() bool {
		_, st := app.Status()
		return !app.IsRunning() && strings.Contains(st, "完了")
	})

	p.Send(tea.KeyPressMsg{Code: 'q', Mod: tea.ModCtrl})
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Program.Run returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for Bubble Tea program to exit")
	}

	plainOut := ansi.Strip(app.OutputText())
	if !strings.Contains(plainOut, "こんにちは") || !strings.Contains(plainOut, `["key"]`) || !strings.Contains(plainOut, "int(42)") {
		t.Fatalf("unexpected real PHP output: %q", plainOut)
	}
}

func TestOutputPaneIncrementalMatchesFullWrap(t *testing.T) {
	full := strings.Join([]string{
		"short line",
		"very long ascii line 0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ",
		ansiRed + "日本語を含む長い行テスト：全角文字とASCIIが混在した出力の折り返し検証" + ansiReset,
		"",
		"trailing without newline",
	}, "\n")

	for _, width := range []int{12, 20, 40, 80} {
		wantLines := strings.Split(wrapOutputText(full, width), "\n")

		// 任意チャンクサイズで分割して増分追記した結果が完全一致することを検証
		for _, step := range []int{1, 3, 7, 19, len(full)} {
			pane := newOutputPane(width, 5)
			for i := 0; i < len(full); i += step {
				end := i + step
				if end > len(full) {
					end = len(full)
				}
				pane.Append(full[i:end], true)
			}
			if pane.TotalLineCount() != len(wantLines) {
				t.Fatalf("width=%d step=%d: TotalLineCount=%d, want %d", width, step, pane.TotalLineCount(), len(wantLines))
			}
			for idx, want := range wantLines {
				if got := pane.lineAt(idx); got != want {
					t.Fatalf("width=%d step=%d line %d: got %q, want %q", width, step, idx, got, want)
				}
			}
		}

		// 幅変更時に raw から正しく再折り返しされ、高さ変更のみでも壊れないことを検証
		pane := newOutputPane(80, 4)
		pane.SetContent(full)
		pane.SetSize(width, 4, full)
		pane.SetSize(width, 6, full)
		if pane.TotalLineCount() != len(wantLines) {
			t.Fatalf("after resize width=%d: TotalLineCount=%d, want %d", width, pane.TotalLineCount(), len(wantLines))
		}
		for idx, want := range wantLines {
			if got := pane.lineAt(idx); got != want {
				t.Fatalf("after resize width=%d line %d: got %q, want %q", width, idx, got, want)
			}
		}
	}
}

func visualIndexOf(plainLine, substr string) int {
	byteIdx := strings.Index(plainLine, substr)
	if byteIdx < 0 {
		return -1
	}
	return lipgloss.Width(plainLine[:byteIdx])
}

func TestFooterCenteredUnderCommandAndMultiTierWrapping(t *testing.T) {
	// バッジの描画幅が footerColumnWidth の前提と一致していることを検証
	for _, st := range []lipgloss.Style{styleBadgePrimary, styleBadgeStopActive, styleBadgeNormal} {
		for _, sp := range defaultFooterSpecs {
			gotW := lipgloss.Width(st.Render(sp.key))
			wantW := displayWidth(sp.key) + footerBadgePadding
			if gotW != wantW {
				t.Fatalf("badge width for %q = %d, want %d", sp.key, gotW, wantW)
			}
		}
	}

	session := newTestSession(t)

	// 幅ごとに段数・全項目表示・中央揃え・画面寸法を検証
	cases := []struct {
		name        string
		width       int
		height      int
		wantFooterH int
	}{
		{name: "wide_120", width: 120, height: 32, wantFooterH: 2},
		{name: "compact_100", width: 100, height: 30, wantFooterH: 2},
		{name: "compact_80", width: 80, height: 24, wantFooterH: 2},
		{name: "narrow_60", width: 60, height: 24, wantFooterH: 4},
		{name: "narrow_40", width: 40, height: 24, wantFooterH: 6},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := New(session, Options{})
			app.Update(tea.WindowSizeMsg{Width: tc.width, Height: tc.height})

			g := app.Geometry()
			if g.FooterH != tc.wantFooterH {
				t.Fatalf("width=%d: FooterH = %d, want %d", tc.width, g.FooterH, tc.wantFooterH)
			}

			lines := strings.Split(app.RenderContent(), "\n")
			if len(lines) != tc.height {
				t.Fatalf("line count = %d, want %d", len(lines), tc.height)
			}
			for i, line := range lines {
				if w := lipgloss.Width(line); w != tc.width {
					t.Fatalf("line %d: visual width = %d, want %d (line=%q)", i, w, tc.width, ansi.Strip(line))
				}
			}

			footerLines := lines[len(lines)-g.FooterH:]
			plainFooter := make([]string, len(footerLines))
			for i, fl := range footerLines {
				plainFooter[i] = ansi.Strip(fl)
			}

			// 全コマンドがキー行に存在し、その直下の意味行に中央揃えで対応する意味が配置されていることを確認
			for _, sp := range defaultFooterSpecs {
				found := false
				for tier := 0; tier < len(plainFooter); tier += 2 {
					keyRow := plainFooter[tier]
					descRow := plainFooter[tier+1]
					keyX := visualIndexOf(keyRow, sp.key)
					if keyX < 0 {
						continue
					}
					descX := visualIndexOf(descRow, sp.desc)
					if descX < 0 {
						t.Fatalf("key %q found on footer row %d, but desc %q missing on row %d\nkeyRow:  %q\ndescRow: %q",
							sp.key, tier, sp.desc, tier+1, keyRow, descRow)
					}
					// 中央揃え検証: キーと意味の中心座標の差が 0.5 桁以内（2倍値で差 <= 1）
					keyCenter2 := 2*keyX + displayWidth(sp.key)
					descCenter2 := 2*descX + displayWidth(sp.desc)
					diff := keyCenter2 - descCenter2
					if diff < 0 {
						diff = -diff
					}
					if diff > 1 {
						t.Fatalf("key %q (x=%d,w=%d) and desc %q (x=%d,w=%d) not centered (center2 diff=%d)\nkeyRow:  %q\ndescRow: %q",
							sp.key, keyX, displayWidth(sp.key), sp.desc, descX, displayWidth(sp.desc), diff, keyRow, descRow)
					}
					found = true
					break
				}
				if !found {
					t.Fatalf("footer item (%q, %q) not found in footer:\n%s", sp.key, sp.desc, strings.Join(plainFooter, "\n"))
				}
			}
		})
	}

	// 高さに制約がある狭い端末で、コマンドバー開閉に伴うフッター行数変化・キャッシュ無効化・寸法維持を検証
	t.Run("height_constrained_cmdbar_toggle", func(t *testing.T) {
		app := New(session, Options{})
		app.Update(tea.WindowSizeMsg{Width: 40, Height: 11})

		steps := []struct {
			openCmd     bool
			wantFooterH int
		}{
			{openCmd: false, wantFooterH: 4},
			{openCmd: true, wantFooterH: 2},
			{openCmd: false, wantFooterH: 4},
		}
		for _, st := range steps {
			if st.openCmd {
				app.showCommandBar(":")
			} else {
				app.hideCommandBar()
			}
			g := app.Geometry()
			if g.FooterH != st.wantFooterH {
				t.Fatalf("cmd=%v: FooterH = %d, want %d", st.openCmd, g.FooterH, st.wantFooterH)
			}
			if g.BodyH < 6 {
				t.Fatalf("cmd=%v: BodyH = %d, want >= 6", st.openCmd, g.BodyH)
			}
			lines := strings.Split(app.RenderContent(), "\n")
			if len(lines) != 11 {
				t.Fatalf("cmd=%v: line count = %d, want 11 (FooterH=%d, BodyH=%d)", st.openCmd, len(lines), g.FooterH, g.BodyH)
			}
			for i, line := range lines {
				if w := lipgloss.Width(line); w != 40 {
					t.Fatalf("cmd=%v line %d: width = %d, want 40", st.openCmd, i, w)
				}
			}
		}

		// 複数段フッター表示中でもコマンドバーのマウスクリック座標が一致することを確認
		app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		app.showCommandBar(":")
		app.setFocus(focusEditor)
		g := app.Geometry()
		app.Update(tea.MouseClickMsg{X: 5, Y: g.BodyY + g.BodyH, Button: tea.MouseLeft})
		if app.focus != focusCommand {
			t.Fatalf("expected focusCommand when clicking command bar with multi-tier footer (BodyY=%d BodyH=%d FooterH=%d)",
				g.BodyY, g.BodyH, g.FooterH)
		}
	})
}

func TestCommandBarShortcutF2AndCtrlColon(t *testing.T) {
	session := newTestSession(t)

	openCases := []struct {
		name string
		msg  tea.KeyPressMsg
	}{
		{name: "f2", msg: tea.KeyPressMsg{Code: tea.KeyF2}},
		{name: "f2_with_numlock", msg: tea.KeyPressMsg{Code: tea.KeyF2, Mod: tea.ModNumLock}},
		{name: "ctrl_o", msg: tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl}},
		{name: "ctrl_o_with_numlock", msg: tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl | tea.ModNumLock}},
		{name: "ctrl_o_with_capslock", msg: tea.KeyPressMsg{Code: 'O', Mod: tea.ModCtrl | tea.ModCapsLock}},
		{name: "ctrl_colon_jis", msg: tea.KeyPressMsg{Code: ':', Mod: tea.ModCtrl}},
		{name: "ctrl_colon_with_numlock", msg: tea.KeyPressMsg{Code: ':', Mod: tea.ModCtrl | tea.ModNumLock}},
		{name: "ctrl_shift_colon", msg: tea.KeyPressMsg{Code: ':', Mod: tea.ModCtrl | tea.ModShift}},
		{name: "ctrl_shift_semicolon_shifted_colon", msg: tea.KeyPressMsg{Code: ';', ShiftedCode: ':', Mod: tea.ModCtrl | tea.ModShift}},
		{name: "ctrl_shift_semicolon_us_csi_u", msg: tea.KeyPressMsg{Code: ';', Mod: tea.ModCtrl | tea.ModShift}},
	}

	for _, tc := range openCases {
		t.Run("open_"+tc.name, func(t *testing.T) {
			for _, startFocus := range []focusPane{focusEditor, focusOutput} {
				app := New(session, Options{})
				app.Update(tea.WindowSizeMsg{Width: 120, Height: 32})
				app.setFocus(startFocus)
				app.comp.open = true

				_, cmd := app.Update(tc.msg)
				if !app.cmdVisible || app.focus != focusCommand {
					t.Fatalf("focus=%v key=%+v: expected command bar open & focused, got cmdVisible=%v focus=%v",
						startFocus, tc.msg, app.cmdVisible, app.focus)
				}
				if app.cmdInput.Value() != ":" {
					t.Fatalf("expected cmdInput value %q, got %q", ":", app.cmdInput.Value())
				}
				if app.comp.open {
					t.Fatal("expected completion popup to close when opening command bar")
				}
				if cmd == nil {
					t.Fatal("expected textinput.Blink cmd when opening command bar")
				}

				// コマンドバー表示中の再押下では入力内容が壊れないこと
				app.Update(tc.msg)
				if !app.cmdVisible || app.cmdInput.Value() != ":" {
					t.Fatalf("repeating shortcut while cmdVisible mutated input: visible=%v val=%q",
						app.cmdVisible, app.cmdInput.Value())
				}
			}
		})
	}

	// エディタ上で通常の ':' 等はコマンドバーを開かず通常入力されること
	noOpenCases := []struct {
		name      string
		msg       tea.KeyPressMsg
		wantInput string
	}{
		{name: "plain_o", msg: tea.KeyPressMsg{Code: 'o', Text: "o"}, wantInput: "o"},
		{name: "ctrl_shift_o", msg: tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl | tea.ModShift}},
		{name: "ctrl_alt_o", msg: tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl | tea.ModAlt}},
		{name: "plain_colon", msg: tea.KeyPressMsg{Code: ':', Text: ":"}, wantInput: ":"},
		{name: "shifted_colon_us", msg: tea.KeyPressMsg{Code: ';', ShiftedCode: ':', Mod: tea.ModShift, Text: ":"}, wantInput: ":"},
		{name: "ctrl_alt_colon", msg: tea.KeyPressMsg{Code: ':', Mod: tea.ModCtrl | tea.ModAlt}},
		{name: "ctrl_semicolon_no_shift", msg: tea.KeyPressMsg{Code: ';', Mod: tea.ModCtrl}},
		{name: "jis_ctrl_asterisk", msg: tea.KeyPressMsg{Code: ':', ShiftedCode: '*', Mod: tea.ModCtrl | tea.ModShift}},
		{name: "jis_ctrl_plus", msg: tea.KeyPressMsg{Code: ';', ShiftedCode: '+', Mod: tea.ModCtrl | tea.ModShift}},
		{name: "ctrl_f2", msg: tea.KeyPressMsg{Code: tea.KeyF2, Mod: tea.ModCtrl}},
	}

	for _, tc := range noOpenCases {
		t.Run("no_open_"+tc.name, func(t *testing.T) {
			app := New(session, Options{})
			app.Update(tea.WindowSizeMsg{Width: 120, Height: 32})
			app.Update(tc.msg)
			if app.cmdVisible {
				t.Fatalf("key %+v should not open command bar", tc.msg)
			}
			if tc.wantInput != "" && app.EditorText() != tc.wantInput {
				t.Fatalf("expected editor text %q, got %q", tc.wantInput, app.EditorText())
			}
		})
	}

	// Ctrl+O でコマンドバーを開きそのままコマンド実行できること
	t.Run("execute_command_via_ctrl_o", func(t *testing.T) {
		app := New(session, Options{})
		app.Update(tea.WindowSizeMsg{Width: 120, Height: 32})
		app.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
		for _, r := range "layout rl" {
			app.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
		app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if app.cmdVisible {
			t.Fatal("expected command bar to close after Enter")
		}
		if app.Layout() != LayoutRightLeft {
			t.Fatalf("expected LayoutRightLeft after :layout rl via Ctrl+O, got %v", app.Layout())
		}
	})

	// Ctrl+: でコマンドバーを開きそのままコマンド実行できること
	t.Run("execute_command_via_ctrl_colon", func(t *testing.T) {
		app := New(session, Options{})
		app.Update(tea.WindowSizeMsg{Width: 120, Height: 32})
		app.Update(tea.KeyPressMsg{Code: ':', Mod: tea.ModCtrl})
		for _, r := range "layout tb" {
			app.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
		app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if app.cmdVisible {
			t.Fatal("expected command bar to close after Enter")
		}
		if app.Layout() != LayoutTopBottom {
			t.Fatalf("expected LayoutTopBottom after :layout tb via Ctrl+:, got %v", app.Layout())
		}
	})
}
