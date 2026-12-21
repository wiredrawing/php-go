package inputter

import (
	"fmt"
	"os"
	"phpgo/config"
	"phpgo/wiredrawing"
	"runtime"

	//"runtime"
	"runtime/debug"
	"strings"
)

// ----------------------------------------------//
// パッケージの初期化
// init関数は値を返却できない
// ----------------------------------------------

// StandByInput 標準入力を待ち受ける関数
// session には実行先（local・WSL・Docker）と実行方式（repl・once）を渡す。
func StandByInput(session *Session, inputPrompt string, saveFileName string) (bool, error) {
	processId := os.Getpid()
	fmt.Println("------------------------------------------------")
	fmt.Printf("Process Id: %v \n", processId)
	fmt.Println("入力したコードの実行: Alt + Enter or Input `_` ")
	fmt.Println("直前までの入力内容を確認: Input `cat` ")
	fmt.Println("直前の入力を取り消す: Input `rollback` ")
	fmt.Println("シェルを終了する: Input `exit` then `yes` ")
	fmt.Println("実行中の処理を停止する: Ctrl + C ")
	fmt.Println("実行先・実行方式の確認と変更: Input `:config` / `:set` / `:mode` (`:help` で一覧) ")
	fmt.Println("------------------------------------------------")
	session.PrintSummary()

	// ターミナルを終了させるためのキーワード群
	//var wordsToExit = make([]string, 0, 32)
	var wordsToExit []string = []string{
		"y",
		"Y",
		"yes",
	}

	// ----------------------------------------------
	// 標準入力を可能にする
	// 標準入力の開始
	// ----------------------------------------------
	var prompt = fmt.Sprintf(" %s ", inputPrompt)
	var inputText string
	//var previousInputText = ""

	// forループ外で宣言する
	// 実行は runner パッケージ経由で行う（実行先は session.Settings）
	var php = wiredrawing.PHPExecuter{}
	php.InitDB()

	// ヘルプメッセージを定義
	var helpMessages = make([]string, 0, 32)
	helpMessages = append(helpMessages, fmt.Sprintf("[help]"))
	helpMessages = append(helpMessages, fmt.Sprintf("clear:    入力途中の内容を破棄します."))
	helpMessages = append(helpMessages, fmt.Sprintf("rollback: 入力済みの入力を一行ずつ削除します."))
	helpMessages = append(helpMessages, fmt.Sprintf("cat:      入力済みの内容を表示します."))
	helpMessages = append(helpMessages, fmt.Sprintf("exit:     アプリケーションを終了します."))
	helpMessages = append(helpMessages, fmt.Sprintf("errors:   過去のエラーを全て表示します."))
	helpMessages = append(helpMessages, fmt.Sprintf(":help:    実行先・実行方式を変更するコマンドを表示します."))
	var helpMessage = strings.Join(helpMessages, "\n")

	var rawInputText string = ""
	var counter int = 0
	var mem runtime.MemStats
	for {
		counter++
		func() {
			runtime.ReadMemStats(&mem)
			fmt.Println(mem.Alloc, mem.TotalAlloc, mem.HeapAlloc, mem.HeapSys)
		}()
		fmt.Print(config.ColorWrapping("0", prompt))
		// 両端のスペースを削除
		var isExit int
		// multiline-ny側で非同期実行するためにphpオブジェクトを渡す
		rawInputText, isExit = wiredrawing.StdInput("", inputText, &php)
		if isExit == 1 {
			continue
		} else if isExit == 2 {
			break
		}

		inputText = strings.TrimSpace(rawInputText)

		if len(inputText) == 0 {
			runtime.GC()
			continue
		}

		// 「:」で始まる入力は実行先・実行方式を変更するコマンド
		if strings.HasPrefix(inputText, ":") {
			session.HandleCommand(inputText)
			inputText = ""
			continue
		}

		if inputText == "help" {
			fmt.Println(config.ColorWrapping("33", helpMessage))
			continue
		} else if inputText == "error" {
			var wholeErrors = php.WholeErrors()
			for key, value := range wholeErrors {
				fmt.Print(config.ColorWrapping(config.Green, fmt.Sprintf("[%03d] => ", key+1)))
				fmt.Print(config.ColorWrapping(config.Red, value))
			}
			continue
		} else if inputText == "reset errors" {
			php.ResetWholeErrors()
			continue
		} else if inputText == "rollback" {
			php.Rollback()
			// 取り消し後の出力位置は記録から戻す（コードを再実行しない）
			php.RestoreOffset()
			prompt = " " + (inputPrompt) + " "
			logs := php.Cat(1)
			for index := range logs {
				indexStr := fmt.Sprintf("%04d", logs[index]["id"])
				fmt.Printf("%v[%s]: ", index+1, config.ColorWrapping("34", indexStr))
				var statement string = (logs[index]["text"]).(string)
				var _ []string = strings.Split(statement, "\n")
				fmt.Println(config.ColorWrapping("32", statement))
			}
			inputText = ""
			continue
		}

		if inputText == "save" {
			saveFileName = "save_" + fmt.Sprintf("%04d", counter) + ".php"
			php.Save(saveFileName)
			continue
		}
		if inputText == "exit" {
			// コンソールを終了するための標準入力を取得する

			fmt.Println(config.ColorWrapping("31", "[PHPコマンドラインを終了します。本当に終了する場合は<yes>と入力して下さい。]"))
			//fmt.Print(prompt)
			// 両端のスペースを削除
			rawInputText = ""
			var inputText, _ = wiredrawing.StdInput(prompt, rawInputText, &php)
			inputText = strings.TrimSpace(inputText)
			if wiredrawing.InArray(inputText, wordsToExit) {
				// 終了メッセージを表示
				// string型を[]byteに変換して書き込み
				var messageToEnd = []byte("Thank you for using me! Good by.")
				_, err := os.Stdout.Write([]byte(config.ColorWrapping("34", string(messageToEnd))))
				os.Stdout.Write([]byte("\n\n"))
				if err != nil {
					return false, err
				}
				break
			}
			// 入力内容が空文字の場合コマンドラインを終了する
			fmt.Println(config.ColorWrapping("31", "キャンセルしました。"))
			continue
		}

		// 入力内容が [clear] or [refresh] だった場合は入力内容をクリア
		// ファイルサイズを空にする
		if inputText == "clear" {
			// バリデーション用のファイルを空にする
			php.Clear()
			// ただPHP開始タグのみ先頭に追記しておく
			php.WriteToNg("<?php "+"\n", 1)
			php.ResetOffsets()
			fmt.Print("\033[0m")
			prompt = fmt.Sprintf(" %s ", inputPrompt)
			runtime.GC()
			debug.FreeOSMemory()
			continue
		}

		// cat と入力すると現在まで入力している内容を出力する
		if inputText == "cat" {
			logs := php.Cat(1)
			for index, log := range logs {
				indexStr := fmt.Sprintf("%04d", index)
				fmt.Print(config.ColorWrapping("34", indexStr) + ": ")
				fmt.Println(config.ColorWrapping("32", (log["text"]).(string)))
			}
			continue
		}

		// once: 入力ごとに新しいPHPプロセスで1回だけ実行する（Laravel・WSL・Docker の既定）
		if session.EffectiveMode() == "once" {
			if session.RunOnce(rawInputText) {
				inputText = ""
			}
			continue
		}

		// repl: 入力を蓄積し、全体を1回だけ実行して新しい出力だけを表示する。
		// エラー・警告が出た入力は取り消し、次の入力欄に残す。
		latestID := php.WriteToNg(rawInputText+"\n", 1)
		if !php.RunAccumulated(session.Settings, latestID) {
			continue
		}
		inputText = ""
		prompt = fmt.Sprintf(" %s ", inputPrompt)
		continue
	}
	// 標準入力の終了

	return true, nil
}
