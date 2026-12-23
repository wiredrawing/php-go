package runner

import (
	"bytes"
	"encoding/json"
	"unicode/utf16"
	"unicode/utf8"
)

// protocol は WSL・Docker の実行テンプレートが標準エラーに書く
// "<marker>{json}\n" 形式の制御行を取り除き、イベントとして取り出す。
type protocol struct {
	marker []byte
	buffer []byte
}

func newProtocol(marker string) *protocol {
	return &protocol{marker: []byte(marker)}
}

// push は受け取ったバイト列から制御行を取り除き、表示する部分とイベントを返す。
// マーカーの途中で区切られている可能性がある末尾は次回まで保持する。
func (p *protocol) push(b []byte) ([]byte, []map[string]any) {
	if len(b) == 0 {
		return nil, nil
	}
	p.buffer = append(p.buffer, b...)
	var visible []byte
	var events []map[string]any
	keep := len(p.marker) - 1
	if keep < 0 {
		keep = 0
	}
	for {
		i := bytes.Index(p.buffer, p.marker)
		if i >= 0 {
			if i > 0 {
				visible = append(visible, p.buffer[:i]...)
			}
			rest := p.buffer[i:]
			end := bytes.IndexByte(rest, '\n')
			if end >= 0 {
				line := rest[:end+1]
				var event map[string]any
				if err := json.Unmarshal(line[len(p.marker):], &event); err == nil && event != nil {
					events = append(events, event)
				} else {
					visible = append(visible, line...)
				}
				rem := copy(p.buffer, rest[end+1:])
				p.buffer = p.buffer[:rem]
				continue
			}
			if len(rest) > 4096 {
				visible = append(visible, rest[0])
				rem := copy(p.buffer, rest[1:])
				p.buffer = p.buffer[:rem]
				continue
			}
			if i > 0 {
				rem := copy(p.buffer, rest)
				p.buffer = p.buffer[:rem]
			}
			break
		}
		count := len(p.buffer) - keep
		if count > 0 {
			if visible == nil {
				visible = make([]byte, count)
				copy(visible, p.buffer[:count])
			} else {
				visible = append(visible, p.buffer[:count]...)
			}
			rem := copy(p.buffer, p.buffer[count:])
			p.buffer = p.buffer[:rem]
		}
		break
	}
	// 大きなスパイクの後もメモリを保持し続けないよう、余剰キャパシティのみ縮小する。
	if cap(p.buffer) > 64*1024 && len(p.buffer) < 4096 {
		p.buffer = append([]byte(nil), p.buffer...)
	}
	return visible, events
}

// flush は保持している残りをすべて返す。
func (p *protocol) flush() []byte {
	rest := p.buffer
	p.buffer = nil
	return rest
}

// decode は wsl.exe が UTF-16LE で書くメッセージを UTF-8 に変換する。
// UTF-8 として正しいバイト列はそのまま返す。
func decode(b []byte) []byte {
	isUTF16 := bytes.IndexByte(b, 0) >= 0 || (!utf8.Valid(b) && len(b)%2 == 0)
	if !isUTF16 {
		return b
	}
	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	runes := utf16.Decode(units)
	if len(runes) > 0 && runes[0] == '\uFEFF' {
		runes = runes[1:]
	}
	out := make([]byte, 0, len(runes))
	for _, r := range runes {
		if r == 0 {
			continue
		}
		out = utf8.AppendRune(out, r)
	}
	return out
}
