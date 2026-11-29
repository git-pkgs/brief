package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/git-pkgs/brief"
)

const cliHelperEnv = "BRIEF_CLI_HELPER"

// TestCLIHelper is not a test: runCLI re-executes the test binary with
// cliHelperEnv set so Run parses the arguments after "--".
func TestCLIHelper(t *testing.T) {
	if os.Getenv(cliHelperEnv) == "" {
		return
	}
	for i, arg := range os.Args {
		if arg == "--" {
			os.Exit(Run(os.Args[i+1:]))
		}
	}
	t.Fatal("missing helper arguments")
}

type cliResult struct {
	stdout string
	stderr string
	exit   int
}

func runCLI(t *testing.T, dir string, args ...string) cliResult {
	t.Helper()
	cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestCLIHelper$", "--"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), cliHelperEnv+"=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	res := cliResult{}
	err := cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case errors.As(err, &exitErr):
		res.exit = exitErr.ExitCode()
	case err != nil:
		t.Fatalf("running brief %v: %v", args, err)
	}
	res.stdout = stdout.String()
	res.stderr = stderr.String()
	return res
}

func cliFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeScanFixture(t, root, "go.mod", "module example.com/fixture\n\ngo 1.22\n")
	writeScanFixture(t, root, "main.go", "package main\n\nfunc main() {}\n")
	// A directory sharing a subcommand's name, for the dispatch cases.
	writeScanFixture(t, root, "list/go.mod", "module example.com/list\n\ngo 1.22\n")
	writeScanFixture(t, root, "completion/go.mod", "module example.com/completion\n\ngo 1.22\n")
	return root
}

// Scan duration as printed by the JSON report and by the human and
// markdown footers.
var scanDuration = regexp.MustCompile(`"duration_ms": [0-9.]+|(?m)^[0-9.]+(µs|ms|s)\b`)

func stableOutput(s string) string {
	return scanDuration.ReplaceAllString(s, "DURATION")
}

func isJSONObject(s string) bool {
	var v map[string]any
	return json.Unmarshal([]byte(s), &v) == nil
}

func isJSONArray(s string) bool {
	var v []any
	return json.Unmarshal([]byte(s), &v) == nil
}

func TestCLIInvocations(t *testing.T) {
	root := cliFixture(t)
	archive := writeZip(t, map[string]string{"README.txt": "example package\n"})

	tests := []struct {
		name     string
		args     []string
		wantExit int
		stdout   func(string) bool
		stderr   string
	}{
		{name: "scan defaults to JSON off a terminal", args: []string{root}, stdout: isJSONObject},
		{name: "scan current directory", args: nil, stdout: isJSONObject},
		{name: "scan markdown", args: []string{"-markdown", root}, stdout: hasPrefix("# brief ")},
		{name: "scan human", args: []string{"-human", root}, stdout: hasPrefix("brief ")},
		{name: "scan category", args: []string{"-category", "language", root}, stdout: isJSONObject},
		{name: "scan negative flag value", args: []string{"-depth", "-1", "-json", root}, stdout: isJSONObject},
		{name: "scan after terminator", args: []string{"-json", "--", root}, stdout: isJSONObject},
		{name: "scan missing path", args: []string{"no-such-dir"}, wantExit: 1, stderr: "path does not exist"},
		{name: "scan archive routes to inspect", args: []string{"-json", archive}, stdout: contains(`"format": "zip"`)},
		{name: "version", args: []string{"-version"}, stdout: equals("brief " + brief.Version + "\n")},
		{name: "help", args: []string{"-h"}},
		{name: "subcommand name after a flag is a path", args: []string{"--json", "list"}, stdout: isJSONObject},
		{name: "completion after a flag is a path", args: []string{"--json", "completion"}, stdout: isJSONObject},

		{name: "list tools", args: []string{"list", "tools"}, stdout: isJSONArray},
		{name: "list ecosystems", args: []string{"list", "ecosystems"}, stdout: isJSONArray},
		{name: "list readme", args: []string{"list", "-readme", "tools"}, stdout: hasPrefix("## What it detects")},
		{name: "list without type", args: []string{"list"}, wantExit: 1, stderr: "usage: brief list <tools|ecosystems>"},
		{name: "list unknown type", args: []string{"list", "bogus"}, wantExit: 1, stderr: "unknown list type: bogus"},
		{name: "schema", args: []string{"schema"}, stdout: isJSONObject},
		{name: "missing", args: []string{"missing", "-json", root}, stdout: isJSONObject},
		{name: "threat-model", args: []string{"threat-model", "-json", root}, stdout: isJSONObject},
		{name: "sinks", args: []string{"sinks", "-json", root}, stdout: isJSONObject},
		{name: "outline", args: []string{"outline", root}, stdout: hasPrefix("## Structure")},
		{name: "outline xml", args: []string{"outline", "-xml", root}, stdout: hasPrefix("<directory_structure>")},
		{name: "inspect", args: []string{"inspect", "-json", archive}, stdout: contains(`"format": "zip"`)},
		{name: "inspect without path", args: []string{"inspect"}, wantExit: 1, stderr: "usage: brief inspect"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := runCLI(t, root, tt.args...)
			if res.exit != tt.wantExit {
				t.Fatalf("exit = %d, want %d\nstderr: %s", res.exit, tt.wantExit, res.stderr)
			}
			if tt.stdout != nil && !tt.stdout(res.stdout) {
				t.Errorf("unexpected stdout:\n%s", res.stdout)
			}
			if !strings.Contains(res.stderr, tt.stderr) {
				t.Errorf("stderr = %q, want it to contain %q", res.stderr, tt.stderr)
			}
		})
	}
}

func TestCLIUnknownFlagExitsTwo(t *testing.T) {
	root := cliFixture(t)
	for _, sub := range []string{"", "list", "enrich", "diff", "missing", "threat-model", "sinks", "outline", "inspect", "schema"} {
		for _, flag := range []string{"-nope", "--nope", "-hh", "-test.typo", "---version"} {
			args := []string{flag}
			if sub != "" {
				args = []string{sub, flag}
			}
			t.Run(strings.Join(args, " "), func(t *testing.T) {
				if res := runCLI(t, root, args...); res.exit != 2 {
					t.Errorf("exit = %d, want 2\nstderr: %s", res.exit, res.stderr)
				}
			})
		}
	}
}

func TestCLIHelp(t *testing.T) {
	root := cliFixture(t)

	tests := []struct {
		name string
		args []string
		want string
	}{
		{"help flag", []string{"--help"}, "threat-model"},
		{"single-dash help flag", []string{"-help"}, "threat-model"},
		{"short help flag", []string{"-h"}, "threat-model"},
		{"double-dash short help flag", []string{"--h"}, "threat-model"},
		{"help flag after a path", []string{root, "--help"}, "threat-model"},
		{"help command", []string{"help"}, "threat-model"},
		{"help for a subcommand", []string{"help", "list"}, "brief list <tools|ecosystems>"},
		{"subcommand help flag", []string{"list", "-help"}, "brief list <tools|ecosystems>"},
		{"completion", []string{"completion", "bash"}, "bash completion"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := runCLI(t, root, tt.args...)
			if res.exit != 0 {
				t.Fatalf("exit = %d, want 0\nstderr: %s", res.exit, res.stderr)
			}
			if !strings.Contains(res.stdout, tt.want) {
				t.Errorf("stdout does not contain %q:\n%s", tt.want, res.stdout)
			}
		})
	}

	t.Run("usage after a bad flag lists subcommands", func(t *testing.T) {
		res := runCLI(t, root, "--nope")
		if !strings.Contains(res.stderr, "threat-model") {
			t.Errorf("stderr does not list subcommands:\n%s", res.stderr)
		}
	})
}

func TestCLIShellCompletion(t *testing.T) {
	root := cliFixture(t)

	tests := []struct {
		name string
		args []string
		want string
	}{
		{"subcommands", []string{""}, "threat-model\t"},
		{"path keeps filename completion", []string{"./li"}, ":0\n"},
		{"flag after a single-dash flag", []string{"-json", "--scan-d"}, "--scan-depth\t"},
		{"subcommand flag after a single-dash flag", []string{"outline", "-xml", "--max-f"}, "--max-files\t"},
		{"flag after a path named like a subcommand", []string{"--json", "list", "--scan-d"}, "--scan-depth\t"},
		{"shells for the completion command", []string{"completion", ""}, "bash\t"},
		{"commands for the help command", []string{"help", ""}, "threat-model\t"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := runCLI(t, root, append([]string{"__complete"}, tt.args...)...)
			if res.exit != 0 {
				t.Fatalf("exit = %d, want 0\nstderr: %s", res.exit, res.stderr)
			}
			if !strings.Contains(res.stdout, tt.want) {
				t.Errorf("stdout does not contain %q:\n%s", tt.want, res.stdout)
			}
		})
	}
}

func TestNormalizeArgs(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"single dash", []string{"-json", "."}, []string{"--json", "."}},
		{"double dash", []string{"--json", "."}, []string{"--json", "."}},
		{"attached value", []string{"-category=test"}, []string{"--category=test"}},
		{"separate value", []string{"-category", "test"}, []string{"--category", "test"}},
		{"negative value", []string{"-depth", "-1"}, []string{"--depth", "-1"}},
		{"value that looks like a flag", []string{"-category", "-json"}, []string{"--category", "-json"}},
		{"after a path", []string{".", "-json"}, []string{".", "--json"}},
		{"after the terminator", []string{"--", "-json"}, []string{"--", "-json"}},
		{"help", []string{"-help"}, []string{"--help"}},
		{"shorthand", []string{"-h"}, []string{"-h"}},
		{"unknown flag", []string{"-nope"}, []string{"--nope"}},
		{"repeated shorthand", []string{"-hh"}, []string{"--hh"}},
		{"go test flag", []string{"-test.typo"}, []string{"--test.typo"}},
		{"double-dash shorthand", []string{"--h"}, []string{"--help"}},
		{"lone dash", []string{"-"}, []string{"-"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := normalizeArgs(newScanCmd(), tt.args)
			if !slices.Equal(got, tt.want) {
				t.Errorf("normalizeArgs(%q) = %q, want %q", tt.args, got, tt.want)
			}
		})
	}
}

// Every flag is accepted with one dash or two, with a separate or attached
// value, and before or after the path.
func TestCLIFlagSpellingsAgree(t *testing.T) {
	root := cliFixture(t)
	archive := writeZip(t, map[string]string{"README.txt": "example package\n"})

	tests := []struct {
		name     string
		spelling [][]string
	}{
		{"version", [][]string{{"-version"}, {"--version"}}},
		{"scan json", [][]string{{"-json", root}, {"--json", root}, {"-json=true", root}, {root, "-json"}, {root, "--json"}}},
		{"scan markdown", [][]string{{"-markdown", root}, {"--markdown", root}}},
		{"scan category", [][]string{
			{"-json", "-category", "language", root},
			{"--json", "--category", "language", root},
			{"-json", "-category=language", root},
			{"--json", "--category=language", root},
		}},
		{"scan limits", [][]string{
			{"-json", "-scan-depth", "1", "-scan-limit", "100", "-line-count-timeout", "1s", root},
			{"--json", "--scan-depth=1", "--scan-limit=100", "--line-count-timeout=1s", root},
		}},
		{"scan skip", [][]string{{"-json", "-skip", "list", root}, {"--json", "--skip=list", root}}},
		{"list readme", [][]string{{"list", "-readme", "tools"}, {"list", "--readme", "tools"}}},
		{"missing", [][]string{{"missing", "-json", root}, {"missing", "--json", root}}},
		{"threat-model", [][]string{{"threat-model", "-markdown", root}, {"threat-model", "--markdown", root}}},
		{"sinks", [][]string{{"sinks", "-json", "-scan-depth", "1", root}, {"sinks", "--json", "--scan-depth=1", root}}},
		{"outline xml", [][]string{{"outline", "-xml", root}, {"outline", "--xml", root}}},
		{"outline limits", [][]string{
			{"outline", "-full", "-ignore", "list/", "-max-files", "5", root},
			{"outline", "--full", "--ignore=list/", "--max-files=5", root},
		}},
		{"inspect", [][]string{{"inspect", "-json", archive}, {"inspect", "--json", archive}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var want string
			for i, args := range tt.spelling {
				res := runCLI(t, root, args...)
				if res.exit != 0 {
					t.Fatalf("brief %v: exit = %d\nstderr: %s", args, res.exit, res.stderr)
				}
				got := stableOutput(res.stdout)
				if got == "" {
					t.Fatalf("brief %v printed nothing", args)
				}
				if i == 0 {
					want = got
					continue
				}
				if got != want {
					t.Errorf("brief %v and brief %v print different output", tt.spelling[0], args)
				}
			}
		})
	}
}

func hasPrefix(prefix string) func(string) bool {
	return func(s string) bool { return strings.HasPrefix(s, prefix) }
}

func contains(substr string) func(string) bool {
	return func(s string) bool { return strings.Contains(s, substr) }
}

func equals(want string) func(string) bool {
	return func(s string) bool { return s == want }
}
