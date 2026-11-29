package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/git-pkgs/brief"
	"github.com/git-pkgs/brief/detect"
	"github.com/git-pkgs/brief/kb"
	"github.com/git-pkgs/brief/report"
)

// outputFormat is the resolved output mode after flag parsing.
type outputFormat int

const (
	formatJSON outputFormat = iota
	formatHuman
	formatMarkdown
)

// detectionOptions holds the flags shared by the subcommands that run
// detection and post-process the report.
type detectionOptions struct {
	format formatFlags
	engine engineFlags
	skip   string
}

// newDetectionCmd builds a subcommand that runs detection on a path and
// hands the engine, report and resolved output format to render.
func newDetectionCmd(use, short string, render func(*detect.Engine, *brief.Report, outputFormat)) *cobra.Command {
	var opts detectionOptions
	cmd := &cobra.Command{
		Use:   use + " [path]",
		Short: short,
		Run: func(_ *cobra.Command, args []string) {
			engine, r := runDetection(&opts, pathArg(args))
			render(engine, r, opts.format.format())
		},
	}
	fs := cmd.Flags()
	opts.format.register(fs)
	opts.engine.register(fs)
	registerSkip(fs, &opts.skip)
	return cmd
}

// runDetection loads the knowledge base and runs the engine on path. It
// exits on error.
func runDetection(opts *detectionOptions, path string) (*detect.Engine, *brief.Report) {
	knowledgeBase, err := kb.Load(brief.KnowledgeFS)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error loading knowledge base: %v\n", err)
		os.Exit(1)
	}

	engine := detect.New(knowledgeBase, path)
	opts.engine.apply(engine)
	if opts.skip != "" {
		engine.SkipDirs = strings.Split(opts.skip, ",")
	}
	r, err := engine.Run()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	return engine, r
}

func writeJSONOrExit(err error) {
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error writing JSON: %v\n", err)
		os.Exit(1)
	}
}

func newThreatModelCmd() *cobra.Command {
	return newDetectionCmd("threat-model", "Show the threat categories implied by the detected stack",
		func(engine *detect.Engine, r *brief.Report, format outputFormat) {
			tr := engine.ThreatModel(r)

			switch format {
			case formatMarkdown:
				report.ThreatMarkdown(os.Stdout, tr)
			case formatJSON:
				writeJSONOrExit(report.ThreatJSON(os.Stdout, tr))
			default:
				report.ThreatHuman(os.Stdout, tr)
			}
		})
}

func newSinksCmd() *cobra.Command {
	return newDetectionCmd("sinks", "List the dangerous functions in the detected tools",
		func(engine *detect.Engine, r *brief.Report, format outputFormat) {
			sr := engine.Sinks(r)

			switch format {
			case formatMarkdown:
				report.SinksMarkdown(os.Stdout, sr)
			case formatJSON:
				writeJSONOrExit(report.SinksJSON(os.Stdout, sr))
			default:
				report.SinksHuman(os.Stdout, sr)
			}
		})
}
