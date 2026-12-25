package wiredrawing

import (
	"bufio"
	"bytes"
	"context"
	//"database/sql"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"phpgo/config"
	. "phpgo/errorhandler"
	"phpgo/highlight"
	"regexp"

	"github.com/atotto/clipboard"
	"github.com/hymkor/go-multiline-ny"
	"github.com/mattn/go-colorable"
	"github.com/nyaosorg/go-readline-ny"
	"github.com/nyaosorg/go-readline-ny/keys"
	"github.com/nyaosorg/go-readline-ny/simplehistory"
	//"runtime"
	//"runtime/debug"
	"strings"
	"sync"
)

type PHPSource struct {
	text     string
	sourceId int
}

// InArray ------------------------------------------------
// PHPのin_array関数をシミュレーション
// 第二引数 haystackに第一引数 needleが含まれていれば
// true それ以外は false
// ------------------------------------------------
func InArray(needle string, haystack []string) bool {

	// 第二引数に指定されたスライスをループさせる
	for _, value := range haystack {
		if needle == value {
			return true
		}
	}

	return false
}

var ed multiline.Editor

// SubmitOnEnterWhen はキー入力のたびに走るため、線形検索を避けて
// O(1) ルックアップ可能な set 形式で保持する。
var worsToExisSet = map[string]struct{}{
	"exit":     {},
	"cat":      {},
	"yes":      {},
	"rollback": {},
	"save":     {},
	"clear":    {},
	"\\c":      {},
}

// StdInput 用の一度だけの初期化。
// BindKey / SetPrompt / SubmitOnEnterWhen / SetWriter / SetHistory などは
// 入力ごとに変える必要がない静的な設定なので、プロセス内で 1 度だけ実行する。
var (
	stdInputInitOnce  sync.Once
	stdInputHistory   = simplehistory.New()
	stdInputCompleter = newCLICompleter()
	// エディタ出力と拡張キーボードプロトコルの制御シーケンスを書き込む共有 Writer。
	stdInputWriter = colorable.NewColorableStdout()
)

// SetCompletionProvider は --cli モードの入力補完が参照する
// プロジェクトシンボル・Laravel モード・蓄積コードのプロバイダを設定する。
func SetCompletionProvider(p CompletionProvider) {
	stdInputCompleter.setProvider(p)
}

// Ctrl+Enter を Enter と区別するための拡張キーボードプロトコル制御シーケンス。
// 非対応の端末では単に無視される。
//   - "\x1b[>4;1m" : xterm modifyOtherKeys=1 (xterm / VTE 系など)
//   - "\x1b[>1u"   : kitty keyboard protocol disambiguate (kitty / WezTerm / Alacritty / foot など)
//
// 入力読み取り中のみ有効化し、PHP 実行中やアプリ終了後に親シェルへ
// 影響を残さないよう読み取り完了直後に必ず解除する。
const (
	enableExtendedKeys  = "\x1b[>4;1m\x1b[>1u"
	disableExtendedKeys = "\x1b[<u\x1b[>4;0m"
)

type osClipboard struct{}

func (osClipboard) Read() (string, error) {
	return clipboard.ReadAll()
}

func (osClipboard) Write(s string) error {
	return clipboard.WriteAll(s)
}

func configureMultilineEditor(editor *multiline.Editor, writer io.Writer, history readline.IHistory, comp *cliCompleter) error {
	// BindKey は内部で editor.init() -> LineEditor.Init() を呼ぶため、
	// Tty / Writer / History / Clipboard / Prompt / Highlight / OnAfterRender は BindKey より前に設定する。
	// 既定の fav.Tty (tty10pe.Tty) は Kitty CSI-u / modifyOtherKeys を途中分断するため、
	// テスト等で Tty が差し替えられていない場合は cliTty を使用する。
	if editor.LineEditor.Tty == nil {
		editor.SetTty(newCLITty())
	}
	// To enable escape sequence on Windows.
	// (On other operating systems, it can be omitted)
	if writer != nil {
		editor.SetWriter(writer)
	}
	if history != nil {
		editor.SetHistory(history)
	}
	editor.SetHistoryCycling(true)
	editor.LineEditor.Clipboard = osClipboard{}

	editor.SetPrompt(func(w io.Writer, lnum int) (int, error) {
		return fmt.Fprintf(w, "\033[0m%d:>>> ", lnum+1)
	})

	// TUI と同じ PHP 字句解析器・256色配色でリアルタイムにシンタックスハイライトする。
	editor.Highlight = NewPHPReadlineHighlights()
	editor.DefaultColor = highlight.ANSIReset
	editor.ResetColor = highlight.ANSIReset

	// インライン予測（ゴーストテキスト）はアクティブ行専用の LineEditor.OnAfterRender に設定する。
	// （editor.OnAfterRender に設定すると非アクティブ行にも描かれてしまうため。）
	if comp != nil {
		editor.LineEditor.OnAfterRender = func(b *readline.Buffer, availWidth int) {
			comp.onAfterRender(editor, b, availWidth)
		}
	}

	type ac = readline.AnonymousCommand
	bindings := []struct {
		key keys.Code
		cmd readline.Command
	}{
		{keys.Delete, ac(editor.CmdBackwardDeleteChar)},
		{keys.Backspace, ac(editor.CmdBackwardDeleteChar)},
		{keys.CtrlBackslash, ac(editor.Submit)},
		{keys.CtrlZ, ac(editor.Submit)},
		{keys.CtrlUnderbar, ac(editor.Submit)},
		// TUI と同様に Ctrl+X で入力途中からでも即座に実行 (Submit) する。
		{keys.CtrlX, ac(editor.Submit)},
		{keys.Code("\x1b[120;5u"), ac(editor.Submit)},    // kitty protocol Ctrl+X
		{keys.Code("\x1b[27;5;120~"), ac(editor.Submit)}, // xterm modifyOtherKeys Ctrl+X
		// Ctrl+Enter で入力内容を実行 (Submit) する。
		// Windows (conhost / Windows Terminal) は Ctrl+Enter を LF(0x0A) として
		// 送信するため CtrlJ で検出できる。
		{keys.CtrlJ, ac(editor.Submit)},
		// Linux の多くの端末は素の状態では Enter と Ctrl+Enter をどちらも CR で
		// 送信して区別できないため、enableExtendedKeys で有効化したプロトコルが
		// 送ってくる Ctrl+Enter のシーケンスにもバインドする。
		{keys.Code("\x1b[13;5u"), ac(editor.Submit)},    // kitty protocol / xterm formatOtherKeys=1
		{keys.Code("\x1b[27;5;13~"), ac(editor.Submit)}, // xterm modifyOtherKeys
	}
	if comp != nil {
		bindings = append(bindings,
			// 行末のゴースト予測を → / Ctrl+F で確定（予測なし時は通常の右移動）
			struct {
				key keys.Code
				cmd readline.Command
			}{keys.Right, ac(comp.cmdForwardOrAcceptGhost(editor))},
			struct {
				key keys.Code
				cmd readline.Command
			}{keys.CtrlF, ac(comp.cmdForwardOrAcceptGhost(editor))},
			// Tab: 行頭・空白直後はインデント、コード入力中は補完＆対話選択メニュー
			struct {
				key keys.Code
				cmd readline.Command
			}{keys.CtrlI, ac(comp.cmdTabComplete(editor))},
			// Ctrl+Space: 任意位置から手動補完（標準 NUL + Kitty 拡張シーケンス）
			struct {
				key keys.Code
				cmd readline.Command
			}{keys.Code("\x00"), ac(comp.cmdManualComplete(editor))},
			struct {
				key keys.Code
				cmd readline.Command
			}{keys.Code("\x1b[32;5u"), ac(comp.cmdManualComplete(editor))},
		)
	}
	for _, b := range bindings {
		if err := editor.BindKey(b.key, b.cmd); err != nil {
			return err
		}
	}

	// BindKey で editor.init() が完了した後に LineFeedWriter をラップし、
	// ReadLine 終了時（Submit / NewLine / 上下移動 / Ctrl+C 等）に必ずゴーストテキストを消去する。
	if comp != nil {
		origLF := editor.LineEditor.LineFeedWriter
		editor.LineEditor.LineFeedWriter = func(rc readline.Result, w io.Writer) (int, error) {
			comp.clearGhost(w)
			if origLF != nil {
				return origLF(rc, w)
			}
			return 0, nil
		}
	}

	editor.SubmitOnEnterWhen(func(lines []string, index int) bool {
		// 「:」で始まる1行（:mode・:set など）はEnterだけで確定する
		if len(lines) == 1 && strings.HasPrefix(lines[0], ":") {
			return true
		}
		// strip input text.
		var lineFeed = 0
		var c = 0
		for i := len(lines) - 1; i >= 0; i-- {
			if i == len(lines)-1 {
				if _, ok := worsToExisSet[lines[i]]; ok {
					return true
				}
			}
			if c < 2 {
				if lines[i] == "" {
					lineFeed++
				} else {
					lineFeed = 0
				}
				if lineFeed >= 2 {
					return true
				}
			}
			c++
		}
		return false
	})
	return nil
}

func initStdInput() {
	Catch(configureMultilineEditor(&ed, stdInputWriter, stdInputHistory, stdInputCompleter))
}

// readLines は拡張キーボードプロトコルを有効化した状態で ed.Read を実行する。
// Read から戻ったら (エラーや panic 時も含めて) 即座にプロトコルを解除し、
// PHP 実行中や終了後のシェルに影響を残さない。
func readLines(ctx context.Context) ([]string, error) {
	_, _ = io.WriteString(stdInputWriter, enableExtendedKeys)
	defer func() {
		_, _ = io.WriteString(stdInputWriter, disableExtendedKeys)
	}()
	return ed.Read(ctx)
}

// StdInput ----------------------------------------
// 標準入力から入力された内容を文字列で返却する
// ----------------------------------------
func StdInput(prompt string, previousInput string, p *PHPExecuter) (string, int) {
	stdInputInitOnce.Do(initStdInput)
	stdInputCompleter.refreshTurnSnapshot()

	ctx := context.Background()

	if len(previousInput) > 0 &&
		previousInput != "exit" && previousInput != "rollback" &&
		previousInput != "cat" && previousInput != "save" {
		ed.SetDefault(strings.Split(previousInput, "\n"))
	} else {
		ed.SetDefault(nil)
	}

	for {
		lines, err := readLines(ctx)
		if err != nil {
			_, ferr := fmt.Fprintln(os.Stderr, err.Error())
			Catch(ferr)
			return strings.Join(lines, ""), 0
		}
		if len(lines) == 0 {
			return "", 0
		}

		// 末尾の非空行が "\\c" センチネルなら除外対象としてインデックスを記録。
		// (旧コードの "fixed[len(fixed)-1] == \\c なら drop" を中間スライス無しで実現)
		sentinelIdx := -1
		for i := len(lines) - 1; i >= 0; i-- {
			if len(lines[i]) > 0 {
				if lines[i] == "\\c" {
					sentinelIdx = i
				}
				break
			}
		}

		// 履歴用 (空文字以外を含める) と 結果用 (TrimSpace で空でない行のみ) の
		// 2 文字列を、中間 []string を介さず 1 パスで Builder に積む。
		var historyBuilder, resultBuilder strings.Builder
		hasHistory := false
		hasResult := false
		for i, v := range lines {
			if i == sentinelIdx || len(v) == 0 {
				continue
			}
			if hasHistory {
				historyBuilder.WriteByte('\n')
			}
			historyBuilder.WriteString(v)
			hasHistory = true
			if strings.TrimSpace(v) != "" {
				if hasResult {
					resultBuilder.WriteByte('\n')
				}
				resultBuilder.WriteString(v)
				hasResult = true
			}
		}
		if !hasHistory {
			return "", 0
		}

		stdInputHistory.Add(historyBuilder.String())
		result := resultBuilder.String()
		if strings.HasSuffix(result, "_") {
			result = result[:len(result)-1]
		}
		result = strings.TrimRight(result, "\n")
		return result, 0
	}
}

type PHPExecuter struct {
	PhpPath            string
	IsPermissibleError bool
	ErrorBuffer        []byte
	ngFile             string
	ngFileFp           *os.File
	previousLine       int
	// アプリケーション起動時からの全エラーメッセージを保持する
	wholeErrors []string
	//db              *sql.DB
	fp *os.File
	// 物理ファイルへ書き込んだ直後の累積バイト数を積むスタック。
	// Rollback 時に末尾を pop し、その手前の値まで Truncate するための位置情報。
	// 入力文字列そのものは保持しない (ファイルに書き戻すのと同じ内容を二重に持たない)。
	sizeStack []int64
	// 各入力まで実行したときの標準出力バイト数を積むスタック (sizeStack と同じ深さ)。
	offsetStack  []int
	physicalPath string
	// DetectFatalError が PHP を 1 度起動した際に拾った stdout の "新規分" を
	// キャッシュしておくバッファ。続けて呼ばれる Execute が PHP を再起動せずに
	// これをそのまま os.Stdout に流すことで、入力 1 回あたりの fork+exec を半減させる。
	// WriteToFile / Rollback でソースが変わるたびに nil に戻して無効化する。
	cachedStdout *bytes.Buffer
}

func (p *PHPExecuter) InitDB() {
	path, err := os.UserHomeDir()
	if err != nil {
		log.Fatal(err)
	}
	p.InitWithPath(path + "/.hidden.php")
}

// InitWithPath は指定した物理ファイルパスで PHPExecuter を初期化する。
func (p *PHPExecuter) InitWithPath(physicalPath string) {
	const InitialInput = "<?php" + "\n"
	p.physicalPath = physicalPath
	physicalPointer, fileErr := os.Create(physicalPath)
	Catch(fileErr)
	p.fp = physicalPointer
	// <?phpタグを記述
	_, e := p.fp.WriteString(InitialInput)
	Catch(e)
	e = p.fp.Close()
	Catch(e)
	// 初期状態 (<?php\n) のサイズをスタックの底に積む。
	p.sizeStack = []int64{int64(len(InitialInput))}
	p.offsetStack = []int{0}
}

// Clear は蓄積した入力を初期状態（<?php のみ）に戻す。
func (p *PHPExecuter) Clear() {
	const initialInput = "<?php\n"
	fp, err := os.Create(p.physicalPath)
	Catch(err)
	_, err = fp.WriteString(initialInput)
	Catch(err)
	Catch(fp.Close())
	p.sizeStack = []int64{int64(len(initialInput))}
	p.offsetStack = []int{0}
	p.previousLine = 0
	p.cachedStdout = nil
}

// Save は蓄積した PHP コードを指定ファイルへ保存する。
func (p *PHPExecuter) Save(fileName string) error {
	return os.WriteFile(fileName, []byte(p.AccumulatedCode()), 0o644)
}

// WholeErrors ----------------------------------------
func (p *PHPExecuter) WholeErrors() []string {
	return p.wholeErrors
}

// ResetWholeErrors ----------------------------------------
// 溜まったエラーメッセージをリセットする
func (p *PHPExecuter) ResetWholeErrors() {
	p.wholeErrors = []string{}
}

func (p *PHPExecuter) Cat() []map[string]interface{} {
	var logs []map[string]interface{}
	var f []byte
	p.fp, _ = os.OpenFile(p.physicalPath, os.O_RDWR|os.O_CREATE, 0777)
	_, _ = p.fp.Seek(0, 0)
	f, _ = io.ReadAll(p.fp)
	var sliced = strings.Split(string(f), "\n")
	for k, v := range sliced {
		var tempMap = map[string]interface{}{
			"id":   k,
			"text": v,
		}
		logs = append(logs, tempMap)
	}
	p.fp.Close()
	return logs
}

// SetPreviousList ----------------------------------------
// 前回のセーブポイントを変更する
func (p *PHPExecuter) SetPreviousList(number int) int {
	var currenetLine = p.previousLine
	p.previousLine = number
	return currenetLine
}
func (p *PHPExecuter) GetPreviousList() int {
	return p.previousLine
}
func (p *PHPExecuter) SetPhpExcutePath(phpPath string) {
	if phpPath == "" {
		p.PhpPath = "php"
	}
	p.PhpPath = phpPath
}

func (p *PHPExecuter) Execute(showBuffer bool) (int, error) {
	// DetectFatalError が既に PHP を起動して stdout 新規分をキャッシュしていれば、
	// 再起動せずにそれを流すだけで済む (= プロセス起動コストの半減)。
	if p.cachedStdout != nil {
		return p.consumeCachedStdout(showBuffer), nil
	}
	// キャッシュ無し (例: rollback 後のサイレント再走) は従来通り PHP を起動して
	// stdout をストリーミングする。
	return p.runAndStreamStdout(showBuffer)
}

func (p *PHPExecuter) consumeCachedStdout(showBuffer bool) int {
	buf := p.cachedStdout
	p.cachedStdout = nil

	written := buf.Len()

	fmt.Print("\033[" + config.Blue + "m")
	if showBuffer {
		_, _ = buf.WriteTo(os.Stdout)
	}
	fmt.Print("\033[0m")

	// previousLine は DetectFatalError 実行時の "skip 量" を維持しているので、
	// 今回の新規分 written を足せばこの run 全体の総バイト数になる。
	p.previousLine += written
	p.ErrorBuffer = []byte{}
	return written
}

func (p *PHPExecuter) runAndStreamStdout(showBuffer bool) (int, error) {
	command := exec.Command(p.PhpPath, p.fp.Name())

	stdout, err := command.StdoutPipe()
	if err != nil {
		return 0, err
	}
	if err = command.Start(); err != nil {
		return 0, err
	}

	fmt.Print("\033[" + config.Blue + "m")

	// 前回実行までに出力済みのバイトはスキップして、未出力分のみを
	// 4KB の固定バッファでストリーミングする。
	buf := make([]byte, 4096)

	var skipped int64
	if p.previousLine > 0 {
		skipped, err = io.CopyN(io.Discard, stdout, int64(p.previousLine))
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			fmt.Fprintln(os.Stderr, err.Error())
			_ = command.Wait()
			fmt.Print("\033[0m")
			p.previousLine = int(skipped)
			p.ErrorBuffer = []byte{}
			return 0, nil
		}
	}

	var dst io.Writer = io.Discard
	if showBuffer {
		dst = os.Stdout
	}
	written, copyErr := io.CopyBuffer(dst, stdout, buf)
	if copyErr != nil {
		fmt.Fprintln(os.Stderr, copyErr.Error())
	}

	_ = command.Wait()

	fmt.Print("\033[0m")
	p.previousLine = int(skipped + written)
	p.ErrorBuffer = []byte{}
	return int(written), nil
}

// DetectFatalError ----------------------------------------
// 事前にPHPの実行結果がエラーであるかどうかを判定する
func (p *PHPExecuter) DetectFatalError() (bool, error) {

	defer func() {
		if err := recover(); err != nil {
			if err, ok := err.(error); ok {
				fmt.Println(err)
				return
				//return []byte{}, err
			}
		}
		return
	}()
	//panic(errors.New("意図しないエラー"))
	// PHPのエラーメッセージの正規表現を事前コンパイルする
	//const ParseErrorString = `PHP[ ]+?Parse[ ]+?error:[ ]+?syntax[ ]+?error`
	const ParseErrorString = `PHP[ ]+?Parse[ ]+?error:[ ]+?`
	var parseErrorRegex = regexp.MustCompile(ParseErrorString)
	p.IsPermissibleError = false
	// 終了コードが不正な場合,FatalErrorを取得する
	c := exec.Command(p.PhpPath, p.fp.Name())
	stderrPipe, err := c.StderrPipe()
	if err != nil {
		fmt.Printf("err in DetectFatalError: %v\n", err)
		return false, err
	}
	// stdout も同時に拾うことで、後続の Execute が PHP を再起動せずに済むようにする。
	stdoutPipe, err := c.StdoutPipe()
	if err != nil {
		fmt.Printf("err in DetectFatalError (stdout): %v\n", err)
		return false, err
	}
	if err = c.Start(); err != nil {
		return false, err
	}

	// stderr を別 goroutine で行単位スキャン (1 MiB 上限) し、parse error も走査。
	const maxLine = 1 << 20
	var collected bytes.Buffer
	var matchedSyntax bool
	var stderrWg sync.WaitGroup
	stderrWg.Add(1)
	go func() {
		defer stderrWg.Done()
		scanner := bufio.NewScanner(stderrPipe)
		scanner.Buffer(make([]byte, 4096), maxLine)
		for scanner.Scan() {
			line := scanner.Bytes()
			if !matchedSyntax && parseErrorRegex.Match(line) {
				matchedSyntax = true
			}
			collected.Write(line)
			collected.WriteByte('\n')
		}
		if scanErr := scanner.Err(); scanErr != nil {
			fmt.Fprintln(os.Stderr, scanErr.Error())
		}
	}()

	// stdout はメインスレッドで処理。
	// previousLine 分は捨てて、新規分のみ cachedStdout に積む
	// (後で Execute がそのまま再生する → PHP の二重起動を回避)。
	var stdoutBuf bytes.Buffer
	stdoutCopyBuf := make([]byte, 4096)
	if p.previousLine > 0 {
		_, _ = io.CopyN(io.Discard, stdoutPipe, int64(p.previousLine))
	}
	_, _ = io.CopyBuffer(&stdoutBuf, stdoutPipe, stdoutCopyBuf)

	stderrWg.Wait()
	_ = c.Wait()

	// stderr の解釈は従来通り。cachedStdout は呼び出し側 (inputter) が Execute へ
	// 進んだ場合のみ消費される。Rollback ルートでは無効化されるので問題ない。
	p.cachedStdout = &stdoutBuf

	loadedByte := collected.Bytes()

	//fmt.Printf("ExitCode: %v\n", c.ProcessState.ExitCode())
	if c.ProcessState.ExitCode() == 0 {
		if len(loadedByte) > 0 {
			// Fatal Error in PHP ではない
			// また標準エラー出力はオブジェクトから取得する
			p.ErrorBuffer = loadedByte
			p.wholeErrors = append(p.wholeErrors, string(loadedByte))
			return false, nil
			//return loadedByte, false, nil
		}
		// 終了コードが正常な場合,何もしない
		p.ErrorBuffer = []byte{}
		return false, nil
	}
	// エラー内容がシンタックスエラーなら許容する
	if matchedSyntax {
		p.IsPermissibleError = false
	}
	// シンタックスエラーのみ許容するが Fatal Error in PHP である
	p.ErrorBuffer = loadedByte
	p.wholeErrors = append(p.wholeErrors, string(loadedByte))
	return true, nil
}

//func (p *PHPExecuter) DetectErrorExceptFatalError() ([]byte, error) {
//	c := exec.Command(p.PhpPath, p.ngFile)
//	buffer, err := c.StderrPipe()
//	if err != nil {
//		return []byte{}, err
//	}
//	_ = c.Start()
//	loadedByte, err := io.ReadAll(buffer)
//	//loadedByte, err := ioutil.ReadAll(buffer)
//	_ = c.Wait()
//	return loadedByte, nil
//}

//func (p *PHPExecuter) SetNgFile(ngFile string) {
//	if p.ngFile == "" {
//		p.ngFile = ngFile
//	}
//}

// WriteToDB 指定したテキストをSqliteに書き込む
func (p *PHPExecuter) WriteToFile(input string) int {
	var size int
	p.fp, _ = os.OpenFile(p.physicalPath, os.O_RDWR|os.O_CREATE, 0777)
	// 物理ファイルに追記する
	_, _ = p.fp.Seek(0, io.SeekEnd)
	size, _ = p.fp.WriteString(input)
	// 追記後の累積バイト数だけスタックに積む (入力文字列のコピーは保持しない)。
	prev := p.sizeStack[len(p.sizeStack)-1]
	p.sizeStack = append(p.sizeStack, prev+int64(size))
	p.fp.Close()
	// PHP ソースが変わったので前回 run の stdout cache は捨てる。
	p.cachedStdout = nil
	return size
}

// Rollback ----------------------------------------
// OkFileの中身をNgFileまるっとコピーする
func (p *PHPExecuter) Rollback() int {
	p.fp, _ = os.OpenFile(p.physicalPath, os.O_RDWR|os.O_CREATE, 0777)
	// 底 (初期 <?php タグ) は残すため、エントリが 2 つ以上ある時のみ rollback。
	if len(p.sizeStack) > 1 {
		p.sizeStack = p.sizeStack[:len(p.sizeStack)-1]
		newSize := p.sizeStack[len(p.sizeStack)-1]
		_ = p.fp.Truncate(newSize)
	}
	if len(p.offsetStack) > len(p.sizeStack) {
		p.offsetStack = p.offsetStack[:len(p.sizeStack)]
	}
	if len(p.offsetStack) == 0 {
		p.offsetStack = []int{0}
	}
	p.fp.Close()
	// ソースが切り詰められたので cache は捨てる。
	// 次の Execute (rollback 経路) は cache 無しで PHP を実行する。
	p.cachedStdout = nil
	return len(p.sizeStack)
}
