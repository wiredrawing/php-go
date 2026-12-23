package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"phpgo/runner"
	"phpgo/wiredrawing/inputter"
)

func BenchmarkStreamingOutput1MB(b *testing.B) {
	// 256 chunks x ~2KB = ~512KB of mixed ASCII + Japanese + ANSI output
	chunk := strings.Repeat("echo result: array(1) { [0] => string(12) \"こんにちは\" }\r\n", 32)
	const numChunks = 128

	s := newBenchSession(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		app := New(s, Options{})
		app.Update(tea.WindowSizeMsg{Width: 120, Height: 32})
		app.outputRaw.Reset()
		app.output.Clear()

		stream := newRunStream(1)
		app.mu.Lock()
		app.runID = 1
		app.running = true
		app.mu.Unlock()

		fmttr := &streamFormatter{}
		for c := 0; c < numChunks; c++ {
			formatted := fmttr.Format(streamStdout, []byte(chunk))
			app.Update(runOutputMsg{runID: 1, chunk: formatted, stream: stream})
		}
		tail := fmttr.Finish()
		app.Update(runFinishedMsg{runID: 1, tail: tail, statusColor: "green", statusText: "完了"})
	}
}

func BenchmarkRenderFrame(b *testing.B) {
	s := newBenchSession(b)
	app := New(s, Options{})
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 32})

	var code strings.Builder
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&code, "$var_%02d = array_map(fn($x) => $x * %d, range(1, 10));\n", i, i)
	}
	app.SetEditorText(code.String())

	var out strings.Builder
	for i := 0; i < 100; i++ {
		fmt.Fprintf(&out, "[%03d] 実行結果出力サンプル line value = %d\n", i, i*i)
	}
	app.setOutputContent(out.String(), false)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = app.RenderContent()
	}
}

func BenchmarkEditorNavigationKeys(b *testing.B) {
	s := newBenchSession(b)
	app := New(s, Options{})
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 32})

	var code strings.Builder
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&code, "$line_%03d = 'some moderately long php code snippet here for testing';\n", i)
	}
	app.SetEditorText(code.String())

	down := tea.KeyPressMsg{Code: tea.KeyDown}
	up := tea.KeyPressMsg{Code: tea.KeyUp}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i%2 == 0 {
			app.Update(down)
		} else {
			app.Update(up)
		}
	}
}

func BenchmarkStreamFormatter(b *testing.B) {
	asciiChunk := []byte(strings.Repeat("output line with plain newline 0123456789\n", 64))
	crlfChunk := []byte(strings.Repeat("output line with windows crlf こんにちは\r\n", 64))

	b.Run("LF", func(b *testing.B) {
		f := &streamFormatter{}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_ = f.Format(streamStdout, asciiChunk)
		}
	})
	b.Run("CRLF", func(b *testing.B) {
		f := &streamFormatter{}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_ = f.Format(streamStdout, crlfChunk)
		}
	})
}

func newBenchSession(b *testing.B) *inputter.Session {
	b.Helper()
	s := runner.DefaultSettings()
	s.Project = b.TempDir()
	normalized, err := s.Normalized()
	if err != nil {
		b.Fatal(err)
	}
	session := &inputter.Session{
		Settings: normalized,
		Mode:     "once",
		Eval:     "code",
	}
	if err := session.Validate(); err != nil {
		b.Fatal(err)
	}
	return session
}
