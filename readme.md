# モチベーション

**windows端末上で,かつreadlineなどが動作しない環境においてPHPの仮想REPLを使いたい**


## phpデフォルトのインタラクティブシェル
phpにもデフォルトで組み込まれているreadlineを使ったインタラクティブシェルがありますが,
こちらはあやまってctrl+(なにか)を押すと一発で終了してしまいますし,
warningやfatal error 何一つ装飾なしで出力されるので視認性が良くないと感じていました。

## PHP interactive shell written in Golang
PHPのコードをターミナル上でちょこちょこっと実行したいとき,
なにか特定のインターフェースや抽象クラスを実装してテストしたいときなど
そんなときに複数行でクラス定義して実行できる・・そんなPHPシェルをGolangで書いています。
得に難しいことはやってなくて,技術的に注目を集めるものではありませんが,よければ使って下さい。


### Bubble Tea 分割 TUI モード（既定）
引数なしで `phpgo` を起動すると、`Bubble Tea` を使った分割ペイン TUI（既定は **左: PHP ソース入力エディタ / 右: 実行結果出力**）で起動します。
実行方式は `once`（入力ペイン全体のコードを新しい PHP プロセスで1回実行）で、ローカル PHP・Laravel Tinker・WSL・Docker のいずれの接続先でも利用できます。

パネル配置は **4パターン（左右・左右反転・上下・上下反転）の切替** と **分割比率（20%〜80%）の調整** に対応しています。

```
# Bubble Tea TUI（既定: 左=入力エディタ / 右=実行結果）
phpgo
phpgo --phppath C:\php\php.exe --project C:\work\my-app
phpgo --layout top-bottom --ratio 60
phpgo --target docker --docker-container my-app --project /var/www/html

# 従来の CLI REPL モードで起動
phpgo --cli
```

| キー | 操作 |
|---|---|
| `Ctrl+X` / `F5` / `Ctrl+R` / `Alt+Enter` | 入力エディタのソース全体を実行（`Enter` 単体は改行） |
| `Ctrl+C` / `Esc` | 実行中の PHP（と子プロセス）を停止（未実行時の `Ctrl+C` では終了しない） |
| `F6` / `Shift+Tab` | 入力ペインと出力ペインのフォーカス切替（マウスクリック・ホイールスクロール可） |
| `F4` | パネル配置切替（`左入力/右出力` → `左出力/右入力` → `上入力/下出力` → `上出力/下入力`） |
| `F7` | 分割方向を保ったまま入力ペインと出力ペインを入れ替え |
| `Alt+-` / `Alt+=` | 入力パネルの比率を調整（-5% / +5%、出力ペインでは `-` / `+` も可） |
| `F9` / `Alt+0` | パネル比率を 50:50 にリセット |
| `Ctrl+O` / `F2` / `Ctrl+:`（または出力ペインで `:`） | コマンドバーを開く（`:layout` / `:swap` / `:ratio` / `:set` / `:config` / `:containers` / `:eval` / `:save` / `:load` / `:copy` / `:help` / `:quit`） |
| `F3` | `eval` モード切替（`code` ⇔ `expression`） |
| `F8` | 実行結果ペインをクリア |
| `Ctrl+Z` / `Ctrl+Y` / `Ctrl+V` | 元に戻す / やり直し / クリップボード貼り付け（入力エディタ） |
| `Ctrl+Q` / `F10` | TUI を終了 |

#### パネル配置コマンド（`Ctrl+O` / `F2` で開くコマンドバー）
| コマンド | 内容 |
|---|---|
| `:layout [left-right\|right-left\|top-bottom\|bottom-top\|next]` | パネル配置を表示・変更（`lr` / `rl` / `tb` / `bt` の短縮指定可） |
| `:swap` | 入力パネルと出力パネルの位置を入れ替え |
| `:ratio [20-80\|+N\|-N\|reset]` | 入力パネルの比率を表示・変更（例: `:ratio 60` / `:ratio +10` / `:ratio reset`） |


### 従来 CLI REPL モード (`--cli`)
- 入力した内容を実行する
    - Enterキーで次の行を入力する
    - `Alt + Enter` / `Ctrl + Enter` / 空行2回 => コードの実行
    - 実行中に `Ctrl + C` => 実行中のPHP(と子プロセス)を停止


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
| `--tui` | Bubble Tea 分割 TUI で起動する | `true` |
| `--cli` | 従来の CLI REPL モードで起動する | `false` |
| `--layout` | TUI パネル配置: `left-right(lr)` / `right-left(rl)` / `top-bottom(tb)` / `bottom-top(bt)` | `left-right` |
| `--ratio` | TUI 入力パネルの比率（%、20〜80） | `50` |
| `--target` | 接続先: `local` / `wsl` / `docker` | `local` |
| `--project` | プロジェクトフォルダー (wsl・dockerはLinuxの絶対パス。dockerで省略するとコンテナの作業ディレクトリ) | カレントディレクトリ |
| `--runtime` | 実行環境: `auto` / `php` / `laravel` (`artisan` と `bootstrap/app.php` があればlaravel) | `auto` |
| `--mode` | CLI 時の実行方式: `auto` / `repl` / `once` | `auto` |
| `--eval` | onceでの実行モード: `code` / `expression` (式の値を表示) | `code` |
| `--bootstrap` | 実行前に読み込む初期化ファイル | なし |
| `--no-autoload` | `vendor/autoload.php` を自動で読み込まない | 読み込む |
| `--timeout` | 実行時間の上限(秒, 1〜300) | `30` |
| `--output-limit` | 標準出力+標準エラーの上限(MB, 0は上限なし) | `1` |
| `--wsl-distro` / `--wsl-php` | WSLディストリビューション / WSL内のPHP | - / `php` |
| `--docker-host` | dockerコマンドの場所: `local` / `wsl` | `local` |
| `--docker-context` / `--docker-container` / `--docker-php` / `--docker-user` | Dockerの接続先 | 現在のcontext / - / `php` / - |
| `--trust-project` | LaravelのRestricted Modeを解除して実行する (その接続先に限る) | off |


### php組み込みのinteractive shellとの違い
![multiline.png](multiline.png)
上記のように複数行に渡って編集が可能
カーソルキーで上下左右を編集して
Alt + Enterキー(ctrl + Enterキー on windows)で実行するまで
入力したコードは実行されません。

### Sample 01
![alt text](sample.gif)

### Sample 002
![alt text](demo.gif)
