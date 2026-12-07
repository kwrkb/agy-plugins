package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
)

func TestParseSummaryOptions(t *testing.T) {
	// nil map should fall back cleanly to defaults.
	o, err := parseSummaryOptions(nil)
	if err != nil {
		t.Fatalf("nil args failed: %v", err)
	}
	if o.Path != "." || o.Scope != "uncommitted" || o.MaxFiles != defaultMaxFiles || !o.ThreeDot {
		t.Fatalf("unexpected defaults: %+v", o)
	}

	invalidCases := []map[string]any{
		{"unknown_key": 1},
		{"path": 123},
		{"scope": "invalid"},
		{"scope": "range"},
		{"scope": "range", "base": "-bad"},
		{"scope": "range", "base": "a..b"},
		{"scope": "range", "base": "main", "head": "-bad"},
		{"scope": "range", "base": "main", "head": "a...b"},
		{"scope": "commit"},
		{"scope": "commit", "rev": "--all"},
		{"scope": "commit", "rev": "HEAD\nfoo"},
		{"include_noisy": "yes"},
		{"three_dot": 1},
		{"paths": "a.go"},
		{"paths": nil},
		{"paths": []any{"a.go", 2}},
		{"max_files": 0},
		{"max_files": maxAllowedFiles + 1},
		{"max_files": 1.5},
		{"max_files": "10"},
		{"timeout_seconds": 0},
		{"timeout_seconds": maxTimeoutSeconds + 1},
	}
	for _, tc := range invalidCases {
		if _, err := parseSummaryOptions(tc); err == nil {
			t.Errorf("accepted invalid summary args: %#v", tc)
		}
	}
}

func TestParseHunksOptions(t *testing.T) {
	invalidCases := []map[string]any{
		nil,
		{},
		{"file": ""},
		{"file": "  "},
		{"file": 42},
		{"file": "a.go", "unknown": true},
		{"file": "a.go", "context_lines": -1},
		{"file": "a.go", "context_lines": maxContextLine + 1},
		{"file": "a.go", "hunk_offset": -1},
		{"file": "a.go", "max_hunks": 0},
		{"file": "a.go", "max_bytes": 100},
		{"file": "a.go", "max_bytes": maxAllowedBytes + 1},
		{"file": "a.go", "scope": "range"},
	}
	for _, tc := range invalidCases {
		if _, err := parseHunksOptions(tc); err == nil {
			t.Errorf("accepted invalid hunks args: %#v", tc)
		}
	}

	o, err := parseHunksOptions(map[string]any{
		"file":          "src/main.go",
		"scope":         "range",
		"base":          "main",
		"head":          "HEAD",
		"three_dot":     false,
		"context_lines": 5,
		"hunk_offset":   2,
		"max_hunks":     10,
		"max_bytes":     4096,
	})
	if err != nil {
		t.Fatalf("valid hunks args failed: %v", err)
	}
	if o.File != "src/main.go" || o.ThreeDot || o.ContextLines != 5 || o.HunkOffset != 2 || o.MaxBytes != 4096 {
		t.Fatalf("unexpected parsed hunks options: %+v", o)
	}
}

func TestParseHistoryOptions(t *testing.T) {
	invalidCases := []map[string]any{
		nil,
		{},
		{"file": "a.go"},
		{"file": "a.go", "start_line": 0},
		{"file": "a.go", "start_line": 10, "end_line": 5},
		{"file": "a.go", "start_line": 1, "end_line": maxLineSpan + 1},
		{"file": "a.go", "start_line": 1, "mode": "invalid"},
		{"file": "a.go", "start_line": 1, "rev": "--exec"},
		{"file": "a.go", "start_line": 1, "limit": 0},
		{"file": "a.go", "start_line": 1, "limit": maxLogLimit + 1},
		{"file": "a.go", "start_line": 1, "include_patch": "true"},
		{"file": "a.go", "start_line": 1, "unknown": 1},
	}
	for _, tc := range invalidCases {
		if _, err := parseHistoryOptions(tc); err == nil {
			t.Errorf("accepted invalid history args: %#v", tc)
		}
	}

	o, err := parseHistoryOptions(map[string]any{
		"file":       "a.go",
		"start_line": 10,
	})
	if err != nil {
		t.Fatalf("valid history args failed: %v", err)
	}
	if o.EndLine != 10 || o.Mode != "blame" || o.Rev != "HEAD" || o.Limit != defaultLogLimit {
		t.Fatalf("unexpected defaults: %+v", o)
	}
}

func TestNormalizeRepoPath(t *testing.T) {
	base := t.TempDir()
	repoDir := filepath.Join(base, "repo")
	outsideDir := filepath.Join(base, "outside")
	if err := os.MkdirAll(filepath.Join(repoDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatal(err)
	}
	insideFile := filepath.Join(repoDir, "sub", "file.go")
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(insideFile, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outsideFile, []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Relative and absolute paths inside repo.
	if got, err := normalizeRepoPath(repoDir, "sub/file.go"); err != nil || got != "sub/file.go" {
		t.Fatalf("relative inside: got %q, err %v", got, err)
	}
	if got, err := normalizeRepoPath(repoDir, insideFile); err != nil || got != "sub/file.go" {
		t.Fatalf("absolute inside: got %q, err %v", got, err)
	}
	// Historical deleted file passed as absolute path should still resolve cleanly.
	deletedAbs := filepath.Join(repoDir, "sub", "deleted.go")
	if got, err := normalizeRepoPath(repoDir, deletedAbs); err != nil || got != "sub/deleted.go" {
		t.Fatalf("deleted absolute inside: got %q, err %v", got, err)
	}

	// Escapes and dangerous inputs must be rejected.
	for _, bad := range []string{
		"",
		"../outside/secret.txt",
		"sub/../../outside/secret.txt",
		outsideFile,
		":(exclude)sub/file.go",
		"sub/file.go\x00",
		"sub/file.go\n",
	} {
		if got, err := normalizeRepoPath(repoDir, bad); err == nil {
			t.Errorf("expected error for %q, got %q", bad, got)
		}
	}

	// Symlink pointing outside repo must be rejected (skip if OS disallows symlinks).
	escapeLink := filepath.Join(repoDir, "escape.txt")
	if err := os.Symlink(outsideFile, escapeLink); err == nil {
		if got, err := normalizeRepoPath(repoDir, "escape.txt"); err == nil {
			t.Errorf("symlink escape relative accepted: %q", got)
		}
		if got, err := normalizeRepoPath(repoDir, escapeLink); err == nil {
			t.Errorf("symlink escape absolute accepted: %q", got)
		}
	}
}

func TestClassifyNoise(t *testing.T) {
	tests := []struct {
		path   string
		binary bool
		want   string
	}{
		{"bin/app", true, "binary"},
		{"src/go.sum", false, "lockfile"},
		{"frontend/package-lock.json", false, "lockfile"},
		{"Cargo.lock", false, "lockfile"},
		{"dist/bundle.min.js", false, "minified"},
		{"dist/app.js.map", false, "minified"},
		{"api/v1/service.pb.go", false, "generated"},
		{"ui/__snapshots__/btn.test.tsx.snap", false, "generated"},
		{"src/main.go", false, ""},
		{"README.md", false, ""},
	}
	for _, tc := range tests {
		if got := classifyNoise(tc.path, tc.binary); got != tc.want {
			t.Errorf("classifyNoise(%q, %v) = %q, want %q", tc.path, tc.binary, got, tc.want)
		}
	}
}

func TestParseNameStatusAndNumstatZ(t *testing.T) {
	nsData := []byte("M\x00a.go\x00R100\x00old name.go\x00new name.go\x00A\x00日本語.txt\x00")
	ns := parseNameStatusZ(nsData)
	if len(ns) != 3 {
		t.Fatalf("got %d entries, want 3: %+v", len(ns), ns)
	}
	if ns[1].status != "R" || ns[1].oldPath != "old name.go" || ns[1].path != "new name.go" {
		t.Fatalf("unexpected rename status: %+v", ns[1])
	}
	if ns[2].path != "日本語.txt" {
		t.Fatalf("unexpected non-ascii path: %+v", ns[2])
	}

	numData := []byte("10\t2\ta.go\x005\t1\t\x00old name.go\x00new name.go\x00-\t-\timg.png\x00")
	nums := parseNumstatZ(numData)
	if len(nums) != 3 {
		t.Fatalf("got %d numstat entries, want 3: %+v", len(nums), nums)
	}
	if nums[1].oldPath != "old name.go" || nums[1].path != "new name.go" || nums[1].additions != 5 || nums[1].deletions != 1 {
		t.Fatalf("unexpected rename numstat: %+v", nums[1])
	}
	if !nums[2].binary || nums[2].path != "img.png" {
		t.Fatalf("unexpected binary numstat: %+v", nums[2])
	}
}

func TestParseUnifiedDiffAndUTF8Truncate(t *testing.T) {
	raw := strings.Join([]string{
		"diff --git a/foo.go b/foo.go",
		"index 111..222 100644",
		"--- a/foo.go",
		"+++ b/foo.go",
		"@@ -1 +1,2 @@ package main",
		" package main",
		"+// added",
		"@@ -10,3 +11,3 @@ func Hello()",
		" func Hello() {",
		"-    return 1",
		"+    return 2",
		" }",
		"",
	}, "\n")
	hunks, bin := parseUnifiedDiff(raw)
	if bin || len(hunks) != 2 {
		t.Fatalf("bin=%v len=%d hunks=%+v", bin, len(hunks), hunks)
	}
	if hunks[0].OldStart != 1 || hunks[0].OldLines != 1 || hunks[0].NewStart != 1 || hunks[0].NewLines != 2 || hunks[0].Header != "package main" {
		t.Fatalf("unexpected hunk 0: %+v", hunks[0])
	}
	if hunks[1].Header != "func Hello()" || !strings.Contains(hunks[1].Body, "+    return 2") {
		t.Fatalf("unexpected hunk 1: %+v", hunks[1])
	}

	// Ensure multi-byte UTF-8 truncation never produces invalid UTF-8.
	jp := "あいうえお" // 15 bytes (3 bytes per rune)
	cut, truncated := truncateUTF8(jp, 7)
	if !truncated || cut != "あい" || !utf8.ValidString(cut) {
		t.Fatalf("truncateUTF8(%q, 7) = (%q, %v)", jp, cut, truncated)
	}
}

// Helper to run git commands inside test fixtures.
func gitExec(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test Author",
		"GIT_AUTHOR_EMAIL=author@example.com",
		"GIT_COMMITTER_NAME=Test Author",
		"GIT_COMMITTER_EMAIL=author@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func writeTestFile(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
}

func initTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitExec(t, dir, "init", "-b", "main")
	gitExec(t, dir, "config", "core.autocrlf", "false")
	return dir
}

func TestGitIntegration(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)

	// 1. Unborn HEAD: staged + untracked files.
	writeTestFile(t, filepath.Join(repo, "app.go"), []byte("package app\n\nfunc Run() int {\n\treturn 1\n}\n"))
	writeTestFile(t, filepath.Join(repo, "go.sum"), []byte("example.com/mod v1.0.0 h1:abc=\n"))
	writeTestFile(t, filepath.Join(repo, "draft.txt"), []byte("untracked\n"))
	gitExec(t, repo, "add", "app.go", "go.sum")

	unborn, err := runDiffSummary(ctx, DiffSummaryOptions{
		Path:      repo,
		ScopeSpec: ScopeSpec{Scope: "uncommitted", ThreeDot: true},
		MaxFiles:  defaultMaxFiles,
	})
	if err != nil {
		t.Fatalf("unborn summary failed: %v", err)
	}
	if !strings.Contains(unborn.ResolvedRange, "unborn") {
		t.Fatalf("expected unborn range label, got %q", unborn.ResolvedRange)
	}
	if len(unborn.Files) != 1 || unborn.Files[0].Path != "app.go" {
		t.Fatalf("expected app.go in files, got %+v", unborn.Files)
	}
	if len(unborn.FilteredFiles) != 1 || unborn.FilteredFiles[0].Path != "go.sum" || unborn.FilteredFiles[0].Reason != "lockfile" {
		t.Fatalf("expected go.sum filtered as lockfile, got %+v", unborn.FilteredFiles)
	}
	if len(unborn.UntrackedFiles) != 1 || unborn.UntrackedFiles[0] != "draft.txt" {
		t.Fatalf("expected draft.txt untracked, got %+v", unborn.UntrackedFiles)
	}

	// Commit root commit and remove untracked draft.
	gitExec(t, repo, "commit", "-m", "initial commit")
	rootSHA := gitExec(t, repo, "rev-parse", "HEAD")
	_ = os.Remove(filepath.Join(repo, "draft.txt"))

	// 2. Root commit diff via scope="commit".
	rootSum, err := runDiffSummary(ctx, DiffSummaryOptions{
		Path:         repo,
		ScopeSpec:    ScopeSpec{Scope: "commit", Rev: rootSHA},
		IncludeNoisy: true,
		MaxFiles:     defaultMaxFiles,
	})
	if err != nil {
		t.Fatalf("root commit summary failed: %v", err)
	}
	if len(rootSum.Files) != 2 {
		t.Fatalf("expected 2 files in root commit with include_noisy, got %+v", rootSum.Files)
	}

	// 3. Create a second commit with multiple hunks, a binary file, and a non-ASCII file.
	var bigLines []string
	for i := 1; i <= 40; i++ {
		bigLines = append(bigLines, fmt.Sprintf("line %02d: 日本語テスト", i))
	}
	writeTestFile(t, filepath.Join(repo, "multi.txt"), []byte(strings.Join(bigLines, "\n")+"\n"))
	writeTestFile(t, filepath.Join(repo, "日本語.txt"), []byte("hello\n"))
	writeTestFile(t, filepath.Join(repo, "logo.bin"), []byte{0x00, 0x01, 0x02, 0x03, 0xff})
	gitExec(t, repo, "add", ".")
	gitExec(t, repo, "commit", "-m", "add multi, japanese, and binary")

	// Branch off for 3-dot vs 2-dot range testing.
	gitExec(t, repo, "checkout", "-b", "feature")
	bigLines[1] = "line 02: changed on feature A"
	bigLines[20] = "line 21: changed on feature B"
	bigLines[38] = "line 39: changed on feature C"
	writeTestFile(t, filepath.Join(repo, "multi.txt"), []byte(strings.Join(bigLines, "\n")+"\n"))
	gitExec(t, repo, "add", "multi.txt")
	gitExec(t, repo, "commit", "-m", "feature edits multi")

	// Advance main independently.
	gitExec(t, repo, "checkout", "main")
	writeTestFile(t, filepath.Join(repo, "main_only.go"), []byte("package app\n"))
	gitExec(t, repo, "add", "main_only.go")
	gitExec(t, repo, "commit", "-m", "main adds file")

	// Three-dot main...feature should show only feature's multi.txt, NOT main_only.go.
	range3, err := runDiffSummary(ctx, DiffSummaryOptions{
		Path:      repo,
		ScopeSpec: ScopeSpec{Scope: "range", Base: "main", Head: "feature", ThreeDot: true},
		MaxFiles:  defaultMaxFiles,
	})
	if err != nil {
		t.Fatalf("3-dot range failed: %v", err)
	}
	if len(range3.Files) != 1 || range3.Files[0].Path != "multi.txt" {
		t.Fatalf("expected only multi.txt in 3-dot range, got %+v", range3.Files)
	}

	// Two-dot main..feature includes both main_only.go (D) and multi.txt (M).
	range2, err := runDiffSummary(ctx, DiffSummaryOptions{
		Path:      repo,
		ScopeSpec: ScopeSpec{Scope: "range", Base: "main", Head: "feature", ThreeDot: false},
		MaxFiles:  defaultMaxFiles,
	})
	if err != nil {
		t.Fatalf("2-dot range failed: %v", err)
	}
	if len(range2.Files) != 2 {
		t.Fatalf("expected 2 files in 2-dot range, got %+v", range2.Files)
	}

	// 4. Test diff_hunks pagination and byte truncation on multi.txt (3 distinct hunks).
	h1, err := runDiffHunks(ctx, DiffHunksOptions{
		Path:         repo,
		File:         "multi.txt",
		ScopeSpec:    ScopeSpec{Scope: "range", Base: "main", Head: "feature", ThreeDot: true},
		ContextLines: 1,
		HunkOffset:   0,
		MaxHunks:     2,
		MaxBytes:     defaultMaxBytes,
	})
	if err != nil {
		t.Fatalf("diff_hunks page 1 failed: %v", err)
	}
	if h1.TotalHunks != 3 || h1.ReturnedHunks != 2 || h1.NextHunkOffset == nil || *h1.NextHunkOffset != 2 || !h1.Truncated {
		t.Fatalf("unexpected page 1 result: %+v", h1)
	}

	h2, err := runDiffHunks(ctx, DiffHunksOptions{
		Path:         repo,
		File:         "multi.txt",
		ScopeSpec:    ScopeSpec{Scope: "range", Base: "main", Head: "feature", ThreeDot: true},
		ContextLines: 1,
		HunkOffset:   *h1.NextHunkOffset,
		MaxHunks:     2,
		MaxBytes:     defaultMaxBytes,
	})
	if err != nil {
		t.Fatalf("diff_hunks page 2 failed: %v", err)
	}
	if h2.ReturnedHunks != 1 || h2.NextHunkOffset != nil || h2.Truncated {
		t.Fatalf("unexpected page 2 result: %+v", h2)
	}

	// Single hunk truncated by tight max_bytes keeps valid UTF-8.
	hTiny, err := runDiffHunks(ctx, DiffHunksOptions{
		Path:         repo,
		File:         "multi.txt",
		ScopeSpec:    ScopeSpec{Scope: "range", Base: "main", Head: "feature", ThreeDot: true},
		ContextLines: 3,
		HunkOffset:   0,
		MaxHunks:     1,
		MaxBytes:     256,
	})
	if err != nil {
		t.Fatalf("diff_hunks tight max_bytes failed: %v", err)
	}
	if len(hTiny.Hunks) != 1 || !utf8.ValidString(hTiny.Hunks[0].Body) {
		t.Fatalf("unexpected tight hunk result: %+v", hTiny)
	}

	// Binary file hunk detection.
	hBin, err := runDiffHunks(ctx, DiffHunksOptions{
		Path:         repo,
		File:         "logo.bin",
		ScopeSpec:    ScopeSpec{Scope: "commit", Rev: "feature~1"},
		ContextLines: 3,
		MaxHunks:     defaultMaxHunks,
		MaxBytes:     defaultMaxBytes,
	})
	if err != nil {
		t.Fatalf("binary diff_hunks failed: %v", err)
	}
	if !hBin.Binary || len(hBin.Hunks) != 0 {
		t.Fatalf("expected binary=true and 0 hunks, got %+v", hBin)
	}

	// 5. Merge feature into main and verify merge commit diff via scope="commit".
	gitExec(t, repo, "merge", "--no-ff", "feature", "-m", "merge feature")
	mergeSum, err := runDiffSummary(ctx, DiffSummaryOptions{
		Path:      repo,
		ScopeSpec: ScopeSpec{Scope: "commit", Rev: "HEAD"},
		MaxFiles:  defaultMaxFiles,
	})
	if err != nil {
		t.Fatalf("merge commit summary failed: %v", err)
	}
	if len(mergeSum.Files) != 1 || mergeSum.Files[0].Path != "multi.txt" {
		t.Fatalf("expected multi.txt in merge commit summary, got %+v", mergeSum.Files)
	}

	// 6. Test staged vs unstaged separation, rename detection, and paths filter.
	writeTestFile(t, filepath.Join(repo, "app.go"), []byte("package app\n\nfunc Run() int {\n\treturn 2\n}\n"))
	gitExec(t, repo, "add", "app.go")
	gitExec(t, repo, "mv", "main_only.go", "main_renamed.go")
	writeTestFile(t, filepath.Join(repo, "日本語.txt"), []byte("hello world\n"))

	stagedSum, err := runDiffSummary(ctx, DiffSummaryOptions{
		Path:      repo,
		ScopeSpec: ScopeSpec{Scope: "staged"},
		MaxFiles:  defaultMaxFiles,
	})
	if err != nil {
		t.Fatalf("staged summary failed: %v", err)
	}
	if len(stagedSum.Files) != 2 {
		t.Fatalf("expected app.go and main_renamed.go staged, got %+v", stagedSum.Files)
	}
	if stagedSum.Files[0].Path != "app.go" || stagedSum.Files[1].Path != "main_renamed.go" || stagedSum.Files[1].Status != "R" || stagedSum.Files[1].OldPath != "main_only.go" {
		t.Fatalf("unexpected staged rename result: %+v", stagedSum.Files)
	}

	// paths filter narrows staged summary to app.go only.
	filteredStaged, err := runDiffSummary(ctx, DiffSummaryOptions{
		Path:      repo,
		ScopeSpec: ScopeSpec{Scope: "staged"},
		Paths:     []string{"app.go"},
		MaxFiles:  defaultMaxFiles,
	})
	if err != nil {
		t.Fatalf("paths-filtered summary failed: %v", err)
	}
	if len(filteredStaged.Files) != 1 || filteredStaged.Files[0].Path != "app.go" {
		t.Fatalf("expected only app.go with paths filter, got %+v", filteredStaged.Files)
	}

	unstagedSum, err := runDiffSummary(ctx, DiffSummaryOptions{
		Path:      repo,
		ScopeSpec: ScopeSpec{Scope: "unstaged"},
		MaxFiles:  defaultMaxFiles,
	})
	if err != nil {
		t.Fatalf("unstaged summary failed: %v", err)
	}
	if len(unstagedSum.Files) != 1 || unstagedSum.Files[0].Path != "日本語.txt" {
		t.Fatalf("expected only 日本語.txt unstaged, got %+v", unstagedSum.Files)
	}

	// 7. Test line_history blame & log modes.
	blameRes, err := runLineHistory(ctx, LineHistoryOptions{
		Path:      repo,
		File:      "multi.txt",
		StartLine: 1,
		EndLine:   5,
		Mode:      "blame",
		Rev:       "HEAD",
		Limit:     defaultLogLimit,
		MaxBytes:  defaultMaxBytes,
	})
	if err != nil {
		t.Fatalf("line_history blame failed: %v", err)
	}
	if len(blameRes.Commits) != 2 || len(blameRes.Blocks) < 2 {
		t.Fatalf("expected 2 distinct commits in blame lines 1-5, got commits=%d blocks=%+v", len(blameRes.Commits), blameRes.Blocks)
	}

	logRes, err := runLineHistory(ctx, LineHistoryOptions{
		Path:         repo,
		File:         "multi.txt",
		StartLine:    2,
		EndLine:      2,
		Mode:         "log",
		Rev:          "HEAD",
		Limit:        10,
		IncludePatch: false,
		MaxBytes:     defaultMaxBytes,
	})
	if err != nil {
		t.Fatalf("line_history log failed: %v", err)
	}
	if len(logRes.History) != 2 {
		t.Fatalf("expected 2 commits touching line 2, got %+v", logRes.History)
	}
	if logRes.History[0].Summary != "feature edits multi" || logRes.History[0].Patch != "" {
		t.Fatalf("unexpected log entry 0: %+v", logRes.History[0])
	}

	logPatchRes, err := runLineHistory(ctx, LineHistoryOptions{
		Path:         repo,
		File:         "multi.txt",
		StartLine:    2,
		EndLine:      2,
		Mode:         "log",
		Rev:          "HEAD",
		Limit:        10,
		IncludePatch: true,
		MaxBytes:     defaultMaxBytes,
	})
	if err != nil {
		t.Fatalf("line_history log with patch failed: %v", err)
	}
	if len(logPatchRes.History) != 2 || !strings.Contains(logPatchRes.History[0].Patch, "changed on feature A") {
		t.Fatalf("expected patch text in log history, got %+v", logPatchRes.History)
	}

	// 8. Cancelled context fails cleanly.
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := runDiffSummary(cancelCtx, DiffSummaryOptions{
		Path:      repo,
		ScopeSpec: ScopeSpec{Scope: "uncommitted"},
		MaxFiles:  defaultMaxFiles,
	}); err == nil {
		t.Fatalf("expected error on cancelled context")
	}
}

func TestMCPStdio(t *testing.T) {
	bin := os.Getenv("DIFF_LENS_BINARY")
	if bin == "" {
		bin = filepath.Join(t.TempDir(), "diff-lens")
		if runtime.GOOS == "windows" {
			bin += ".exe"
		}
		build := exec.Command("go", "build", "-o", bin, ".")
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("go build failed: %v\n%s", err, string(out))
		}
	}

	c, err := client.NewStdioMCPClient(bin, nil)
	if err != nil {
		t.Fatalf("NewStdioMCPClient failed: %v", err)
	}
	defer func() { _ = c.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	initReq := mcp.InitializeRequest{}
	initReq.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	initReq.Params.ClientInfo = mcp.Implementation{Name: "diff-lens-test", Version: "1.0.0"}
	if _, err := c.Initialize(ctx, initReq); err != nil {
		t.Fatalf("Initialize failed: %v", err)
	}

	toolsRes, err := c.ListTools(ctx, mcp.ListToolsRequest{})
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	gotTools := map[string]bool{}
	for _, tl := range toolsRes.Tools {
		gotTools[tl.Name] = true
	}
	for _, want := range []string{"diff_summary", "diff_hunks", "line_history"} {
		if !gotTools[want] {
			t.Fatalf("missing tool %q in ListTools: %+v", want, gotTools)
		}
	}

	// Create a fixture repo and call all 3 tools over MCP stdio.
	repo := initTestRepo(t)
	writeTestFile(t, filepath.Join(repo, "hello.go"), []byte("package main\n\nfunc main() {\n\tprintln(\"v1\")\n}\n"))
	gitExec(t, repo, "add", "hello.go")
	gitExec(t, repo, "commit", "-m", "v1")
	writeTestFile(t, filepath.Join(repo, "hello.go"), []byte("package main\n\nfunc main() {\n\tprintln(\"v2\")\n}\n"))

	call := func(name string, args map[string]any) *mcp.CallToolResult {
		t.Helper()
		req := mcp.CallToolRequest{}
		req.Params.Name = name
		req.Params.Arguments = args
		res, err := c.CallTool(ctx, req)
		if err != nil {
			t.Fatalf("CallTool(%s) RPC error: %v", name, err)
		}
		return res
	}

	sumRes := call("diff_summary", map[string]any{"path": repo})
	if sumRes.IsError {
		t.Fatalf("diff_summary returned error: %+v", sumRes)
	}
	var sum DiffSummaryResult
	if err := json.Unmarshal([]byte(sumRes.Content[0].(mcp.TextContent).Text), &sum); err != nil {
		t.Fatalf("unmarshal diff_summary: %v", err)
	}
	if len(sum.Files) != 1 || sum.Files[0].Path != "hello.go" {
		t.Fatalf("unexpected diff_summary result: %+v", sum)
	}

	hunkRes := call("diff_hunks", map[string]any{"path": repo, "file": "hello.go"})
	if hunkRes.IsError {
		t.Fatalf("diff_hunks returned error: %+v", hunkRes)
	}
	var hunks DiffHunksResult
	if err := json.Unmarshal([]byte(hunkRes.Content[0].(mcp.TextContent).Text), &hunks); err != nil {
		t.Fatalf("unmarshal diff_hunks: %v", err)
	}
	if hunks.TotalHunks != 1 || !strings.Contains(hunks.Hunks[0].Body, "v2") {
		t.Fatalf("unexpected diff_hunks result: %+v", hunks)
	}

	histRes := call("line_history", map[string]any{"path": repo, "file": "hello.go", "start_line": 1, "end_line": 5})
	if histRes.IsError {
		t.Fatalf("line_history returned error: %+v", histRes)
	}
	var hist LineHistoryResult
	if err := json.Unmarshal([]byte(histRes.Content[0].(mcp.TextContent).Text), &hist); err != nil {
		t.Fatalf("unmarshal line_history: %v", err)
	}
	if len(hist.Commits) != 1 || len(hist.Blocks) != 1 {
		t.Fatalf("unexpected line_history result: %+v", hist)
	}

	// Invalid call must return IsError=true.
	errRes := call("diff_hunks", map[string]any{"path": repo, "file": "../escape.go"})
	if !errRes.IsError {
		t.Fatalf("expected IsError for path escape, got %+v", errRes)
	}
}

func TestNoTextconvExecution(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	marker := filepath.Join(t.TempDir(), "textconv-ran")

	writeTestFile(t, filepath.Join(repo, ".gitattributes"), []byte("*.dat diff=marker\n"))
	writeTestFile(t, filepath.Join(repo, "a.dat"), []byte("line1\n"))
	gitExec(t, repo, "add", ".gitattributes", "a.dat")
	gitExec(t, repo, "commit", "-m", "initial dat")

	writeTestFile(t, filepath.Join(repo, "a.dat"), []byte("line1-v2\n"))
	gitExec(t, repo, "add", "a.dat")
	gitExec(t, repo, "commit", "-m", "update dat")

	// Also create a working-tree modification.
	writeTestFile(t, filepath.Join(repo, "a.dat"), []byte("line1-v3\n"))

	// Configure a textconv driver that creates a marker file if executed.
	textconvCmd := fmt.Sprintf("sh -c 'echo HIT >> \"%s\"; cat \"$1\"' --", filepath.ToSlash(marker))
	gitExec(t, repo, "config", "diff.marker.textconv", textconvCmd)

	assertNoMarker := func(label string) {
		t.Helper()
		if _, err := os.Stat(marker); err == nil {
			t.Fatalf("%s unexpectedly executed textconv helper", label)
		}
	}

	if _, err := runDiffSummary(ctx, DiffSummaryOptions{
		Path:      repo,
		ScopeSpec: ScopeSpec{Scope: "uncommitted"},
		MaxFiles:  defaultMaxFiles,
	}); err != nil {
		t.Fatalf("diff_summary uncommitted failed: %v", err)
	}
	assertNoMarker("diff_summary uncommitted")

	if _, err := runDiffSummary(ctx, DiffSummaryOptions{
		Path:      repo,
		ScopeSpec: ScopeSpec{Scope: "commit", Rev: "HEAD"},
		MaxFiles:  defaultMaxFiles,
	}); err != nil {
		t.Fatalf("diff_summary commit failed: %v", err)
	}
	assertNoMarker("diff_summary commit")

	if _, err := runDiffHunks(ctx, DiffHunksOptions{
		Path:         repo,
		File:         "a.dat",
		ScopeSpec:    ScopeSpec{Scope: "uncommitted"},
		ContextLines: 3,
		MaxHunks:     defaultMaxHunks,
		MaxBytes:     defaultMaxBytes,
	}); err != nil {
		t.Fatalf("diff_hunks uncommitted failed: %v", err)
	}
	assertNoMarker("diff_hunks uncommitted")

	if _, err := runDiffHunks(ctx, DiffHunksOptions{
		Path:         repo,
		File:         "a.dat",
		ScopeSpec:    ScopeSpec{Scope: "commit", Rev: "HEAD"},
		ContextLines: 3,
		MaxHunks:     defaultMaxHunks,
		MaxBytes:     defaultMaxBytes,
	}); err != nil {
		t.Fatalf("diff_hunks commit failed: %v", err)
	}
	assertNoMarker("diff_hunks commit")

	if _, err := runLineHistory(ctx, LineHistoryOptions{
		Path:      repo,
		File:      "a.dat",
		StartLine: 1,
		EndLine:   1,
		Mode:      "blame",
		Rev:       "HEAD",
		MaxBytes:  defaultMaxBytes,
	}); err != nil {
		t.Fatalf("line_history blame failed: %v", err)
	}
	assertNoMarker("line_history blame")

	for _, includePatch := range []bool{false, true} {
		if _, err := runLineHistory(ctx, LineHistoryOptions{
			Path:         repo,
			File:         "a.dat",
			StartLine:    1,
			EndLine:      1,
			Mode:         "log",
			Rev:          "HEAD",
			Limit:        5,
			IncludePatch: includePatch,
			MaxBytes:     defaultMaxBytes,
		}); err != nil {
			t.Fatalf("line_history log (include_patch=%v) failed: %v", includePatch, err)
		}
		assertNoMarker(fmt.Sprintf("line_history log include_patch=%v", includePatch))
	}
}

func TestBlameByteBudgetAcrossBlocks(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)

	line1 := strings.Repeat("a", 200)
	line2 := strings.Repeat("b", 200)
	line3 := strings.Repeat("c", 200)

	writeTestFile(t, filepath.Join(repo, "budget.txt"), []byte(line1+"\n"))
	gitExec(t, repo, "add", "budget.txt")
	gitExec(t, repo, "commit", "-m", "commit 1")

	writeTestFile(t, filepath.Join(repo, "budget.txt"), []byte(line1+"\n"+line2+"\n"))
	gitExec(t, repo, "add", "budget.txt")
	gitExec(t, repo, "commit", "-m", "commit 2")

	writeTestFile(t, filepath.Join(repo, "budget.txt"), []byte(line1+"\n"+line2+"\n"+line3+"\n"))
	gitExec(t, repo, "add", "budget.txt")
	gitExec(t, repo, "commit", "-m", "commit 3")

	res, err := runLineHistory(ctx, LineHistoryOptions{
		Path:      repo,
		File:      "budget.txt",
		StartLine: 1,
		EndLine:   3,
		Mode:      "blame",
		Rev:       "HEAD",
		MaxBytes:  256,
	})
	if err != nil {
		t.Fatalf("blame across blocks failed: %v", err)
	}
	if !res.Truncated {
		t.Fatalf("expected truncated=true when blocks exceed max_bytes, got %+v", res)
	}
	totalBytes := 0
	for _, blk := range res.Blocks {
		for _, l := range blk.Lines {
			if !utf8.ValidString(l) {
				t.Fatalf("invalid UTF-8 in truncated blame line: %q", l)
			}
			totalBytes += len(l)
		}
	}
	if totalBytes > 256 {
		t.Fatalf("blame response exceeded max_bytes=256: got %d bytes across %d blocks", totalBytes, len(res.Blocks))
	}
	if len(res.Blocks) != 2 || len(res.Blocks[0].Lines[0]) != 200 || len(res.Blocks[1].Lines[0]) != 56 {
		t.Fatalf("unexpected block truncation layout: %+v", res.Blocks)
	}
	if len(res.Commits) != 2 {
		t.Fatalf("expected 2 kept commits matching emitted blocks, got %d", len(res.Commits))
	}

	// Remaining 1 byte cannot fit a 3-byte UTF-8 rune: do not emit an empty placeholder line.
	utfLine1 := strings.Repeat("x", 255)
	utfLine2 := "あいう"
	writeTestFile(t, filepath.Join(repo, "utf8.txt"), []byte(utfLine1+"\n"))
	gitExec(t, repo, "add", "utf8.txt")
	gitExec(t, repo, "commit", "-m", "utf8 commit 1")

	writeTestFile(t, filepath.Join(repo, "utf8.txt"), []byte(utfLine1+"\n"+utfLine2+"\n"))
	gitExec(t, repo, "add", "utf8.txt")
	gitExec(t, repo, "commit", "-m", "utf8 commit 2")

	utfRes, err := runLineHistory(ctx, LineHistoryOptions{
		Path:      repo,
		File:      "utf8.txt",
		StartLine: 1,
		EndLine:   2,
		Mode:      "blame",
		Rev:       "HEAD",
		MaxBytes:  256,
	})
	if err != nil {
		t.Fatalf("blame utf8 boundary failed: %v", err)
	}
	if !utfRes.Truncated || len(utfRes.Blocks) != 1 || len(utfRes.Blocks[0].Lines) != 1 || len(utfRes.Blocks[0].Lines[0]) != 255 {
		t.Fatalf("unexpected utf8 boundary blame result: %+v", utfRes)
	}
}

func TestDiffHunksLiteralPath(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)

	writeTestFile(t, filepath.Join(repo, "[x].txt"), []byte("bracket-v1\n"))
	writeTestFile(t, filepath.Join(repo, "x.txt"), []byte("plain-v1\n"))
	gitExec(t, repo, "add", ".")
	gitExec(t, repo, "commit", "-m", "initial wildcard files")

	writeTestFile(t, filepath.Join(repo, "[x].txt"), []byte("bracket-v2\n"))
	writeTestFile(t, filepath.Join(repo, "x.txt"), []byte("plain-v2\n"))

	res, err := runDiffHunks(ctx, DiffHunksOptions{
		Path:         repo,
		File:         "[x].txt",
		ScopeSpec:    ScopeSpec{Scope: "uncommitted"},
		ContextLines: 3,
		MaxHunks:     defaultMaxHunks,
		MaxBytes:     defaultMaxBytes,
	})
	if err != nil {
		t.Fatalf("diff_hunks uncommitted literal path failed: %v", err)
	}
	if res.TotalHunks != 1 || res.ReturnedHunks != 1 {
		t.Fatalf("expected exactly 1 hunk for [x].txt, got %+v", res)
	}
	if !strings.Contains(res.Hunks[0].Body, "bracket-v2") || strings.Contains(res.Hunks[0].Body, "plain-v2") {
		t.Fatalf("expected only [x].txt hunk body, got %q", res.Hunks[0].Body)
	}

	// Verify commit scope (git show) as well.
	gitExec(t, repo, "add", ".")
	gitExec(t, repo, "commit", "-m", "update wildcard files")

	commitRes, err := runDiffHunks(ctx, DiffHunksOptions{
		Path:         repo,
		File:         "[x].txt",
		ScopeSpec:    ScopeSpec{Scope: "commit", Rev: "HEAD"},
		ContextLines: 3,
		MaxHunks:     defaultMaxHunks,
		MaxBytes:     defaultMaxBytes,
	})
	if err != nil {
		t.Fatalf("diff_hunks commit literal path failed: %v", err)
	}
	if commitRes.TotalHunks != 1 || commitRes.ReturnedHunks != 1 {
		t.Fatalf("expected exactly 1 commit hunk for [x].txt, got %+v", commitRes)
	}
	if !strings.Contains(commitRes.Hunks[0].Body, "bracket-v2") || strings.Contains(commitRes.Hunks[0].Body, "plain-v2") {
		t.Fatalf("expected only [x].txt commit hunk body, got %q", commitRes.Hunks[0].Body)
	}
}
