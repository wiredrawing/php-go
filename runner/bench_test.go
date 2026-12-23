package runner

import (
	"bytes"
	"strings"
	"testing"
)

func BenchmarkProtocolPush(b *testing.B) {
	chunk := []byte(strings.Repeat("PHP Warning: Undefined variable $foo in /var/www/html/app.php on line 42\n", 32))
	marker := "__PHP_WORKBENCH_0123456789abcdef0123456789abcdef__"

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p := newProtocol(marker)
		for j := 0; j < 64; j++ {
			_, _ = p.push(chunk)
		}
		_ = p.flush()
	}
}

func BenchmarkDecodeUTF16(b *testing.B) {
	var raw bytes.Buffer
	raw.Write([]byte{0xFF, 0xFE})
	for _, r := range strings.Repeat("WSL error message sample text\r\n", 32) {
		raw.WriteByte(byte(r))
		raw.WriteByte(byte(r >> 8))
	}
	data := raw.Bytes()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = decode(data)
	}
}
