package cli

import (
	"errors"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/git-pkgs/brief/detect"
	"github.com/git-pkgs/brief/remote"
)

const (
	exitError = 1
	exitUsage = 2
)

// flagError marks a flag parsing failure so Run can exit with exitUsage.
type flagError struct{ err error }

func (e *flagError) Error() string { return e.err.Error() }
func (e *flagError) Unwrap() error { return e.err }

// Run executes the CLI and returns its exit code. Commands that fail after
// flag parsing report the error and exit themselves.
func Run(args []string) int {
	root := Root()
	root.SetArgs(prepareArgs(root, args))
	if err := root.Execute(); err != nil {
		var fe *flagError
		if errors.As(err, &fe) {
			return exitUsage
		}
		return exitError
	}
	return 0
}

// Root returns the full command tree.
func Root() *cobra.Command {
	root := newScanCmd()
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return &flagError{err: err}
	})
	root.AddCommand(
		newDiffCmd(),
		newInspectCmd(),
		newMissingCmd(),
		newThreatModelCmd(),
		newSinksCmd(),
		newEnrichCmd(),
		newOutlineCmd(),
		newListCmd(),
		newSchemaCmd(),
	)
	return root
}

// prepareArgs applies the two rules cobra does not have: only the first
// argument can name a subcommand, and long flags may be written with a
// single dash.
func prepareArgs(root *cobra.Command, args []string) []string {
	if len(args) > 0 {
		switch args[0] {
		case "help", "completion":
			return args
		case cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd:
			return completionArgs(root, args)
		}
	}
	out, sub := normalizeForCommand(root, args)
	if !sub {
		detachSubcommands(root)
	}
	return out
}

// normalizeForCommand normalizes args against the subcommand named by
// args[0], or against root when there is none.
func normalizeForCommand(root *cobra.Command, args []string) (out []string, sub bool) {
	if len(args) > 0 {
		for _, c := range root.Commands() {
			if c.Name() == args[0] {
				return append([]string{args[0]}, normalizeArgs(c, args[1:])...), true
			}
		}
	}
	return normalizeArgs(root, args), false
}

// completionArgs normalizes the words already typed in a shell completion
// request and leaves the word being completed as it is.
func completionArgs(root *cobra.Command, args []string) []string {
	last := len(args) - 1
	if last < 1 {
		return args
	}
	// cobra adds these two when it executes, so root does not list them yet.
	if last > 1 && (args[1] == "help" || args[1] == "completion") {
		return args
	}
	typed, sub := normalizeForCommand(root, args[1:last])
	if len(typed) > 0 && !sub {
		detachSubcommands(root)
	}
	return append(append([]string{args[0]}, typed...), args[last])
}

// detachSubcommands stops cobra treating a later argument such as the
// "list" in `brief --json list` as a subcommand. They are put back if help
// or usage is printed, so both still list every command.
func detachSubcommands(root *cobra.Command) {
	subs := root.Commands()
	root.RemoveCommand(subs...)
	// Execute would otherwise add the completion command back.
	root.CompletionOptions.DisableDefaultCmd = true
	restore := func() {
		root.AddCommand(subs...)
		root.CompletionOptions.DisableDefaultCmd = false
		root.InitDefaultHelpCmd()
		root.InitDefaultCompletionCmd()
		root.SetHelpFunc(nil)
		root.SetUsageFunc(nil)
	}
	root.SetHelpFunc(func(c *cobra.Command, a []string) {
		restore()
		c.HelpFunc()(c, a)
	})
	root.SetUsageFunc(func(c *cobra.Command) error {
		restore()
		return c.UsageFunc()(c)
	})
}

// normalizeArgs rewrites -name to --name. The value following a non-boolean
// flag is copied through untouched, so `-depth -1` keeps its negative
// number. Unknown names are rewritten too, because pflag would otherwise
// read -hh as shorthands and skip anything starting with -test.
func normalizeArgs(cmd *cobra.Command, args []string) []string {
	cmd.InitDefaultHelpFlag()
	flags := cmd.Flags()

	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return append(out, args[i:]...)
		}
		name, hasValue := longFlagName(arg)
		if name == "" {
			out = append(out, arg)
			continue
		}
		// The flag package accepted --h for help.
		if arg == "--h" {
			arg, name = "--help", "help"
		}
		if !strings.HasPrefix(arg, "--") {
			arg = "-" + arg
		}
		out = append(out, arg)
		f := flags.Lookup(name)
		if f != nil && !hasValue && f.NoOptDefVal == "" && i+1 < len(args) {
			i++
			out = append(out, args[i])
		}
	}
	return out
}

// longFlagName returns the flag name in -name, --name, -name=v or --name=v,
// and whether a value is attached. It returns "" for anything else,
// including single-letter shorthands.
func longFlagName(arg string) (name string, hasValue bool) {
	rest, ok := strings.CutPrefix(arg, "-")
	if !ok {
		return "", false
	}
	rest, doubleDash := strings.CutPrefix(rest, "-")
	name, _, hasValue = strings.Cut(rest, "=")
	if !doubleDash && len(name) == 1 {
		return "", false
	}
	return name, hasValue
}

// formatFlags are the output format flags shared by most commands.
type formatFlags struct {
	json, human, markdown bool
}

func (f *formatFlags) register(fs *pflag.FlagSet) {
	fs.BoolVar(&f.json, "json", false, "Force JSON output")
	fs.BoolVar(&f.human, "human", false, "Force human-readable output")
	fs.BoolVar(&f.markdown, "markdown", false, "Force markdown output")
}

func (f *formatFlags) format() outputFormat {
	switch {
	case f.markdown:
		return formatMarkdown
	case f.json || (!f.human && !isTTY()):
		return formatJSON
	default:
		return formatHuman
	}
}

// engineFlags bound the filesystem scan.
type engineFlags struct {
	scanDepth, scanLimit int
	lineCountTimeout     time.Duration
	includeSubmodules    bool
}

func (e *engineFlags) register(fs *pflag.FlagSet) {
	fs.IntVar(&e.scanDepth, "scan-depth", detect.DefaultScanDepth, "Max directory depth for recursive detection (0 = unlimited)")
	fs.IntVar(&e.scanLimit, "scan-limit", detect.DefaultScanLimit, "Max filesystem entries to scan (0 = unlimited)")
	fs.DurationVar(&e.lineCountTimeout, "line-count-timeout", detect.DefaultLineCountTimeout, "Max time for line counting (0 = unlimited)")
	fs.BoolVar(&e.includeSubmodules, "include-submodules", false, "Include initialized Git submodule contents")
}

func (e *engineFlags) apply(engine *detect.Engine) {
	engine.ScanDepth = e.scanDepth
	engine.ScanLimit = e.scanLimit
	engine.LineCountTimeout = e.lineCountTimeout
	engine.IncludeSubmodules = e.includeSubmodules
}

func registerSkip(fs *pflag.FlagSet, skip *string) {
	fs.StringVar(skip, "skip", "", "Additional directories to skip, comma-separated")
}

// remoteFlags control how a git URL or registry package is fetched.
type remoteFlags struct {
	keep       bool
	depth      int
	dir, cache string
}

func (r *remoteFlags) register(fs *pflag.FlagSet) {
	fs.BoolVar(&r.keep, "keep", false, "Keep downloaded remote source")
	fs.IntVar(&r.depth, "depth", -1, "Git clone depth (0 = full clone, default shallow)")
	fs.StringVar(&r.dir, "dir", "", "Directory to clone remote source into")
	fs.StringVar(&r.cache, "cache", "", "Persistent shallow cache for HTTPS remotes (incompatible with --depth 0 and --dir)")
}

func (r *remoteFlags) options() remote.Options {
	return remote.Options{Keep: r.keep, Depth: r.depth, Dir: r.dir, Cache: r.cache}
}

// pathArg returns the path argument, defaulting to the current directory.
func pathArg(args []string) string {
	if len(args) > 0 {
		return args[0]
	}
	return "."
}
