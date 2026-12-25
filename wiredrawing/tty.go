package wiredrawing

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/nyaosorg/go-readline-ny/keys"
	"github.com/nyaosorg/go-ttyadapter"
	"github.com/nyaosorg/go-ttyadapter/tty10"
)

// cliTty は tty10.Tty をラップし、Kitty キーボードプロトコル (CSI ... u)、
// xterm modifyOtherKeys (CSI 27;mod;code~)、Win32 Input Mode (CSI ... _)、
// NumLock/CapsLock ビット付きシーケンスを go-readline-ny 標準のキーコードへ正規化する。
//
// go-readline-ny 既定の fav.Tty (tty10pe.Tty) は限定されたプレフィックスのみを待機するため、
// enableExtendedKeys (\x1b[>4;1m\x1b[>1u) 有効時に端末が送る \x1b[120;5u (Ctrl+X) や
// \x1b[13;5u (Ctrl+Enter)、\x1b[27;5;120~ 等を途中で分断してしまう問題を回避する。
type cliTty struct {
	base    ttyadapter.Tty
	pending []string
}

func newCLITty() ttyadapter.Tty {
	return &cliTty{base: &tty10.Tty{}}
}

func wrapCLITty(base ttyadapter.Tty) ttyadapter.Tty {
	return &cliTty{base: base}
}

func (t *cliTty) Open(onResize func(int, int)) error {
	return t.base.Open(onResize)
}

func (t *cliTty) IsOpen() bool {
	return t.base.IsOpen()
}

func (t *cliTty) Size() (int, int, error) {
	return t.base.Size()
}

func (t *cliTty) Close() error {
	t.pending = nil
	return t.base.Close()
}

func (t *cliTty) GetKey() (string, error) {
	for {
		if len(t.pending) == 0 {
			raw, err := t.base.GetKey()
			if err != nil {
				return "", err
			}
			// Read 境界で CSI / SS3 シーケンスが分断された場合は終端バイトまで結合する
			for isIncompleteEscape(raw) && len(raw) < 64 {
				more, moreErr := t.base.GetKey()
				if moreErr != nil {
					break
				}
				raw += more
			}
			t.pending = splitTerminalTokens(raw)
		}
		if len(t.pending) == 0 {
			continue
		}
		tok := t.pending[0]
		t.pending = t.pending[1:]
		if norm, keep := normalizeTerminalKey(tok); keep {
			return norm, nil
		}
	}
}

// isIncompleteEscape は末尾に終端バイト未到達の CSI / SS3 シーケンスがあるか判定する。
// 単独の "\x1b" (Esc) は完結した入力として false を返す。
func isIncompleteEscape(s string) bool {
	if len(s) < 2 {
		return false
	}
	if strings.HasSuffix(s, "\x1bO") {
		return true
	}
	if idx := strings.LastIndex(s, "\x1b["); idx >= 0 {
		j := idx + 2
		for j < len(s) && s[j] >= 0x20 && s[j] <= 0x3F {
			j++
		}
		if j >= len(s) {
			return true
		}
	}
	return false
}

// splitTerminalTokens は 1 回の Read で届いたバイト列を個別のキーシーケンスへ分割する。
func splitTerminalTokens(s string) []string {
	if len(s) == 0 {
		return nil
	}
	var tokens []string
	for i := 0; i < len(s); {
		if s[i] != '\x1b' {
			_, sz := utf8.DecodeRuneInString(s[i:])
			if sz <= 0 {
				sz = 1
			}
			tokens = append(tokens, s[i:i+sz])
			i += sz
			continue
		}
		// ESC 単独
		if i+1 >= len(s) {
			tokens = append(tokens, "\x1b")
			i++
			continue
		}
		switch s[i+1] {
		case '[': // CSI: ESC [ <params/intermediates> <final 0x40..0x7E>
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7E) {
				j++
			}
			if j < len(s) {
				j++
			}
			tokens = append(tokens, s[i:j])
			i = j
		case 'O': // SS3: ESC O <final>
			end := i + 2
			if end < len(s) {
				end++
			}
			tokens = append(tokens, s[i:end])
			i = end
		case '\x1b':
			tokens = append(tokens, "\x1b")
			i++
		default: // Alt + 1 ルーン（例: \x1b\r, \x1bp）
			_, sz := utf8.DecodeRuneInString(s[i+1:])
			if sz <= 0 {
				sz = 1
			}
			tokens = append(tokens, s[i:i+1+sz])
			i += 1 + sz
		}
	}
	return tokens
}

// normalizeTerminalKey は拡張キーボードシーケンスを go-readline-ny が扱うキーコードへ変換する。
// キーリリースイベントやフォーカス通知など無視すべきシーケンスは keep=false を返す。
func normalizeTerminalKey(tok string) (string, bool) {
	if len(tok) < 3 || tok[0] != '\x1b' || tok[1] != '[' {
		return tok, true
	}
	// フォーカスイン / アウト通知を無視
	if tok == "\x1b[I" || tok == "\x1b[O" {
		return "", false
	}

	final := tok[len(tok)-1]
	body := tok[2 : len(tok)-1]

	switch final {
	case 'u':
		return normalizeKittyCSIu(body, tok)
	case '~':
		return normalizeTildeCSI(body, tok)
	case '_':
		return normalizeWin32InputCSI(body)
	default:
		// 矢印・Home/End・F1-F4 等の NumLock/CapsLock ビット除去 (例: \x1b[1;133C -> \x1b[1;5C)
		if strings.HasPrefix(body, "1;") {
			if mod, ok := parseFirstInt(body[2:]); ok && mod > 1 {
				cleanMask := (mod - 1) &^ (64 | 128)
				if cleanMask != mod-1 {
					if cleanMask == 0 {
						return "\x1b[" + string(final), true
					}
					return "\x1b[1;" + strconv.Itoa(cleanMask+1) + string(final), true
				}
			}
		}
		return tok, true
	}
}

// normalizeKittyCSIu は Kitty keyboard protocol (CSI code[:shifted[:base]][;mod[:event]] u) を正規化する。
func normalizeKittyCSIu(body, orig string) (string, bool) {
	parts := strings.Split(body, ";")
	if len(parts) == 0 || parts[0] == "" {
		return orig, true
	}

	// code[:shifted[:base]]
	keyParts := strings.Split(parts[0], ":")
	code, err := strconv.Atoi(keyParts[0])
	if err != nil {
		return orig, true
	}
	shifted := 0
	if len(keyParts) >= 2 && keyParts[1] != "" {
		if v, err2 := strconv.Atoi(keyParts[1]); err2 == nil {
			shifted = v
		}
	}

	mod := 1
	eventType := 1
	if len(parts) >= 2 && parts[1] != "" {
		modParts := strings.Split(parts[1], ":")
		if modParts[0] != "" {
			if v, err2 := strconv.Atoi(modParts[0]); err2 == nil && v >= 1 {
				mod = v
			}
		}
		if len(modParts) >= 2 && modParts[1] != "" {
			if v, err2 := strconv.Atoi(modParts[1]); err2 == nil {
				eventType = v
			}
		}
	}
	// eventType == 3 はキーリリースイベントなので無視
	if eventType == 3 {
		return "", false
	}

	return mapCodeAndModifier(code, shifted, mod, orig)
}

// normalizeTildeCSI は xterm modifyOtherKeys (CSI 27;mod;code~) および
// NumLock/CapsLock 付き機能キー (CSI num;mod~) を正規化する。
func normalizeTildeCSI(body, orig string) (string, bool) {
	parts := strings.Split(body, ";")
	if len(parts) == 3 && parts[0] == "27" {
		mod, err1 := strconv.Atoi(parts[1])
		code, err2 := strconv.Atoi(parts[2])
		if err1 == nil && err2 == nil {
			return mapCodeAndModifier(code, 0, mod, orig)
		}
	}
	if len(parts) == 2 {
		if mod, ok := parseFirstInt(parts[1]); ok && mod > 1 {
			cleanMask := (mod - 1) &^ (64 | 128)
			if cleanMask != mod-1 {
				if cleanMask == 0 {
					return "\x1b[" + parts[0] + "~", true
				}
				return "\x1b[" + parts[0] + ";" + strconv.Itoa(cleanMask+1) + "~", true
			}
		}
	}
	return orig, true
}

func mapCodeAndModifier(code, shifted, mod int, orig string) (string, bool) {
	if mod < 1 {
		mod = 1
	}
	// Kitty / xterm 修飾ビット: shift=1, alt=2, ctrl=4, super=8, hyper=16, meta=32, caps_lock=64, num_lock=128
	mask := (mod - 1) &^ (64 | 128)
	shift := mask&1 != 0
	alt := mask&2 != 0
	ctrl := mask&4 != 0
	other := mask&^7 != 0

	if other {
		return orig, true
	}

	// Ctrl 単体（Shift/Alt なし）
	if ctrl && !alt {
		if !shift {
			if code >= 'a' && code <= 'z' {
				return string(byte(code - 'a' + 1)), true
			}
			if code >= 'A' && code <= 'Z' {
				return string(byte(code - 'A' + 1)), true
			}
		}
		switch code {
		case 13, 57414: // Enter / KP_Enter
			return "\x1b[13;5u", true
		case 32, '@': // Ctrl+Space / Ctrl+@
			return "\x00", true
		case '\\':
			return keys.CtrlBackslash, true
		case '_', '/':
			return keys.CtrlUnderbar, true
		case '[':
			return keys.Escape, true
		case ']':
			return keys.CtrlRBracket, true
		case '^':
			return keys.CtrlCaret, true
		}
		return orig, true
	}

	// Alt 単体（Ctrl なし）
	if alt && !ctrl {
		switch code {
		case 13, 57414:
			return keys.Escape + "\r", true
		case 127, 8:
			return keys.AltBackspace, true
		}
		if code >= 32 && code <= 126 {
			ch := rune(code)
			if shift && shifted >= 32 && shifted <= 126 {
				ch = rune(shifted)
			}
			return keys.Escape + string(ch), true
		}
		return orig, true
	}

	// 修飾なし / Shift のみ
	if !ctrl && !alt {
		switch code {
		case 27:
			return keys.Escape, true
		case 13, 57414:
			return keys.Enter, true
		case 9:
			if shift {
				return keys.ShiftTab, true
			}
			return keys.CtrlI, true
		case 127, 8:
			return keys.Backspace, true
		}
		if code >= 32 && code <= utf8.MaxRune {
			ch := rune(code)
			if shift && shifted >= 32 && shifted <= utf8.MaxRune {
				ch = rune(shifted)
			}
			return string(ch), true
		}
	}

	return orig, true
}

// normalizeWin32InputCSI は Windows Terminal の Win32 Input Mode
// (CSI Vk ; Sc ; Uc ; Kd ; Cs ; Rc _) を正規化する。
func normalizeWin32InputCSI(body string) (string, bool) {
	parts := strings.Split(body, ";")
	if len(parts) < 5 {
		return "", false
	}
	vk, _ := strconv.Atoi(parts[0])
	uc, _ := strconv.Atoi(parts[2])
	kd, _ := strconv.Atoi(parts[3])
	cs, _ := strconv.Atoi(parts[4])

	// キー解放イベントは無視
	if kd == 0 {
		return "", false
	}
	ctrl := cs&(0x0008|0x0004) != 0
	alt := cs&(0x0002|0x0001) != 0
	shift := cs&0x0010 != 0

	if ctrl && !alt && !shift && vk >= 'A' && vk <= 'Z' {
		return string(byte(vk - 'A' + 1)), true
	}
	switch vk {
	case 0x0D: // VK_RETURN
		if ctrl {
			return "\x1b[13;5u", true
		}
		if alt {
			return keys.Escape + "\r", true
		}
		return keys.Enter, true
	case 0x20: // VK_SPACE
		if ctrl {
			return "\x00", true
		}
	case 0x1B: // VK_ESCAPE
		return keys.Escape, true
	case 0x09: // VK_TAB
		if shift {
			return keys.ShiftTab, true
		}
		return keys.CtrlI, true
	case 0x08: // VK_BACK
		if alt {
			return keys.AltBackspace, true
		}
		return keys.Backspace, true
	case 0x25: // VK_LEFT
		if ctrl {
			return keys.CtrlLeft, true
		}
		return keys.Left, true
	case 0x26: // VK_UP
		if ctrl {
			return keys.CtrlUp, true
		}
		return keys.Up, true
	case 0x27: // VK_RIGHT
		if ctrl {
			return keys.CtrlRight, true
		}
		return keys.Right, true
	case 0x28: // VK_DOWN
		if ctrl {
			return keys.CtrlDown, true
		}
		return keys.Down, true
	case 0x24: // VK_HOME
		return keys.Home, true
	case 0x23: // VK_END
		return keys.End, true
	case 0x2E: // VK_DELETE
		return keys.Delete, true
	case 0x21: // VK_PRIOR (PageUp)
		return keys.PageUp, true
	case 0x22: // VK_NEXT (PageDown)
		return keys.PageDown, true
	}

	if uc > 0 && uc <= utf8.MaxRune {
		if alt && !ctrl {
			return keys.Escape + string(rune(uc)), true
		}
		return string(rune(uc)), true
	}
	// 修飾キー単体押下（uc == 0）は無視
	return "", false
}

func parseFirstInt(s string) (int, bool) {
	head, _, _ := strings.Cut(s, ":")
	v, err := strconv.Atoi(head)
	if err != nil {
		return 0, false
	}
	return v, true
}
