# モチベーション

**windows端末上で,かつreadlineなどが動作しない環境においてPHPの仮想REPLを使いたい**


## phpデフォルトのインタラクティブシェル
phpにもデフォルトで組み込まれているreadlineを使ったインタラクティブシェルがありますが,
こちらはあやまってctrl+(なにか)を押すと一発で終了してしまいますし,
warningやfatal error 何一つ装飾なしで出力されるので視認性が良くないと感じていました。

## PHP  interactive shell written in Golang
PHPのコードをターミナル上でちょこちょこっと実行したいとき,
なにか特定のインターフェースや抽象クラスを実装してテストしたいときなど
そんなときに複数行でクラス定義して実行できる・・そんなPHPシェルをGolangで書いています。
得に難しいことはやってなくて,技術的に注目を集めるものではありませんが,よければ使って下さい。


### 使い方
- 入力した内容を実行する
    - Enterキー次の行を入力する
    - ALTキー + Enterキー => コードの実行
        - ※Alt+Enterを押さない限りソースは実行されません
    - 実行中に Ctrl + C => 実行中のPHP(と子プロセス)を停止


### 接続先と実行環境 (Laravel / WSL / Docker)
PHP Workbench (Rust製GUI) と同じ方式で,
ローカルのPHPだけでなく **Laravel(Artisan Tinker)・WSL・Dockerコンテナ** でもコードを実行できます。
PHPの実行テンプレート(`runner/php/*.php`)はPHP Workbenchと同じものを埋め込んでいます。

```
# ローカル (カレントディレクトリがLaravelプロジェクトなら自動でTinkerを使う)
phpgo
phpgo --project C:\work\my-app --phppath C:\php\php.exe

# WSL内のPHP・プロジェクト
phpgo --target wsl --wsl-distro Ubuntu --project /home/me/my-app

# Dockerコンテナ内のPHP (Sailなら laravel.test のコンテナ)
phpgo --target docker --docker-container my-app --project /var/www/html --docker-user sail

# WSL内のdockerコマンドを使う場合
phpgo --target docker --docker-host wsl --wsl-distro Ubuntu --docker-container my-app
```

| オプション | 内容 | 初期値 |
|---|---|---|
| `--target` | 接続先: `local` / `wsl` / `docker` | `local` |
| `--project` | プロジェクトフォルダー (wsl・dockerはLinuxの絶対パス。dockerで省略するとコンテナの作業ディレクトリ) | カレントディレクトリ |
| `--runtime` | 実行環境: `auto` / `php` / `laravel` (`artisan` と `bootstrap/app.php` があればlaravel) | `auto` |
| `--mode` | 実行方式: `auto` / `repl` / `once` (下記) | `auto` |
| `--eval` | onceでの実行モード: `code` / `expression` (式の値を表示) | `code` |
| `--bootstrap` | 実行前に読み込む初期化ファイル | なし |
| `--no-autoload` | `vendor/autoload.php` を自動で読み込まない | 読み込む |
| `--timeout` | 実行時間の上限(秒, 1〜300) | `30` |
| `--output-limit` | 標準出力+標準エラーの上限(MB, 0は上限なし) | `1` |
| `--wsl-distro` / `--wsl-php` | WSLディストリビューション / WSL内のPHP | - / `php` |
| `--docker-host` | dockerコマンドの場所: `local` / `wsl` | `local` |
| `--docker-context` / `--docker-container` / `--docker-php` / `--docker-user` | Dockerの接続先 | 現在のcontext / - / `php` / - |
| `--trust-project` | LaravelのRestricted Modeを解除して実行する (その接続先に限る) | off |

#### 実行方式 (repl / once)
- `repl` : 入力を蓄積して毎回全体を実行し, 新しい出力だけを表示します(変数が引き継がれます)。
  エラーや警告が出た入力は取り消されます。ローカルの通常のPHPの既定です。
- `once` : 入力ごとに新しいPHPプロセスで1回だけ実行します(変数は引き継ぎません)。
  Laravel・WSL・Dockerの既定です。毎回全体を実行し直すとTinkerの起動やDBへの書き込みが
  入力のたびに繰り返されるためです。

実行対象へのファイル・DBの変更は実際に反映され, 停止しても実行済みの変更は元に戻りません。

#### 起動後に切り替える
`:` で始まる行はコマンドです(Enterだけで確定します)。

| コマンド | 内容 |
|---|---|
| `:config` | 現在の設定を表示 |
| `:set <項目> <値>` | 設定を変更 (例: `:set target docker` / `:set docker-container my-app` / `:set timeout 60`) |
| `:mode [auto\|repl\|once]` | 実行方式を表示・変更 |
| `:containers` | 起動中のDockerコンテナを一覧表示 |
| `:help` | コマンドの一覧 |

#### 必要なもの
- WSL: `sh`, util-linuxの `setsid --wait`, GNU coreutilsの `timeout`
- Docker: LinuxコンテナのPHP CLI(`proc_open` が有効), `/proc`, `posix_kill` または `/bin/sh`
- Laravel: 対象プロジェクトの `laravel/tinker`

#### テスト
```
go test ./runner/
# 実際のWSL・Dockerで確認する場合 (テスト用のコンテナを指定してください)
set PHPGO_TEST_WSL_DISTRO=Ubuntu
set PHPGO_TEST_DOCKER_CONTAINER=my-test-container
go test ./runner/
```


### php組み込みのinteractive shellとの違い
![multiline.png](multiline.png)
上記のように複数行に渡って変種が可能
カーソルキーで上下左右を編集して
Alt + Enterキー(ctrl + Enterキー on windows)で実行するまで
入力したコードは実行されません。

### Sample 01
![alt text](sample.gif)

### Sample 002
![alt text](demo.gif)
