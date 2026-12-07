# PLAN: agy-plugins

## 現在地

フェーズ1〜19 完了。次のフェーズは未定。

## 完了フェーズ

経緯と判断の根拠は `LESSONS.md`（番号付き教訓・設計判断ログ）と各 PR を参照。

| # | フェーズ | 要約 |
|---|---|---|
| 1 | github プラグイン gh CLI ラッパー移行（PR #7） | 公式 `github-mcp-server` を廃し `gh` を exec する自前 Go サーバーへ統合。`args: string[]` 化・tmux+agy 実機検証（LESSONS #23-25） |
| 2 | CI 検証ゲート | 決定論ビルドフラグ導入、`build-verify.yml`（vet・test・govulncheck・stale 検出）新設、`CLAUDE.md` 作成 |
| 3 | github / gitlab へスキル追加（PR #9） | `rules/` 非機能のため `skills/` で知識を渡す。glab 実スキーマで裏取り（LESSONS #29-31） |
| 4 | agy 1.0.9 再検証と validator フック再導入 | hooks 部分機能化・rules 継続非機能を確定、validator を agy payload 対応で再同梱（LESSONS #34-36） |
| 5 | retro-status プラグイン追加 | リポジトリ統計を RPG ステータス風 AA で出力する MCP サーバー |
| 6 | agy 1.0.10 での hook / rule 再検証 | project `.agents/AGENTS.md` のみ注入機能化、プラグイン `rules/` は継続非機能、hooks 動的リロード（LESSONS #41-42、upstream #396 更新） |
| 7 | settings-advisor プラグイン追加（PR #16） | レビュー指摘対応込みで squash マージ（LESSONS #45-47） |
| 8 | Codex Security リポジトリスキャン | reportable 2件（`FD-KITVAL-001` / `FD-KITCMD-001`）。成果物はリポジトリ外に保存 |
| 9 | 全プラグインのメンテナンスと安全性向上 | フェーズ8の2件を修正、CI に settings-advisor 追加、日英ドキュメント同期 |
| 10 | worktree-manager プラグイン追加（PR #19） | Git ワークツリー管理 MCP サーバー、ビルド・CI 統合 |
| 11 | PR #19 レビュー指摘の修正 | Codex Review 指摘の修正と回帰テスト、Go 1.26.5 で再ビルド |
| 12 | settings-advisor の検知精度向上（PR #20） | スキャン検知拡充、`models.json` 更新と traits 駆動のモデル選定 |
| 13 | test-runner プラグイン追加（PR #23） | `go test -json` の集計と失敗テストの `rerun` 引数を返す MCP サーバー。CI 3 OS pass で squash マージ |
| 14 | test-runner レビュー指摘修正と実機検証（PR #24, #25, #26） | `go list` によるパッケージ探索バリデーション、`rewriteRun` の Unicode Cn 素通し・サイズ上限（PR #24）。Linux / Windows 実機検証（PR #25）、起動検証前の稼働中 MCP キャッシュ削除（承認必須）をスキルに明記（PR #26） |
| 15 | mcp-go v1 移行（PR #35） | 7 モジュールを v0.54.1 → v1.3.0 へ。ソース変更なし・Go の引き上げなし。新旧バイナリの JSON-RPC 応答比較と agy 1.4.2 実機（7 サーバーのキャッシュ一致・go_test / gh_command 実行）で確認 |
| 16 | agy 1.4.2 でのプラグイン仕様再検証（PR #28） | プラグイン `rules/`・`agents/*.md`・`PLUGIN_DATA`・`bin/` PATH の機能化を確認。MCP `command` の `${PLUGIN_ROOT}` 未展開を受けて同梱バイナリは `gemini-extension.json` 形式を維持。validator の C2/C10 を拡張し、サブディレクトリ配置のマニフェストに対応 |
| 17 | validator フックの結果をエージェントへ届ける（PR #29, #31, #32、Issue #30） | PostToolUse → PreInvocation の受け渡しで指摘を差し込み、`timeout` を秒に修正（C11 新設）。Windows 形と Unix 形を `||` でつなぐ command にし、Linux / macOS / Windows の実機で確認 |
| 18 | 同梱バイナリの native 形式への移行（PR #42、upstream #390 の回答を受けて） | 8 プラグインを `plugin.json` + `mcp_config.json`（`./bin/<name>`）へ。validator の C1/C2/C6 と `--fix-paths` を新形式に合わせ、雛形・skill・doctor・VISION を更新。agy 1.4.12 の Linux / Windows で 8 サーバーのキャッシュ一致、Linux の対話で `go_test` 実行を確認 |
| 19 | diff-lens プラグイン追加 | 完全 Read-only の構造化 Git 差分・ハンクページング・行履歴/Blame 解析 MCP サーバー（`diff_summary` / `diff_hunks` / `line_history`）。3 OS バイナリ・CI 3 OS テスト・dispatcher スモークテスト統合 |
