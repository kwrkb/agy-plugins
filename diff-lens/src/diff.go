package main

import (
	"bytes"
	"context"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
)

const (
	defaultMaxFiles    = 200
	maxAllowedFiles    = 2000
	defaultContextLine = 3
	maxContextLine     = 20
	defaultMaxHunks    = 20
	maxAllowedHunks    = 200
	defaultMaxBytes    = 32768
	maxAllowedBytes    = 65536
)

// lockfileNames lists common dependency lockfiles separated from primary diffs by default.
var lockfileNames = map[string]struct{}{
	"go.sum":             {},
	"package-lock.json":  {},
	"yarn.lock":          {},
	"pnpm-lock.yaml":     {},
	"bun.lock":           {},
	"bun.lockb":          {},
	"cargo.lock":         {},
	"poetry.lock":        {},
	"uv.lock":            {},
	"pipfile.lock":       {},
	"gemfile.lock":       {},
	"composer.lock":      {},
	"podfile.lock":       {},
	"package.resolved":   {},
	"flake.lock":         {},
	"mix.lock":           {},
	"pubspec.lock":       {},
	"gradle.lockfile":    {},
	"packages.lock.json": {},
}

// classifyNoise returns a non-empty reason if a file is typically low-signal for
// manual diff review (binary, lockfile, minified asset, or generated code).
func classifyNoise(filePath string, isBinary bool) string {
	if isBinary {
		return "binary"
	}
	base := strings.ToLower(path.Base(filePath))
	if _, ok := lockfileNames[base]; ok {
		return "lockfile"
	}
	if strings.HasSuffix(base, ".min.js") ||
		strings.HasSuffix(base, ".min.css") ||
		strings.HasSuffix(base, ".min.mjs") ||
		strings.HasSuffix(base, ".js.map") ||
		strings.HasSuffix(base, ".css.map") {
		return "minified"
	}
	if strings.HasSuffix(base, ".pb.go") ||
		strings.HasSuffix(base, "_pb2.py") ||
		strings.HasSuffix(base, ".gen.go") ||
		strings.HasSuffix(base, "_gen.go") ||
		strings.HasSuffix(base, ".generated.go") ||
		strings.HasSuffix(base, ".generated.ts") ||
		strings.HasSuffix(base, ".g.dart") ||
		strings.HasSuffix(base, ".freezed.dart") ||
		strings.HasSuffix(base, ".designer.cs") ||
		strings.HasSuffix(base, ".snap") {
		return "generated"
	}
	return ""
}

type DiffSummaryOptions struct {
	Path string `json:"path"`
	ScopeSpec
	IncludeNoisy  bool     `json:"include_noisy"`
	Paths         []string `json:"paths,omitempty"`
	MaxFiles      int      `json:"max_files"`
	TimeoutSecond int      `json:"timeout_seconds"`
}

type FileSummary struct {
	Path      string `json:"path"`
	OldPath   string `json:"old_path,omitempty"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Binary    bool   `json:"binary,omitempty"`
	Noise     string `json:"noise_reason,omitempty"`
}

type FilteredFile struct {
	Path      string `json:"path"`
	OldPath   string `json:"old_path,omitempty"`
	Status    string `json:"status"`
	Reason    string `json:"reason"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

type DiffTotals struct {
	Files         int `json:"files"`
	ShownFiles    int `json:"shown_files"`
	FilteredFiles int `json:"filtered_files"`
	Untracked     int `json:"untracked_files"`
	Additions     int `json:"additions"`
	Deletions     int `json:"deletions"`
}

type DiffSummaryResult struct {
	RepoRoot       string         `json:"repo_root"`
	Scope          string         `json:"scope"`
	ResolvedRange  string         `json:"resolved_range"`
	Totals         DiffTotals     `json:"totals"`
	Files          []FileSummary  `json:"files"`
	FilteredFiles  []FilteredFile `json:"filtered_files,omitempty"`
	UntrackedFiles []string       `json:"untracked_files,omitempty"`
	Truncated      bool           `json:"truncated,omitempty"`
}

type rawNameStatus struct {
	status  string
	path    string
	oldPath string
}

type rawNumstat struct {
	path      string
	oldPath   string
	additions int
	deletions int
	binary    bool
}

// parseNameStatusZ parses `git diff --name-status -z` output.
func parseNameStatusZ(data []byte) []rawNameStatus {
	tokens := splitNullTokens(data)
	var out []rawNameStatus
	for i := 0; i < len(tokens); {
		status := tokens[i]
		i++
		if status == "" {
			continue
		}
		if (strings.HasPrefix(status, "R") || strings.HasPrefix(status, "C")) && i+1 < len(tokens) {
			oldP := tokens[i]
			newP := tokens[i+1]
			i += 2
			out = append(out, rawNameStatus{
				status:  status[:1],
				path:    newP,
				oldPath: oldP,
			})
			continue
		}
		if i < len(tokens) {
			p := tokens[i]
			i++
			out = append(out, rawNameStatus{
				status: status[:1],
				path:   p,
			})
		}
	}
	return out
}

// parseNumstatZ parses `git diff --numstat -z` output.
// Standard entry: "<add>\t<del>\t<path>\0"
// Rename/copy entry: "<add>\t<del>\t\0<old_path>\0<new_path>\0"
func parseNumstatZ(data []byte) []rawNumstat {
	tokens := splitNullTokens(data)
	var out []rawNumstat
	for i := 0; i < len(tokens); {
		tok := tokens[i]
		i++
		if tok == "" {
			continue
		}
		parts := strings.SplitN(tok, "\t", 3)
		if len(parts) < 3 {
			continue
		}
		addStr, delStr, p := parts[0], parts[1], parts[2]
		var entry rawNumstat
		if addStr == "-" && delStr == "-" {
			entry.binary = true
		} else {
			entry.additions, _ = strconv.Atoi(addStr)
			entry.deletions, _ = strconv.Atoi(delStr)
		}
		if p == "" && i+1 < len(tokens) {
			entry.oldPath = tokens[i]
			entry.path = tokens[i+1]
			i += 2
		} else {
			entry.path = p
		}
		out = append(out, entry)
	}
	return out
}

// parseUntrackedZ extracts untracked file paths from `git status --porcelain=v1 -z -uall`.
func parseUntrackedZ(data []byte) []string {
	tokens := splitNullTokens(data)
	var out []string
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if len(tok) < 4 {
			continue
		}
		xy := tok[:2]
		p := tok[3:]
		// In porcelain -z, rename/copy lines are followed by an extra NUL-terminated original path.
		if xy[0] == 'R' || xy[0] == 'C' || xy[1] == 'R' || xy[1] == 'C' {
			i++
			continue
		}
		if xy == "??" {
			out = append(out, p)
		}
	}
	return out
}

func splitNullTokens(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	// Strip a single trailing NUL so we don't produce an empty tail element.
	data = bytes.TrimSuffix(data, []byte{0})
	if len(data) == 0 {
		return nil
	}
	raw := bytes.Split(data, []byte{0})
	out := make([]string, len(raw))
	for i, b := range raw {
		out[i] = string(b)
	}
	return out
}

func runDiffSummary(ctx context.Context, opts DiffSummaryOptions) (DiffSummaryResult, error) {
	ctx, cancel := withTimeout(ctx, opts.TimeoutSecond)
	defer cancel()

	repoRoot, err := resolveRepoRoot(ctx, opts.Path)
	if err != nil {
		return DiffSummaryResult{}, err
	}

	normPaths := make([]string, 0, len(opts.Paths))
	for _, p := range opts.Paths {
		np, err := normalizeRepoPath(repoRoot, p)
		if err != nil {
			return DiffSummaryResult{}, err
		}
		normPaths = append(normPaths, np)
	}

	baseArgs, resolvedRange, _, err := buildDiffBaseArgs(ctx, repoRoot, opts.ScopeSpec)
	if err != nil {
		return DiffSummaryResult{}, err
	}

	// Fetch name-status and numstat with -z for unambiguous parsing.
	nsArgs := append(append([]string{}, baseArgs...), "--name-status", "--no-ext-diff", "--no-textconv", "-M", "-z", "--")
	nsArgs = append(nsArgs, normPaths...)
	nsOut, err := runGit(ctx, repoRoot, nsArgs...)
	if err != nil {
		return DiffSummaryResult{}, err
	}

	numArgs := append(append([]string{}, baseArgs...), "--numstat", "--no-ext-diff", "--no-textconv", "-M", "-z", "--")
	numArgs = append(numArgs, normPaths...)
	numOut, err := runGit(ctx, repoRoot, numArgs...)
	if err != nil {
		return DiffSummaryResult{}, err
	}

	statuses := parseNameStatusZ(nsOut.stdout)
	numstats := parseNumstatZ(numOut.stdout)

	// Merge by path while preserving stable order.
	merged := make(map[string]*FileSummary, len(statuses))
	order := make([]string, 0, len(statuses))
	for _, st := range statuses {
		if _, exists := merged[st.path]; !exists {
			order = append(order, st.path)
			merged[st.path] = &FileSummary{
				Path:    st.path,
				OldPath: st.oldPath,
				Status:  st.status,
			}
		}
	}
	for _, ns := range numstats {
		f, exists := merged[ns.path]
		if !exists {
			order = append(order, ns.path)
			f = &FileSummary{
				Path:    ns.path,
				OldPath: ns.oldPath,
				Status:  "M",
			}
			merged[ns.path] = f
		}
		f.Additions = ns.additions
		f.Deletions = ns.deletions
		f.Binary = ns.binary
		if f.OldPath == "" && ns.oldPath != "" {
			f.OldPath = ns.oldPath
		}
	}
	sort.Strings(order)

	res := DiffSummaryResult{
		RepoRoot:      repoRoot,
		Scope:         opts.Scope,
		ResolvedRange: resolvedRange,
		Files:         []FileSummary{},
	}

	if nsOut.stdoutTruncated || numOut.stdoutTruncated {
		res.Truncated = true
	}

	for _, p := range order {
		f := merged[p]
		noise := classifyNoise(f.Path, f.Binary)
		f.Noise = noise
		res.Totals.Files++
		res.Totals.Additions += f.Additions
		res.Totals.Deletions += f.Deletions

		if noise != "" && !opts.IncludeNoisy {
			res.Totals.FilteredFiles++
			if len(res.FilteredFiles) < opts.MaxFiles {
				res.FilteredFiles = append(res.FilteredFiles, FilteredFile{
					Path:      f.Path,
					OldPath:   f.OldPath,
					Status:    f.Status,
					Reason:    noise,
					Additions: f.Additions,
					Deletions: f.Deletions,
				})
			} else {
				res.Truncated = true
			}
			continue
		}

		if len(res.Files) < opts.MaxFiles {
			res.Files = append(res.Files, *f)
		} else {
			res.Truncated = true
		}
	}
	res.Totals.ShownFiles = len(res.Files)

	// Include untracked files for uncommitted / unstaged scopes so agents don't miss brand-new files.
	if opts.Scope == "uncommitted" || opts.Scope == "unstaged" {
		stArgs := []string{"status", "--porcelain=v1", "-z", "-uall", "--"}
		stArgs = append(stArgs, normPaths...)
		stOut, err := runGit(ctx, repoRoot, stArgs...)
		if err == nil {
			untracked := parseUntrackedZ(stOut.stdout)
			sort.Strings(untracked)
			res.Totals.Untracked = len(untracked)
			if len(untracked) > opts.MaxFiles {
				res.UntrackedFiles = untracked[:opts.MaxFiles]
				res.Truncated = true
			} else if len(untracked) > 0 {
				res.UntrackedFiles = untracked
			}
		}
	}

	return res, nil
}

type DiffHunksOptions struct {
	Path string `json:"path"`
	File string `json:"file"`
	ScopeSpec
	ContextLines  int `json:"context_lines"`
	HunkOffset    int `json:"hunk_offset"`
	MaxHunks      int `json:"max_hunks"`
	MaxBytes      int `json:"max_bytes"`
	TimeoutSecond int `json:"timeout_seconds"`
}

type DiffHunk struct {
	Index     int    `json:"index"`
	OldStart  int    `json:"old_start"`
	OldLines  int    `json:"old_lines"`
	NewStart  int    `json:"new_start"`
	NewLines  int    `json:"new_lines"`
	Header    string `json:"header,omitempty"`
	Body      string `json:"body"`
	Truncated bool   `json:"truncated,omitempty"`
}

type DiffHunksResult struct {
	RepoRoot       string     `json:"repo_root"`
	File           string     `json:"file"`
	Scope          string     `json:"scope"`
	ResolvedRange  string     `json:"resolved_range"`
	Binary         bool       `json:"binary,omitempty"`
	TotalHunks     int        `json:"total_hunks"`
	ReturnedHunks  int        `json:"returned_hunks"`
	NextHunkOffset *int       `json:"next_hunk_offset,omitempty"`
	Truncated      bool       `json:"truncated,omitempty"`
	Hunks          []DiffHunk `json:"hunks"`
}

// parseHunkHeader parses a unified diff hunk header line:
//
//	@@ -oldStart[,oldLines] +newStart[,newLines] @@[ optional section header]
func parseHunkHeader(line string) (oldStart, oldLines, newStart, newLines int, section string, ok bool) {
	if !strings.HasPrefix(line, "@@ ") {
		return 0, 0, 0, 0, "", false
	}
	rest := line[3:]
	endIdx := strings.Index(rest, " @@")
	if endIdx < 0 {
		return 0, 0, 0, 0, "", false
	}
	coords := strings.Fields(rest[:endIdx])
	if len(coords) < 2 {
		return 0, 0, 0, 0, "", false
	}
	var err error
	oldStart, oldLines, err = parseHunkRange(coords[0], '-')
	if err != nil {
		return 0, 0, 0, 0, "", false
	}
	newStart, newLines, err = parseHunkRange(coords[1], '+')
	if err != nil {
		return 0, 0, 0, 0, "", false
	}
	section = strings.TrimSpace(rest[endIdx+3:])
	return oldStart, oldLines, newStart, newLines, section, true
}

func parseHunkRange(token string, prefix byte) (start, count int, err error) {
	if len(token) < 2 || token[0] != prefix {
		return 0, 0, fmt.Errorf("invalid range %q", token)
	}
	body := token[1:]
	if comma := strings.IndexByte(body, ','); comma >= 0 {
		start, err = strconv.Atoi(body[:comma])
		if err != nil {
			return 0, 0, err
		}
		count, err = strconv.Atoi(body[comma+1:])
		if err != nil {
			return 0, 0, err
		}
		return start, count, nil
	}
	start, err = strconv.Atoi(body)
	if err != nil {
		return 0, 0, err
	}
	return start, 1, nil
}

// parseUnifiedDiff splits raw unified diff output for a single file into structured hunks.
func parseUnifiedDiff(raw string) (hunks []DiffHunk, isBinary bool) {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var current *DiffHunk
	var bodyLines []string

	flush := func() {
		if current == nil {
			return
		}
		current.Body = strings.Join(bodyLines, "\n")
		hunks = append(hunks, *current)
		current = nil
		bodyLines = nil
	}

	for _, line := range lines {
		if current == nil {
			if strings.HasPrefix(line, "Binary files ") || line == "GIT binary patch" {
				isBinary = true
			}
		}
		if strings.HasPrefix(line, "@@ ") {
			os, ol, ns, nl, sec, ok := parseHunkHeader(line)
			if ok {
				flush()
				current = &DiffHunk{
					Index:    len(hunks),
					OldStart: os,
					OldLines: ol,
					NewStart: ns,
					NewLines: nl,
					Header:   sec,
				}
				continue
			}
		}
		if current != nil {
			// Stop collecting if another file header starts (e.g., merge commit or copy).
			if strings.HasPrefix(line, "diff --git ") {
				flush()
				continue
			}
			bodyLines = append(bodyLines, line)
		}
	}
	flush()

	// Trim a single trailing empty line produced by final newline split on the last hunk.
	if len(hunks) > 0 {
		last := &hunks[len(hunks)-1]
		last.Body = strings.TrimSuffix(last.Body, "\n")
	}
	return hunks, isBinary
}

func runDiffHunks(ctx context.Context, opts DiffHunksOptions) (DiffHunksResult, error) {
	ctx, cancel := withTimeout(ctx, opts.TimeoutSecond)
	defer cancel()

	repoRoot, err := resolveRepoRoot(ctx, opts.Path)
	if err != nil {
		return DiffHunksResult{}, err
	}
	normFile, err := normalizeRepoPath(repoRoot, opts.File)
	if err != nil {
		return DiffHunksResult{}, err
	}
	if normFile == "." {
		return DiffHunksResult{}, fmt.Errorf("file must specify a file path, not repository root")
	}

	baseArgs, resolvedRange, _, err := buildDiffBaseArgs(ctx, repoRoot, opts.ScopeSpec)
	if err != nil {
		return DiffHunksResult{}, err
	}

	args := append(append([]string{}, baseArgs...),
		fmt.Sprintf("-U%d", opts.ContextLines),
		"--no-color",
		"--no-ext-diff",
		"--no-textconv",
		"-M",
		"--",
		":(literal)"+normFile,
	)
	out, err := runGit(ctx, repoRoot, args...)
	if err != nil {
		return DiffHunksResult{}, err
	}

	allHunks, isBinary := parseUnifiedDiff(string(out.stdout))
	res := DiffHunksResult{
		RepoRoot:      repoRoot,
		File:          normFile,
		Scope:         opts.Scope,
		ResolvedRange: resolvedRange,
		Binary:        isBinary,
		TotalHunks:    len(allHunks),
		Hunks:         []DiffHunk{},
	}
	if out.stdoutTruncated {
		res.Truncated = true
	}
	if isBinary || len(allHunks) == 0 || opts.HunkOffset >= len(allHunks) {
		return res, nil
	}

	usedBytes := 0
	nextIdx := opts.HunkOffset
	for i := opts.HunkOffset; i < len(allHunks) && len(res.Hunks) < opts.MaxHunks; i++ {
		h := allHunks[i]
		if len(res.Hunks) > 0 && usedBytes+len(h.Body) > opts.MaxBytes {
			res.Truncated = true
			break
		}
		if len(h.Body) > opts.MaxBytes {
			trimmed, cut := truncateUTF8(h.Body, opts.MaxBytes)
			h.Body = trimmed
			h.Truncated = cut
			res.Truncated = true
		}
		usedBytes += len(h.Body)
		res.Hunks = append(res.Hunks, h)
		nextIdx = i + 1
	}

	res.ReturnedHunks = len(res.Hunks)
	if nextIdx < len(allHunks) {
		n := nextIdx
		res.NextHunkOffset = &n
		res.Truncated = true
	}
	return res, nil
}
