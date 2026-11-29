package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/git-pkgs/brief"
)

const cliHelperEnv = "BRIEF_CLI_HELPER"

// TestCLIHelper is not a test: runCLI re-executes the test binary with
// cliHelperEnv set so main() parses the arguments after "--".
func TestCLIHelper(t *testing.T) {
	if os.Getenv(cliHelperEnv) == "" {
		return
	}
	for i, arg := range os.Args {
		if arg == "--" {
			os.Args = append([]string{"brief"}, os.Args[i+1:]...)
			main()
			os.Exit(0)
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
	for _, sub := range []string{"", "list", "enrich", "diff", "missing", "threat-model", "sinks", "outline", "inspect"} {
		for _, flag := range []string{"-nope", "--nope"} {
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

// Every flag is accepted with one dash or two, and with a separate or
// attached value.
func TestCLIFlagSpellingsAgree(t *testing.T) {
	root := cliFixture(t)
	archive := writeZip(t, map[string]string{"README.txt": "example package\n"})

	tests := []struct {
		name     string
		spelling [][]string
	}{
		{"version", [][]string{{"-version"}, {"--version"}}},
		{"scan json", [][]string{{"-json", root}, {"--json", root}, {"-json=true", root}}},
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
