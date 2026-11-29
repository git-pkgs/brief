package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/git-pkgs/brief"
	"github.com/git-pkgs/brief/detect"
	"github.com/git-pkgs/brief/kb"
	"github.com/git-pkgs/brief/remote"
	"github.com/git-pkgs/brief/report"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

const schemaTypeKey = "type"

// scanOptions holds the flags of the default scan command.
type scanOptions struct {
	format   formatFlags
	engine   engineFlags
	remote   remoteFlags
	category string
	skip     string
	verbose  bool
	tracked  bool
	notebook bool
	version  bool
}

func newScanCmd() *cobra.Command {
	var opts scanOptions
	cmd := &cobra.Command{
		Use:   "brief [path | url]",
		Short: "Detect a project's toolchain, configuration and conventions",
		Long: `brief detects a software project's toolchain, configuration and conventions,
then prints a structured report: JSON when piped, human-readable on a terminal.

It works on local paths, git URLs and registry packages such as npm:express.
A binary or package archive is routed to inspect.`,
		Args: cobra.ArbitraryArgs,
		// Without this cobra turns off filename completion for a command
		// that has subcommands, and the argument is usually a path.
		ValidArgsFunction: func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
			return nil, cobra.ShellCompDirectiveDefault
		},
		Run: func(_ *cobra.Command, args []string) {
			scan(&opts, pathArg(args))
		},
	}

	fs := cmd.Flags()
	opts.format.register(fs)
	opts.engine.register(fs)
	opts.remote.register(fs)
	registerSkip(fs, &opts.skip)
	fs.BoolVar(&opts.verbose, "verbose", false, "Include breadcrumb/reference information")
	fs.StringVar(&opts.category, "category", "", "Only report on specific category")
	fs.BoolVar(&opts.tracked, "tracked", false, "Only consider files tracked by git")
	fs.BoolVar(&opts.notebook, "notebooks", false, "Include bounded Jupyter code-cell statistics in JSON output")
	fs.BoolVar(&opts.version, "version", false, "Print version and exit")
	return cmd
}

func scan(opts *scanOptions, path string) {
	if opts.version {
		_, _ = fmt.Println("brief", brief.Version)
		os.Exit(0)
	}

	// A regular-file argument that sniffs as a native object or archive is
	// routed to inspect so `brief foo.whl` and `brief foo.so` work without
	// the subcommand. Only the output format flags carry over.
	if shouldAutoInspect(path) {
		inspect(&opts.format, path)
		return
	}

	src, err := remote.Resolve(context.Background(), path, opts.remote.options())
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	code := runScan(
		src.Dir, opts.engine.scanDepth, opts.engine.scanLimit, opts.engine.lineCountTimeout, opts.skip, opts.category,
		opts.tracked, opts.engine.includeSubmodules, opts.format.json, opts.format.human, opts.format.markdown, opts.verbose, opts.notebook,
	)
	src.Cleanup()
	os.Exit(code)
}

func runScan(
	dir string,
	scanDepth, scanLimit int,
	lineCountTimeout time.Duration,
	skip, category string,
	tracked, includeSubmodules, jsonFlag, humanFlag, markdownFlag, verbose, notebooks bool,
) int {
	knowledgeBase, err := kb.Load(brief.KnowledgeFS)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error loading knowledge base: %v\n", err)
		return 1
	}

	engine := detect.New(knowledgeBase, dir)
	engine.ScanDepth = scanDepth
	engine.ScanLimit = scanLimit
	engine.LineCountTimeout = lineCountTimeout
	engine.TrackedOnly = tracked
	engine.NotebookStats = notebooks
	engine.IncludeSubmodules = includeSubmodules
	if skip != "" {
		engine.SkipDirs = strings.Split(skip, ",")
	}
	r, err := engine.Run()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	if category != "" {
		r = filterCategory(r, category)
	}

	switch {
	case markdownFlag:
		report.Markdown(os.Stdout, r, verbose)
	case jsonFlag || (!humanFlag && !isTTY()):
		if err := report.JSON(os.Stdout, r); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "error writing JSON: %v\n", err)
			return 1
		}
	default:
		report.Human(os.Stdout, r, verbose)
	}
	return 0
}

func newListCmd() *cobra.Command {
	var readme bool
	cmd := &cobra.Command{
		Use:   "list <tools|ecosystems>",
		Short: "List the tools or ecosystems in the knowledge base",
		Run: func(_ *cobra.Command, args []string) {
			list(args, readme)
		},
	}
	cmd.Flags().BoolVar(&readme, "readme", false, "Output markdown for README")
	return cmd
}

func list(args []string, readme bool) {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(os.Stderr, "usage: brief list <tools|ecosystems>")
		os.Exit(1)
	}

	knowledgeBase, err := kb.Load(brief.KnowledgeFS)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error loading knowledge base: %v\n", err)
		os.Exit(1)
	}

	switch args[0] {
	case "tools":
		if readme {
			listToolsReadme(knowledgeBase)
		} else {
			listTools(knowledgeBase)
		}
	case "ecosystems":
		listEcosystems(knowledgeBase)
	default:
		_, _ = fmt.Fprintf(os.Stderr, "unknown list type: %s\nusage: brief list <tools|ecosystems>\n", args[0])
		os.Exit(1)
	}
}

func listTools(knowledgeBase *kb.KnowledgeBase) {
	type toolEntry struct {
		Name        string `json:"name"`
		Category    string `json:"category"`
		Description string `json:"description,omitempty"`
	}

	var tools []toolEntry
	for _, t := range knowledgeBase.Tools {
		tools = append(tools, toolEntry{
			Name:        t.Tool.Name,
			Category:    t.Tool.Category,
			Description: t.Tool.Description,
		})
	}
	sort.Slice(tools, func(i, j int) bool {
		if tools[i].Category != tools[j].Category {
			return tools[i].Category < tools[j].Category
		}
		return tools[i].Name < tools[j].Name
	})

	if isTTY() {
		currentCat := ""
		for _, t := range tools {
			if t.Category != currentCat {
				if currentCat != "" {
					fmt.Println()
				}
				currentCat = t.Category
				_, _ = fmt.Printf("%s:\n", currentCat)
			}
			_, _ = fmt.Printf("  %-25s %s\n", t.Name, t.Description)
		}
	} else {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(tools); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "error writing JSON: %v\n", err)
			os.Exit(1)
		}
	}
}

func listToolsReadme(knowledgeBase *kb.KnowledgeBase) {
	writeToolsReadme(os.Stdout, knowledgeBase)
}

func writeToolsReadme(out io.Writer, knowledgeBase *kb.KnowledgeBase) {
	// Group tools by category, deduplicating names.
	seen := make(map[string]map[string]bool)
	byCategory := make(map[string][]string)
	for _, t := range knowledgeBase.Tools {
		if t.Tool.Name == "" {
			continue
		}
		cat := t.Tool.Category
		if seen[cat] == nil {
			seen[cat] = make(map[string]bool)
		}
		if seen[cat][t.Tool.Name] {
			continue
		}
		seen[cat][t.Tool.Name] = true
		byCategory[cat] = append(byCategory[cat], t.Tool.Name)
	}
	for _, names := range byCategory {
		sort.Strings(names)
	}

	languages := byCategory["language"]

	_, _ = fmt.Fprint(out, "## What it detects\n\n")
	_, _ = fmt.Fprint(out, "Language ecosystems and development tools across multiple categories.\n\n")

	// Languages
	if len(languages) > 0 {
		_, _ = fmt.Fprintf(out, "**Languages:** %s.\n\n", strings.Join(languages, ", "))
	}

	// Package managers
	if pms := byCategory["package_manager"]; len(pms) > 0 {
		_, _ = fmt.Fprintf(out, "**Package Managers:** %s.\n\n", strings.Join(pms, ", "))
	}

	// Tool categories in display order.
	for _, cat := range report.CategoryOrder {
		names := byCategory[cat]
		if len(names) == 0 {
			continue
		}
		label := report.CategoryLabels[cat]
		if label == "" {
			label = cat
		}
		_, _ = fmt.Fprintf(out, "**%s:** %s.\n\n", label, strings.Join(names, ", "))
	}

	_, _ = fmt.Fprint(out, "Run `brief list tools` for the full list.\n")
}

func listEcosystems(knowledgeBase *kb.KnowledgeBase) {
	type ecoEntry struct {
		Name  string `json:"name"`
		Tools int    `json:"tools"`
	}

	ecos := knowledgeBase.AllEcosystems()
	sort.Strings(ecos)

	var entries []ecoEntry
	for _, e := range ecos {
		entries = append(entries, ecoEntry{
			Name:  e,
			Tools: len(knowledgeBase.ToolsForEcosystem(e)),
		})
	}

	if isTTY() {
		for _, e := range entries {
			_, _ = fmt.Printf("%-15s %d tools\n", e.Name, e.Tools)
		}
	} else {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(entries); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "error writing JSON: %v\n", err)
			os.Exit(1)
		}
	}
}

func newSchemaCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "schema",
		Short: "Print the JSON schema of the report",
		Run: func(*cobra.Command, []string) {
			schema()
		},
	}
}

func schema() {
	defs := make(map[string]any)
	root := schemaForType(reflect.TypeFor[brief.Report](), defs)
	root["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	root["title"] = "brief report"
	root["description"] = "Output of brief project detection"
	if len(defs) > 0 {
		root["$defs"] = defs
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(root); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error writing schema: %v\n", err)
		os.Exit(1)
	}
}

// schemaForType generates a JSON Schema object for a Go type using reflection.
// Named struct types are emitted as $ref pointers into the $defs map.
func schemaForType(t reflect.Type, defs map[string]any) map[string]any {
	// Unwrap pointers.
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	// Skip special types that don't appear in JSON output.
	if t == reflect.TypeFor[time.Duration]() {
		return map[string]any{schemaTypeKey: "string"}
	}

	switch t.Kind() {
	case reflect.String:
		return map[string]any{schemaTypeKey: "string"}
	case reflect.Bool:
		return map[string]any{schemaTypeKey: "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return map[string]any{schemaTypeKey: "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{schemaTypeKey: "number"}
	case reflect.Slice:
		return map[string]any{
			schemaTypeKey: "array",
			"items":       schemaForType(t.Elem(), defs),
		}
	case reflect.Map:
		return map[string]any{
			schemaTypeKey:          "object",
			"additionalProperties": schemaForType(t.Elem(), defs),
		}
	case reflect.Struct:
		return schemaForStruct(t, defs)
	default:
		return map[string]any{}
	}
}

func schemaForStruct(t reflect.Type, defs map[string]any) map[string]any {
	// For the root type (Report), inline it. For other named types, use $ref.
	if t != reflect.TypeFor[brief.Report]() && t.Name() != "" {
		name := schemaDefName(t)
		if _, exists := defs[name]; !exists {
			// Insert placeholder to break cycles, then fill it in.
			defs[name] = map[string]any{}
			defs[name] = buildStructSchema(t, defs)
		}
		return map[string]any{"$ref": "#/$defs/" + name}
	}
	return buildStructSchema(t, defs)
}

func buildStructSchema(t reflect.Type, defs map[string]any) map[string]any {
	props := make(map[string]any)
	for f := range t.Fields() {
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if name == "" {
			name = f.Name
		}
		props[name] = schemaForType(f.Type, defs)
	}
	return map[string]any{
		schemaTypeKey: "object",
		"properties":  props,
	}
}

// schemaDefName returns a lowercase name for use in $defs.
func schemaDefName(t reflect.Type) string {
	return strings.ToLower(t.Name())
}

func filterCategory(r *brief.Report, category string) *brief.Report {
	filtered := *r
	filtered.Languages = nil
	filtered.PackageManagers = nil
	filtered.Scripts = nil
	filtered.Tools = make(map[string][]brief.Detection)

	switch category {
	case "language":
		filtered.Languages = r.Languages
	case "package_manager":
		filtered.PackageManagers = r.PackageManagers
	case "scripts":
		filtered.Scripts = r.Scripts
	default:
		if tools, ok := r.Tools[category]; ok {
			filtered.Tools[category] = tools
		}
	}

	return &filtered
}

func isTTY() bool {
	return term.IsTerminal(int(os.Stdout.Fd()))
}
