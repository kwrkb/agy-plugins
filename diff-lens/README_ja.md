# diff-lens

agy CLI 向けの、完全 Read-only 構造化 Git 差分・ハンクページング・行履歴/Blame 解析 MCP サーバーです。

## 特徴

エージェントが素の `git diff` や `git log` を実行すると、ロックファイル・バイナリ・生成物や巨大な unified diff でコンテキストが溢れがちです。`diff-lens` は次の 3 段階で安全かつコンパクトに変更を把握できます。

1. **`diff_summary`** — 変更ファイル一覧と統計を構造化返却。ロックファイル・バイナリ・minify 済み・生成物を `filtered_files` に理由付きで自動分離し、作業ツリー系スコープでは `untracked_files` も併記します。
2. **`diff_hunks`** — 単一ファイルの差分をハンク単位で構造化返却。`hunk_offset` によるページングと UTF-8 境界を守ったバイト上限に対応します。
3. **`line_history`** — 指定行範囲の `git blame --porcelain`（コミット辞書へ重複排除した `mode: "blame"`）または `git log -L`（`mode: "log"`）を返します。

## 前提条件

- `PATH` 上に `git` があること
- 認証不要

## インストール

```bash
agy plugin install https://github.com/kwrkb/agy-plugins/diff-lens
```

`linux/amd64`・`darwin/arm64`・`windows/amd64` 向けネイティブバイナリと `bin/diff-lens` ディスパッチャを同梱しています。

## 提供ツール

### `diff_summary`

Git リポジトリの変更ファイル一覧と統計を返します。

| 引数 | 型 | 既定値 | 説明 |
|---|---|---|---|
| `path` | string | `"."` | Git リポジトリ内のディレクトリ（絶対パス推奨） |
| `scope` | string | `"uncommitted"` | `uncommitted` / `staged` / `unstaged` / `range` / `commit` |
| `base` | string | — | 比較元リビジョン（`scope: "range"` 時は必須） |
| `head` | string | `"HEAD"` | 比較先リビジョン（`scope: "range"` 時） |
| `rev` | string | — | 対象コミット（`scope: "commit"` 時は必須） |
| `three_dot` | boolean | `true` | `scope: "range"` で merge-base 比較（`base...head`）を使う |
| `include_noisy` | boolean | `false` | ロックファイル・バイナリ・生成物も `files` に含める |
| `paths` | string[] | — | 対象パスをリポジトリ内の指定パスに絞り込む |
| `max_files` | integer | `200` | 各リストの返却上限（`1`〜`2000`） |
| `timeout_seconds` | integer | `30` | タイムアウト秒数（`1`〜`120`） |

### `diff_hunks`

単一ファイルの差分をハンク単位・サイズ上限付きで返します。

| 引数 | 型 | 既定値 | 説明 |
|---|---|---|---|
| `path` | string | `"."` | Git リポジトリ内のディレクトリ |
| `file` | string | *（必須）* | リポジトリ相対またはリポジトリ内の絶対パス |
| `scope` / `base` / `head` / `rev` / `three_dot` | — | `diff_summary` と共通 | 差分の対象範囲 |
| `context_lines` | integer | `3` | 前後のコンテキスト行数（`0`〜`20`） |
| `hunk_offset` | integer | `0` | ページング用の開始ハンク番号（0 始まり） |
| `max_hunks` | integer | `20` | 返却ハンク数上限（`1`〜`200`） |
| `max_bytes` | integer | `32768` | ハンク本文の合計バイト上限（`256`〜`65536`） |
| `timeout_seconds` | integer | `30` | タイムアウト秒数（`1`〜`120`） |

### `line_history`

指定行範囲の Blame またはコミット変遷履歴（`git log -L`）を返します。

| 引数 | 型 | 既定値 | 説明 |
|---|---|---|---|
| `path` | string | `"."` | Git リポジトリ内のディレクトリ |
| `file` | string | *（必須）* | リポジトリ相対またはリポジトリ内の絶対パス |
| `start_line` | integer | *（必須）* | 1 始まりの開始行 |
| `end_line` | integer | `start_line` | 1 始まりの終了行（含む。最大スパン 200 行） |
| `mode` | string | `"blame"` | `"blame"`（重複排除済み porcelain blame）または `"log"`（`git log -L`） |
| `rev` | string | `"HEAD"` | 基準リビジョン |
| `limit` | integer | `10` | `mode: "log"` 時の最大コミット数（`1`〜`50`） |
| `include_patch` | boolean | `false` | `mode: "log"` 時にパッチ本文も含める |
| `max_bytes` | integer | `32768` | 行・パッチ本文の合計バイト上限（`256`〜`65536`） |
| `timeout_seconds` | integer | `30` | タイムアウト秒数（`1`〜`120`） |

## 安全性

- 完全 Read-only：`GIT_OPTIONAL_LOCKS=0`・`GIT_TERMINAL_PROMPT=0`・`-c core.quotepath=false` を付与して実行します。
- `-` 始まりのリビジョン、制御文字、pathspec magic 接頭辞（`:`）、リポジトリ外へ抜けるパスや symlink を拒否します。
- `git` の生出力と返却本文の両方にサイズ上限を設け、メモリ・コンテキスト枯渇を防ぎます。

## 開発・ビルド

```bash
cd diff-lens/src
go vet ./...
go test ./...

# リポジトリルートから決定論ビルド
./build.sh diff-lens
```
