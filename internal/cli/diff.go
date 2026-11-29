package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/git-pkgs/brief"
	"github.com/git-pkgs/brief/detect"
	"github.com/git-pkgs/brief/kb"
	"github.com/git-pkgs/brief/report"
)

// diffOptions holds the flags of the diff subcommand.
type diffOptions struct {
	format   formatFlags
	engine   engineFlags
	category string
	verbose  bool
}

func newDiffCmd() *cobra.Command {
	var opts diffOptions
	cmd := &cobra.Command{
		Use:   "diff [ref1] [ref2]",
		Short: "Detect only what changed between refs",
		Long: `diff runs the same detection as the default command, then filters the report
to the tools, languages and configuration relevant to the changed files.

With no refs it compares the default branch to the working tree, including
uncommitted changes. One ref compares that ref to the working tree, and two
refs compare one to the other.`,
		Run: func(_ *cobra.Command, args []string) {
			diff(&opts, args)
		},
	}
	fs := cmd.Flags()
	opts.format.register(fs)
	opts.engine.register(fs)
	fs.BoolVar(&opts.verbose, "verbose", false, "Include breadcrumb/reference information")
	fs.StringVar(&opts.category, "category", "", "Only report on specific category")
	return cmd
}

func diff(opts *diffOptions, args []string) {
	// Determine the project root (git toplevel).
	root, err := gitToplevel()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error: not a git repository\n")
		os.Exit(1)
	}

	// Determine diff refs.
	// No args: diff from default branch to working tree (including uncommitted).
	// One arg: diff from that ref to working tree.
	// Two args: diff between two refs.
	var ref1, ref2 string
	var diffRef string
	includeUncommitted := false

	switch len(args) {
	case 0:
		// Default: compare against the default branch + uncommitted changes.
		ref1 = detectDefaultBranch(root)
		includeUncommitted = true
		diffRef = ref1 + "..HEAD (+ uncommitted)"
	case 1:
		ref1 = args[0]
		includeUncommitted = true
		diffRef = ref1 + " (+ uncommitted)"
	case 2: //nolint:mnd // two refs
		ref1 = args[0]
		ref2 = args[1]
		diffRef = ref1 + ".." + ref2
	default:
		_, _ = fmt.Fprintf(os.Stderr, "usage: brief diff [ref1] [ref2]\n")
		os.Exit(1)
	}

	changedFiles, err := gitChangedFiles(context.Background(), root, ref1, ref2, includeUncommitted)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	if len(changedFiles) == 0 {
		_, _ = fmt.Fprintf(os.Stderr, "no changed files\n")
		os.Exit(0)
	}

	knowledgeBase, err := kb.Load(brief.KnowledgeFS)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error loading knowledge base: %v\n", err)
		os.Exit(1)
	}

	// Run detection and git log concurrently.
	var commits []string
	done := make(chan struct{})
	go func() {
		commits = gitCommitLog(root, ref1, ref2)
		close(done)
	}()

	engine := detect.New(knowledgeBase, root)
	opts.engine.apply(engine)
	r, err := engine.Run()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	<-done
	r.DiffRef = diffRef
	r.DiffCommits = commits
	r.ChangedFiles = changedFiles

	filterFiles := engine.ExpandSubmoduleChanges(changedFiles)
	r = detect.FilterByChangedFiles(r, knowledgeBase, filterFiles)

	if opts.category != "" {
		r = filterCategory(r, opts.category)
	}

	switch opts.format.format() {
	case formatMarkdown:
		report.Markdown(os.Stdout, r, opts.verbose)
	case formatJSON:
		if err := report.JSON(os.Stdout, r); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "error writing JSON: %v\n", err)
			os.Exit(1)
		}
	default:
		report.Human(os.Stdout, r, opts.verbose)
	}
}

// gitToplevel returns the root of the git repository.
func gitToplevel() (string, error) {
	cmd := exec.Command("git", "rev-parse", "--show-toplevel")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// detectDefaultBranch tries to find the default branch name (main or master).
func detectDefaultBranch(root string) string {
	cmd := exec.Command("git", "rev-parse", "--abbrev-ref", "origin/HEAD")
	cmd.Dir = root
	if out, err := cmd.Output(); err == nil {
		ref := strings.TrimSpace(string(out))
		if after, ok := strings.CutPrefix(ref, "origin/"); ok && after != "" {
			return after
		}
	}

	// Fall back to checking if main or master exists.
	for _, branch := range []string{"main", "master"} {
		cmd := exec.Command("git", "rev-parse", "--verify", branch)
		cmd.Dir = root
		if err := cmd.Run(); err == nil {
			return branch
		}
	}

	return "main"
}

// gitChangedFiles returns the list of files that differ between refs.
// If includeUncommitted is true, also includes staged and unstaged changes.
func gitChangedFiles(ctx context.Context, root, ref1, ref2 string, includeUncommitted bool) ([]string, error) {
	seen := make(map[string]bool)
	var files []string

	addFiles := func(output []byte) {
		for entry := range bytes.SplitSeq(output, []byte{0}) {
			if len(entry) == 0 {
				continue
			}
			file := string(entry)
			if !seen[file] {
				seen[file] = true
				files = append(files, file)
			}
		}
	}

	if ref2 != "" {
		out, err := gitDiffNames(ctx, root, ref1, ref2)
		if err != nil {
			return nil, fmt.Errorf("git diff %s %s: %w", ref1, ref2, err)
		}
		addFiles(out)
	} else {
		out, err := gitDiffNames(ctx, root, ref1, "HEAD")
		if err != nil {
			return nil, fmt.Errorf("git diff %s: %w", ref1, err)
		}
		addFiles(out)

		if includeUncommitted {
			for _, out := range gitUncommittedNames(ctx, root) {
				addFiles(out)
			}
		}
	}

	// Make paths relative to root.
	for i, f := range files {
		if filepath.IsAbs(f) {
			if rel, err := filepath.Rel(root, f); err == nil {
				files[i] = rel
			}
		}
	}

	return files, nil
}

// gitDiffNames lists the files changed between the merge base of from and
// to, and to. It falls back to a direct comparison if that fails.
func gitDiffNames(ctx context.Context, root, from, to string) ([]byte, error) {
	out, err := gitOutput(ctx, root, "diff", "--name-only", "-z", from+"..."+to)
	if err == nil {
		return out, nil
	}
	return gitOutput(ctx, root, "diff", "--name-only", "-z", from, to)
}

// gitUncommittedNames lists staged, unstaged and untracked files.
func gitUncommittedNames(ctx context.Context, root string) [][]byte {
	var outputs [][]byte
	add := func(out []byte, err error) {
		if err == nil {
			outputs = append(outputs, out)
		}
	}
	add(gitOutput(ctx, root, "diff", "--name-only", "-z", "--cached"))
	add(gitOutput(ctx, root, "diff", "--name-only", "-z"))
	add(gitOutput(ctx, root, "ls-files", "--others", "--exclude-standard", "-z"))
	return outputs
}

func gitOutput(ctx context.Context, root string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = root
	return cmd.Output()
}

// gitCommitLog returns oneline commit summaries between two refs.
func gitCommitLog(root, ref1, ref2 string) []string {
	var args []string
	if ref2 != "" {
		args = []string{"log", "--oneline", ref1 + ".." + ref2}
	} else {
		args = []string{"log", "--oneline", ref1 + "..HEAD"}
	}

	cmd := exec.Command("git", args...)
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return nil
	}

	var commits []string
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		if line != "" {
			commits = append(commits, line)
		}
	}
	return commits
}
