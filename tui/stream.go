package tui

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

const (
	streamStdout = 0
	streamStderr = 1
)

const (
	ansiReset  = "\x1b[0m"
	ansiRed    = "\x1b[31m"
	ansiGreen  = "\x1b[32m"
	ansiYellow = "\x1b[33m"
	ansiCyan   = "\x1b[36m"
	ansiGray   = "\x1b[90m"
	ansiBold   = "\x1b[1m"
)

var stderrFatalKeywords = [][]byte{
	[]byte("Fatal error"),
	[]byte("Parse error"),
	[]byte("Uncaught"),
}

// streamFormatter は子プロセスから分割されて届く stdout/stderr のバイト列を
// UTF-8 の文字境界や CRLF を壊さずに ANSI 色付き文字列へ変換する。
type streamFormatter struct {
	carry     [2][]byte
	lastColor string
	lastByte  byte
	wrote     bool
}

// Format は stream（0: stdout, 1: stderr）のチャンクを表示用文字列へ変換する。
func (f *streamFormatter) Format(stream int, b []byte) string {
	if len(b) == 0 {
		return ""
	}
	var data []byte
	if len(f.carry[stream]) == 0 {
		data = b
	} else {
		data = make([]byte, len(f.carry[stream])+len(b))
		copy(data, f.carry[stream])
		copy(data[len(f.carry[stream]):], b)
	}
	complete, rest := splitStreamTail(data)
	if len(rest) > 0 {
		f.carry[stream] = append(f.carry[stream][:0], rest...)
	} else {
		f.carry[stream] = f.carry[stream][:0]
	}
	return f.render(stream, complete)
}

// Finish はストリーム末尾に保留されていた残りバイトを出力し、色をリセットする。
func (f *streamFormatter) Finish() string {
	var b strings.Builder
	for stream := range f.carry {
		if len(f.carry[stream]) > 0 {
			b.WriteString(f.render(stream, f.carry[stream]))
			f.carry[stream] = f.carry[stream][:0]
		}
	}
	if f.lastColor != "" {
		b.WriteString(ansiReset)
		f.lastColor = ""
	}
	return b.String()
}

// NeedsNewline は出力が改行以外で終わっている場合に true を返す。
func (f *streamFormatter) NeedsNewline() bool {
	return f.wrote && f.lastByte != '\n'
}

func (f *streamFormatter) render(stream int, b []byte) string {
	if len(b) == 0 {
		return ""
	}
	color := ""
	if stream == streamStderr {
		color = stderrANSIColor(b)
	}
	normalized := normalizeLineEndings(b)
	if len(normalized) == 0 {
		return ""
	}
	f.lastByte = normalized[len(normalized)-1]
	f.wrote = true

	// 色変更が不要な通常 stdout の高速パス（文字列変換 1 回のみ）
	if f.lastColor == color {
		return string(normalized)
	}

	var out strings.Builder
	out.Grow(len(normalized) + len(ansiReset) + len(color))
	out.WriteString(ansiReset)
	if color != "" {
		out.WriteString(color)
	}
	f.lastColor = color
	out.Write(normalized)
	return out.String()
}

func stderrANSIColor(b []byte) string {
	for _, word := range stderrFatalKeywords {
		if bytes.Contains(b, word) {
			return ansiRed
		}
	}
	return ansiYellow
}

func normalizeLineEndings(b []byte) []byte {
	idx := bytes.IndexByte(b, '\r')
	if idx < 0 {
		return b
	}
	out := make([]byte, 0, len(b))
	out = append(out, b[:idx]...)
	for i := idx; i < len(b); i++ {
		if b[i] == '\r' {
			out = append(out, '\n')
			if i+1 < len(b) && b[i+1] == '\n' {
				i++
			}
		} else {
			out = append(out, b[i])
		}
	}
	return out
}

// splitStreamTail は末尾の不完全な UTF-8 シーケンスまたは単独の '\r' を切り離す。
func splitStreamTail(b []byte) ([]byte, []byte) {
	if len(b) == 0 {
		return nil, nil
	}
	if b[len(b)-1] == '\r' {
		return b[:len(b)-1], b[len(b)-1:]
	}
	return splitIncompleteUTF8(b)
}

// splitIncompleteUTF8 は末尾の不完全な UTF-8 文字を切り離す。
func splitIncompleteUTF8(b []byte) ([]byte, []byte) {
	for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax; i-- {
		c := b[i]
		if c&0xC0 == 0x80 {
			continue
		}
		need := 1
		switch {
		case c&0xE0 == 0xC0:
			need = 2
		case c&0xF0 == 0xE0:
			need = 3
		case c&0xF8 == 0xF0:
			need = 4
		}
		if len(b)-i < need {
			return b[:i], b[i:]
		}
		return b, nil
	}
	return b, nil
}
