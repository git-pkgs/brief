package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/git-pkgs/brief"
)

const scanHelperRootEnv = "BRIEF_SCAN_HELPER_ROOT"
const diffHelperEnv = "BRIEF_DIFF_HELPER"
const dependencyLanguageDiffHelperEnv = "BRIEF_DEPENDENCY_LANGUAGE_DIFF_HELPER"
const developmentToolDiffHelperEnv = "BRIEF_DEVELOPMENT_TOOL_DIFF_HELPER"
const nonASCIIManifestDiffHelperEnv = "BRIEF_NON_ASCII_MANIFEST_DIFF_HELPER"
const submoduleHelperRootEnv = "BRIEF_SUBMODULE_HELPER_ROOT"
const submoduleDiffHelperEnv = "BRIEF_SUBMODULE_DIFF_HELPER"
const yamlResourceDiffHelperEnv = "BRIEF_YAML_RESOURCE_DIFF_HELPER"
const changedFilesDiffHelperEnv = "BRIEF_CHANGED_FILES_DIFF_HELPER"
const securityToolsHelperEnv = "BRIEF_SECURITY_TOOLS_HELPER_ROOT"

func TestScanDetectsSecurityActions(t *testing.T) {
	if root := os.Getenv(securityToolsHelperEnv); root != "" {
		Run([]string{"-json", root})
		return
	}

	root := t.TempDir()
	writeScanFixture(t, root, "Cargo.toml", "[package]\nname = \"security-actions\"\nversion = \"0.1.0\"\n")
	writeScanFixture(t, root, ".github/workflows/security.yml", `name: security
on: [push]
jobs:
  scan:
    runs-on: ubuntu-latest
    steps:
      - uses: zizmorcore/zizmor-action@v0
      - uses: anchore/sbom-action/download-syft@v0
      - uses: EmbarkStudios/cargo-deny-action@v2
      - uses: gitleaks/gitleaks-action@v2
      - uses: bridgecrewio/checkov-action@v12
      - uses: GitGuardian/ggshield-action@v1
      - uses: actions/dependency-review-action@v4
      - uses: step-security/harden-runner@v2
      - uses: ossf/scorecard-action@v2
      - uses: github/codeql-action/init@v3
      - uses: anchore/scan-action/download-grype@v6
      - uses: aquasecurity/trivy-action@v0
      - uses: trufflesecurity/trufflehog@main
      - uses: snyk/actions/node@master
`)

	cmd := exec.Command(os.Args[0], "-test.run=^TestScanDetectsSecurityActions$")
	cmd.Env = append(os.Environ(), securityToolsHelperEnv+"="+root, "PATH=")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("scan command failed: %v", err)
	}

	var report brief.Report
	if err := json.Unmarshal(out, &report); err != nil {
		t.Fatalf("parsing scan output: %v\n%s", err, out)
	}
	for _, name := range []string{
		"zizmor",
		"Syft",
		"cargo-deny",
		"Gitleaks",
		"Checkov",
		"ggshield",
		"Dependency Review Action",
		"Harden-Runner",
		"OpenSSF Scorecard",
		"CodeQL",
		"Grype",
		"Trivy",
		"TruffleHog",
		"Snyk",
	} {
		if !reportHasTool(&report, "security", name) {
			t.Errorf("expected %s in security category", name)
		}
	}
}

func TestScanUsesPathRoles(t *testing.T) {
	const helperEnv = "BRIEF_ROLES_HELPER_ROOT"
	if root := os.Getenv(helperEnv); root != "" {
		Run([]string{"-json", root})
		return
	}
	root := t.TempDir()
	writeScanFixture(t, root, "main.go", "package main\nfunc main() {\n\tprintln(1)\n}\n")
	for _, name := range []string{"evals/fixtures/a/app.py", "evals/fixtures/b/app.py", "skills/semgrep/scripts/scan.py"} {
		writeScanFixture(t, root, name, "def run():\n    print('fixture')\n")
	}
	writeScanFixture(t, root, "fixtures/deploy.yaml", "apiVersion: argoproj.io/v1alpha1\nkind: Application\n")
	cmd := exec.Command(os.Args[0], "-test.run=^TestScanUsesPathRoles$")
	cmd.Env = append(os.Environ(), helperEnv+"="+root, "PATH=")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("scan command failed: %v", err)
	}
	var report brief.Report
	if err := json.Unmarshal(out, &report); err != nil {
		t.Fatalf("parsing scan output: %v\n%s", err, out)
	}
	if len(report.Languages) != 1 || report.Languages[0].Name != "Go" {
		t.Errorf("languages = %+v, want only Go", report.Languages)
	}
	if report.Style == nil || report.Style.Indentation != "tabs" {
		t.Errorf("style = %+v, want tabs", report.Style)
	}
	if reportHasTool(&report, "infrastructure", "Argo CD") {
		t.Error("fixture manifest triggered Argo CD")
	}
}

func TestScanReportsTypeScriptDeclarationOnly(t *testing.T) {
	const helperEnv = "BRIEF_TYPESCRIPT_FILES_HELPER_ROOT"
	if root := os.Getenv(helperEnv); root != "" {
		Run([]string{"-json", root})
		return
	}

	tests := []struct {
		name  string
		files []string
		want  string
	}{
		{
			name:  "declarations with JavaScript and nested configuration",
			files: []string{"index.d.ts", "types/tsconfig.json", "dist/ignored.ts", "testdata/ignored.mts"},
			want:  "true",
		},
		{
			name:  "declarations and implementation",
			files: []string{"index.d.ts", "src/index.ts"},
			want:  "false",
		},
		{
			name:  "ES module declarations",
			files: []string{"types/index.d.mts"},
			want:  "true",
		},
		{
			name:  "CommonJS declarations",
			files: []string{"types/index.d.cts"},
			want:  "true",
		},
		{
			name:  "CommonJS implementation",
			files: []string{"types/index.d.cts", "src/index.cts"},
			want:  "false",
		},
		{
			name:  "nested JSX implementation",
			files: []string{"src/view.tsx"},
			want:  "false",
		},
		{
			name:  "configuration only",
			files: []string{"tsconfig.json"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			writeScanFixture(t, root, "index.js", "exports.answer = () => 42;\n")
			for _, file := range tt.files {
				writeScanFixture(t, root, file, "{}\n")
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestScanReportsTypeScriptDeclarationOnly$")
			cmd.Env = append(os.Environ(), helperEnv+"="+root, "PATH=")
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("scan command failed: %v", err)
			}
			var report struct {
				Languages []struct {
					Name             string          `json:"name"`
					DeclarationsOnly json.RawMessage `json:"declarations_only"`
				} `json:"languages"`
			}
			if err := json.Unmarshal(out, &report); err != nil {
				t.Fatalf("parsing scan output: %v\n%s", err, out)
			}
			found := false
			for _, language := range report.Languages {
				got := string(language.DeclarationsOnly)
				if language.Name != "TypeScript" {
					if got != "" {
						t.Errorf("%s has unexpected declarations_only metadata", language.Name)
					}
					continue
				}
				found = true
				if got != tt.want {
					t.Errorf("declarations_only = %q, want %q (empty means omitted)", got, tt.want)
				}
			}
			if !found {
				t.Fatal("TypeScript language missing")
			}
		})
	}
}

func TestScanDefaultsBoundRecursiveDetection(t *testing.T) {
	if root := os.Getenv(scanHelperRootEnv); root != "" {
		Run([]string{"-json", root})
		return
	}

	root := t.TempDir()
	writeScanFixture(t, root, "pyproject.toml", "[project]\nname = \"example\"\nversion = \"1.0.0\"\n")
	writeScanFixture(t, root, "pipelines/example/Snakefile", "rule all:\n")
	deep := filepath.Join(
		"one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "asv.conf.json",
	)
	writeScanFixture(t, root, deep, "{}\n")

	cmd := exec.Command(os.Args[0], "-test.run=^TestScanDefaultsBoundRecursiveDetection$")
	cmd.Env = append(os.Environ(), scanHelperRootEnv+"="+root, "PATH=")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("scan command failed: %v", err)
	}

	var report brief.Report
	if err := json.Unmarshal(out, &report); err != nil {
		t.Fatalf("parsing scan output: %v\n%s", err, out)
	}
	if !reportHasTool(&report, "build", "Snakemake") {
		t.Fatal("expected nested Snakemake project within the default depth")
	}
	if reportHasTool(&report, "test", "ASV") {
		t.Fatal("did not expect ASV beyond the default depth")
	}
	if !report.Stats.ScanTruncated {
		t.Fatal("expected scan output to report the depth truncation")
	}
}

func TestDiffAppliesScanOverrides(t *testing.T) {
	if os.Getenv(diffHelperEnv) != "" {
		Run([]string{"diff", "-scan-limit=-1", "HEAD"})
		return
	}

	dir := t.TempDir()
	writeScanFixture(t, dir, "go.mod", "module example.com/project\n\ngo 1.22\n")
	writeScanFixture(t, dir, "main.go", "package main\n")
	runGitFixture(t, dir, "init", "-q")
	runGitFixture(t, dir, "add", "go.mod", "main.go")
	runGitFixture(t, dir, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-q", "-m", "initial")
	writeScanFixture(t, dir, "main.go", "package main\n\nfunc main() {}\n")

	cmd := exec.Command(os.Args[0], "-test.run=^TestDiffAppliesScanOverrides$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), diffHelperEnv+"=1", "PATH="+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("diff command succeeded with a negative scan limit\n%s", out)
	}
	if !strings.Contains(string(out), "scan limit must not be negative") {
		t.Fatalf("diff command output = %q, want scan limit validation error", out)
	}
}

func TestDiffReportsYAMLResourceWithUppercaseExtension(t *testing.T) {
	if os.Getenv(yamlResourceDiffHelperEnv) != "" {
		Run([]string{"diff", "-json", "HEAD"})
		os.Exit(0)
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	dir := t.TempDir()
	initGitScanFixture(t, dir)
	writeScanFixture(t, dir, "README.md", "# Example\n")
	runGitFixture(t, dir, "add", "README.md")
	runGitFixture(t, dir, "commit", "-q", "-m", "initial")
	writeScanFixture(t, dir, "manifest.YAML", "apiVersion: argoproj.io/v1alpha1\nkind: Application\n")

	cmd := exec.Command(os.Args[0], "-test.run=^TestDiffReportsYAMLResourceWithUppercaseExtension$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), yamlResourceDiffHelperEnv+"=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("diff command failed: %v", err)
	}

	var report brief.Report
	if err := json.Unmarshal(out, &report); err != nil {
		t.Fatalf("parsing diff output: %v\n%s", err, out)
	}
	if !reportHasTool(&report, "infrastructure", "Argo CD") {
		t.Fatalf("tools = %+v, want Argo CD from changed manifest.YAML", report.Tools)
	}
}

func TestDiffChangedFiles(t *testing.T) {
	if args := os.Getenv(changedFilesDiffHelperEnv); args != "" {
		Run(append([]string{"diff"}, strings.Fields(args)...))
		os.Exit(0)
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	dir := t.TempDir()
	initGitScanFixture(t, dir)
	writeScanFixture(t, dir, "README.md", "# Example\n")
	runGitFixture(t, dir, "add", "README.md")
	runGitFixture(t, dir, "commit", "-q", "-m", "initial")
	writeScanFixture(t, dir, "committed.go", "package main\n")
	runGitFixture(t, dir, "add", "committed.go")
	runGitFixture(t, dir, "commit", "-q", "-m", "second")
	// staged.go shows up in both the staged and the unstaged listing.
	writeScanFixture(t, dir, "staged.go", "package main\n")
	runGitFixture(t, dir, "add", "staged.go")
	writeScanFixture(t, dir, "staged.go", "package main\n\nfunc main() {}\n")
	writeScanFixture(t, dir, "README.md", "# Example\n\nChanged.\n")
	writeScanFixture(t, dir, "untracked.go", "package main\n")

	// A commit of the empty tree with no parent, so it shares no merge base
	// with HEAD.
	const emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
	commitTree := exec.Command("git", "commit-tree", emptyTree, "-m", "unrelated")
	commitTree.Dir = dir
	unrelated, err := commitTree.Output()
	if err != nil {
		t.Fatalf("git commit-tree: %v", err)
	}
	runGitFixture(t, dir, "tag", "unrelated", strings.TrimSpace(string(unrelated)))

	tests := []struct {
		args string
		want []string
	}{
		{"-json HEAD~1", []string{"committed.go", "staged.go", "README.md", "untracked.go"}},
		{"-json HEAD~1 HEAD", []string{"committed.go"}},
		{"-json HEAD unrelated", []string{"README.md", "committed.go"}},
	}
	for _, tt := range tests {
		t.Run(tt.args, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestDiffChangedFiles$")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), changedFilesDiffHelperEnv+"="+tt.args)
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("diff command failed: %v", err)
			}
			var report brief.Report
			if err := json.Unmarshal(out, &report); err != nil {
				t.Fatalf("parsing diff output: %v\n%s", err, out)
			}
			if !slices.Equal(report.ChangedFiles, tt.want) {
				t.Errorf("changed files = %q, want %q", report.ChangedFiles, tt.want)
			}
		})
	}
}

func TestDiffExcludesDependencyLanguageForUnrelatedManifest(t *testing.T) {
	if os.Getenv(dependencyLanguageDiffHelperEnv) != "" {
		Run([]string{"diff", "-json", "HEAD"})
		os.Exit(0)
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	dir := t.TempDir()
	initGitScanFixture(t, dir)
	writeScanFixture(t, dir, "package.json", `{"devDependencies":{"typescript":"^5.0.0"}}`)
	writeScanFixture(t, dir, "Cargo.toml", "[package]\nname = \"example\"\nversion = \"0.1.0\"\n")
	runGitFixture(t, dir, "add", "package.json", "Cargo.toml")
	runGitFixture(t, dir, "commit", "-q", "-m", "initial")
	writeScanFixture(t, dir, "Cargo.toml", "[package]\nname = \"example\"\nversion = \"0.2.0\"\n")

	cmd := exec.Command(os.Args[0], "-test.run=^TestDiffExcludesDependencyLanguageForUnrelatedManifest$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), dependencyLanguageDiffHelperEnv+"=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("diff command failed: %v", err)
	}

	var report brief.Report
	if err := json.Unmarshal(out, &report); err != nil {
		t.Fatalf("parsing diff output: %v\n%s", err, out)
	}
	if slices.ContainsFunc(report.Languages, func(language brief.Detection) bool {
		return language.Name == "TypeScript"
	}) {
		t.Fatalf("languages = %+v, did not want TypeScript for Cargo.toml", report.Languages)
	}
}

func TestDiffRetainsDevelopmentToolForChangedYarnLock(t *testing.T) {
	if os.Getenv(developmentToolDiffHelperEnv) != "" {
		Run([]string{"diff", "-json", "HEAD"})
		os.Exit(0)
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	dir := t.TempDir()
	initGitScanFixture(t, dir)
	writeScanFixture(t, dir, "package.json", `{"devDependencies":{"@storybook/react":"^8.0.0"}}`)
	writeScanFixture(t, dir, "yarn.lock", `"@storybook/react@^8.0.0":
  version "8.0.0"
`)
	runGitFixture(t, dir, "add", "package.json", "yarn.lock")
	runGitFixture(t, dir, "commit", "-q", "-m", "initial")
	writeScanFixture(t, dir, "yarn.lock", `"@storybook/react@^8.0.0":
  version "8.0.1"
`)

	cmd := exec.Command(os.Args[0], "-test.run=^TestDiffRetainsDevelopmentToolForChangedYarnLock$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), developmentToolDiffHelperEnv+"=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("diff command failed: %v", err)
	}

	var report brief.Report
	if err := json.Unmarshal(out, &report); err != nil {
		t.Fatalf("parsing diff output: %v\n%s", err, out)
	}
	if !reportHasTool(&report, "docs", "Storybook") {
		t.Fatalf("tools = %+v, want Storybook for changed yarn.lock", report.Tools)
	}
}

func TestDiffRetainsDependencyLanguageForNonASCIIManifest(t *testing.T) {
	if os.Getenv(nonASCIIManifestDiffHelperEnv) != "" {
		Run([]string{"diff", "-json", "HEAD"})
		os.Exit(0)
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	dir := t.TempDir()
	initGitScanFixture(t, dir)
	manifest := "packages/café/package.json"
	writeScanFixture(t, dir, "package.json", `{"workspaces":["packages/*"]}`)
	writeScanFixture(t, dir, manifest, `{"devDependencies":{"typescript":"5.0.0"}}`)
	runGitFixture(t, dir, "add", "package.json", manifest)
	runGitFixture(t, dir, "commit", "-q", "-m", "initial")
	writeScanFixture(t, dir, manifest, `{"devDependencies":{"typescript":"5.1.0"}}`)

	cmd := exec.Command(os.Args[0], "-test.run=^TestDiffRetainsDependencyLanguageForNonASCIIManifest$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), nonASCIIManifestDiffHelperEnv+"=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("diff command failed: %v", err)
	}

	var report brief.Report
	if err := json.Unmarshal(out, &report); err != nil {
		t.Fatalf("parsing diff output: %v\n%s", err, out)
	}
	if !slices.ContainsFunc(report.Languages, func(language brief.Detection) bool {
		return language.Name == "TypeScript"
	}) {
		t.Fatalf("languages = %+v, want TypeScript for %s", report.Languages, manifest)
	}
}

func TestScanIncludeSubmodulesFlag(t *testing.T) {
	if root := os.Getenv(submoduleHelperRootEnv); root != "" {
		Run([]string{"-json", "-include-submodules", root})
		return
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	native := t.TempDir()
	initGitScanFixture(t, native)
	writeScanFixture(t, native, "native.c", "int native(void) { return 0; }\n")
	runGitFixture(t, native, "add", "native.c")
	runGitFixture(t, native, "commit", "-q", "-m", "add native source")

	parent := t.TempDir()
	initGitScanFixture(t, parent)
	writeScanFixture(t, parent, "main.py", "print('example')\n")
	runGitFixture(t, parent, "add", "main.py")
	runGitFixture(t, parent, "commit", "-q", "-m", "add parent source")
	runGitFixture(t, parent, "-c", "protocol.file.allow=always", "submodule", "add", "-q", native, "vendor/native")
	runGitFixture(t, parent, "commit", "-q", "-m", "add submodule")

	cmd := exec.Command(os.Args[0], "-test.run=^TestScanIncludeSubmodulesFlag$")
	cmd.Env = append(os.Environ(), submoduleHelperRootEnv+"="+parent)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("scan command failed: %v", err)
	}

	var report brief.Report
	if err := json.Unmarshal(out, &report); err != nil {
		t.Fatalf("parsing scan output: %v\n%s", err, out)
	}
	if !slices.ContainsFunc(report.Languages, func(language brief.Detection) bool {
		return language.Name == "C"
	}) {
		t.Errorf("languages = %+v, want C from initialized submodule", report.Languages)
	}
}

func TestDiffIncludeSubmodulesFlag(t *testing.T) {
	if os.Getenv(submoduleDiffHelperEnv) != "" {
		Run([]string{"diff", "-json", "-include-submodules", "HEAD"})
		os.Exit(0)
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	native := t.TempDir()
	initGitScanFixture(t, native)
	writeScanFixture(t, native, "go.mod", "module example.com/native\n\ngo 1.22\n")
	writeScanFixture(t, native, "native.c", "int native(void) { return 0; }\n")
	runGitFixture(t, native, "add", "go.mod", "native.c")
	runGitFixture(t, native, "commit", "-q", "-m", "add native source")

	parent := t.TempDir()
	initGitScanFixture(t, parent)
	writeScanFixture(t, parent, "main.py", "print('example')\n")
	runGitFixture(t, parent, "add", "main.py")
	runGitFixture(t, parent, "commit", "-q", "-m", "add parent source")
	runGitFixture(t, parent, "-c", "protocol.file.allow=always", "submodule", "add", "-q", native, "modules/native")
	runGitFixture(t, parent, "commit", "-q", "-m", "add submodule")

	checkout := filepath.Join(parent, "modules/native")
	writeScanFixture(t, checkout, "version.txt", "2\n")
	runGitFixture(t, checkout, "add", "version.txt")
	runGitFixture(
		t, checkout, "-c", "user.name=Test", "-c", "user.email=test@example.com",
		"commit", "-q", "-m", "update native source",
	)
	runGitFixture(t, parent, "add", "modules/native")

	cmd := exec.Command(os.Args[0], "-test.run=^TestDiffIncludeSubmodulesFlag$")
	cmd.Dir = parent
	cmd.Env = append(os.Environ(), submoduleDiffHelperEnv+"=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("diff command failed: %v", err)
	}

	var report brief.Report
	if err := json.Unmarshal(out, &report); err != nil {
		t.Fatalf("parsing diff output: %v\n%s", err, out)
	}
	if !slices.ContainsFunc(report.Languages, func(language brief.Detection) bool {
		return language.Name == "C"
	}) {
		t.Errorf("languages = %+v, want C from changed submodule", report.Languages)
	}
	if !slices.ContainsFunc(report.Manifests, func(manifest brief.ManifestInfo) bool {
		return manifest.Path == "modules/native/go.mod"
	}) {
		t.Errorf("manifests = %+v, want modules/native/go.mod", report.Manifests)
	}
}

func initGitScanFixture(t *testing.T, dir string) {
	t.Helper()
	runGitFixture(t, dir, "init", "-q")
	runGitFixture(t, dir, "config", "user.name", "Test")
	runGitFixture(t, dir, "config", "user.email", "test@example.com")
}

func runGitFixture(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func writeScanFixture(t *testing.T, root, name, content string) {
	t.Helper()
	full := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func reportHasTool(report *brief.Report, category, name string) bool {
	for _, tool := range report.Tools[category] {
		if tool.Name == name {
			return true
		}
	}
	return false
}
