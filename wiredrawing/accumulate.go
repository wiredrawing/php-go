package wiredrawing

import (
	"bytes"
	"fmt"
	"os"
	"strings"

	"phpgo/config"
	"phpgo/runner"
)

// AccumulatedCode は蓄積した入力（先頭の <?php を含む）を連結して返す。
// 物理ファイルを直接 1 回だけ読み、行ごとの map 生成・再連結を避ける。
func (p *PHPExecuter) AccumulatedCode() string {
	data, err := os.ReadFile(p.physicalPath)
	if err != nil {
		return "\n"
	}
	return string(data) + "\n"
}

// RunAccumulated は蓄積した入力全体を1回だけ実行し、前回までに表示した分を除いた
// 新しい標準出力だけを表示する（repl モード）。
// PHP のエラー・警告が出た場合や停止した場合は、最後の入力を取り消して false を返す。
func (p *PHPExecuter) RunAccumulated(s runner.Settings) bool {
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
		for len(p.offsetStack) < len(p.sizeStack) {
			p.offsetStack = append(p.offsetStack, seen)
		}
		if len(p.offsetStack) > 0 {
			p.offsetStack[len(p.offsetStack)-1] = seen
		}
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
	if len(p.offsetStack) == 0 {
		p.previousLine = 0
		return
	}
	p.previousLine = p.offsetStack[len(p.offsetStack)-1]
}

// ResetOffsets は clear で入力を破棄したときに出力位置を初期化する。
func (p *PHPExecuter) ResetOffsets() {
	p.previousLine = 0
	p.offsetStack = []int{0}
}
