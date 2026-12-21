// build option go build -ldflags "-w -s"  -trimpath
package main

import (
	//"crypto/sha256"
	"fmt"
	//"github.com/fsnotify/fsnotify"
	//"golang.org/x/sys/windows"
	//"io/ioutil"
	//"log"
	"os"
	"os/signal"
	"phpgo/cmd"
	"phpgo/config"
	"phpgo/runner"
	//"phpgo/errorhandler"
	//"phpgo/wiredrawing"
	"phpgo/wiredrawing/inputter"
	"phpgo/wiredrawing/parallel"
	"runtime"
	// ここは独自パッケージ
	//"golang.org/x/sys/windows"
)

func stringp(s string) *string {
	return &s
}

func main() {
	var _ bool
	var err error

	commandLineOption := cmd.Execute()

	if commandLineOption.Help || commandLineOption.Version || commandLineOption.Toggle {
		os.Exit(0)
	}
	// コマンドライン引数を取得
	var phpPath *string = stringp(commandLineOption.Phppath)
	_ = stringp(commandLineOption.Surveillance)
	var prompt *string = stringp(commandLineOption.Prompt)
	var saveFileName *string = stringp(commandLineOption.SaveFileName)
	_ = stringp(commandLineOption.EditorPath)

	// phpの実行パスを設定
	if *phpPath == "-" {
		// デフォルトのままの場合は<php>に設定
		*phpPath = "php"
	}

	// 実行先・実行条件（PHP Workbench と同等）
	session, err := newSession(commandLineOption, *phpPath)
	if err != nil {
		fmt.Println(config.ColorWrapping(config.Red, err.Error()))
		os.Exit(1)
	}

	// 割り込み監視用
	var signalChan = make(chan os.Signal)

	// コンソールの監視
	signal.Notify(
		signalChan,
		os.Interrupt,
		os.Kill,
		//windows.SIGKILL,
		//windows.SIGHUP,
		//windows.SIGINT,
		//windows.SIGTERM,
		//windows.SIGQUIT,
		//windows.SIGTRAP,
		//windows.SIGSEGV,
		//windows.SIGABRT,
		//windows.Signal(0x0A),
		//windows.Signal(0x0B),
		//windows.Signal(0x0C),
		//windows.Signal(0x0D),
		//windows.Signal(0x0E),
		//windows.Signal(0x0F),
		//windows.Signal(0x10),
		//windows.Signal(0x13),
		//windows.Signal(0x14), // Windowsの場合 SIGTSTPを認識しないためリテラルで指定する
	)

	// GCを実行
	//go regularsGarbageCollection()

	var exit = make(chan int)
	// 割り込み対処を実行するGoルーチン
	go parallel.InterruptProcess(exit, signalChan)

	go func(exit chan int) {
		// var echo = fmt.Print
		var code = 0
		for {
			code = <-exit
			if code == 1 {
				os.Exit(code)
			} else if code == 4 {
				// 実行中なら PHP（WSL・Docker ではリモート側も）を停止する
				if runner.StopActive() {
					fmt.Print(config.ColorWrapping(config.Yellow, "[実行中の処理を停止しています...]\r\n"))
					continue
				}
				fmt.Printf(config.ColorWrapping(config.Yellow, "Please input the word 'exit' to exit the program.\r\n"))
				//fmt.Print("[Ignored interrupt].\r\n")
			} else {
				if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
					fmt.Print("[Ignored interrupt].\r\n")
				}
			}
			fmt.Printf("code: %v\r\n", code)
		}
	}(exit)
	// ----------------------------------了する場合はもう一度 ctrl+C を押して下さ------------
	// 標準入力を可能にする
	// 標準入力の開始
	// ----------------------------------------------
	defer func() {
		if err := recover(); err != nil {
			if err, ok := err.(error); ok {
				fmt.Println(err)
				_, err = inputter.StandByInput(session, *prompt, *saveFileName)
			} else {
				fmt.Printf("%T\r\n", err)
				fmt.Println("errorの型アサーションに失敗")
			}
		}
	}()
	//fmt.Println(inputter.ColorWrapping(config.Green, "[The applicaiton was just started.]"))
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
