package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	defaultTimeoutSeconds = 30
	maxTimeoutSeconds     = 120
	maxGitStdoutBytes     = 8 * 1024 * 1024 // 8 MiB safety cap for raw git output
	maxGitStderrBytes     = 64 * 1024       // 64 KiB cap for stderr
)

// boundedBuffer captures up to limit bytes while draining further writes so
// child processes never block on a full pipe.
type boundedBuffer struct {
	buf       bytes.Buffer
	limit     int
	total     int
	truncated bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.total += len(p)
	remaining := b.limit - b.buf.Len()
	if remaining > 0 {
		if len(p) <= remaining {
			_, _ = b.buf.Write(p)
		} else {
			_, _ = b.buf.Write(p[:remaining])
			b.truncated = true
		}
	} else if len(p) > 0 {
		b.truncated = true
	}
	return len(p), nil
}

func (b *boundedBuffer) String() string {
	return b.buf.String()
}

func (b *boundedBuffer) Bytes() []byte {
	return b.buf.Bytes()
}

type gitOutput struct {
	stdout          []byte
	stderr          string
	stdoutTruncated bool
	stdoutTotal     int
}

// runGit executes a read-only git command with locked-down environment and
// bounded output capture.
func runGit(ctx context.Context, dir string, args ...string) (gitOutput, error) {
	cmdArgs := make([]string, 0, len(args)+4)
	if dir != "" {
		cmdArgs = append(cmdArgs, "-C", dir)
	}
	// Keep non-ASCII paths unquoted so parsers receive raw UTF-8 paths.
	cmdArgs = append(cmdArgs, "-c", "core.quotepath=false")
	cmdArgs = append(cmdArgs, args...)

	cmd := exec.CommandContext(ctx, "git", cmdArgs...)
	cmd.Stdin = nil
	cmd.Env = append(os.Environ(),
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_TERMINAL_PROMPT=0",
		"LC_ALL=C",
	)

	stdout := &boundedBuffer{limit: maxGitStdoutBytes}
	stderr := &boundedBuffer{limit: maxGitStderrBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	err := cmd.Run()
	out := gitOutput{
		stdout:          stdout.Bytes(),
		stderr:          strings.TrimSpace(stderr.String()),
		stdoutTruncated: stdout.truncated,
		stdoutTotal:     stdout.total,
	}
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return out, fmt.Errorf("git command timed out")
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			return out, fmt.Errorf("git command cancelled")
		}
		var execErr *exec.Error
		if errors.As(err, &execErr) {
			return out, fmt.Errorf("failed to execute git: %w", err)
		}
		if out.stderr != "" {
			return out, fmt.Errorf("git failed: %s", out.stderr)
		}
		return out, fmt.Errorf("git failed: %w", err)
	}
	return out, nil
}

func withTimeout(ctx context.Context, timeoutSec int) (context.Context, context.CancelFunc) {
	if timeoutSec <= 0 {
		timeoutSec = defaultTimeoutSeconds
	}
	return context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
}

// resolveRepoRoot returns the canonical top-level directory of the git
// repository containing startPath.
func resolveRepoRoot(ctx context.Context, startPath string) (string, error) {
	if startPath == "" {
		startPath = "."
	}
	if strings.ContainsAny(startPath, "\x00\r\n") {
		return "", fmt.Errorf("path must not contain NUL or newline characters")
	}
	abs, err := filepath.Abs(startPath)
	if err != nil {
		return "", fmt.Errorf("invalid path %q: %w", startPath, err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("cannot access path %q: %w", startPath, err)
	}
	dir := abs
	if !info.IsDir() {
		dir = filepath.Dir(abs)
	}
	out, err := runGit(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("not a git repository (%s): %w", startPath, err)
	}
	root := strings.TrimSpace(string(out.stdout))
	if root == "" {
		return "", fmt.Errorf("could not determine git repository root for %q", startPath)
	}
	return filepath.Clean(root), nil
}

func hasHEAD(ctx context.Context, repoRoot string) bool {
	_, err := runGit(ctx, repoRoot, "rev-parse", "--verify", "--quiet", "HEAD")
	return err == nil
}

// validateRev checks that a git revision argument cannot be interpreted as a
// CLI option or contain unsafe control characters.
func validateRev(name, rev string) error {
	if strings.TrimSpace(rev) == "" {
		return fmt.Errorf("%s must be a nonempty string", name)
	}
	if strings.HasPrefix(rev, "-") {
		return fmt.Errorf("%s must not start with '-': %q", name, rev)
	}
	for _, r := range rev {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%s must not contain control characters", name)
		}
	}
	return nil
}

// normalizeRepoPath validates that rawPath stays within repoRoot and returns a
// forward-slash path relative to repoRoot suitable for git pathspecs.
func normalizeRepoPath(repoRoot, rawPath string) (string, error) {
	if strings.TrimSpace(rawPath) == "" {
		return "", fmt.Errorf("file path must be a nonempty string")
	}
	if strings.ContainsAny(rawPath, "\x00\r\n") {
		return "", fmt.Errorf("file path must not contain NUL or newline characters")
	}
	// Reject git pathspec magic prefixes like ":(exclude)...".
	if strings.HasPrefix(rawPath, ":") {
		return "", fmt.Errorf("file path must not start with ':': %q", rawPath)
	}

	canonicalRoot := repoRoot
	if evalRoot, err := filepath.EvalSymlinks(repoRoot); err == nil {
		canonicalRoot = evalRoot
	}

	var rel string
	if filepath.IsAbs(rawPath) {
		cleanRaw := filepath.Clean(rawPath)
		if evalTarget, err := filepath.EvalSymlinks(cleanRaw); err == nil {
			// Target exists: resolve symlinks so symlink escapes are caught.
			var relErr error
			rel, relErr = filepath.Rel(canonicalRoot, evalTarget)
			if relErr != nil {
				return "", fmt.Errorf("path %q is outside repository root", rawPath)
			}
		} else {
			// Target does not exist on disk (e.g. deleted file in historical commit).
			// Try both raw repoRoot and canonicalRoot (macOS /var vs /private/var).
			rel1, err1 := filepath.Rel(canonicalRoot, cleanRaw)
			if err1 == nil && rel1 != ".." && !strings.HasPrefix(rel1, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel1) {
				rel = rel1
			} else {
				rel2, err2 := filepath.Rel(repoRoot, cleanRaw)
				if err2 != nil {
					return "", fmt.Errorf("path %q is outside repository root", rawPath)
				}
				rel = rel2
			}
		}
	} else {
		rel = filepath.Clean(rawPath)
	}

	if rel == "." || rel == "" {
		return ".", nil
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("path %q escapes repository root", rawPath)
	}

	// If the path currently exists in the working tree, ensure symlinks do not
	// point outside the repository root.
	joined := filepath.Join(repoRoot, rel)
	if _, err := os.Lstat(joined); err == nil {
		if evalJoined, err := filepath.EvalSymlinks(joined); err == nil {
			checkedRel, err := filepath.Rel(canonicalRoot, evalJoined)
			if err != nil || checkedRel == ".." || strings.HasPrefix(checkedRel, ".."+string(filepath.Separator)) {
				return "", fmt.Errorf("path %q resolves outside repository root", rawPath)
			}
		}
	}

	slash := filepath.ToSlash(rel)
	if strings.HasPrefix(slash, ":") {
		return "", fmt.Errorf("file path must not start with ':': %q", rawPath)
	}
	return slash, nil
}

// ScopeSpec describes what diff range to inspect.
type ScopeSpec struct {
	Scope    string `json:"scope"`
	Base     string `json:"base,omitempty"`
	Head     string `json:"head,omitempty"`
	Rev      string `json:"rev,omitempty"`
	ThreeDot bool   `json:"three_dot"`
}

func validateScopeSpec(s ScopeSpec) error {
	switch s.Scope {
	case "uncommitted", "staged", "unstaged":
		return nil
	case "range":
		if err := validateRev("base", s.Base); err != nil {
			return err
		}
		if strings.Contains(s.Base, "..") {
			return fmt.Errorf("base must be a single revision, not a range: %q", s.Base)
		}
		if s.Head != "" {
			if err := validateRev("head", s.Head); err != nil {
				return err
			}
			if strings.Contains(s.Head, "..") {
				return fmt.Errorf("head must be a single revision, not a range: %q", s.Head)
			}
		}
		return nil
	case "commit":
		return validateRev("rev", s.Rev)
	default:
		return fmt.Errorf("invalid scope %q (expected: uncommitted | staged | unstaged | range | commit)", s.Scope)
	}
}

// buildDiffBaseArgs returns the git subcommand and range arguments for summary
// or hunk inspection, plus a human-readable resolved range label.
func buildDiffBaseArgs(ctx context.Context, repoRoot string, s ScopeSpec) (subcmd []string, resolvedRange string, isCommit bool, err error) {
	switch s.Scope {
	case "uncommitted":
		if hasHEAD(ctx, repoRoot) {
			return []string{"diff", "HEAD"}, "HEAD..WORKTREE", false, nil
		}
		return []string{"diff", "--cached"}, "EMPTY..INDEX (unborn HEAD)", false, nil
	case "staged":
		return []string{"diff", "--cached"}, "HEAD..INDEX", false, nil
	case "unstaged":
		return []string{"diff"}, "INDEX..WORKTREE", false, nil
	case "range":
		head := s.Head
		if head == "" {
			head = "HEAD"
		}
		sep := "..."
		if !s.ThreeDot {
			sep = ".."
		}
		expr := s.Base + sep + head
		return []string{"diff", expr}, expr, false, nil
	case "commit":
		// Use --first-parent -m --root so root commits and merge commits both produce meaningful diffs.
		return []string{"show", "--format=", "--root", "--first-parent", "-m", s.Rev}, s.Rev, true, nil
	default:
		return nil, "", false, fmt.Errorf("unsupported scope %q", s.Scope)
	}
}

// truncateUTF8 cuts s to at most maxBytes without splitting a multi-byte UTF-8 rune.
func truncateUTF8(s string, maxBytes int) (string, bool) {
	if maxBytes <= 0 {
		return "", len(s) > 0
	}
	if len(s) <= maxBytes {
		return s, false
	}
	n := maxBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n], true
}
