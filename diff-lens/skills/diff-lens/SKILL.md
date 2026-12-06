---
name: diff-lens
description: "diff_summary / diff_hunks / line_history MCP ツールを使って、Git 差分・ハンク・行履歴を構造化・ノイズ分離・上限付きで安全に調査するスキル。diff-lens プラグイン利用時に参照する。"
---

# diff-lens スキル

`diff-lens` プラグインは、**完全 Read-only** の Git 差分・履歴解析 MCP サーバーです。素の `git diff` / `git log` による出力爆発やロックファイル・バイナリのノイズを避けながら、段階的に変更を把握できます。

## 基本ワークフロー（必ず段階的に絞る）

1. **全体像を取る（`diff_summary`）**:
   - まず `diff_summary` を呼び、変更ファイル一覧と統計を取得します。
   - MCP サーバーの CWD はリポジトリルートと異なる場合があるため、`path` には**リポジトリ内の絶対パス**を渡すことを推奨します。
   - ロックファイル（`go.sum`, `package-lock.json` 等）・バイナリ・生成物・minify 済みファイルは既定で `filtered_files` に理由付きで分離されます。これらも本一覧に含めたいときだけ `include_noisy: true` を指定します。
   - `scope: "uncommitted"`（既定）または `"unstaged"` では未追跡ファイルが `untracked_files` に返ります。

2. **必要なファイルだけ差分を読む（`diff_hunks`）**:
   - `diff_summary` で絞った `file` に対して `diff_hunks` を呼びます。
   - ハンク数が多い・大きい場合は `truncated: true` と `next_hunk_offset` が返ります。続きが必要なら `hunk_offset` に `next_hunk_offset` を渡してページングします。
   - バイナリファイルは `binary: true`・`hunks: []` で返ります。

3. **指定行の背景・意図を追う（`line_history`）**:
   - 「誰が・いつ・どのコミットでこの行を書いたか」は `mode: "blame"`（既定）。同一コミットのメタ情報は `commits` に集約され、連続行は `blocks` にまとまります。
   - 「この行範囲が過去にどう変遷したか」は `mode: "log"`。既定ではコミット一覧のみ（`include_patch: false`）で軽量に返ります。具体的な変更内容も必要なときだけ `include_patch: true` を指定します。

## `scope` の使い分け（`diff_summary` / `diff_hunks` 共通）

| `scope` | 対象 | 追加引数 |
|---|---|---|
| `uncommitted`（既定） | 作業ツリー全体の未コミット差分（`HEAD..WORKTREE`、初回コミット前は `EMPTY..INDEX`） | なし |
| `staged` | ステージ済み差分のみ（`--cached`） | なし |
| `unstaged` | 未ステージ差分のみ | なし |
| `range` | リビジョン間の差分（既定 `three_dot: true` で PR と同じ merge-base 比較 `base...head`） | `base` 必須、`head` 既定 `HEAD`、`three_dot` 既定 `true` |
| `commit` | 単一コミットの差分（ルートコミット・マージコミット対応） | `rev` 必須 |

## 制約と注意点

- **完全 Read-only**: `GIT_OPTIONAL_LOCKS=0` / `GIT_TERMINAL_PROMPT=0` で実行するためリポジトリを一切変更しません。
- **パス・リビジョンの境界チェック**: リポジトリ外への参照（`..` や外部 symlink）、`-` 始まりのリビジョン、`..` を含む単一リビジョン指定はエラーになります。
- **サイズ上限**: 1 回の返却は既定 32 KiB（上限 64 KiB）に制限されます。`truncated: true` が返った場合は `hunk_offset` や `paths`、`start_line`/`end_line` で範囲を絞ってください。
- `line_history` の行範囲は 1 回あたり最大 200 行です。`mode: "log"` ではファイル名に `:` を含むパスは非対応です。
