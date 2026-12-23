// build option go build -ldflags "-w -s" -trimpath
package main

import (
	"fmt"
	"os"
	"os/signal"
	"phpgo/cmd"
	"phpgo/config"
	"phpgo/runner"
	"phpgo/tui"
	"phpgo/wiredrawing/inputter"
	"phpgo/wiredrawing/parallel"
	"runtime"
)

func stringp(s string) *string {
	return &s
}

func main() {
	commandLineOption := cmd.Execute()

	if commandLineOption.Help || commandLineOption.Version || commandLineOption.Toggle {
		os.Exit(0)
	}

	var phpPath *string = stringp(commandLineOption.Phppath)
	_ = stringp(commandLineOption.Surveillance)
	var prompt *string = stringp(commandLineOption.Prompt)
	var saveFileName *string = stringp(commandLineOption.SaveFileName)
	_ = stringp(commandLineOption.EditorPath)

	if *phpPath == "-" {
		*phpPath = "php"
	}

	session, err := newSession(commandLineOption, *phpPath)
	if err != nil {
		fmt.Println(config.ColorWrapping(config.Red, err.Error()))
		os.Exit(1)
	}

	// 既定で Bubble Tea ベースの分割 TUI を起動する。
	// 従来の CLI REPL を使う場合は --cli（または --tui=false）を指定する。
	if !commandLineOption.CLI && commandLineOption.TUI {
		layoutMode, err := tui.ParseLayout(commandLineOption.Layout)
		if err != nil {
			fmt.Fprintln(os.Stderr, config.ColorWrapping(config.Red, err.Error()))
			os.Exit(1)
		}
		if commandLineOption.Ratio < tui.MinRatioPct || commandLineOption.Ratio > tui.MaxRatioPct {
			fmt.Fprintln(os.Stderr, config.ColorWrapping(
				config.Red,
				fmt.Sprintf("--ratio は %d〜%d の範囲で指定してください。", tui.MinRatioPct, tui.MaxRatioPct),
			))
			os.Exit(1)
		}
		opts := tui.Options{
			SaveFile: *saveFileName,
			Layout:   layoutMode,
			RatioPct: commandLineOption.Ratio,
		}
		if err := tui.Run(session, opts); err != nil {
			fmt.Fprintln(os.Stderr, config.ColorWrapping(config.Red, err.Error()))
			os.Exit(1)
		}
		return
	}

	// 従来 CLI モード用の割り込み監視
	signalChan := make(chan os.Signal, 1)
	signal.Notify(
		signalChan,
		os.Interrupt,
		os.Kill,
	)

	exit := make(chan int)
	go parallel.InterruptProcess(exit, signalChan)

	go func(exit chan int) {
		for {
			code := <-exit
			if code == 1 {
				os.Exit(code)
			} else if code == 4 {
				// 実行中なら PHP（WSL・Docker ではリモート側も）を停止する
				if runner.StopActive() {
					fmt.Print(config.ColorWrapping(config.Yellow, "[実行中の処理を停止しています...]\r\n"))
					continue
				}
				fmt.Printf(config.ColorWrapping(config.Yellow, "Please input the word 'exit' to exit the program.\r\n"))
			} else {
				if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
					fmt.Print("[Ignored interrupt].\r\n")
				}
			}
			fmt.Printf("code: %v\r\n", code)
		}
	}(exit)

	defer func() {
		if err := recover(); err != nil {
			if err, ok := err.(error); ok {
				fmt.Println(err)
				_, _ = inputter.StandByInput(session, *prompt, *saveFileName)
			} else {
				fmt.Printf("%T\r\n", err)
				fmt.Println("errorの型アサーションに失敗")
			}
		}
	}()

	_, err = inputter.StandByInput(session, *prompt, *saveFileName)
	if err != nil {
		panic(err)
	}
}

// newSession はコマンドライン引数から実行先・実行方式を組み立てる。
func newSession(o cmd.CommandLineOption, phpPath string) (*inputter.Session, error) {
	s := runner.DefaultSettings()
	s.PhpPath = phpPath
	s.Target = o.Target
	s.Project = o.Project
	s.Runtime = o.Runtime
	s.Bootstrap = o.Bootstrap
	s.Autoload = !o.NoAutoload
	s.Timeout = o.Timeout
	s.OutputLimitMB = o.OutputLimitMB
	s.WslDistribution = o.WslDistribution
	s.WslPhpPath = o.WslPhpPath
	s.DockerHost = o.DockerHost
	s.DockerContext = o.DockerContext
	s.DockerContainer = o.DockerContainer
	s.DockerPhpPath = o.DockerPhpPath
	s.DockerUser = o.DockerUser
	s.TrustProject = o.TrustProject
	if s.Timeout < 1 || s.Timeout > 300 {
		return nil, fmt.Errorf("--timeout は1〜300秒で指定してください。")
	}
	normalized, err := s.Normalized()
	if err != nil {
		return nil, err
	}
	session := &inputter.Session{Settings: normalized, Mode: o.Mode, Eval: o.Eval}
	if err := session.Validate(); err != nil {
		return nil, err
	}
	return session, nil
}
