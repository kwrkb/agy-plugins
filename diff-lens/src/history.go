package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	maxLineSpan     = 200
	defaultLogLimit = 10
	maxLogLimit     = 50
	commitRecordSep = "\x1eDIFF_LENS_COMMIT\x1f"
	commitFieldSep  = "\x1f"
)

type LineHistoryOptions struct {
	Path          string `json:"path"`
	File          string `json:"file"`
	StartLine     int    `json:"start_line"`
	EndLine       int    `json:"end_line"`
	Mode          string `json:"mode"`
	Rev           string `json:"rev"`
	Limit         int    `json:"limit"`
	IncludePatch  bool   `json:"include_patch"`
	MaxBytes      int    `json:"max_bytes"`
	TimeoutSecond int    `json:"timeout_seconds"`
}

type BlameCommit struct {
	SHA        string `json:"sha"`
	ShortSHA   string `json:"short_sha"`
	Author     string `json:"author"`
	AuthorTime string `json:"author_time"`
	Summary    string `json:"summary"`
}

type BlameBlock struct {
	Commit    string   `json:"commit"`
	StartLine int      `json:"start_line"`
	EndLine   int      `json:"end_line"`
	Lines     []string `json:"lines"`
}

type LogCommitEntry struct {
	SHA        string `json:"sha"`
	ShortSHA   string `json:"short_sha"`
	Author     string `json:"author"`
	AuthorTime string `json:"author_time"`
	Summary    string `json:"summary"`
	Patch      string `json:"patch,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
}

type LineHistoryResult struct {
	RepoRoot  string                 `json:"repo_root"`
	File      string                 `json:"file"`
	Mode      string                 `json:"mode"`
	Rev       string                 `json:"rev"`
	StartLine int                    `json:"start_line"`
	EndLine   int                    `json:"end_line"`
	Commits   map[string]BlameCommit `json:"commits,omitempty"`
	Blocks    []BlameBlock           `json:"blocks,omitempty"`
	History   []LogCommitEntry       `json:"history,omitempty"`
	Truncated bool                   `json:"truncated,omitempty"`
}

// parseBlamePorcelain parses `git blame --porcelain` output into deduplicated
// commit metadata and contiguous line blocks.
func parseBlamePorcelain(raw string) (map[string]BlameCommit, []BlameBlock) {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	commits := make(map[string]BlameCommit)
	var blocks []BlameBlock

	var curSHA string
	var curFinalLine int
	var author string
	var authorTime int64
	var authorTZ string
	var summary string

	for _, line := range lines {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "\t") {
			if curSHA == "" {
				continue
			}
			if _, exists := commits[curSHA]; !exists {
				short := curSHA
				if len(short) > 12 {
					short = short[:12]
				}
				commits[curSHA] = BlameCommit{
					SHA:        curSHA,
					ShortSHA:   short,
					Author:     author,
					AuthorTime: formatBlameTime(authorTime, authorTZ),
					Summary:    summary,
				}
			}
			content := line[1:]
			if n := len(blocks); n > 0 && blocks[n-1].Commit == curSHA && blocks[n-1].EndLine+1 == curFinalLine {
				blocks[n-1].EndLine = curFinalLine
				blocks[n-1].Lines = append(blocks[n-1].Lines, content)
			} else {
				blocks = append(blocks, BlameBlock{
					Commit:    curSHA,
					StartLine: curFinalLine,
					EndLine:   curFinalLine,
					Lines:     []string{content},
				})
			}
			curSHA = ""
			continue
		}

		if curSHA == "" {
			fields := strings.Fields(line)
			if len(fields) >= 3 && isHexSHA(fields[0]) {
				curSHA = fields[0]
				curFinalLine, _ = strconv.Atoi(fields[2])
				author = ""
				authorTime = 0
				authorTZ = ""
				summary = ""
			}
			continue
		}

		switch {
		case strings.HasPrefix(line, "author "):
			author = strings.TrimPrefix(line, "author ")
		case strings.HasPrefix(line, "author-time "):
			authorTime, _ = strconv.ParseInt(strings.TrimPrefix(line, "author-time "), 10, 64)
		case strings.HasPrefix(line, "author-tz "):
			authorTZ = strings.TrimPrefix(line, "author-tz ")
		case strings.HasPrefix(line, "summary "):
			summary = strings.TrimPrefix(line, "summary ")
		}
	}
	return commits, blocks
}

func isHexSHA(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func formatBlameTime(unixSec int64, tz string) string {
	if unixSec == 0 {
		return ""
	}
	loc := time.UTC
	if len(tz) == 5 && (tz[0] == '+' || tz[0] == '-') {
		h, err1 := strconv.Atoi(tz[1:3])
		m, err2 := strconv.Atoi(tz[3:5])
		if err1 == nil && err2 == nil {
			offset := (h*60 + m) * 60
			if tz[0] == '-' {
				offset = -offset
			}
			loc = time.FixedZone(tz, offset)
		}
	}
	return time.Unix(unixSec, 0).In(loc).Format(time.RFC3339)
}

// parseLineLog parses `git log -L` output emitted with commitRecordSep format.
func parseLineLog(raw string, includePatch bool, maxBytes int) ([]LogCommitEntry, bool) {
	if raw == "" {
		return nil, false
	}
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	parts := strings.Split(normalized, commitRecordSep)
	entries := make([]LogCommitEntry, 0, len(parts))
	usedBytes := 0
	truncated := false

	for _, part := range parts {
		if strings.TrimSpace(part) == "" {
			continue
		}
		fields := strings.SplitN(part, commitFieldSep, 6)
		if len(fields) < 5 {
			continue
		}
		entry := LogCommitEntry{
			SHA:        fields[0],
			ShortSHA:   fields[1],
			Author:     fields[2],
			AuthorTime: fields[3],
			Summary:    strings.TrimRight(fields[4], "\n"),
		}
		if includePatch && len(fields) == 6 {
			patch := strings.TrimSpace(fields[5])
			if patch != "" {
				remaining := maxBytes - usedBytes
				if remaining <= 0 {
					truncated = true
					entry.Truncated = true
				} else if len(patch) > remaining {
					cutPatch, cut := truncateUTF8(patch, remaining)
					entry.Patch = cutPatch
					entry.Truncated = cut
					usedBytes += len(cutPatch)
					truncated = true
				} else {
					entry.Patch = patch
					usedBytes += len(patch)
				}
			}
		}
		entries = append(entries, entry)
	}
	return entries, truncated
}

func runLineHistory(ctx context.Context, opts LineHistoryOptions) (LineHistoryResult, error) {
	ctx, cancel := withTimeout(ctx, opts.TimeoutSecond)
	defer cancel()

	repoRoot, err := resolveRepoRoot(ctx, opts.Path)
	if err != nil {
		return LineHistoryResult{}, err
	}
	normFile, err := normalizeRepoPath(repoRoot, opts.File)
	if err != nil {
		return LineHistoryResult{}, err
	}
	if normFile == "." {
		return LineHistoryResult{}, fmt.Errorf("file must specify a file path, not repository root")
	}

	res := LineHistoryResult{
		RepoRoot:  repoRoot,
		File:      normFile,
		Mode:      opts.Mode,
		Rev:       opts.Rev,
		StartLine: opts.StartLine,
		EndLine:   opts.EndLine,
	}

	switch opts.Mode {
	case "blame":
		args := []string{
			"blame",
			"--no-textconv",
			"--porcelain",
			fmt.Sprintf("-L%d,%d", opts.StartLine, opts.EndLine),
			opts.Rev,
			"--",
			normFile,
		}
		out, err := runGit(ctx, repoRoot, args...)
		if err != nil {
			return LineHistoryResult{}, err
		}
		commits, blocks := parseBlamePorcelain(string(out.stdout))
		// Enforce response byte cap across all blame blocks.
		usedBytes := 0
		cappedBlocks := make([]BlameBlock, 0, len(blocks))
		for _, blk := range blocks {
			var kept []string
			for _, l := range blk.Lines {
				remaining := opts.MaxBytes - usedBytes
				if remaining <= 0 {
					res.Truncated = true
					break
				}
				if len(l) > remaining {
					trimmed, _ := truncateUTF8(l, remaining)
					res.Truncated = true
					if len(trimmed) > 0 {
						usedBytes += len(trimmed)
						kept = append(kept, trimmed)
					}
					break
				}
				usedBytes += len(l)
				kept = append(kept, l)
			}
			if len(kept) > 0 {
				blk.EndLine = blk.StartLine + len(kept) - 1
				blk.Lines = kept
				cappedBlocks = append(cappedBlocks, blk)
			}
			if res.Truncated {
				break
			}
		}
		if out.stdoutTruncated {
			res.Truncated = true
		}
		keptCommits := make(map[string]BlameCommit, len(cappedBlocks))
		for _, blk := range cappedBlocks {
			if c, ok := commits[blk.Commit]; ok {
				keptCommits[blk.Commit] = c
			}
		}
		res.Commits = keptCommits
		res.Blocks = cappedBlocks
		return res, nil

	case "log":
		// git log -L uses ":" to delimit range and file path.
		if strings.Contains(normFile, ":") {
			return LineHistoryResult{}, fmt.Errorf("file path containing ':' is not supported in log mode: %q", normFile)
		}
		format := commitRecordSep + "%H" + commitFieldSep + "%h" + commitFieldSep + "%an" + commitFieldSep + "%aI" + commitFieldSep + "%s" + commitFieldSep
		args := []string{
			"log",
			fmt.Sprintf("-n%d", opts.Limit),
			"--no-color",
			"--no-ext-diff",
			"--no-textconv",
			"--format=" + format,
			fmt.Sprintf("-L%d,%d:%s", opts.StartLine, opts.EndLine, normFile),
		}
		if !opts.IncludePatch {
			args = append(args, "-s")
		}
		args = append(args, opts.Rev)

		out, err := runGit(ctx, repoRoot, args...)
		if err != nil {
			return LineHistoryResult{}, err
		}
		entries, trunc := parseLineLog(string(out.stdout), opts.IncludePatch, opts.MaxBytes)
		res.History = entries
		res.Truncated = trunc || out.stdoutTruncated
		return res, nil

	default:
		return LineHistoryResult{}, fmt.Errorf("invalid mode %q (expected: blame | log)", opts.Mode)
	}
}
