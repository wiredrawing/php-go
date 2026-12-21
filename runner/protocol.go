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
	p.buffer = append(p.buffer, b...)
	var visible []byte
	var events []map[string]any
	for {
		i := bytes.Index(p.buffer, p.marker)
		if i >= 0 {
			visible = append(visible, p.buffer[:i]...)
			p.buffer = p.buffer[i:]
			end := bytes.IndexByte(p.buffer, '\n')
			if end >= 0 {
				line := p.buffer[:end+1]
				var event map[string]any
				if err := json.Unmarshal(line[len(p.marker):], &event); err == nil && event != nil {
					events = append(events, event)
				} else {
					visible = append(visible, line...)
				}
				p.buffer = append([]byte(nil), p.buffer[end+1:]...)
				continue
			}
			if len(p.buffer) > 4096 {
				visible = append(visible, p.buffer[0])
				p.buffer = p.buffer[1:]
				continue
			}
			break
		}
		keep := len(p.marker) - 1
		if keep < 0 {
			keep = 0
		}
		count := len(p.buffer) - keep
		if count > 0 {
			visible = append(visible, p.buffer[:count]...)
			p.buffer = append([]byte(nil), p.buffer[count:]...)
		}
		break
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
	units := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		units = append(units, uint16(b[i])|uint16(b[i+1])<<8)
	}
	s := string(utf16.Decode(units))
	s = string(bytes.TrimPrefix([]byte(s), []byte("\uFEFF")))
	return bytes.ReplaceAll([]byte(s), []byte{0}, nil)
}
