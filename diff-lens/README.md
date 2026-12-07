# diff-lens

Read-only Git diff, hunk pagination, and line history/blame MCP server for the agy CLI.

## Why diff-lens?

Running raw `git diff` or `git log` in an agent shell often floods the context window with lockfiles, binaries, generated code, or massive unified diffs. `diff-lens` provides structured, bounded, read-only inspection in three progressive steps:

1. **`diff_summary`** — Overview of changed files with noisy files (`lockfile`, `binary`, `minified`, `generated`) separated into `filtered_files`, plus `untracked_files` for working-tree scopes.
2. **`diff_hunks`** — Structured unified diff hunks for a single file with `hunk_offset` pagination and byte caps (UTF-8 safe truncation).
3. **`line_history`** — Deduplicated `git blame --porcelain` (`mode: "blame"`) or `git log -L` evolution (`mode: "log"`) for a specific line range.

## Prerequisites

- `git` available on `PATH`
- No authentication required

## Installation

```bash
agy plugin install https://github.com/kwrkb/agy-plugins/diff-lens
```

Prebuilt native binaries are bundled for `linux/amd64`, `darwin/arm64`, and `windows/amd64` behind the `bin/diff-lens` dispatcher.

## Tools

### `diff_summary`

Summarize changed files in a Git repository.

| Argument | Type | Default | Description |
|---|---|---|---|
| `path` | string | `"."` | Directory inside the Git repository (absolute path recommended) |
| `scope` | string | `"uncommitted"` | `uncommitted` / `staged` / `unstaged` / `range` / `commit` |
| `base` | string | — | Base revision (required when `scope: "range"`) |
| `head` | string | `"HEAD"` | Head revision when `scope: "range"` |
| `rev` | string | — | Commit revision (required when `scope: "commit"`) |
| `three_dot` | boolean | `true` | Use merge-base `base...head` when `scope: "range"` |
| `include_noisy` | boolean | `false` | Include lockfiles, binaries, and generated/minified assets in `files` |
| `paths` | string[] | — | Restrict summary to specific paths within the repository |
| `max_files` | integer | `200` | Maximum entries per list (`1`–`2000`) |
| `timeout_seconds` | integer | `30` | Timeout in seconds (`1`–`120`) |

### `diff_hunks`

Fetch structured diff hunks for a single file with pagination and byte caps.

| Argument | Type | Default | Description |
|---|---|---|---|
| `path` | string | `"."` | Directory inside the Git repository |
| `file` | string | *(required)* | Repository-relative or absolute path inside the repository |
| `scope` / `base` / `head` / `rev` / `three_dot` | — | same as `diff_summary` | Diff target range |
| `context_lines` | integer | `3` | Context lines (`0`–`20`) |
| `hunk_offset` | integer | `0` | 0-based hunk index for pagination |
| `max_hunks` | integer | `20` | Maximum hunks to return (`1`–`200`) |
| `max_bytes` | integer | `32768` | Maximum total bytes of hunk body (`256`–`65536`) |
| `timeout_seconds` | integer | `30` | Timeout in seconds (`1`–`120`) |

### `line_history`

Inspect line-level blame or commit evolution (`git log -L`).

| Argument | Type | Default | Description |
|---|---|---|---|
| `path` | string | `"."` | Directory inside the Git repository |
| `file` | string | *(required)* | Repository-relative or absolute path inside the repository |
| `start_line` | integer | *(required)* | 1-based start line |
| `end_line` | integer | `start_line` | 1-based inclusive end line (max span: 200 lines) |
| `mode` | string | `"blame"` | `"blame"` (deduplicated porcelain blame) or `"log"` (`git log -L`) |
| `rev` | string | `"HEAD"` | Base revision to inspect |
| `limit` | integer | `10` | Maximum commits in `mode: "log"` (`1`–`50`) |
| `include_patch` | boolean | `false` | Include patch body in `mode: "log"` |
| `max_bytes` | integer | `32768` | Maximum total bytes of line/patch content (`256`–`65536`) |
| `timeout_seconds` | integer | `30` | Timeout in seconds (`1`–`120`) |

## Safety

- Strictly read-only: passes `GIT_OPTIONAL_LOCKS=0`, `GIT_TERMINAL_PROMPT=0`, and `-c core.quotepath=false`.
- Rejects revision strings starting with `-`, control characters, pathspec magic prefixes (`:`), and paths or symlinks escaping the repository root.
- Caps raw `git` output and response size to prevent memory or context exhaustion.

## Development & Build

```bash
cd diff-lens/src
go vet ./...
go test ./...

# From repository root (deterministic cross-platform build)
./build.sh diff-lens
```
