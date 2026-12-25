package inputter

import (
	"fmt"
	"os"
	"phpgo/config"
	"phpgo/wiredrawing"
	"strings"
)

// StandByInput 標準入力を待ち受ける関数（従来 CLI REPL モード）。
// session には実行先（local・WSL・Docker）と実行方式（repl・once）を渡す。
func StandByInput(session *Session, inputPrompt string, saveFileName string) (bool, error) {
	processId := os.Getpid()
	fmt.Println("------------------------------------------------")
	fmt.Printf("Process Id: %v \n", processId)
	fmt.Println("入力したコードの実行: Ctrl + X / Alt + Enter / Ctrl + Enter / 空行を2回")
	fmt.Println("直前までの入力内容を確認: Input `cat` ")
	fmt.Println("直前の入力を取り消す: Input `rollback` ")
	fmt.Println("シェルを終了する: Input `exit` then `yes` ")
	fmt.Println("実行中の処理を停止する: Ctrl + C ")
	fmt.Println("実行先・実行方式の確認と変更: Input `:config` / `:set` / `:mode` (`:help` で一覧) ")
	fmt.Println("------------------------------------------------")
	session.PrintSummary()

	wordsToExit := []string{
		"y",
		"Y",
		"yes",
	}

	prompt := fmt.Sprintf(" %s ", inputPrompt)
	var inputText string

	php := wiredrawing.PHPExecuter{
		PhpPath: session.Settings.PhpPath,
	}
	php.InitDB()

	helpMessages := []string{
		"[help]",
		"clear:    入力途中の内容を破棄します.",
		"rollback: 入力済みの入力を一行ずつ削除します.",
		"cat:      入力済みの内容を表示します.",
		"save:     入力済みの内容をファイルへ保存します.",
		"exit:     アプリケーションを終了します.",
		"error:    過去のエラーを全て表示します.",
		":help:    実行先・実行方式を変更するコマンドを表示します.",
	}
	helpMessage := strings.Join(helpMessages, "\n")

	var rawInputText string
	var counter int
	for {
		counter++
		if php.IsPermissibleError {
			fmt.Print("\033[33m")
			fmt.Print(config.ColorWrapping("33", prompt))
		}

		var isExit int
		rawInputText, isExit = wiredrawing.StdInput("", inputText, &php)
		if isExit == 1 {
			continue
		} else if isExit == 2 {
			break
		}

		inputText = strings.TrimRight(strings.TrimSpace(rawInputText), "\n")
		if len(inputText) == 0 {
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
			inputText = ""
			continue
		} else if inputText == "error" || inputText == "errors" {
			wholeErrors := php.WholeErrors()
			for key, value := range wholeErrors {
				fmt.Print(config.ColorWrapping(config.Green, fmt.Sprintf("[%03d] => ", key+1)))
				fmt.Print(config.ColorWrapping(config.Red, value))
			}
			inputText = ""
			continue
		} else if inputText == "reset errors" {
			php.ResetWholeErrors()
			inputText = ""
			continue
		} else if inputText == "rollback" {
			_ = php.Rollback()
			php.RestoreOffset()
			prompt = " " + inputPrompt + " "
			logs := php.Cat()
			for index, logEntry := range logs {
				text := logEntry["text"].(string)
				if len(text) == 0 {
					continue
				}
				indexStr := fmt.Sprintf("%04d", index)
				fmt.Print(config.ColorWrapping("34", indexStr) + ": ")
				fmt.Println(config.ColorWrapping("32", text))
			}
			inputText = ""
			continue
		}

		if inputText == "save" {
			target := saveFileName
			if target == "" {
				target = fmt.Sprintf("save_%04d.php", counter)
			}
			if err := php.Save(target); err != nil {
				fmt.Println(config.ColorWrapping(config.Red, err.Error()))
			} else {
				fmt.Println(config.ColorWrapping(config.Green, "保存しました: "+target))
			}
			inputText = ""
			continue
		}

		if inputText == "exit" {
			fmt.Println(config.ColorWrapping("31", "[PHPコマンドラインを終了します。本当に終了する場合は<yes>と入力して下さい。]"))
			rawInputText = ""
			confirmText, _ := wiredrawing.StdInput(prompt, rawInputText, &php)
			confirmText = strings.TrimSpace(confirmText)
			if wiredrawing.InArray(confirmText, wordsToExit) {
				messageToEnd := []byte("Thank you for using me! Good by.")
				_, err := os.Stdout.Write([]byte(config.ColorWrapping("34", string(messageToEnd))))
				_, _ = os.Stdout.Write([]byte("\n\n"))
				if err != nil {
					return false, err
				}
				break
			}
			fmt.Println(config.ColorWrapping("31", "キャンセルしました。"))
			inputText = ""
			continue
		}

		if inputText == "clear" {
			php.Clear()
			php.ResetOffsets()
			fmt.Print("\033[0m")
			prompt = fmt.Sprintf(" %s ", inputPrompt)
			inputText = ""
			continue
		}

		if inputText == "cat" {
			logs := php.Cat()
			for index, logEntry := range logs {
				text := logEntry["text"].(string)
				if len(text) == 0 {
					continue
				}
				indexStr := fmt.Sprintf("%04d", index)
				fmt.Print(config.ColorWrapping("34", indexStr) + ": ")
				fmt.Println(config.ColorWrapping("32", text))
			}
			inputText = ""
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
		php.WriteToFile(rawInputText + "\n")
		if !php.RunAccumulated(session.Settings) {
			continue
		}
		inputText = ""
		prompt = fmt.Sprintf(" %s ", inputPrompt)
	}

	return true, nil
}
