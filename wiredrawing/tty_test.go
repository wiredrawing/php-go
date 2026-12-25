package wiredrawing

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/hymkor/go-multiline-ny"
	"github.com/nyaosorg/go-readline-ny/keys"
	"github.com/nyaosorg/go-readline-ny/simplehistory"
	"github.com/nyaosorg/go-ttyadapter/auto"
)

func TestNormalizeTerminalKeyExtendedProtocols(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		want     string
		wantKeep bool
	}{
		// Kitty CSI-u: Ctrl+X（通常・NumLock・CapsLock・大文字・event=1/2・release=3）
		{name: "kitty_ctrl_x", raw: "\x1b[120;5u", want: keys.CtrlX, wantKeep: true},
		{name: "kitty_ctrl_x_numlock", raw: "\x1b[120;133u", want: keys.CtrlX, wantKeep: true},
		{name: "kitty_ctrl_x_capslock", raw: "\x1b[120;69u", want: keys.CtrlX, wantKeep: true},
		{name: "kitty_ctrl_x_num_caps", raw: "\x1b[120;197u", want: keys.CtrlX, wantKeep: true},
		{name: "kitty_ctrl_x_upper", raw: "\x1b[88;5u", want: keys.CtrlX, wantKeep: true},
		{name: "kitty_ctrl_x_press_event", raw: "\x1b[120;5:1u", want: keys.CtrlX, wantKeep: true},
		{name: "kitty_ctrl_x_release_ignored", raw: "\x1b[120;5:3u", want: "", wantKeep: false},
		// Kitty CSI-u: その他のよく使うキー
		{name: "kitty_ctrl_enter", raw: "\x1b[13;5u", want: "\x1b[13;5u", wantKeep: true},
		{name: "kitty_ctrl_enter_numlock", raw: "\x1b[13;133u", want: "\x1b[13;5u", wantKeep: true},
		{name: "kitty_alt_enter", raw: "\x1b[13;3u", want: keys.Escape + "\r", wantKeep: true},
		{name: "kitty_ctrl_space", raw: "\x1b[32;5u", want: "\x00", wantKeep: true},
		{name: "kitty_ctrl_c", raw: "\x1b[99;5u", want: keys.CtrlC, wantKeep: true},
		{name: "kitty_esc", raw: "\x1b[27u", want: keys.Escape, wantKeep: true},
		{name: "kitty_shift_tab", raw: "\x1b[9;2u", want: keys.ShiftTab, wantKeep: true},
		// xterm modifyOtherKeys
		{name: "mok_ctrl_x", raw: "\x1b[27;5;120~", want: keys.CtrlX, wantKeep: true},
		{name: "mok_ctrl_enter", raw: "\x1b[27;5;13~", want: "\x1b[13;5u", wantKeep: true},
		{name: "mok_alt_enter", raw: "\x1b[27;3;13~", want: keys.Escape + "\r", wantKeep: true},
		{name: "mok_ctrl_space", raw: "\x1b[27;5;32~", want: "\x00", wantKeep: true},
		// Win32 Input Mode
		{name: "win32_ctrl_x_keydown", raw: "\x1b[88;45;24;1;8;1_", want: keys.CtrlX, wantKeep: true},
		{name: "win32_ctrl_x_keyup_ignored", raw: "\x1b[88;45;24;0;8;1_", want: "", wantKeep: false},
		{name: "win32_ctrl_only_ignored", raw: "\x1b[17;29;0;1;8;1_", want: "", wantKeep: false},
		{name: "win32_ctrl_enter", raw: "\x1b[13;28;13;1;8;1_", want: "\x1b[13;5u", wantKeep: true},
		// NumLock ビット付き矢印キー / Focus イベント
		{name: "arrow_up_numlock", raw: "\x1b[1;129A", want: keys.Up, wantKeep: true},
		{name: "ctrl_right_numlock", raw: "\x1b[1;133C", want: keys.CtrlRight, wantKeep: true},
		{name: "focus_in_ignored", raw: "\x1b[I", want: "", wantKeep: false},
		// 素の制御文字・単独 Esc
		{name: "raw_ctrl_x", raw: keys.CtrlX, want: keys.CtrlX, wantKeep: true},
		{name: "raw_esc", raw: keys.Escape, want: keys.Escape, wantKeep: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, keep := normalizeTerminalKey(tc.raw)
			if keep != tc.wantKeep || got != tc.want {
				t.Fatalf("normalizeTerminalKey(%q) = (%q, %v), want (%q, %v)", tc.raw, got, keep, tc.want, tc.wantKeep)
			}
		})
	}
}

func TestCLITtySplitAndSubmitWithCtrlXVariants(t *testing.T) {
	// Read 境界で分断された Kitty CSI-u（"\x1b[12" + "0;133u"）や Win32 Input Mode、
	// modifyOtherKeys、キーリリース付きバーストで Ctrl+X が確実に実行されることを検証
	cases := []struct {
		name   string
		chunks []string
		want   string
	}{
		{
			name:   "split_kitty_ctrl_x_numlock",
			chunks: []string{"echo 1;", "\x1b[12", "0;133u\x1b[120;133:3u"},
			want:   "echo 1;",
		},
		{
			name:   "mok_ctrl_x",
			chunks: []string{"$a = 1;\r$b = 2;\x1b[27;5;120~"},
			want:   "$a = 1;\n$b = 2;",
		},
		{
			name:   "win32_ctrl_x",
			chunks: []string{"echo 2;", "\x1b[17;29;0;1;8;1_", "\x1b[88;45;24;1;8;1_"},
			want:   "echo 2;",
		},
		{
			name:   "single_esc_cancels_menu_then_kitty_ctrl_x",
			chunks: []string{"array_", "\t", "\x1b", "\x1b[120;5u"},
			want:   "array_",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			var testEd multiline.Editor
			testEd.SetTty(wrapCLITty(&auto.Pilot{Text: tc.chunks, Width: 80, Height: 24}))
			if err := configureMultilineEditor(&testEd, &out, simplehistory.New(), newCLICompleter()); err != nil {
				t.Fatalf("configureMultilineEditor failed: %v", err)
			}
			got, err := testEd.Read(context.Background())
			if err != nil {
				t.Fatalf("Read failed: %v", err)
			}
			if strings.Join(got, "\n") != tc.want {
				t.Fatalf("got %q, want %q", strings.Join(got, "\n"), tc.want)
			}
		})
	}
}
