# iris

[English](README.md) | **日本語**

`iris` は [IrisBooks](https://irisbooks.io) のコマンドラインツールです。IrisBooks
は複式簿記のツールで、帳簿は Markdown と YAML のファイルを入れたフォルダとして、
手元のコンピューターに置きます。作業は、お使いの AI アシスタントが `iris` を実行して
進めます。iris は仕訳を検査し、レポートを計算し、帳簿の整合性を保ちます。
すべてオフラインで動きます。

## 2つのエディション

iris には2つのエディションがあります。どちらも名前は `iris` で、どちらが動いているかは
`iris --version` で分かります（`iris 1.2.0 (oss)` または `iris 1.2.0 (online)`）。

- **oss エディション**のソースは、このリポジトリで [Apache License 2.0](LICENSE)
  のもとに公開しています。エンジンと、IrisBooks のアカウントなしで使えるコマンドが
  すべて入っています（`init`、`status`、`validate`、`journal`、`reconcile`、`asset`、
  `report`、`export`、`networth`、`price`、`analytics`、`yearend`、`docs`、
  `overlay`、`onboard`、`update` など）。IrisBooks のサービスには一切接続しません。
  ネットワークを使うのは次のコマンドだけで、それも実行したときに限ります。
  - `iris update`: このリポジトリから最新のリリースをインストールします（`--check`
    なら確認だけ）
  - `iris overlay upgrade`: 帳簿のパッケージに新しいバージョンがないか、
    [irisbooks/overlays](https://github.com/irisbooks/overlays) で確認します
  - `iris overlay fetch`、`iris overlay install`: iris に組み込まれていないバージョンの
    パッケージを irisbooks/overlays からダウンロードします
- **online エディション**は IrisBooks の公式リリースで、下のインストーラーで入るのはこちらです。
  oss エディションに、IrisBooks のアカウントで使う機能を加えたものです。加わるのは、
  サインインとクラウド API（`iris api`）、`sync`、`diff`、`clone`、`seal`、`reopen`、
  `price sync`、帳簿の画面をブラウザで開く `iris view` です。追加部分のコードは公開していません。
  online エディションも、自分で設定しない限り、自動でネットワークにアクセスすることは
  ありません。自動で通信するのは、`iris view` で **自動で確認する**（更新の確認。1日1回まで）か
  **クラウドを自動で確認する** をオンにした場合だけです。

oss エディションで online エディションのコマンドを実行すると、その旨を1行で表示して終了コード
2 で終わります。帳簿のフォルダはどちらのエディションでも使えます。エディションを切り替えるときは、
もう一方を上書きインストールします。

## インストール

online エディション（macOS、Linux）:

```sh
curl -fsSL https://irisbooks.io/install.sh | sh
```

Windows（PowerShell）:

```powershell
irm https://irisbooks.io/install.ps1 | iex
```

oss エディションは、[最新のリリース](https://github.com/irisbooks/iris/releases/latest)
から `iris-oss_<os>_<arch>` をダウンロードし、下の手順で検証してから、`iris` という名前で
`PATH` の通った場所に置きます。ソースからビルドすることもできます。

```sh
go install github.com/irisbooks/iris/cmd/iris@latest
```

ソースからビルドしたものはバージョンが `0.1.0-dev` と表示され、自動では更新されません。
ダウンロードしたリリースは `iris update` で最新に保てます。

インストールしたら、[はじめに](https://irisbooks.io/docs/ja/getting-started/)のページに進んでください。

## ダウンロードの検証

各リリースには `checksums.txt`（すべてのファイルの SHA-256）と、IrisBooks
のリリース鍵による署名 `checksums.txt.minisig` が付いています。

```sh
minisign -Vm checksums.txt -P RWRln0tEJszZEcTL7VcSL5XR+zcAA2FyqnfOAeLDnwaE7LAa7E3tJCCJ
grep " iris-oss_darwin_arm64$" checksums.txt | shasum -a 256 -c -
```

oss エディションのバイナリは、リリースタグのソースからビルドし直し、署名済みの
チェックサムとバイト単位で照合することもできます。リリースのたびに
`release-rebuild` ワークフローが GitHub のランナーで照合しています。手元で
照合するには、次のようにします。

```sh
git fetch origin tag v1.2.3
.github/rebuild.sh v1.2.3
```

照合には Go、curl、minisign が、darwin のバイナリではさらに rcodesign 0.29.0
が必要です。rcodesign の入れ方は、スクリプトの冒頭に書いてあります。

## リリースのファイル

| ファイル | 内容 |
|---|---|
| `iris_<os>_<arch>` | online エディション |
| `iris-oss_<os>_<arch>` | oss エディション。このリポジトリの、リリースタグ時点のソースからビルドしたもの |
| `….gz` | 同じバイナリを gzip で圧縮したもの |
| `checksums.txt`、`checksums.txt.minisig` | チェックサムとその署名 |

`<os>_<arch>` は `darwin_arm64`、`darwin_amd64`、`linux_arm64`、`linux_amd64`、
`windows_arm64.exe`、`windows_amd64.exe` のいずれかです。

## ビルドとテスト

[go.mod](go.mod) に書かれたバージョンの Go が必要です。

```sh
go build ./cmd/iris
go test ./...
go vet ./...
```

テストが守るべきことと、各コマンドの出力をそのまま固定するゴールデンについては
[TESTING.ja.md](TESTING.ja.md) にまとめています。

## リポジトリの構成

| パス | 内容 |
|---|---|
| `cmd/iris/` | コマンドラインツール |
| `accounting/`、`book/`、`validate/`、`overlay/` など | エンジン（複式簿記の基本処理、帳簿の形式、検証、パッケージの読み込み） |
| `overlays/` | 公開済みの地域パッケージ。[irisbooks/overlays](https://github.com/irisbooks/overlays) から取り込んだもの |
| `bundleddocs/` | `iris docs` がオフラインで表示する英語のマニュアル |
| `internal/` | コマンドラインツールだけが使うパッケージ |
| `docs/` | 利用者向けマニュアル。リリースのたびにここへ反映したもの |

エンジンには、特定の国や地域のルールを入れていません。税や申告のルールは
[irisbooks/overlays](https://github.com/irisbooks/overlays) のパッケージに、YAML と
CEL で書かれています。

## ドキュメント

- 利用者向けマニュアル: <https://irisbooks.io/docs/>。各リリース時点のものは [docs/](docs/)
- AI アシスタント向けに1つのファイルにまとめたマニュアル: <https://irisbooks.io/llms-full.txt>
- インストールしたバイナリからオフラインで: `iris docs`

## 貢献

[CONTRIBUTING.ja.md](CONTRIBUTING.ja.md) を参照してください。セキュリティ上の問題は
公開の Issue にせず、そこに書いた手順で非公開に報告してください。

## ライセンス

ソースのライセンスは [Apache License 2.0](LICENSE) です。[NOTICE](NOTICE)
もあわせて参照してください。IrisBooks の名前とロゴはライセンスの対象外です。
