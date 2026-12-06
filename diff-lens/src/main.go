package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func checkAllowedKeys(args map[string]any, allowed map[string]struct{}) error {
	for k := range args {
		if _, ok := allowed[k]; !ok {
			return fmt.Errorf("unknown argument %q", k)
		}
	}
	return nil
}

func parseOptionalString(args map[string]any, key, def string) (string, error) {
	v, exists := args[key]
	if !exists {
		return def, nil
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("%s must be a string", key)
	}
	return s, nil
}

func parseRequiredString(args map[string]any, key string) (string, error) {
	v, exists := args[key]
	if !exists {
		return "", fmt.Errorf("%s is required", key)
	}
	s, ok := v.(string)
	if !ok || strings.TrimSpace(s) == "" {
		return "", fmt.Errorf("%s must be a nonempty string", key)
	}
	return s, nil
}

func parseOptionalBool(args map[string]any, key string, def bool) (bool, error) {
	v, exists := args[key]
	if !exists {
		return def, nil
	}
	b, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("%s must be a boolean", key)
	}
	return b, nil
}

func parseOptionalInt(args map[string]any, key string, def, minVal, maxVal int) (int, error) {
	v, exists := args[key]
	if !exists {
		return def, nil
	}
	b, err := json.Marshal(v)
	var n float64
	if err != nil || json.Unmarshal(b, &n) != nil || math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n || n < float64(minVal) || n > float64(maxVal) {
		return 0, fmt.Errorf("%s must be an integer from %d to %d", key, minVal, maxVal)
	}
	return int(n), nil
}

func parseRequiredInt(args map[string]any, key string, minVal, maxVal int) (int, error) {
	if _, exists := args[key]; !exists {
		return 0, fmt.Errorf("%s is required", key)
	}
	return parseOptionalInt(args, key, 0, minVal, maxVal)
}

func parseOptionalStringSlice(args map[string]any, key string) ([]string, error) {
	v, exists := args[key]
	if !exists {
		return nil, nil
	}
	if v == nil {
		return nil, fmt.Errorf("%s must be a string array", key)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("%s must be a string array", key)
	}
	var out []string
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("%s must be a string array", key)
	}
	return out, nil
}

func parseScopeArgs(args map[string]any) (ScopeSpec, error) {
	scope, err := parseOptionalString(args, "scope", "uncommitted")
	if err != nil {
		return ScopeSpec{}, err
	}
	base, err := parseOptionalString(args, "base", "")
	if err != nil {
		return ScopeSpec{}, err
	}
	head, err := parseOptionalString(args, "head", "")
	if err != nil {
		return ScopeSpec{}, err
	}
	rev, err := parseOptionalString(args, "rev", "")
	if err != nil {
		return ScopeSpec{}, err
	}
	threeDot, err := parseOptionalBool(args, "three_dot", true)
	if err != nil {
		return ScopeSpec{}, err
	}
	spec := ScopeSpec{
		Scope:    scope,
		Base:     base,
		Head:     head,
		Rev:      rev,
		ThreeDot: threeDot,
	}
	if err := validateScopeSpec(spec); err != nil {
		return ScopeSpec{}, err
	}
	return spec, nil
}

var summaryAllowedKeys = map[string]struct{}{
	"path": {}, "scope": {}, "base": {}, "head": {}, "rev": {},
	"three_dot": {}, "include_noisy": {}, "paths": {}, "max_files": {}, "timeout_seconds": {},
}

func parseSummaryOptions(args map[string]any) (DiffSummaryOptions, error) {
	if args == nil {
		args = map[string]any{}
	}
	if err := checkAllowedKeys(args, summaryAllowedKeys); err != nil {
		return DiffSummaryOptions{}, err
	}
	p, err := parseOptionalString(args, "path", ".")
	if err != nil {
		return DiffSummaryOptions{}, err
	}
	scope, err := parseScopeArgs(args)
	if err != nil {
		return DiffSummaryOptions{}, err
	}
	includeNoisy, err := parseOptionalBool(args, "include_noisy", false)
	if err != nil {
		return DiffSummaryOptions{}, err
	}
	paths, err := parseOptionalStringSlice(args, "paths")
	if err != nil {
		return DiffSummaryOptions{}, err
	}
	maxFiles, err := parseOptionalInt(args, "max_files", defaultMaxFiles, 1, maxAllowedFiles)
	if err != nil {
		return DiffSummaryOptions{}, err
	}
	timeout, err := parseOptionalInt(args, "timeout_seconds", defaultTimeoutSeconds, 1, maxTimeoutSeconds)
	if err != nil {
		return DiffSummaryOptions{}, err
	}
	return DiffSummaryOptions{
		Path:          p,
		ScopeSpec:     scope,
		IncludeNoisy:  includeNoisy,
		Paths:         paths,
		MaxFiles:      maxFiles,
		TimeoutSecond: timeout,
	}, nil
}

var hunksAllowedKeys = map[string]struct{}{
	"path": {}, "file": {}, "scope": {}, "base": {}, "head": {}, "rev": {},
	"three_dot": {}, "context_lines": {}, "hunk_offset": {}, "max_hunks": {}, "max_bytes": {}, "timeout_seconds": {},
}

func parseHunksOptions(args map[string]any) (DiffHunksOptions, error) {
	if args == nil {
		args = map[string]any{}
	}
	if err := checkAllowedKeys(args, hunksAllowedKeys); err != nil {
		return DiffHunksOptions{}, err
	}
	p, err := parseOptionalString(args, "path", ".")
	if err != nil {
		return DiffHunksOptions{}, err
	}
	file, err := parseRequiredString(args, "file")
	if err != nil {
		return DiffHunksOptions{}, err
	}
	scope, err := parseScopeArgs(args)
	if err != nil {
		return DiffHunksOptions{}, err
	}
	ctxLines, err := parseOptionalInt(args, "context_lines", defaultContextLine, 0, maxContextLine)
	if err != nil {
		return DiffHunksOptions{}, err
	}
	offset, err := parseOptionalInt(args, "hunk_offset", 0, 0, 100000)
	if err != nil {
		return DiffHunksOptions{}, err
	}
	maxHunks, err := parseOptionalInt(args, "max_hunks", defaultMaxHunks, 1, maxAllowedHunks)
	if err != nil {
		return DiffHunksOptions{}, err
	}
	maxBytes, err := parseOptionalInt(args, "max_bytes", defaultMaxBytes, 256, maxAllowedBytes)
	if err != nil {
		return DiffHunksOptions{}, err
	}
	timeout, err := parseOptionalInt(args, "timeout_seconds", defaultTimeoutSeconds, 1, maxTimeoutSeconds)
	if err != nil {
		return DiffHunksOptions{}, err
	}
	return DiffHunksOptions{
		Path:          p,
		File:          file,
		ScopeSpec:     scope,
		ContextLines:  ctxLines,
		HunkOffset:    offset,
		MaxHunks:      maxHunks,
		MaxBytes:      maxBytes,
		TimeoutSecond: timeout,
	}, nil
}

var historyAllowedKeys = map[string]struct{}{
	"path": {}, "file": {}, "start_line": {}, "end_line": {},
	"mode": {}, "rev": {}, "limit": {}, "include_patch": {}, "max_bytes": {}, "timeout_seconds": {},
}

func parseHistoryOptions(args map[string]any) (LineHistoryOptions, error) {
	if args == nil {
		args = map[string]any{}
	}
	if err := checkAllowedKeys(args, historyAllowedKeys); err != nil {
		return LineHistoryOptions{}, err
	}
	p, err := parseOptionalString(args, "path", ".")
	if err != nil {
		return LineHistoryOptions{}, err
	}
	file, err := parseRequiredString(args, "file")
	if err != nil {
		return LineHistoryOptions{}, err
	}
	startLine, err := parseRequiredInt(args, "start_line", 1, 10_000_000)
	if err != nil {
		return LineHistoryOptions{}, err
	}
	endLine, err := parseOptionalInt(args, "end_line", startLine, startLine, 10_000_000)
	if err != nil {
		return LineHistoryOptions{}, err
	}
	if endLine-startLine+1 > maxLineSpan {
		return LineHistoryOptions{}, fmt.Errorf("line range exceeds maximum span of %d lines", maxLineSpan)
	}
	mode, err := parseOptionalString(args, "mode", "blame")
	if err != nil {
		return LineHistoryOptions{}, err
	}
	if mode != "blame" && mode != "log" {
		return LineHistoryOptions{}, fmt.Errorf("invalid mode %q (expected: blame | log)", mode)
	}
	rev, err := parseOptionalString(args, "rev", "HEAD")
	if err != nil {
		return LineHistoryOptions{}, err
	}
	if err := validateRev("rev", rev); err != nil {
		return LineHistoryOptions{}, err
	}
	limit, err := parseOptionalInt(args, "limit", defaultLogLimit, 1, maxLogLimit)
	if err != nil {
		return LineHistoryOptions{}, err
	}
	includePatch, err := parseOptionalBool(args, "include_patch", false)
	if err != nil {
		return LineHistoryOptions{}, err
	}
	maxBytes, err := parseOptionalInt(args, "max_bytes", defaultMaxBytes, 256, maxAllowedBytes)
	if err != nil {
		return LineHistoryOptions{}, err
	}
	timeout, err := parseOptionalInt(args, "timeout_seconds", defaultTimeoutSeconds, 1, maxTimeoutSeconds)
	if err != nil {
		return LineHistoryOptions{}, err
	}
	return LineHistoryOptions{
		Path:          p,
		File:          file,
		StartLine:     startLine,
		EndLine:       endLine,
		Mode:          mode,
		Rev:           rev,
		Limit:         limit,
		IncludePatch:  includePatch,
		MaxBytes:      maxBytes,
		TimeoutSecond: timeout,
	}, nil
}

func jsonResult(v any) *mcp.CallToolResult {
	b, err := json.Marshal(v)
	if err != nil {
		return mcp.NewToolResultError(err.Error())
	}
	return mcp.NewToolResultText(string(b))
}

func newServer() *server.MCPServer {
	s := server.NewMCPServer("diff-lens", "1.0.0")

	s.AddTool(mcp.NewTool("diff_summary",
		mcp.WithDescription("Summarize changed files in a Git repository (read-only), separating noisy files (lockfiles, binaries, generated/minified assets) and listing untracked files."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithString("path", mcp.Description("Directory inside the Git repository. Prefer an absolute path; defaults to current working directory.")),
		mcp.WithString("scope", mcp.Enum("uncommitted", "staged", "unstaged", "range", "commit"), mcp.DefaultString("uncommitted"), mcp.Description("Diff target scope: uncommitted (default), staged, unstaged, range (requires base), or commit (requires rev).")),
		mcp.WithString("base", mcp.Description("Base revision for scope='range' (e.g. 'origin/main').")),
		mcp.WithString("head", mcp.Description("Head revision for scope='range' (defaults to 'HEAD').")),
		mcp.WithString("rev", mcp.Description("Commit revision for scope='commit'.")),
		mcp.WithBoolean("three_dot", mcp.DefaultBool(true), mcp.Description("Use merge-base three-dot diff (base...head) when scope='range'. Default true.")),
		mcp.WithBoolean("include_noisy", mcp.DefaultBool(false), mcp.Description("Include lockfiles, binaries, and generated/minified files in the primary files list instead of separating them into filtered_files.")),
		mcp.WithArray("paths", mcp.Items(map[string]any{"type": "string"}), mcp.Description("Optional repository-relative or absolute paths to restrict the summary.")),
		mcp.WithInteger("max_files", mcp.Min(1), mcp.Max(maxAllowedFiles), mcp.DefaultNumber(defaultMaxFiles), mcp.Description("Maximum number of entries to return per list (default 200).")),
		mcp.WithInteger("timeout_seconds", mcp.Min(1), mcp.Max(maxTimeoutSeconds), mcp.DefaultNumber(defaultTimeoutSeconds), mcp.Description("Timeout in seconds (1-120, default 30).")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		opts, err := parseSummaryOptions(req.GetArguments())
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		res, err := runDiffSummary(ctx, opts)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return jsonResult(res), nil
	})

	s.AddTool(mcp.NewTool("diff_hunks",
		mcp.WithDescription("Return structured diff hunks for a single file (read-only) with pagination and byte caps to prevent context overflow."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithString("path", mcp.Description("Directory inside the Git repository. Prefer an absolute path; defaults to current working directory.")),
		mcp.WithString("file", mcp.Required(), mcp.Description("Repository-relative or absolute path of the file to inspect.")),
		mcp.WithString("scope", mcp.Enum("uncommitted", "staged", "unstaged", "range", "commit"), mcp.DefaultString("uncommitted"), mcp.Description("Diff target scope: uncommitted (default), staged, unstaged, range, or commit.")),
		mcp.WithString("base", mcp.Description("Base revision for scope='range'.")),
		mcp.WithString("head", mcp.Description("Head revision for scope='range' (defaults to 'HEAD').")),
		mcp.WithString("rev", mcp.Description("Commit revision for scope='commit'.")),
		mcp.WithBoolean("three_dot", mcp.DefaultBool(true), mcp.Description("Use merge-base three-dot diff (base...head) when scope='range'. Default true.")),
		mcp.WithInteger("context_lines", mcp.Min(0), mcp.Max(maxContextLine), mcp.DefaultNumber(defaultContextLine), mcp.Description("Number of unchanged context lines around changes (0-20, default 3).")),
		mcp.WithInteger("hunk_offset", mcp.Min(0), mcp.DefaultNumber(0), mcp.Description("0-based hunk index to start from for pagination.")),
		mcp.WithInteger("max_hunks", mcp.Min(1), mcp.Max(maxAllowedHunks), mcp.DefaultNumber(defaultMaxHunks), mcp.Description("Maximum number of hunks to return (default 20).")),
		mcp.WithInteger("max_bytes", mcp.Min(256), mcp.Max(maxAllowedBytes), mcp.DefaultNumber(defaultMaxBytes), mcp.Description("Maximum total bytes of hunk body text to return (256-65536, default 32768).")),
		mcp.WithInteger("timeout_seconds", mcp.Min(1), mcp.Max(maxTimeoutSeconds), mcp.DefaultNumber(defaultTimeoutSeconds), mcp.Description("Timeout in seconds (1-120, default 30).")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		opts, err := parseHunksOptions(req.GetArguments())
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		res, err := runDiffHunks(ctx, opts)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return jsonResult(res), nil
	})

	s.AddTool(mcp.NewTool("line_history",
		mcp.WithDescription("Inspect commit history or blame for a specific line range in a file (read-only)."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithString("path", mcp.Description("Directory inside the Git repository. Prefer an absolute path; defaults to current working directory.")),
		mcp.WithString("file", mcp.Required(), mcp.Description("Repository-relative or absolute path of the file.")),
		mcp.WithInteger("start_line", mcp.Required(), mcp.Min(1), mcp.Description("1-based starting line number.")),
		mcp.WithInteger("end_line", mcp.Min(1), mcp.Description("1-based ending line number (inclusive, defaults to start_line; max span 200 lines).")),
		mcp.WithString("mode", mcp.Enum("blame", "log"), mcp.DefaultString("blame"), mcp.Description("Inspection mode: 'blame' (default, deduplicated git blame) or 'log' (git log -L evolution).")),
		mcp.WithString("rev", mcp.DefaultString("HEAD"), mcp.Description("Base revision to inspect (defaults to 'HEAD').")),
		mcp.WithInteger("limit", mcp.Min(1), mcp.Max(maxLogLimit), mcp.DefaultNumber(defaultLogLimit), mcp.Description("Maximum commits to return in mode='log' (1-50, default 10).")),
		mcp.WithBoolean("include_patch", mcp.DefaultBool(false), mcp.Description("Include line-range patch text in mode='log'. Default false.")),
		mcp.WithInteger("max_bytes", mcp.Min(256), mcp.Max(maxAllowedBytes), mcp.DefaultNumber(defaultMaxBytes), mcp.Description("Maximum total bytes of line/patch content to return (256-65536, default 32768).")),
		mcp.WithInteger("timeout_seconds", mcp.Min(1), mcp.Max(maxTimeoutSeconds), mcp.DefaultNumber(defaultTimeoutSeconds), mcp.Description("Timeout in seconds (1-120, default 30).")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		opts, err := parseHistoryOptions(req.GetArguments())
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		res, err := runLineHistory(ctx, opts)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return jsonResult(res), nil
	})

	return s
}

func main() {
	if err := server.ServeStdio(newServer()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
