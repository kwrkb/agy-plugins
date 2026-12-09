---
name: github
description: GitHub の issue/PR/repo/release/search を gh_command MCP ツールで操作する際のルールと頻出パターン。agy 経由で GitHub 操作を行う前に参照する。
---

# GitHub MCP プラグイン（gh_command）使用ガイド

## ツール概要

このプラグインは `gh_command` という**単一の MCP ツール**を提供する。`gh` CLI の任意のサブコマンドを実行できる。

```
gh_command(args=["<subcommand>", "<args...>"])
```

## args 配列のルール（最重要）

- `args` は `["issue", "list", "--limit", "10"]` のようにトークンを**1要素ずつ**渡す配列
- `"gh"` 自体は含めない
- スペースを含む値（タイトル・本文・検索クエリ）は**1要素にまとめる**:
  - 正: `["pr", "create", "--title", "Fix the bug in login flow"]`
  - 誤: `["pr", "create", "--title", "Fix", "the", "bug"]`（gh が複数引数として受け取る）

## 出力上限とタイムアウト

- **出力の上限**: stdout は先頭 64 KiB、stderr は先頭 16 KiB だけを返す。打ち切ったときは末尾に
  `[output truncated: kept the first N of M bytes]` の行が付く（N は返した分、M は gh が出した全体）。
  この行があれば結果は**途中まで**なので、`--limit` / `--json` のフィールド / `--jq` / `api` の `per_page` などで絞って呼び直す
- **タイムアウト**: 既定で 300 秒たつと gh を（子プロセスごと）止め、エラーで返す。エラーには
  `timed out after ...` と、それまでの stdout / stderr が入る
- **流し続けるコマンド**（`run watch` など）はジョブが終わるまで返らない。`timeout_seconds`（1〜3600 の整数）で期限を延ばす:

```
gh_command(args=["run", "watch", "123456", "-R", "org/repo", "--exit-status"], timeout_seconds=1800)
```

## CWD 非定常 — リポジトリは必ず明示する

`gh_command` は MCP サーバーが agy に起動されたディレクトリを CWD として継承する。暗黙のカレントリポジトリ検出（`gh issue list` だけ等）は**信頼できない**。

**常に `-R OWNER/REPO` を指定する:**

```
gh_command(args=["issue", "list", "-R", "org/repo", "--limit", "20"])
gh_command(args=["pr", "view", "42", "-R", "org/repo"])
```

## --json フラグの活用

機械処理しやすい JSON 出力には `--json` でフィールド名を明示する（`--json` だけではエラー）:

```
gh_command(args=["issue", "list", "-R", "org/repo", "--json", "number,title,state,labels", "--limit", "30"])
gh_command(args=["pr", "view", "123", "-R", "org/repo", "--json", "number,title,body,state,reviews"])
```

`-q` / `--jq` と組み合わせてフィルタも可能:

```
gh_command(args=["issue", "list", "-R", "org/repo", "--json", "number,title", "-q", ".[].title"])
```

## 頻出パターン

### issue

```
# 一覧（JSON）
gh_command(args=["issue", "list", "-R", "org/repo", "--json", "number,title,state,assignees", "--limit", "20"])

# 作成
gh_command(args=["issue", "create", "-R", "org/repo", "--title", "Bug: login fails on mobile", "--body", "Steps to reproduce: ..."])

# 表示
gh_command(args=["issue", "view", "42", "-R", "org/repo", "--json", "number,title,body,comments"])

# クローズ
gh_command(args=["issue", "close", "42", "-R", "org/repo"])

# 検索（スペース含むクエリは1要素）
gh_command(args=["search", "issues", "auth error is:open", "-R", "org/repo", "--json", "number,title,repository"])
```

### pr

```
# 一覧
gh_command(args=["pr", "list", "-R", "org/repo", "--json", "number,title,state,author,headRefName", "--limit", "20"])

# 作成
gh_command(args=["pr", "create", "-R", "org/repo", "--title", "Add OAuth support", "--body", "Closes #123", "--base", "main"])

# diff 確認
gh_command(args=["pr", "diff", "42", "-R", "org/repo"])

# 承認
gh_command(args=["pr", "review", "42", "-R", "org/repo", "--approve"])

# マージ
gh_command(args=["pr", "merge", "42", "-R", "org/repo", "--squash"])
```

### repo

```
# リポジトリ情報
gh_command(args=["repo", "view", "org/repo", "--json", "name,description,defaultBranchRef,isPrivate"])

# フォーク
gh_command(args=["repo", "fork", "upstream/repo"])
```

### search

```
# リポジトリ検索（クエリは1要素）
gh_command(args=["search", "repos", "mark3labs mcp-go", "--limit", "5", "--json", "name,fullName,description"])

# PR 横断検索
gh_command(args=["search", "prs", "is:open review-requested:@me", "--json", "number,title,repository"])
```

**自分が関わる全リポジトリの open PR を漏れなく集めたいとき**は `search prs` ではなく GraphQL の
`viewer.repositories` を使う。`search` は検索インデックス経由なので、private リポジトリの PR が欠けたり
クエリの書き方次第で空になったりする。`viewer.repositories` は自分が owner / collaborator / org メンバーである
リポジトリを直接列挙する（`ownerAffiliations` の既定は OWNER, COLLABORATOR だけなので、org 所有のリポジトリも
拾うには明示する）。ただし SAML SSO を強制する org や、OAuth アプリのアクセスを制限している org のリポジトリは
**エラーなしで抜ける**ことがあるので、そうした org が関わるなら `pr list -R` で個別に補う。
`--paginate` と `$endCursor` / `pageInfo` の組で 100 件を超えるリポジトリも全ページ取る（`--jq` は各ページに適用される）:

```
gh_command(args=["api", "graphql", "--paginate", "-f", "query=query($endCursor: String) { viewer { repositories(first: 100, after: $endCursor, affiliations: [OWNER, COLLABORATOR, ORGANIZATION_MEMBER], ownerAffiliations: [OWNER, COLLABORATOR, ORGANIZATION_MEMBER], orderBy: {field: PUSHED_AT, direction: DESC}) { pageInfo { hasNextPage endCursor } nodes { nameWithOwner pullRequests(states: OPEN, first: 20) { totalCount nodes { number title isDraft headRefName baseRefName } } } } } }", "--jq", ".data.viewer.repositories.nodes[] | select(.pullRequests.nodes | length > 0)"])
```

- クエリ全体（スペース込み）は `"query=..."` の**1要素**にまとめる
- 1 リポジトリあたりの PR は `first: 20` までしか取らない。`pullRequests.totalCount` が 20 を超えるリポジトリは
  取りこぼしがあるので、`pr list -R` で個別に取り直す
- `mergeable` / `mergeStateStatus` は GitHub が遅延計算するため、まとめて取ると大半が `UNKNOWN` になるうえ遅くなる。
  この一覧には含めず、必要な PR だけ `pr view <番号> -R OWNER/REPO --json mergeable,mergeStateStatus` で取る
- リポジトリや PR が多いと 64 KiB の出力上限に当たりうる。末尾に `[output truncated ...]` があれば一覧は途中までなので、
  `--jq` でさらに絞る（例: `nameWithOwner` と番号だけにする）

### release

```
# 一覧
gh_command(args=["release", "list", "-R", "org/repo", "--json", "name,tagName,publishedAt", "--limit", "10"])

# 作成
gh_command(args=["release", "create", "v1.2.0", "-R", "org/repo", "--title", "v1.2.0", "--notes", "Release notes here"])
```

### api（任意の GitHub REST / GraphQL 呼び出し）

```
# REST: コントリビューター一覧
gh_command(args=["api", "repos/org/repo/contributors", "--jq", ".[].login"])

# GraphQL
gh_command(args=["api", "graphql", "-f", "query={viewer{login}}"])
```

### Actions

```
# ワークフロー一覧
gh_command(args=["workflow", "list", "-R", "org/repo"])

# 最新 run の確認
gh_command(args=["run", "list", "-R", "org/repo", "--limit", "5", "--json", "status,conclusion,workflowName,createdAt"])

# 承認待ち（conclusion: action_required）の run を探す
gh_command(args=["run", "list", "-R", "org/repo", "--status", "action_required", "--json", "databaseId,workflowName,headBranch,headSha,event,createdAt"])

# run の headSha から対象 PR を特定し、中身を確かめる
gh_command(args=["pr", "list", "-R", "org/repo", "--search", "<headSha>", "--json", "number,title,author,headRepositoryOwner,headRefName"])
gh_command(args=["pr", "diff", "<番号>", "-R", "org/repo"])

# 承認待ちの PR run を承認して実行させる（書き込み操作）
gh_command(args=["api", "-X", "POST", "repos/org/repo/actions/runs/123456/approve"])
```

PR の run が `conclusion: action_required` でジョブが空（`jobs: []`）のまま止まっているのは、メンテナの承認待ち。
`approve` エンドポイントは GitHub のドキュメント上 **fork からの PR**（初回・外部コントリビューターなど）の run が対象で、
`databaseId`（＝ run_id）で叩く。同じリポジトリのブランチから bot が作った PR は別の承認手順のことがあり、
`approve` が 403 / 422 で失敗したら GitHub の画面で承認方法を確かめる。

- **PR の特定は `headBranch` でなく `headSha` で行う**。fork の PR はブランチ名が `main` や `patch-1` のように
  base 側と衝突しやすく、名前で引くと別の PR の diff を見てしまう
- 承認すると fork のコードが CI で実行されるので、**必ず先に `pr diff` で中身を確かめる**
- `api` のパスにも `{owner}/{repo}` のプレースホルダは使わず、`repos/OWNER/REPO/...` と明示する（CWD からの推定は信頼できない）

## 主要サブコマンド一覧

| カテゴリ | サブコマンド |
|---|---|
| コア | `issue` / `pr` / `repo` / `release` |
| Actions | `run` / `workflow` / `cache` |
| 検索 | `search` の `repos` / `issues` / `prs` / `commits` / `code` |
| 低レベル | `api` |
| その他 | `discussion` / `gist` / `org` / `project` / `label` / `secret` / `variable` / `skill` |

## 注意: 破壊的操作

`gh_command` は `gh` の**あらゆるサブコマンドを実行できる**。`gh pr merge` / `gh issue close` / `gh repo delete` / `gh api`（任意 REST 呼び出し）といった**書き込み・破壊的操作も実行可能**で、`gh auth login` 済みアカウントの権限で動く。実行前に必ず意図を確認する。
