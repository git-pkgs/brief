package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"

	"github.com/git-pkgs/brief/remote"
	"github.com/git-pkgs/outline"
	"github.com/spf13/cobra"
)

// outlineOptions holds the flags of the outline subcommand.
type outlineOptions struct {
	remote      remoteFlags
	xml, full   bool
	ignore      string
	maxFileSize int64
	maxFiles    int
}

func newOutlineCmd() *cobra.Command {
	var opts outlineOptions
	cmd := &cobra.Command{
		Use:   "outline [path | url]",
		Short: "Pack a source tree into one document for an LLM",
		Long: `outline packs the source tree into a single markdown document: a directory
tree followed by each file's content, with function and method bodies
stripped so only signatures, types, comments and imports remain.`,
		Run: func(_ *cobra.Command, args []string) {
			runOutlineCmd(&opts, pathArg(args))
		},
	}
	fs := cmd.Flags()
	opts.remote.register(fs)
	fs.BoolVar(&opts.xml, "xml", false, "Output XML instead of markdown")
	fs.BoolVar(&opts.full, "full", false, "Include full file contents (no body stripping)")
	fs.StringVar(&opts.ignore, "ignore", "", "Additional ignore patterns, comma-separated")
	fs.Int64Var(&opts.maxFileSize, "max-file-size", 0, "Skip files larger than this many bytes (default 1MB)")
	fs.IntVar(&opts.maxFiles, "max-files", 0, "Stop after this many files (default 10000)")
	return cmd
}

func runOutlineCmd(opts *outlineOptions, path string) {
	// Re-enable GC: outline parses every source file via tree-sitter, which
	// allocates substantial arena memory per file. Without GC the pooled
	// arenas accumulate unboundedly across thousands of files.
	const defaultGCPercent = 100
	debug.SetGCPercent(defaultGCPercent)

	src, err := remote.Resolve(context.Background(), path, opts.remote.options())
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	packOpts := outline.Options{
		Compress:    !opts.full,
		MaxFileSize: opts.maxFileSize,
		MaxFiles:    opts.maxFiles,
	}
	if opts.ignore != "" {
		packOpts.Ignore = strings.Split(opts.ignore, ",")
	}

	code := runOutline(src.Dir, packOpts, opts.xml, os.Stdout)
	src.Cleanup()
	os.Exit(code)
}

func runOutline(dir string, opts outline.Options, xmlOut bool, output io.Writer) int {
	r, err := outline.Pack(dir, opts)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	if xmlOut {
		err = r.XML(output)
	} else {
		err = r.Markdown(output)
	}
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error writing output: %v\n", err)
		return 1
	}
	return 0
}
