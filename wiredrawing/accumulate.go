package wiredrawing

import (
	"bytes"
	"fmt"
	"strings"

	"phpgo/config"
	"phpgo/runner"
)

// AccumulatedCode は蓄積した入力（先頭の <?php を含む）を連結して返す。
func (p *PHPExecuter) AccumulatedCode() string {
	var b strings.Builder
	for _, log := range p.Cat(1) {
		b.WriteString(log["text"].(string))
		b.WriteString("\n")
	}
	return b.String()
}

// RunAccumulated は蓄積した入力全体を1回だけ実行し、前回までに表示した分を除いた
// 新しい標準出力だけを表示する（repl モード）。
// PHP のエラー・警告が出た場合や停止した場合は、最後の入力（latestID）を取り消して false を返す。
func (p *PHPExecuter) RunAccumulated(s runner.Settings, latestID int64) bool {
	skip := p.previousLine
	seen := 0
	printer := &ConsolePrinter{}
	var stderr bytes.Buffer
	out := runner.Output{
		Stdout: func(b []byte) {
			start := 0
			if seen < skip {
				start = skip - seen
				if start > len(b) {
					start = len(b)
				}
			}
			seen += len(b)
			if start < len(b) {
				printer.Write(0, config.Blue, b[start:])
			}
		},
		Stderr: func(b []byte) { stderr.Write(b) },
	}
	res, err := runner.Execute(s, p.AccumulatedCode(), "code", out, nil)
	printer.Finish()
	if err != nil {
		fmt.Println(config.ColorWrapping(config.Red, err.Error()))
		p.Rollback()
		return false
	}
	failed := res.ExitCode != 0 || res.Reason != "" || stderr.Len() > 0
	if !failed {
		p.previousLine = seen
		if p.offsets == nil {
			p.offsets = map[int]int{}
		}
		p.offsets[int(latestID)] = seen
		return true
	}
	if stderr.Len() > 0 {
		color := config.Yellow
		if res.ExitCode != 0 {
			color = config.Red
		}
		message := strings.TrimRight(stderr.String(), "\r\n")
		fmt.Println(config.ColorWrapping(color, message))
		p.wholeErrors = append(p.wholeErrors, message+"\n")
	}
	if message := runner.Describe(res, s); res.Reason != "" && message != "" {
		fmt.Println(config.ColorWrapping(config.Red, message))
	}
	// 失敗した入力は蓄積から外す（以前と同じく、警告が出た入力も取り消す）
	p.Rollback()
	return false
}

// RestoreOffset は rollback 後に、残った最後の入力まで実行したときの出力位置に戻す。
// 取り消しのためにコードを再実行しない。
func (p *PHPExecuter) RestoreOffset() {
	p.previousLine = p.offsets[p.currentId()]
}

// ResetOffsets は clear で入力を破棄したときに出力位置を初期化する。
func (p *PHPExecuter) ResetOffsets() {
	p.previousLine = 0
	p.offsets = map[int]int{}
}
