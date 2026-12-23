package wiredrawing

import (
	"os"
	"unicode/utf8"
)

// ConsolePrinter は子プロセスの出力を色付きで端末へ書く。
// 出力は任意の位置で区切られて届くため、UTF-8 の文字の途中に色の
// エスケープシーケンスを挟まないよう、ストリームごとに不完全な末尾を保持する。
type ConsolePrinter struct {
	carry      [2][]byte
	carryColor [2]string
	current    string
	last       byte
	wrote      bool
}

// Write は stream（0: 標準出力、1: 標準エラー）の出力を color で書く。
func (p *ConsolePrinter) Write(stream int, color string, b []byte) {
	if len(b) == 0 {
		return
	}
	var data []byte
	if len(p.carry[stream]) == 0 {
		data = b
	} else {
		data = make([]byte, len(p.carry[stream])+len(b))
		copy(data, p.carry[stream])
		copy(data[len(p.carry[stream]):], b)
	}
	complete, rest := splitIncompleteUTF8(data)
	if len(rest) > 0 {
		p.carry[stream] = append(p.carry[stream][:0], rest...)
	} else {
		p.carry[stream] = p.carry[stream][:0]
	}
	p.carryColor[stream] = color
	p.emit(color, complete)
}

func (p *ConsolePrinter) emit(color string, b []byte) {
	if len(b) == 0 {
		return
	}
	if p.current != color {
		_, _ = os.Stdout.WriteString("\033[0m\033[" + color + "m")
		p.current = color
	}
	_, _ = os.Stdout.Write(b)
	p.last = b[len(b)-1]
	p.wrote = true
}

// Finish は保持していた残りを書いて色を戻し、行の途中なら改行する。
func (p *ConsolePrinter) Finish() {
	for i := range p.carry {
		p.emit(p.carryColor[i], p.carry[i])
		p.carry[i] = nil
	}
	if p.current != "" {
		_, _ = os.Stdout.WriteString("\033[0m")
		p.current = ""
	}
	if p.wrote && p.last != '\n' {
		_, _ = os.Stdout.WriteString("\n")
	}
	p.wrote = false
}

// splitIncompleteUTF8 は末尾の不完全な UTF-8 の文字を切り離す。
func splitIncompleteUTF8(b []byte) ([]byte, []byte) {
	for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax; i-- {
		c := b[i]
		if c&0xC0 == 0x80 {
			continue // 継続バイト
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
