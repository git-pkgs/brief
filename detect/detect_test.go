package detect

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/git-pkgs/brief"
	"github.com/git-pkgs/brief/kb"
)

const lineCounterHelperEnv = "BRIEF_TEST_LINE_COUNTER"

func TestMain(m *testing.M) {
	if os.Getenv(lineCounterHelperEnv) != "" {
		target := filepath.ToSlash(os.Args[len(os.Args)-1])
		if strings.HasSuffix(target, "/vendor/native") {
			_, _ = os.Stdout.WriteString("[{\"Name\":\"C\",\"Lines\":1,\"Code\":1,\"Count\":1}]\n")
		} else {
			_, _ = os.Stdout.WriteString("[]\n")
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func loadKB(t *testing.T) *kb.KnowledgeBase {
	t.Helper()
	knowledgeBase, err := kb.Load(brief.KnowledgeFS)
	if err != nil {
		t.Fatalf("loading knowledge base: %v", err)
	}
	return knowledgeBase
}

func rubyReport(t *testing.T) *brief.Report {
	t.Helper()
	engine := New(loadKB(t), "../testdata/ruby-project")
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return r
}

func TestRubyLanguage(t *testing.T) {
	r := rubyReport(t)
	if len(r.Languages) == 0 {
		t.Fatal("expected at least one language")
	}
	if r.Languages[0].Name != "Ruby" {
		t.Errorf("expected Ruby language, got %s", r.Languages[0].Name)
	}
}

func TestRubyPackageManager(t *testing.T) {
	r := rubyReport(t)
	if len(r.PackageManagers) == 0 {
		t.Fatal("expected at least one package manager")
	}
	found := false
	for _, pm := range r.PackageManagers {
		if pm.Name == "Bundler" {
			found = true
			if pm.Command == nil || pm.Command.Run != "bundle install" {
				t.Errorf("expected 'bundle install' command for Bundler")
			}
			if pm.Lockfile != "Gemfile.lock" {
				t.Errorf("expected lockfile Gemfile.lock, got %q", pm.Lockfile)
			}
		}
	}
	if !found {
		t.Error("expected Bundler package manager")
	}
}

func TestRubyTools(t *testing.T) {
	r := rubyReport(t)
	assertToolDetected(t, r, "test", "RSpec")
	assertToolDetected(t, r, "lint", "RuboCop")
}

func TestRubyAndBEAMRustIntegrations(t *testing.T) {
	t.Run("projects", func(t *testing.T) {
		ruby := runOn(t, "../testdata/ruby-rust-project")
		assertHighConfidenceToolDetected(t, ruby, "native_extension", "rb-sys")
		assertHighConfidenceToolDetected(t, ruby, "library", "Magnus")
		assertToolDetected(t, ruby, "native_extension", "mkmf")

		elixir := runOn(t, "../testdata/rustler-project")
		assertHighConfidenceToolDetected(t, elixir, "native_extension", "Rustler")
	})

	t.Run("signals", func(t *testing.T) {
		tests := []struct {
			name     string
			files    map[string]string
			category string
			tool     string
		}{
			{
				name: "rb-sys Ruby dependency",
				files: map[string]string{
					"Gemfile": "source \"https://rubygems.org\"\ngem \"rb_sys\"\n",
				},
				category: "native_extension",
				tool:     "rb-sys",
			},
			{
				name: "rb-sys Cargo dependency",
				files: map[string]string{
					"Gemfile":    "source \"https://rubygems.org\"\n",
					"Cargo.toml": "[package]\nname = \"example\"\nversion = \"0.1.0\"\n[dependencies.rb-sys]\nversion = \"0.9\"\n",
				},
				category: "native_extension",
				tool:     "rb-sys",
			},
			{
				name: "Magnus Cargo dependency",
				files: map[string]string{
					"Gemfile":    "source \"https://rubygems.org\"\n",
					"Cargo.toml": "[package]\nname = \"example\"\nversion = \"0.1.0\"\n[dependencies]\nmagnus = \"0.8\"\n",
				},
				category: "library",
				tool:     "Magnus",
			},
			{
				name: "Rustler Mix dependency",
				files: map[string]string{
					"mix.exs": "defmodule Example.MixProject do\n  use Mix.Project\n  def project, do: [deps: [{:rustler, \"~> 0.38\"}]]\nend\n",
				},
				category: "native_extension",
				tool:     "Rustler",
			},
			{
				name: "Rustler Cargo dependency",
				files: map[string]string{
					"mix.exs":    "defmodule Example.MixProject do\n  use Mix.Project\n  def project, do: [deps: []]\nend\n",
					"Cargo.toml": "[package]\nname = \"example\"\nversion = \"0.1.0\"\n[dependencies.rustler]\nversion = \"0.38\"\n",
				},
				category: "native_extension",
				tool:     "Rustler",
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				dir := t.TempDir()
				for path, content := range tt.files {
					writeProjectFile(t, dir, path, content)
				}
				assertHighConfidenceToolDetected(t, runOn(t, dir), tt.category, tt.tool)
			})
		}
	})

	t.Run("plain extconf", func(t *testing.T) {
		dir := t.TempDir()
		writeProjectFile(t, dir, "Gemfile", "source \"https://rubygems.org\"\n")
		writeProjectFile(t, dir, "ext/example/extconf.rb", "require \"mkmf\"\ncreate_makefile(\"example\")\n")
		writeProjectFile(
			t,
			dir,
			"Cargo.toml",
			"[package]\nname = \"near-miss\"\nversion = \"0.1.0\"\n[dependencies]\nother-rb-sys = \"1\"\nsuper-magnus = \"1\"\n",
		)

		r := runOn(t, dir)
		assertToolDetected(t, r, "native_extension", "mkmf")
		if slices.ContainsFunc(r.Tools["native_extension"], func(d brief.Detection) bool {
			return d.Name == "rb-sys"
		}) {
			t.Error("plain extconf.rb should not detect rb-sys")
		}
		if slices.ContainsFunc(r.Tools["library"], func(d brief.Detection) bool {
			return d.Name == "Magnus"
		}) {
			t.Error("plain extconf.rb should not detect Magnus")
		}
	})

	t.Run("plain Mix project", func(t *testing.T) {
		dir := t.TempDir()
		writeProjectFile(
			t,
			dir,
			"mix.exs",
			"defmodule Example.MixProject do\n  use Mix.Project\n  def project, do: [deps: []]\nend\n",
		)
		writeProjectFile(
			t,
			dir,
			"README.md",
			"Rustler can be added later if this project needs a native extension.\n",
		)

		r := runOn(t, dir)
		if slices.ContainsFunc(r.Tools["native_extension"], func(d brief.Detection) bool {
			return d.Name == "Rustler"
		}) {
			t.Error("plain Mix project should not detect Rustler")
		}
	})
}

func TestRubyTaxonomyPassesThrough(t *testing.T) {
	r := rubyReport(t)

	// Rails has [taxonomy] populated, should appear on the Detection.
	var rails *brief.Detection
	for i, d := range r.Tools["build"] {
		if d.Name == "Rails" {
			rails = &r.Tools["build"][i]
		}
	}
	if rails == nil {
		t.Fatal("expected Rails in build tools")
	}
	if rails.Taxonomy == nil {
		t.Fatal("expected Rails detection to carry taxonomy")
	}
	if len(rails.Taxonomy.Role) == 0 || rails.Taxonomy.Role[0] != "framework" {
		t.Errorf("Rails taxonomy.role = %v, want [framework]", rails.Taxonomy.Role)
	}
	if len(rails.Taxonomy.Layer) == 0 {
		t.Error("Rails taxonomy.layer should be populated")
	}
}

func TestRubyScripts(t *testing.T) {
	r := rubyReport(t)
	if len(r.Scripts) == 0 {
		t.Error("expected scripts from Makefile")
	}
	foundTest := false
	for _, s := range r.Scripts {
		if s.Name == "test" {
			foundTest = true
		}
	}
	if !foundTest {
		t.Error("expected 'test' script from Makefile")
	}
}

func TestRubyResources(t *testing.T) {
	r := rubyReport(t)
	if r.Resources == nil || r.Resources.Readme == "" {
		t.Error("expected README to be detected")
	}
	if r.Resources == nil || r.Resources.LicenseType == "" {
		t.Error("expected license type to be detected")
	}
	if r.Resources != nil && r.Resources.LicenseType != "MIT" {
		t.Errorf("expected MIT license, got %s", r.Resources.LicenseType)
	}
}

func TestResourceLicenseTypeUsesSPDXDeclaration(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "LICENSE", "SPDX-License-Identifier: Apache-2.0\n")

	r, err := New(loadKB(t), dir).Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if r.Resources == nil {
		t.Fatal("resources are nil")
	}
	if r.Resources.LicenseType != "Apache-2.0" {
		t.Fatalf("license type = %q, want Apache-2.0", r.Resources.LicenseType)
	}
}

func TestResourceGroups(t *testing.T) {
	dir := t.TempDir()
	touch := func(p string) {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	touch("README.md")
	touch("CHANGELOG.md")
	touch("AGENTS.md")
	touch("NOTICES.md")
	touch("CONTRIBUTING.md")
	touch(".github/CODE_OF_CONDUCT.md")
	touch(".github/CODEOWNERS")
	touch(".github/FUNDING.yml")
	touch("docs/SECURITY.md")
	touch("DISCLOSURE")
	touch("CITATION.cff")

	engine := New(loadKB(t), dir)
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	res := r.Resources
	if res == nil {
		t.Fatal("expected resources")
	}

	if res.Readme != "README.md" {
		t.Errorf("readme = %q", res.Readme)
	}
	if res.Agents["agents"] != "AGENTS.md" {
		t.Errorf("agents.agents = %q", res.Agents["agents"])
	}
	if res.Legal["notice"] != "NOTICES.md" {
		t.Errorf("legal.notice = %q", res.Legal["notice"])
	}
	if res.Community["contributing"] != "CONTRIBUTING.md" {
		t.Errorf("community.contributing = %q", res.Community["contributing"])
	}
	if res.Community["code_of_conduct"] != ".github/CODE_OF_CONDUCT.md" {
		t.Errorf("community.code_of_conduct = %q", res.Community["code_of_conduct"])
	}
	if res.Community["codeowners"] != ".github/CODEOWNERS" {
		t.Errorf("community.codeowners = %q", res.Community["codeowners"])
	}
	if res.Security["policy"] != "docs/SECURITY.md" {
		t.Errorf("security.policy = %q", res.Security["policy"])
	}
	if res.Security["disclosure"] != "DISCLOSURE" {
		t.Errorf("security.disclosure = %q", res.Security["disclosure"])
	}
	if res.Metadata["funding"] != ".github/FUNDING.yml" {
		t.Errorf("metadata.funding = %q", res.Metadata["funding"])
	}
	if res.Metadata["citation"] != "CITATION.cff" {
		t.Errorf("metadata.citation = %q", res.Metadata["citation"])
	}
}

func TestResourceDetectionHonorsScanLimit(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "README.md", "readme")
	writeFile(t, dir, "LICENSE", "license")

	engine := New(loadKB(t), dir)
	engine.ScanLimit = 1
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !r.Stats.ScanTruncated {
		t.Fatal("expected scan truncation")
	}
	if r.Resources == nil {
		t.Fatal("expected one indexed resource")
	}

	indexed := make(map[string]bool, len(engine.indexedFiles))
	for _, file := range engine.indexedFiles {
		indexed[filepath.ToSlash(file)] = true
	}
	for _, resource := range []string{r.Resources.Readme, r.Resources.License} {
		if resource != "" && !indexed[resource] {
			t.Errorf("resource %q was detected outside the bounded project index", resource)
		}
	}
}

func TestResourceCaseInsensitive(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{"ReadMe.rst", "Security.MD", ".github/Code_Of_Conduct.md"} {
		full := filepath.Join(dir, p)
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	engine := New(loadKB(t), dir)
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if r.Resources == nil {
		t.Fatal("expected resources")
	}
	if r.Resources.Readme != "ReadMe.rst" {
		t.Errorf("readme = %q", r.Resources.Readme)
	}
	if r.Resources.Security["policy"] != "Security.MD" {
		t.Errorf("security.policy = %q", r.Resources.Security["policy"])
	}
	if r.Resources.Community["code_of_conduct"] != ".github/Code_Of_Conduct.md" {
		t.Errorf("code_of_conduct = %q", r.Resources.Community["code_of_conduct"])
	}
}

func TestDetectTemplates(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{
		".github/ISSUE_TEMPLATE/bug_report.md",
		".github/ISSUE_TEMPLATE/feature.yml",
		".github/ISSUE_TEMPLATE/config.yml",
		".github/ISSUE_TEMPLATE/ignore.png",
		".github/PULL_REQUEST_TEMPLATE.md",
		".gitlab/merge_request_templates/Default.md",
		".gitlab/issue_templates/Bug.md",
		".forgejo/pull_request_template.yaml",
		"docs/issue_template.md",
	} {
		writeFile(t, dir, p, "x")
	}

	engine := New(loadKB(t), dir)
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	tpl := r.Resources.Templates
	if tpl == nil {
		t.Fatal("expected templates")
	}

	wantIssue := []string{
		".github/ISSUE_TEMPLATE/bug_report.md",
		".github/ISSUE_TEMPLATE/feature.yml",
		".gitlab/issue_templates/Bug.md",
		"docs/issue_template.md",
	}
	if !slices.Equal(tpl.Issue, wantIssue) {
		t.Errorf("issue = %v, want %v", tpl.Issue, wantIssue)
	}

	wantPR := []string{
		".forgejo/pull_request_template.yaml",
		".github/PULL_REQUEST_TEMPLATE.md",
		".gitlab/merge_request_templates/Default.md",
	}
	if !slices.Equal(tpl.PullRequest, wantPR) {
		t.Errorf("pull_request = %v, want %v", tpl.PullRequest, wantPR)
	}

	if tpl.Config != ".github/ISSUE_TEMPLATE/config.yml" {
		t.Errorf("config = %q", tpl.Config)
	}
}

func TestDetectTemplatesNone(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "README.md", "x")
	engine := New(loadKB(t), dir)
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if r.Resources.Templates != nil {
		t.Errorf("expected nil templates, got %+v", r.Resources.Templates)
	}
}

func TestResourceRootBeatsSubdir(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{"CONTRIBUTING.md", ".github/CONTRIBUTING.md"} {
		full := filepath.Join(dir, p)
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	engine := New(loadKB(t), dir)
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := r.Resources.Community["contributing"]; got != "CONTRIBUTING.md" {
		t.Errorf("expected root CONTRIBUTING.md to win, got %q", got)
	}
}

func writeFile(t *testing.T, dir, p, content string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(p))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestResourceAgents(t *testing.T) {
	dir := t.TempDir()
	touch := func(p string) {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	touch("AGENTS.md")
	touch("CLAUDE.md")
	touch("GEMINI.md")
	touch(".cursorrules")
	touch(".windsurfrules")
	touch(".github/copilot-instructions.md")
	touch(".aider.conf.yml")
	touch(".clinerules")
	touch(".rules")
	touch(".junie/guidelines.md")
	touch("replit.md")
	touch(".continuerules")
	touch(".augment-guidelines")
	touch(".roorules")

	engine := New(loadKB(t), dir)
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if r.Resources == nil {
		t.Fatal("expected resources")
	}
	want := map[string]string{
		"agents":   "AGENTS.md",
		"claude":   "CLAUDE.md",
		"gemini":   "GEMINI.md",
		"cursor":   ".cursorrules",
		"windsurf": ".windsurfrules",
		"copilot":  ".github/copilot-instructions.md",
		"aider":    ".aider.conf.yml",
		"cline":    ".clinerules",
		"zed":      ".rules",
		"junie":    ".junie/guidelines.md",
		"replit":   "replit.md",
		"continue": ".continuerules",
		"augment":  ".augment-guidelines",
		"roo":      ".roorules",
	}
	for field, path := range want {
		if got := r.Resources.Agents[field]; got != path {
			t.Errorf("agents.%s = %q, want %q", field, got, path)
		}
	}
	if len(r.Resources.Agents) != len(want) {
		t.Errorf("agents has %d entries, want %d: %v", len(r.Resources.Agents), len(want), r.Resources.Agents)
	}
}

func TestResourceAgentsCursorRulesDir(t *testing.T) {
	dir := t.TempDir()
	full := filepath.Join(dir, ".cursor", "rules", "general.mdc")
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	engine := New(loadKB(t), dir)
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if r.Resources == nil {
		t.Fatal("expected resources")
	}
	if got := r.Resources.Agents["cursor"]; got != ".cursor/rules/general.mdc" {
		t.Errorf("agents.cursor = %q", got)
	}
}

func TestDetectSkills(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "skills/pdf/SKILL.md", `---
name: pdf
description: Read and fill PDF forms
---

Body here.
`)
	writeFile(t, dir, ".claude/skills/excel/SKILL.md", `---
name: excel-tools
description: Generate spreadsheets
---
`)
	writeFile(t, dir, ".claude/skills/excel/helper.py", "print('helper')\n")
	writeFile(t, dir, "skills/empty/SKILL.md", "no frontmatter\n")

	engine := New(loadKB(t), dir)
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(r.Skills) != 3 {
		t.Fatalf("expected 3 skills, got %d: %+v", len(r.Skills), r.Skills)
	}
	if slices.Contains(languageNames(r), "Python") {
		t.Errorf("hidden skill support file affected language detection: %v", languageNames(r))
	}

	byPath := map[string]brief.Skill{}
	for _, s := range r.Skills {
		byPath[s.Path] = s
	}

	pdf := byPath["skills/pdf/SKILL.md"]
	if pdf.Name != "pdf" || pdf.Description != "Read and fill PDF forms" || pdf.Format != "claude" {
		t.Errorf("pdf skill = %+v", pdf)
	}
	excel := byPath[".claude/skills/excel/SKILL.md"]
	if excel.Name != "excel-tools" || excel.Description != "Generate spreadsheets" {
		t.Errorf("excel skill = %+v", excel)
	}
	empty := byPath["skills/empty/SKILL.md"]
	if empty.Name != "empty" || empty.Description != "" {
		t.Errorf("empty skill should fall back to dir name, got %+v", empty)
	}
}

func TestDetectSkillsMalformedFrontmatter(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "skills/broken/SKILL.md", `---
name: [unclosed
---
`)
	engine := New(loadKB(t), dir)
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(r.Skills) != 1 {
		t.Fatalf("expected 1 skill, got %d", len(r.Skills))
	}
	if r.Skills[0].Name != "broken" {
		t.Errorf("expected fallback to dir name, got %q", r.Skills[0].Name)
	}
}

func TestDetectSkillsNone(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "README.md", "x")
	engine := New(loadKB(t), dir)
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if r.Skills != nil {
		t.Errorf("expected nil skills, got %+v", r.Skills)
	}
}

func TestDetectSkillsHonorsHiddenDirectorySkip(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".claude/skills/example/SKILL.md", "skill\n")

	engine := New(loadKB(t), dir)
	engine.SkipDirs = []string{".claude"}
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if r.Skills != nil {
		t.Errorf("expected skipped skills to be omitted, got %+v", r.Skills)
	}
}

func TestRubyPlatforms(t *testing.T) {
	r := rubyReport(t)
	if r.Platforms == nil {
		t.Fatal("expected platform info")
	}
	if v, ok := r.Platforms.RuntimeVersionFiles[".ruby-version"]; !ok || v != "3.4.2" {
		t.Errorf("expected .ruby-version 3.4.2, got %v", r.Platforms.RuntimeVersionFiles)
	}
	if versions, ok := r.Platforms.CIMatrixVersions["ruby"]; !ok || len(versions) == 0 {
		t.Error("expected ruby versions from CI matrix")
	} else if len(versions) != 3 {
		t.Errorf("expected 3 ruby versions from CI matrix, got %d", len(versions))
	}
	if len(r.Platforms.CIMatrixOS) == 0 {
		t.Error("expected OS targets from CI matrix")
	}
}

func TestRubyLayout(t *testing.T) {
	r := rubyReport(t)
	if r.Layout == nil {
		t.Fatal("expected layout info")
	}
}

func TestGoProject(t *testing.T) {
	engine := New(loadKB(t), "../testdata/go-project")
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(r.Languages) == 0 || r.Languages[0].Name != "Go" {
		t.Error("expected Go language")
	}

	found := false
	for _, pm := range r.PackageManagers {
		if pm.Name == "Go Modules" {
			found = true
		}
	}
	if !found {
		t.Error("expected Go Modules package manager")
	}

	assertToolDetected(t, r, "test", "go test")
	assertToolDetected(t, r, "lint", "golangci-lint")
}

func TestSQLiteDetection(t *testing.T) {
	engine := New(loadKB(t), "../testdata/sqlite-go-project")
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertToolDetected(t, r, "database", "SQLite")
}

func TestCargoWorkspaceMemberDependencies(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "Cargo.toml", `[workspace]
members = ["crates/*"]
`)
	writeFile(t, dir, "crates/app/Cargo.toml", `[package]
name = "app"
version = "0.1.0"
edition = "2021"

[dependencies]
reqwest = "0.12"
`)
	writeFile(t, dir, "crates/app/src/lib.rs", "pub fn app() {}\n")

	r, err := New(loadKB(t), dir).Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertToolDetected(t, r, "monorepo", "Cargo workspaces")
	assertToolDetected(t, r, "library", "reqwest")
}

func TestCargoWorkspaceMemberLockfileDependencies(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "Cargo.toml", `[workspace]
members = ["crates/*"]
`)
	writeFile(t, dir, "crates/app/Cargo.toml", `[package]
name = "app"
version = "0.1.0"
edition = "2021"

[dependencies]
serde = "1"
`)
	writeFile(t, dir, "crates/app/Cargo.lock", `# This file is automatically @generated by Cargo.
version = 4

[[package]]
name = "app"
version = "0.1.0"
dependencies = [
 "serde",
]

[[package]]
name = "serde"
version = "1.0.219"
source = "registry+https://github.com/rust-lang/crates.io-index"
checksum = "0000000000000000000000000000000000000000000000000000000000000000"
dependencies = [
 "serde_core",
]

[[package]]
name = "serde_core"
version = "1.0.219"
source = "registry+https://github.com/rust-lang/crates.io-index"
checksum = "0000000000000000000000000000000000000000000000000000000000000000"
`)
	writeFile(t, dir, "crates/app/src/lib.rs", "pub fn app() {}\n")

	r := runOn(t, dir)
	wantManifest := brief.ManifestInfo{
		Ecosystem: "cargo",
		Path:      "crates/app/Cargo.lock",
		Kind:      "lockfile",
	}
	if !slices.Contains(r.Manifests, wantManifest) {
		t.Errorf("manifests should contain %+v, got %+v", wantManifest, r.Manifests)
	}
	if !slices.ContainsFunc(r.Dependencies, func(dep brief.DepInfo) bool {
		return dep.Name == "serde_core" && strings.HasPrefix(dep.PURL, "pkg:cargo/serde_core@") &&
			dep.Version == "1.0.219" && !dep.Direct
	}) {
		t.Errorf("dependencies should contain the pinned transitive serde_core package, got %+v", r.Dependencies)
	}
}

func TestCargoWorkspaceMemberFileContains(t *testing.T) {
	r := runOn(t, "../testdata/cargo-workspace-ruby-project")
	assertHighConfidenceToolDetected(t, r, "library", "Magnus")
}

func TestNestedCargoWorkspace(t *testing.T) {
	r := runOn(t, "../testdata/react-compiler-project")
	if !slices.Contains(packageManagerNames(r), "Cargo") {
		t.Fatalf("expected nested Cargo package manager, got %v", packageManagerNames(r))
	}
	assertToolDetected(t, r, "monorepo", "Cargo workspaces")
	assertHighConfidenceToolDetected(t, r, "native_extension", "napi-rs")

	var cargo brief.Detection
	for _, pm := range r.PackageManagers {
		if pm.Name == "Cargo" {
			cargo = pm
			break
		}
	}
	if !slices.Contains(cargo.ConfigFiles, "compiler/Cargo.toml") {
		t.Errorf("Cargo config files should contain the nested root, got %v", cargo.ConfigFiles)
	}
	for _, want := range []string{
		"compiler/Cargo.toml",
		"compiler/packages/babel-plugin-react-compiler-rust/native/Cargo.toml",
	} {
		if !slices.ContainsFunc(r.Manifests, func(manifest brief.ManifestInfo) bool {
			return manifest.Ecosystem == "cargo" && manifest.Path == want && manifest.Kind == "manifest"
		}) {
			t.Errorf("manifests should contain Cargo manifest %q, got %+v", want, r.Manifests)
		}
	}
}

func TestCargoManifestRootPrefersShallowest(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a/deep/Cargo.toml", "[package]\nname = \"deep\"\nversion = \"0.1.0\"\n")
	writeFile(t, dir, "a/deep/src/lib.rs", "pub fn deep() {}\n")
	writeFile(t, dir, "z/Cargo.toml", "[package]\nname = \"shallow\"\nversion = \"0.1.0\"\n")

	report := runOn(t, dir)
	for _, manager := range report.PackageManagers {
		if manager.Name != "Cargo" {
			continue
		}
		if !slices.Contains(manager.ConfigFiles, "z/Cargo.toml") {
			t.Fatalf("Cargo config files = %v, want z/Cargo.toml", manager.ConfigFiles)
		}
		return
	}
	t.Fatalf("package managers = %v, want Cargo", packageManagerNames(report))
}

func TestCargoLockfileDependencies(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "Cargo.toml", `[package]
name = "example"
version = "0.1.0"
edition = "2021"

[dependencies]
serde = "1"
`)
	writeFile(t, dir, "Cargo.lock", `# This file is automatically @generated by Cargo.
version = 4

[[package]]
name = "example"
version = "0.1.0"
dependencies = [
 "serde",
]

[[package]]
name = "serde"
version = "1.0.219"
source = "registry+https://github.com/rust-lang/crates.io-index"
checksum = "0000000000000000000000000000000000000000000000000000000000000000"
dependencies = [
 "serde_core",
]

[[package]]
name = "serde_core"
version = "1.0.219"
source = "registry+https://github.com/rust-lang/crates.io-index"
checksum = "0000000000000000000000000000000000000000000000000000000000000000"
`)

	r := runOn(t, dir)
	for _, want := range []brief.ManifestInfo{
		{Ecosystem: "cargo", Path: "Cargo.toml", Kind: "manifest"},
		{Ecosystem: "cargo", Path: "Cargo.lock", Kind: "lockfile"},
	} {
		if !slices.Contains(r.Manifests, want) {
			t.Errorf("manifests should contain %+v, got %+v", want, r.Manifests)
		}
	}
	if !slices.ContainsFunc(r.Dependencies, func(dep brief.DepInfo) bool {
		return dep.PURL == "pkg:cargo/serde" && dep.Version == "1" && dep.Direct
	}) {
		t.Errorf("dependencies should contain the direct serde constraint, got %+v", r.Dependencies)
	}
	if !slices.ContainsFunc(r.Dependencies, func(dep brief.DepInfo) bool {
		return dep.Name == "serde_core" && strings.HasPrefix(dep.PURL, "pkg:cargo/serde_core@") &&
			dep.Version == "1.0.219" && !dep.Direct
	}) {
		t.Errorf("dependencies should contain the pinned transitive serde_core package, got %+v", r.Dependencies)
	}
}

func TestGoWorkspaceMemberDependencies(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "go.work", `go 1.22

use (
	./services/api
)
`)
	writeFile(t, dir, "services/api/go.mod", `module example.com/api

go 1.22

require github.com/go-resty/resty/v2 v2.16.5
`)
	writeFile(t, dir, "services/api/main.go", "package main\nfunc main() {}\n")

	r, err := New(loadKB(t), dir).Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertToolDetected(t, r, "monorepo", "Go workspace")
	assertToolDetected(t, r, "library", "Resty")
}

func TestPackageWorkspaceMemberDependencies(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "package.json", `{
  "private": true,
  "workspaces": ["packages/*"]
}`)
	writeFile(t, dir, "packages/web/package.json", `{
  "dependencies": {
    "axios": "^1.7.0"
  }
}`)
	writeFile(t, dir, "packages/web/index.js", "import axios from 'axios'\n")

	r, err := New(loadKB(t), dir).Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertToolDetected(t, r, "monorepo", "Yarn workspaces")
	assertToolDetected(t, r, "library", "axios")
}

func TestPackageWorkspaceHonorsScanDepth(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "package.json", `{
  "private": true,
  "workspaces": ["packages/*"]
}`)
	writeFile(t, dir, "packages/web/package.json", `{
  "dependencies": {
    "axios": "^1.7.0"
  }
}`)

	engine := New(loadKB(t), dir)
	engine.ScanDepth = 1
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertToolNotDetected(t, r, "library", "axios")
}

func TestPnpmWorkspaceMemberDependencies(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "package.json", `{"private": true}`)
	writeFile(t, dir, "pnpm-workspace.yaml", "packages:\n  - packages/*\n")
	writeFile(t, dir, "packages/web/package.json", `{
  "dependencies": {
    "axios": "^1.7.0"
  }
}`)
	writeFile(t, dir, "packages/web/index.js", "import axios from 'axios'\n")

	r, err := New(loadKB(t), dir).Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertToolDetected(t, r, "monorepo", "pnpm workspaces")
	assertToolDetected(t, r, "library", "axios")
}

func TestNodeProject(t *testing.T) {
	engine := New(loadKB(t), "../testdata/node-project")
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(r.Languages) == 0 {
		t.Fatal("expected at least one language")
	}
	foundJS := false
	for _, l := range r.Languages {
		if l.Name == "JavaScript" {
			foundJS = true
		}
	}
	if !foundJS {
		t.Error("expected JavaScript language")
	}

	// npm detection via lockfile
	foundNPM := false
	for _, pm := range r.PackageManagers {
		if pm.Name == "npm" {
			foundNPM = true
		}
	}
	if !foundNPM {
		t.Error("expected npm package manager")
	}

	// Jest and ESLint from dependencies
	assertToolDetected(t, r, "test", "Jest")
	assertToolDetected(t, r, "lint", "ESLint")

	// Scripts from package.json
	if len(r.Scripts) == 0 {
		t.Error("expected scripts from package.json")
	}
}

func TestNodeRustNativeExtensions(t *testing.T) {
	t.Run("projects", func(t *testing.T) {
		tests := []struct {
			name    string
			fixture string
			tool    string
		}{
			{name: "napi-rs", fixture: "../testdata/napi-rs-project", tool: "napi-rs"},
			{name: "Neon", fixture: "../testdata/neon-project", tool: "Neon"},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				r := runOn(t, tt.fixture)
				assertHighConfidenceToolDetected(t, r, "native_extension", tt.tool)
			})
		}
	})

	t.Run("signals", func(t *testing.T) {
		tests := []struct {
			name  string
			files map[string]string
			tool  string
		}{
			{
				name: "napi-rs npm dependency",
				files: map[string]string{
					"package.json": `{"name":"example","devDependencies":{"@napi-rs/cli":"^3.0.0"}}`,
				},
				tool: "napi-rs",
			},
			{
				name: "napi-rs build script",
				files: map[string]string{
					"package.json": `{"name":"example","scripts":{"build":"napi build --platform --release"}}`,
				},
				tool: "napi-rs",
			},
			{
				name: "napi crate",
				files: map[string]string{
					"package.json": `{"name":"example"}`,
					"Cargo.toml":   "[package]\nname = \"example\"\nversion = \"0.1.0\"\n[dependencies]\nnapi = \"3\"\n",
				},
				tool: "napi-rs",
			},
			{
				name: "napi-derive crate",
				files: map[string]string{
					"package.json": `{"name":"example"}`,
					"Cargo.toml":   "[package]\nname = \"example\"\nversion = \"0.1.0\"\n[dependencies]\nnapi-derive = \"3\"\n",
				},
				tool: "napi-rs",
			},
			{
				name: "napi-build crate",
				files: map[string]string{
					"package.json": `{"name":"example"}`,
					"Cargo.toml":   "[package]\nname = \"example\"\nversion = \"0.1.0\"\n[build-dependencies]\nnapi-build = \"2\"\n",
				},
				tool: "napi-rs",
			},
			{
				name: "Neon npm dependency",
				files: map[string]string{
					"package.json": `{"name":"example","devDependencies":{"@neon-rs/cli":"^0.1.82"}}`,
				},
				tool: "Neon",
			},
			{
				name: "Neon Cargo dependency",
				files: map[string]string{
					"package.json": `{"name":"example"}`,
					"Cargo.toml":   "[package]\nname = \"example\"\nversion = \"0.1.0\"\n[dependencies.neon]\nversion = \"1.1\"\n",
				},
				tool: "Neon",
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				dir := t.TempDir()
				for path, content := range tt.files {
					writeProjectFile(t, dir, path, content)
				}
				r := runOn(t, dir)
				assertHighConfidenceToolDetected(t, r, "native_extension", tt.tool)
			})
		}
	})

	t.Run("near miss", func(t *testing.T) {
		dir := t.TempDir()
		writeProjectFile(
			t,
			dir,
			"package.json",
			`{"name":"near-miss","dependencies":{"napi":"1","neon":"1"},"scripts":{"palette":"echo neon"}}`,
		)
		writeProjectFile(
			t,
			dir,
			"Cargo.toml",
			"[package]\nname = \"near-miss\"\nversion = \"0.1.0\"\n[dependencies]\nother-napi = \"1\"\nultraviolet-neon = \"1\"\n",
		)
		writeProjectFile(t, dir, "README.md", "napi-rs uses the napi build command.\n")

		r := runOn(t, dir)
		for _, name := range []string{"napi-rs", "Neon"} {
			if slices.ContainsFunc(r.Tools["native_extension"], func(d brief.Detection) bool {
				return d.Name == name
			}) {
				t.Errorf("prose mention should not detect %s", name)
			}
		}
	})
}

func TestPythonProject(t *testing.T) {
	engine := New(loadKB(t), "../testdata/python-project")
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(r.Languages) == 0 || r.Languages[0].Name != "Python" {
		t.Error("expected Python language")
	}

	// uv detection via file_contains and lockfile
	foundUV := false
	for _, pm := range r.PackageManagers {
		if pm.Name == "uv" {
			foundUV = true
		}
	}
	if !foundUV {
		t.Error("expected uv package manager")
	}

	// pytest, ruff, mypy from file_contains
	assertToolDetected(t, r, "test", "pytest")
	assertToolDetected(t, r, "lint", "Ruff")
	assertToolDetected(t, r, "typecheck", "mypy")

	// Detection-only library defs via dependencies primitive
	assertToolDetected(t, r, "library", "requests")
	assertToolDetected(t, r, "library", "Jinja2")

	// Layout
	if r.Layout == nil {
		t.Fatal("expected layout info")
	}
	foundTests := false
	for _, d := range r.Layout.TestDirs {
		if d == "tests" {
			foundTests = true
		}
	}
	if !foundTests {
		t.Error("expected tests/ in layout")
	}
}

func TestPythonRustNativeExtensionProjects(t *testing.T) {
	tests := []struct {
		name    string
		fixture string
		tool    string
	}{
		{name: "Maturin", fixture: "../testdata/maturin-project", tool: "Maturin"},
		{name: "meson-python", fixture: "../testdata/meson-python-rust-project", tool: "meson-python"},
		{name: "setuptools-rust", fixture: "../testdata/setuptools-rust-project", tool: "setuptools-rust"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := runOn(t, tt.fixture)
			assertHighConfidenceToolDetected(t, r, "native_extension", tt.tool)
		})
	}
}

func TestMesonPythonBuildBackendSignal(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "pyproject.toml", "[build-system]\nrequires = ['meson-python']\nbuild-backend = 'mesonpy'\n")

	r := runOn(t, dir)
	assertHighConfidenceToolDetected(t, r, "native_extension", "meson-python")
}

func TestPythonRustNativeExtensionSignals(t *testing.T) {
	tests := []struct {
		name    string
		path    string
		content string
		tool    string
	}{
		{
			name:    "Maturin build backend",
			path:    "pyproject.toml",
			content: "[build-system]\nbuild-backend = \"maturin\"\n",
			tool:    "Maturin",
		},
		{
			name:    "Maturin tool table",
			path:    "pyproject.toml",
			content: "[tool.maturin]\nbindings = \"pyo3\"\n",
			tool:    "Maturin",
		},
		{
			name:    "Maturin parsed dependency",
			path:    "pyproject.toml",
			content: "[project]\nname = \"example\"\nversion = \"0.1.0\"\ndependencies = [\"maturin>=1.0\"]\n",
			tool:    "Maturin",
		},
		{
			name:    "setuptools-rust parsed dependency",
			path:    "pyproject.toml",
			content: "[project]\nname = \"example\"\nversion = \"0.1.0\"\ndependencies = [\"setuptools-rust>=1.10\"]\n",
			tool:    "setuptools-rust",
		},
		{
			name:    "setuptools-rust extension table",
			path:    "pyproject.toml",
			content: "[[tool.setuptools-rust.ext-modules]]\ntarget = \"example._lib\"\n",
			tool:    "setuptools-rust",
		},
		{
			name:    "setuptools-rust binary table",
			path:    "pyproject.toml",
			content: "[[tool.setuptools-rust.bins]]\ntarget = \"example\"\n",
			tool:    "setuptools-rust",
		},
		{
			name:    "setuptools-rust setup.py",
			path:    "setup.py",
			content: "from setuptools_rust import RustExtension\n\nextension = RustExtension(\"example._lib\")\n",
			tool:    "setuptools-rust",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeProjectFile(t, dir, tt.path, tt.content)
			r := runOn(t, dir)
			assertHighConfidenceToolDetected(t, r, "native_extension", tt.tool)
		})
	}
}

func TestPythonRustNativeExtensionNearMiss(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "pyproject.toml", "[project]\nname = \"near-miss\"\nversion = \"0.1.0\"\n")
	writeProjectFile(t, dir, "README.md", "This compares maturin with setuptools-rust.\n")

	r := runOn(t, dir)
	for _, name := range []string{"Maturin", "setuptools-rust"} {
		if slices.ContainsFunc(r.Tools["native_extension"], func(d brief.Detection) bool {
			return d.Name == name
		}) {
			t.Errorf("README mention should not detect %s", name)
		}
	}
}

func TestPerlProject(t *testing.T) {
	r := runOn(t, "../testdata/perl-project")

	if !slices.ContainsFunc(r.Languages, func(d brief.Detection) bool { return d.Name == "Perl" }) {
		t.Fatalf("expected Perl language, got %v", languageNames(r))
	}
	// Perl repos should get a package_managers entry so consumers that key
	// on package_managers[].name (rather than languages) see the ecosystem.
	if !slices.ContainsFunc(r.PackageManagers, func(d brief.Detection) bool { return d.Name == "cpanm" }) {
		t.Errorf("expected cpanm package manager, got %v", r.PackageManagers)
	}
}

func TestNativeExtensionProject(t *testing.T) {
	r := runOn(t, "../testdata/native-ext-project")

	// One fixture with markers for each ecosystem's native-extension build
	// tool: extconf.rb under ext/, setup.py declaring Extension(), config.m4
	// with PHP_ARG_, and binding.gyp.
	assertToolDetected(t, r, "native_extension", "mkmf")
	assertToolDetected(t, r, "native_extension", "setuptools Extension")
	assertToolDetected(t, r, "native_extension", "phpize")
	assertToolDetected(t, r, "native_extension", "node-gyp")

	// The plain ruby-project fixture has no ext/ so must NOT report a
	// native extension: guards against an over-broad detect.files pattern.
	rr := runOn(t, "../testdata/ruby-project")
	if got := rr.Tools["native_extension"]; len(got) != 0 {
		t.Errorf("ruby-project should not detect native_extension, got %v", got)
	}
}

func TestGradleJavaKotlinDSL(t *testing.T) {
	// Regression for #84: a Java project that uses the Kotlin DSL for its
	// Gradle build scripts must be reported as Java, not Kotlin.
	r := runOn(t, "../testdata/gradle-java-kotlin-dsl")

	if len(r.Languages) != 1 || r.Languages[0].Name != "Java" {
		t.Fatalf("expected only Java language, got %v", languageNames(r))
	}
	if !slices.Contains(packageManagerNames(r), "Gradle") {
		t.Errorf("expected Gradle package manager, got %v", packageManagerNames(r))
	}
}

func TestExpandedToolFormatDetection(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		content    string
		extraFiles map[string]string
		category   string
		tool       string
		notTool    string
	}{
		{
			name:       "Gradle version catalog",
			path:       "gradle/libs.versions.toml",
			content:    "[versions]\n",
			extraFiles: map[string]string{"Main.java": "class Main {}\n"},
			category:   "package_manager",
			tool:       "Gradle",
		},
		{
			name:       "NuGet central packages",
			path:       "Directory.Packages.props",
			content:    "<Project />\n",
			extraFiles: map[string]string{"Program.cs": "class Program {}\n"},
			category:   "package_manager",
			tool:       "NuGet",
		},
		{
			name:       "NuGet shared build properties",
			path:       "Directory.Build.props",
			content:    "<Project />\n",
			extraFiles: map[string]string{"Program.cs": "class Program {}\n"},
			category:   "package_manager",
			tool:       "NuGet",
		},
		{
			name:     "Helm chart lock",
			path:     "Chart.lock",
			content:  "dependencies: []\n",
			category: "infrastructure",
			tool:     "Helm",
		},
		{
			name:     "Helm legacy requirements",
			path:     "requirements.yaml",
			content:  "dependencies:\n  - name: example\n    version: 1.0.0\n",
			category: "infrastructure",
			tool:     "Helm",
			notTool:  "Ansible",
		},
		{
			name:     "Helm legacy requirements lock",
			path:     "requirements.lock",
			content:  "dependencies: []\n",
			category: "infrastructure",
			tool:     "Helm",
		},
		{
			name:       "Yarn Plug'n'Play",
			path:       ".pnp.cjs",
			content:    "module.exports = {};\n",
			extraFiles: map[string]string{"package.json": "{}\n"},
			category:   "package_manager",
			tool:       "Yarn",
		},
		{
			name:       "legacy pnpm lockfile",
			path:       "shrinkwrap.yaml",
			content:    "lockfileVersion: 3\n",
			extraFiles: map[string]string{"package.json": "{}\n"},
			category:   "package_manager",
			tool:       "pnpm",
		},
		{
			name:     "Ansible Galaxy requirements yml",
			path:     "requirements.yml",
			content:  "roles: []\n",
			category: "infrastructure",
			tool:     "Ansible",
			notTool:  "Helm",
		},
		{
			name:     "Ansible Galaxy requirements yaml",
			path:     "requirements.yaml",
			content:  "roles: []\n",
			category: "infrastructure",
			tool:     "Ansible",
			notTool:  "Helm",
		},
		{
			name:     "Ansible Galaxy named role requirement",
			path:     "requirements.yml",
			content:  "- name: geerlingguy.apache\n",
			category: "infrastructure",
			tool:     "Ansible",
			notTool:  "Helm",
		},
		{
			name:     "Ansible Galaxy included role requirements",
			path:     "requirements.yaml",
			content:  "- include: requirements/common.yml\n",
			category: "infrastructure",
			tool:     "Ansible",
			notTool:  "Helm",
		},
		{
			name:     "Ansible Galaxy metadata yml",
			path:     "galaxy.yml",
			content:  "namespace: example\n",
			category: "infrastructure",
			tool:     "Ansible",
		},
		{
			name:     "Ansible Galaxy metadata yaml",
			path:     "galaxy.yaml",
			content:  "namespace: example\n",
			category: "infrastructure",
			tool:     "Ansible",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, dir, test.path, test.content)
			for path, content := range test.extraFiles {
				writeFile(t, dir, path, content)
			}

			r, err := New(loadKB(t), dir).Run()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if test.category == "package_manager" {
				if !slices.Contains(packageManagerNames(r), test.tool) {
					t.Errorf("expected %s package manager, got %v", test.tool, packageManagerNames(r))
				}
				return
			}
			assertToolDetected(t, r, test.category, test.tool)
			if test.notTool != "" {
				assertToolNotDetected(t, r, test.category, test.notTool)
			}
		})
	}
}

func TestBazelBuildDoesNotConflictWithPants(t *testing.T) {
	t.Run("Python Bazel project", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "BUILD", "py_library(name = \"example\")\n")
		writeFile(t, dir, "example.py", "VALUE = 1\n")

		r, err := New(loadKB(t), dir).Run()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		assertToolDetected(t, r, "monorepo", "Bazel")
		assertToolNotDetected(t, r, "monorepo", "Pants")
	})

	t.Run("Pants project", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "pants.toml", "[GLOBAL]\n")
		writeFile(t, dir, "BUILD", "python_sources()\n")
		writeFile(t, dir, "example.py", "VALUE = 1\n")

		r, err := New(loadKB(t), dir).Run()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		assertToolDetected(t, r, "monorepo", "Pants")
		assertToolNotDetected(t, r, "monorepo", "Bazel")
	})
}

func TestHelmRequirementsDoesNotHideAnsibleConfig(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "requirements.yaml", "dependencies:\n  - name: example\n    version: 1.0.0\n")
	writeFile(t, dir, "ansible.cfg", "[defaults]\n")

	r, err := New(loadKB(t), dir).Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertToolDetected(t, r, "infrastructure", "Helm")
	assertToolDetected(t, r, "infrastructure", "Ansible")
}

func TestGradleJavaGroovyDSL(t *testing.T) {
	// Regression for #84: with build.gradle in app/ and source under
	// app/src/main/java/<pkg>/, both Java and Gradle must be detected.
	r := runOn(t, "../testdata/gradle-java-groovy-dsl")

	if len(r.Languages) == 0 || r.Languages[0].Name != "Java" {
		t.Fatalf("expected Java language, got %v", languageNames(r))
	}
	for _, l := range r.Languages {
		if l.Name == "Groovy" {
			t.Errorf("did not expect Groovy language for build script only, got %v", languageNames(r))
		}
	}
	if !slices.Contains(packageManagerNames(r), "Gradle") {
		t.Errorf("expected Gradle package manager, got %v", packageManagerNames(r))
	}
}

func TestScanDepthOverride(t *testing.T) {
	engine := New(loadKB(t), "../testdata/gradle-java-groovy-dsl")
	engine.ScanDepth = 2
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, l := range r.Languages {
		if l.Name == "Java" {
			t.Errorf("expected ScanDepth=2 to miss app/src/main/java/..., got %v", languageNames(r))
		}
	}
}

func TestNewUsesDefaultScanBounds(t *testing.T) {
	engine := New(loadKB(t), t.TempDir())
	if engine.ScanDepth != DefaultScanDepth {
		t.Errorf("ScanDepth = %d, want %d", engine.ScanDepth, DefaultScanDepth)
	}
	if engine.ScanLimit != DefaultScanLimit {
		t.Errorf("ScanLimit = %d, want %d", engine.ScanLimit, DefaultScanLimit)
	}
	if engine.LineCountTimeout != DefaultLineCountTimeout {
		t.Errorf("LineCountTimeout = %s, want %s", engine.LineCountTimeout, DefaultLineCountTimeout)
	}
}

func TestRunRejectsNegativeScanBounds(t *testing.T) {
	tests := []struct {
		name string
		set  func(*Engine)
		want string
	}{
		{name: "depth", set: func(engine *Engine) { engine.ScanDepth = -1 }, want: "scan depth"},
		{name: "limit", set: func(engine *Engine) { engine.ScanLimit = -1 }, want: "scan limit"},
		{
			name: "line count timeout",
			set:  func(engine *Engine) { engine.LineCountTimeout = -time.Second },
			want: "line count timeout",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			engine := New(loadKB(t), t.TempDir())
			tt.set(engine)
			if _, err := engine.Run(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Run() error = %v, want an error containing %q", err, tt.want)
			}
		})
	}
}

func TestRecursiveGlobHonorsDefaultDepth(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "pipelines/example/Snakefile", "rule all:\n")
	deep := filepath.Join(
		"one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "asv.conf.json",
	)
	writeProjectFile(t, dir, deep, "{}\n")

	engine := New(loadKB(t), dir)
	if !engine.recursiveGlob("**/Snakefile") {
		t.Fatal("expected nested Snakefile within the default depth")
	}
	if engine.recursiveGlob("**/asv.conf.json") {
		t.Fatal("did not expect a file beyond the default depth")
	}

	unlimited := New(loadKB(t), dir)
	unlimited.ScanDepth = 0
	if !unlimited.recursiveGlob("**/asv.conf.json") {
		t.Fatal("expected ScanDepth=0 to remove the depth bound")
	}
}

func TestRecursiveGlobHonorsScanLimit(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "nested/Snakefile", "rule all:\n")

	engine := New(loadKB(t), dir)
	engine.ScanLimit = 1
	if engine.recursiveGlob("**/Snakefile") {
		t.Fatal("did not expect a file beyond the scan entry limit")
	}
	if !engine.scanTruncated {
		t.Fatal("expected the scan to report truncation")
	}
	if engine.scanEntries != engine.ScanLimit {
		t.Fatalf("scan entries = %d, want %d", engine.scanEntries, engine.ScanLimit)
	}

	unlimited := New(loadKB(t), dir)
	unlimited.ScanLimit = 0
	if !unlimited.recursiveGlob("**/Snakefile") {
		t.Fatal("expected ScanLimit=0 to remove the entry bound")
	}
}

func TestIncludeSubmodules(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	deep := initGitProject(t, map[string]string{
		"Cargo.toml": "[package]\nname = \"deep\"\nversion = \"0.1.0\"\n",
		"src/lib.rs": "pub fn deep() {}\n",
	})
	native := initGitProject(t, map[string]string{
		"CMakeLists.txt":       "cmake_minimum_required(VERSION 3.20)\nproject(native C)\n",
		"deps/local/source.jl": "module LocalDependency\nend\n",
		"go.mod":               "module example.com/native\n\ngo 1.22\n\nrequire github.com/google/uuid v1.6.0\n",
		"native.go":            "package native\n",
		"src/native.c":         "int native(void) { return 0; }\n",
	})
	addGitSubmodule(t, native, deep, "third_party/deep")

	parent := initGitProject(t, map[string]string{
		"main.py":        "print('example')\n",
		"pyproject.toml": "[project]\nname = \"example\"\nversion = \"1.0.0\"\n",
	})
	addGitSubmodule(t, parent, native, "vendor/native")
	gitFixtureCommand(t, parent, "-c", "protocol.file.allow=always", "submodule", "update", "--init", "--recursive")
	writeProjectFile(t, parent, "vendor/unrelated/noise.f90", "program noise\nend program noise\n")
	gitFixtureCommand(t, parent, "add", "vendor/unrelated/noise.f90")
	gitFixtureCommand(t, parent, "commit", "-q", "-m", "add unrelated vendor file")
	installSubmoduleSCC(t)

	withoutEngine := New(loadKB(t), parent)
	withoutEngine.LineCountTimeout = 0
	without, err := withoutEngine.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	assertToolDetected(t, without, "dependency_bot", "Git Submodules")
	for _, name := range []string{"C", "Go", "Julia", "Rust", "Fortran"} {
		if slices.Contains(languageNames(without), name) {
			t.Errorf("default scan included %s from a submodule or vendor directory", name)
		}
	}
	if without.Lines == nil || without.Lines.Source != lineCounterSCC || without.Lines.ByLanguage["C"] != 0 {
		t.Errorf("default line counts should exclude submodule C source, got %+v", without.Lines)
	}

	tooShallow := New(loadKB(t), parent)
	tooShallow.IncludeSubmodules = true
	tooShallow.ScanDepth = 1
	tooShallow.LineCountTimeout = 0
	shallowReport, err := tooShallow.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	for _, name := range []string{"C", "Go", "Julia", "Rust"} {
		if slices.Contains(languageNames(shallowReport), name) {
			t.Errorf("ScanDepth=1 included %s below vendor/native", name)
		}
	}

	engine := New(loadKB(t), parent)
	engine.IncludeSubmodules = true
	engine.ScanDepth = 5
	engine.LineCountTimeout = 0
	with, err := engine.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	for _, name := range []string{"C", "Go", "Julia", "Rust"} {
		if !slices.Contains(languageNames(with), name) {
			t.Errorf("included submodule languages = %v, want %s", languageNames(with), name)
		}
	}
	if slices.Contains(languageNames(with), "Fortran") {
		t.Errorf("submodule scan included unrelated vendored source: %v", languageNames(with))
	}
	assertToolDetected(t, with, "build", "CMake")
	if !slices.Contains(packageManagerNames(with), "Go Modules") {
		t.Errorf("package managers = %v, want Go Modules", packageManagerNames(with))
	}
	if !slices.ContainsFunc(with.Manifests, func(manifest brief.ManifestInfo) bool {
		return manifest.Path == "vendor/native/go.mod" && manifest.Ecosystem == "golang"
	}) {
		t.Errorf("manifests should include vendor/native/go.mod, got %+v", with.Manifests)
	}
	if !slices.ContainsFunc(with.Manifests, func(manifest brief.ManifestInfo) bool {
		return manifest.Path == "vendor/native/third_party/deep/Cargo.toml" && manifest.Ecosystem == "cargo"
	}) {
		t.Errorf("manifests should include the recursive submodule Cargo.toml, got %+v", with.Manifests)
	}
	if !slices.ContainsFunc(with.Dependencies, func(dependency brief.DepInfo) bool {
		return dependency.Name == "github.com/google/uuid"
	}) {
		t.Errorf("dependencies should include the submodule Go dependency, got %+v", with.Dependencies)
	}
	for _, want := range []string{"vendor/native/src", "vendor/native/third_party/deep/src"} {
		if with.Layout == nil || !slices.Contains(with.Layout.SourceDirs, want) {
			t.Errorf("source directories = %+v, want %q", with.Layout, want)
		}
	}
	if with.Lines == nil || with.Lines.Source != lineCounterSCC || with.Lines.ByLanguage["C"] == 0 {
		t.Errorf("line counts should include submodule C source, got %+v", with.Lines)
	}
}

func TestIncludeSubmodulesHonorsExplicitSkip(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	native := initGitProject(t, map[string]string{"native.c": "int native(void) { return 0; }\n"})
	parent := initGitProject(t, map[string]string{"main.py": "print('example')\n"})
	addGitSubmodule(t, parent, native, "vendor/native")

	engine := New(loadKB(t), parent)
	engine.IncludeSubmodules = true
	engine.SkipDirs = []string{"vendor"}
	report, err := engine.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if slices.Contains(languageNames(report), "C") {
		t.Errorf("explicit vendor skip included C: %v", languageNames(report))
	}
}

func installSubmoduleSCC(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	helperName := lineCounterSCC
	if runtime.GOOS == "windows" {
		helperName += ".exe"
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	helperPath := filepath.Join(dir, helperName)
	if runtime.GOOS == "windows" {
		data, err := os.ReadFile(executable)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(helperPath, data, 0o755); err != nil {
			t.Fatal(err)
		}
	} else if err := os.Link(executable, helperPath); err != nil {
		t.Fatal(err)
	}
	t.Setenv(lineCounterHelperEnv, "1")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestIncludeSubmodulesSkipsUninitializedCheckout(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	native := initGitProject(t, map[string]string{"native.c": "int native(void) { return 0; }\n"})
	parent := initGitProject(t, map[string]string{"main.py": "print('example')\n"})
	addGitSubmodule(t, parent, native, "modules/native")
	checkout := filepath.Join(t.TempDir(), "checkout")
	gitFixtureCommand(t, ".", "clone", "-q", parent, checkout)

	engine := New(loadKB(t), checkout)
	engine.IncludeSubmodules = true
	report, err := engine.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	assertToolDetected(t, report, "dependency_bot", "Git Submodules")
	if slices.Contains(languageNames(report), "C") {
		t.Errorf("uninitialized submodule contributed a language: %v", languageNames(report))
	}
}

func TestIncludeSubmodulesHonorsScanLimitWhileReadingGitmodules(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	dir := t.TempDir()
	writeProjectFile(t, dir, ".gitmodules", `[submodule "one"]
	path = modules/one
	url = ../one
[submodule "two"]
	path = modules/two
	url = ../two
[submodule "three"]
	path = modules/three
	url = ../three
`)
	engine := New(loadKB(t), dir)
	engine.IncludeSubmodules = true
	engine.ScanLimit = 2
	report, err := engine.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !report.Stats.ScanTruncated {
		t.Fatal("expected .gitmodules entries to respect the scan limit")
	}
}

func TestDefaultScanIgnoresSubmoduleEntryBudget(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, ".gitmodules", `[submodule "one"]
	path = modules/one
	url = ../one
[submodule "two"]
	path = modules/two
	url = ../two
[submodule "three"]
	path = modules/three
	url = ../three
[submodule "four"]
	path = modules/four
	url = ../four
[submodule "five"]
	path = modules/five
	url = ../five
`)
	writeProjectFile(t, dir, "README.md", "example\n")
	writeProjectFile(t, dir, "src/main.go", "package example\n")

	engine := New(loadKB(t), dir)
	engine.ScanLimit = 4
	report, err := engine.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if report.Stats.ScanTruncated {
		t.Fatal("default scan was truncated by .gitmodules entries")
	}
	if !slices.Contains(languageNames(report), "Go") {
		t.Errorf("languages = %v, want Go", languageNames(report))
	}
}

func TestTrackedSubmodulesHonorScanDepth(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	native := initGitProject(t, map[string]string{"native.c": "int native(void) { return 0; }\n"})
	parent := initGitProject(t, map[string]string{"main.py": "print('example')\n"})
	addGitSubmodule(t, parent, native, "one/two/native")

	engine := New(loadKB(t), parent)
	engine.IncludeSubmodules = true
	engine.TrackedOnly = true
	engine.ScanDepth = 1
	if _, err := engine.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	submoduleFile := filepath.Join("one", "two", "native", "native.c")
	if engine.tracked[submoduleFile] {
		t.Errorf("tracked files include out-of-depth submodule file %q", submoduleFile)
	}
}

func TestIncludeSubmodulesRejectsUnavailableWorktrees(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	tests := []struct {
		name      string
		configure func(*testing.T, string)
	}{
		{
			name: "stale gitdir",
			configure: func(t *testing.T, root string) {
				writeProjectFile(t, root, "modules/native/.git", "gitdir: ../missing\n")
			},
		},
		{
			name: "standalone repository",
			configure: func(t *testing.T, root string) {
				gitFixtureCommand(t, filepath.Join(root, "modules/native"), "init", "-q")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeProjectFile(t, dir, ".gitmodules", `[submodule "native"]
	path = modules/native
	url = ../native
`)
			writeProjectFile(t, dir, "modules/native/native.c", "int native(void) { return 0; }\n")
			tt.configure(t, dir)

			engine := New(loadKB(t), dir)
			engine.IncludeSubmodules = true
			report, err := engine.Run()
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if slices.Contains(languageNames(report), "C") {
				t.Errorf("unavailable submodule contributed a language: %v", languageNames(report))
			}
		})
	}
}

func TestTrackedOnlyIgnoresDepthOfUntrackedDirectories(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "one/tracked.go", "package example\n")
	writeProjectFile(t, dir, "one/two/untracked.go", "package example\n")

	engine := New(loadKB(t), dir)
	engine.ScanDepth = 1
	engine.TrackedOnly = true
	engine.tracked = map[string]bool{filepath.Join("one", "tracked.go"): true}
	engine.trackedDirs = map[string]bool{"one": true}
	engine.loadProjectFiles()

	if engine.scanDepthTruncated {
		t.Fatal("untracked directories must not mark a tracked-only scan as depth-truncated")
	}
}

func languageNames(r *brief.Report) []string {
	names := make([]string, 0, len(r.Languages))
	for _, l := range r.Languages {
		names = append(names, l.Name)
	}
	return names
}

func TestSafeReadFileSymlinks(t *testing.T) {
	t.Run("internal target with symlinked root", func(t *testing.T) {
		parent := t.TempDir()
		realRoot := filepath.Join(parent, "project")
		if err := os.Mkdir(realRoot, 0o755); err != nil {
			t.Fatal(err)
		}
		writeProjectFile(t, realRoot, "real_go.mod", "module example.com/internal\n")

		linkedRoot := filepath.Join(parent, "linked-project")
		if err := os.Symlink(realRoot, linkedRoot); err != nil {
			t.Skipf("creating root symlink: %v", err)
		}
		if err := os.Symlink("real_go.mod", filepath.Join(realRoot, "go.mod")); err != nil {
			t.Skipf("creating file symlink: %v", err)
		}

		assertSafeRead(t, New(nil, linkedRoot), "go.mod", "module example.com/internal\n")
	})

	t.Run("internal target with relative symlinked root", func(t *testing.T) {
		parent := t.TempDir()
		realRoot := filepath.Join(parent, "project")
		if err := os.Mkdir(realRoot, 0o755); err != nil {
			t.Fatal(err)
		}
		writeProjectFile(t, realRoot, "real_go.mod", "module example.com/relative\n")
		if err := os.Symlink("real_go.mod", filepath.Join(realRoot, "go.mod")); err != nil {
			t.Skipf("creating file symlink: %v", err)
		}

		linkedRoot := filepath.Join(parent, "linked-project")
		if err := os.Symlink("project", linkedRoot); err != nil {
			t.Skipf("creating root symlink: %v", err)
		}
		t.Chdir(parent)

		assertSafeRead(t, New(nil, "linked-project"), "go.mod", "module example.com/relative\n")
	})

	t.Run("external target", func(t *testing.T) {
		root := t.TempDir()
		externalRoot := t.TempDir()
		writeProjectFile(t, externalRoot, "external.mod", "module example.com/external\n")
		if err := os.Symlink(filepath.Join(externalRoot, "external.mod"), filepath.Join(root, "go.mod")); err != nil {
			t.Skipf("creating file symlink: %v", err)
		}

		data, err := New(nil, root).safeReadFile("go.mod")
		if err == nil || !strings.Contains(err.Error(), "symlink escapes project root") {
			t.Fatalf("safeReadFile error = %v, want symlink escape error", err)
		}
		if data != nil {
			t.Errorf("safeReadFile returned %q for external target, want no data", data)
		}
	})

	t.Run("regular file", func(t *testing.T) {
		root := t.TempDir()
		writeProjectFile(t, root, "go.mod", "module example.com/regular\n")

		assertSafeRead(t, New(nil, root), "go.mod", "module example.com/regular\n")
	})
}

func assertSafeRead(t *testing.T, e *Engine, path, want string) {
	t.Helper()
	data, err := e.safeReadFile(path)
	if err != nil {
		t.Fatalf("safeReadFile: %v", err)
	}
	if got := string(data); got != want {
		t.Errorf("safeReadFile returned %q, want %q", got, want)
	}
}

func writeProjectFile(t *testing.T, dir, path, content string) {
	t.Helper()
	full := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func initGitProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	gitFixtureCommand(t, dir, "init", "-q")
	gitFixtureCommand(t, dir, "config", "user.name", "Test")
	gitFixtureCommand(t, dir, "config", "user.email", "test@example.com")
	for name, content := range files {
		writeProjectFile(t, dir, name, content)
	}
	gitFixtureCommand(t, dir, "add", ".")
	gitFixtureCommand(t, dir, "commit", "-q", "-m", "initial")
	return dir
}

func addGitSubmodule(t *testing.T, parent, child, path string) {
	t.Helper()
	gitFixtureCommand(t, parent, "-c", "protocol.file.allow=always", "submodule", "add", "-q", child, path)
	gitFixtureCommand(t, parent, "commit", "-q", "-m", "add submodule")
}

func gitFixtureCommand(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func runOn(t *testing.T, dir string) *brief.Report {
	t.Helper()
	r, err := New(loadKB(t), dir).Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return r
}

func packageManagerNames(r *brief.Report) []string {
	names := make([]string, 0, len(r.PackageManagers))
	for _, pm := range r.PackageManagers {
		names = append(names, pm.Name)
	}
	return names
}

func TestPythonPackageManagerManifests(t *testing.T) {
	cases := []struct {
		name    string
		file    string
		content string
		want    string
	}{
		{"setup.py", "setup.py", "from setuptools import setup\nsetup()\n", "setuptools"},
		{"setup.cfg", "setup.cfg", "[metadata]\nname = x\n", "setuptools"},
		{"pyproject setuptools", "pyproject.toml", "[build-system]\nrequires = [\"setuptools\"]\n", "setuptools"},
		{"pyproject hatchling", "pyproject.toml", "[build-system]\nbuild-backend = \"hatchling.build\"\n", "Hatch"},
		{"pyproject flit", "pyproject.toml", "[build-system]\nrequires = [\"flit_core\"]\n", "Flit"},
		{"Pipfile", "Pipfile", "[packages]\n", "Pipenv"},
		{"requirements.txt", "requirements.txt", "requests\n", "pip"},
		{"requirements-dev.txt", "requirements-dev.txt", "pytest\n", "pip"},
		{"pyproject PEP 621", "pyproject.toml", "[project]\nname = \"x\"\ndependencies = [\"requests\"]\n", "pip"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeProjectFile(t, dir, "main.py", "")
			writeProjectFile(t, dir, tc.file, tc.content)
			r := runOn(t, dir)
			got := packageManagerNames(r)
			found := false
			for _, n := range got {
				if n == tc.want {
					found = true
				}
			}
			if !found {
				t.Errorf("manifest %s: want %q in package managers, got %v", tc.file, tc.want, got)
			}
		})
	}
}

func TestPipFallback(t *testing.T) {
	const project = "[project]\nname = \"demo\"\nversion = \"0.1.0\"\ndependencies = [\"fastapi\"]\n"
	cases := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{"nested Cargo crate", map[string]string{
			"pyproject.toml":       project,
			"src-tauri/Cargo.toml": "[package]\nname = \"demo\"\nversion = \"0.1.0\"\n",
			"src-tauri/src/lib.rs": "",
		}, []string{"Cargo", "pip"}},
		{"unknown build backend", map[string]string{
			"pyproject.toml": project + "[build-system]\nrequires = [\"sipbuild\"]\n",
		}, []string{"pip"}},
		{"uv lockfile", map[string]string{"pyproject.toml": project, "uv.lock": ""}, []string{"uv"}},
		{"PDM table", map[string]string{"pyproject.toml": project + "[tool.pdm]\n"}, []string{"PDM"}},
		{"Hatch backend", map[string]string{
			"pyproject.toml": project + "[build-system]\nrequires = [\"hatchling\"]\n",
		}, []string{"Hatch"}},
		{"Poetry backend", map[string]string{
			"pyproject.toml": project + "[tool.poetry.group.dev.dependencies]\npytest = \"*\"\n[build-system]\nrequires = [\"poetry-core\"]\n",
		}, []string{"Poetry"}},
		{"uv backend", map[string]string{
			"pyproject.toml": project + "[build-system]\nrequires = [\"uv_build\"]\n",
		}, []string{"uv"}},
		{"PDM backend", map[string]string{
			"pyproject.toml": project + "[build-system]\nrequires = [\"pdm-backend\"]\n",
		}, []string{"PDM"}},
		{"no dependencies", map[string]string{"pyproject.toml": "[project]\nname = \"demo\"\n"}, nil},
		{"tool settings only", map[string]string{"pyproject.toml": "[tool.ruff]\n"}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeProjectFile(t, dir, "main.py", "")
			for file, content := range tc.files {
				writeProjectFile(t, dir, file, content)
			}
			got := packageManagerNames(runOn(t, dir))
			slices.Sort(got)
			if !slices.Equal(got, tc.want) {
				t.Errorf("package managers = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPythonFromDevRequirementsOnly(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "requirements-dev.txt", "pytest\n")
	if got := packageManagerNames(runOn(t, dir)); !slices.Equal(got, []string{"pip"}) {
		t.Errorf("package managers = %v, want pip", got)
	}
}

func TestPipFallbackCommand(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "main.py", "")
	writeProjectFile(t, dir, "pyproject.toml", "[project]\nname = \"demo\"\ndependencies = [\"fastapi\"]\n")
	writeProjectFile(t, dir, "requirements-dev.txt", "pytest\n")
	for _, want := range []string{"pip install -e .", "pip install -r requirements.txt"} {
		managers := runOn(t, dir).PackageManagers
		if len(managers) != 1 || managers[0].Name != "pip" || managers[0].Command.Run != want {
			t.Errorf("package managers = %+v, want only pip with %q", managers, want)
		}
		writeProjectFile(t, dir, "requirements.txt", "fastapi\n")
	}
}

func TestPipCommandWithoutRequirementsTxt(t *testing.T) {
	const setuptools = "[build-system]\nrequires = [\"setuptools\"]\n"
	cases := []struct {
		name     string
		files    []string
		wantRun  string
		wantFile string
	}{
		{"dev requirements", []string{"requirements-dev.txt"}, "pip install -r requirements-dev.txt", "requirements-dev.txt"},
		{"first of several", []string{"requirements/test.txt", "requirements/base.txt"}, "pip install -r requirements/base.txt", "requirements/base.txt"},
		{"requirements.txt", []string{"requirements-dev.txt", "requirements.txt"}, "pip install -r requirements.txt", "requirements.txt"},
		{"quoted name", []string{"requirements-a b.txt"}, "pip install -r 'requirements-a b.txt'", "requirements-a b.txt"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeProjectFile(t, dir, "pyproject.toml", setuptools)
			for _, file := range tc.files {
				writeProjectFile(t, dir, file, "pytest\n")
			}
			managers := runOn(t, dir).PackageManagers
			i := slices.IndexFunc(managers, func(d brief.Detection) bool { return d.Name == "pip" })
			if len(managers) != 2 || i < 0 {
				t.Fatalf("package managers = %+v, want setuptools and pip", managers)
			}
			if got := managers[i].Command.Run; got != tc.wantRun {
				t.Errorf("command = %q, want %q", got, tc.wantRun)
			}
			if got := managers[i].ConfigFiles; !slices.Equal(got, []string{tc.wantFile}) {
				t.Errorf("config files = %v, want [%s]", got, tc.wantFile)
			}
		})
	}
}

func TestPipWithoutRunCommand(t *testing.T) {
	knowledgeBase := loadKB(t)
	knowledgeBase.ByName["pip"].Commands.Run = ""
	dir := t.TempDir()
	writeProjectFile(t, dir, "requirements-dev.txt", "pytest\n")
	r, err := New(knowledgeBase, dir).Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := brief.Command{Run: "pip install -r requirements-dev.txt", Source: brief.SourceKnowledgeBase}
	if len(r.PackageManagers) != 1 || r.PackageManagers[0].Command == nil || !reflect.DeepEqual(*r.PackageManagers[0].Command, want) {
		t.Errorf("package managers = %+v, want only pip with %+v", r.PackageManagers, want)
	}
}

func TestPipFallbackStats(t *testing.T) {
	stats := func(files map[string]string) brief.Stats {
		dir := t.TempDir()
		writeProjectFile(t, dir, "main.py", "")
		for file, content := range files {
			writeProjectFile(t, dir, file, content)
		}
		return runOn(t, dir).Stats
	}
	const project = "[project]\nname = \"demo\"\ndependencies = [\"demo-lib\"]\n"
	none := stats(map[string]string{"pyproject.toml": "[project]\nname = \"demo\"\n"})
	fallback := stats(map[string]string{"pyproject.toml": project})
	both := stats(map[string]string{"pyproject.toml": project, "requirements-dev.txt": "demo-lib\n"})
	requirements := stats(map[string]string{"requirements.txt": "demo-lib\n"})
	for name, got := range map[string]brief.Stats{"none": none, "fallback": fallback, "both": both} {
		if got.ToolsChecked != requirements.ToolsChecked {
			t.Errorf("%s: tools checked = %d, want %d", name, got.ToolsChecked, requirements.ToolsChecked)
		}
	}
	if fallback.ToolsMatched != none.ToolsMatched+1 || both.ToolsMatched != fallback.ToolsMatched {
		t.Errorf("tools matched = %d, %d with the fallback and %d with requirements-dev.txt too, want pip counted once",
			none.ToolsMatched, fallback.ToolsMatched, both.ToolsMatched)
	}
}

func TestTrackedOnlyIgnoresUntrackedPyproject(t *testing.T) {
	dir := initGitProject(t, map[string]string{"main.py": ""})
	writeProjectFile(t, dir, "pyproject.toml", "[project]\nname = \"demo\"\ndependencies = [\"fastapi\"]\n[tool.uv]\n")
	managers := func() []string {
		engine := New(loadKB(t), dir)
		engine.TrackedOnly = true
		r, err := engine.Run()
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		return packageManagerNames(r)
	}
	if got := managers(); len(got) != 0 {
		t.Errorf("package managers = %v with an untracked pyproject.toml, want none", got)
	}
	gitFixtureCommand(t, dir, "add", "pyproject.toml")
	if got := managers(); !slices.Equal(got, []string{"uv"}) {
		t.Errorf("package managers = %v with a tracked pyproject.toml, want uv", got)
	}
}

func TestPythonFlatLayout(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "setup.py", "")
	writeProjectFile(t, dir, "mypkg/__init__.py", "")
	writeProjectFile(t, dir, "mypkg/core.py", "")
	writeProjectFile(t, dir, "tests/test_core.py", "")
	writeProjectFile(t, dir, "docs/index.md", "")
	writeProjectFile(t, dir, "scripts/release.py", "")

	r := runOn(t, dir)
	if r.Layout == nil {
		t.Fatal("expected layout info")
	}
	if got := r.Layout.SourceDirs; len(got) != 1 || got[0] != "mypkg" {
		t.Errorf("source_dirs = %v, want [mypkg]", got)
	}
	for _, d := range r.Layout.SourceDirs {
		if d == "docs" || d == "scripts" || d == "tests" {
			t.Errorf("source_dirs should not include %q", d)
		}
	}
	foundTests := false
	for _, d := range r.Layout.TestDirs {
		if d == "tests" {
			foundTests = true
		}
	}
	if !foundTests {
		t.Error("expected tests/ in test_dirs")
	}
}

func TestSourceDirsIgnoreTextFiles(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "requirements.txt", "requests\n")
	writeProjectFile(t, dir, "mypkg/a.py", "")
	writeProjectFile(t, dir, "notes/a.txt", "notes\n")

	r := runOn(t, dir)
	if r.Layout == nil || !slices.Equal(r.Layout.SourceDirs, []string{"mypkg"}) {
		t.Errorf("layout = %+v, want source_dirs [mypkg]", r.Layout)
	}
}

func TestFlatLayoutSkippedWhenSrcExists(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "src/mypkg/__init__.py", "")
	writeProjectFile(t, dir, "helper/tool.py", "")

	r := runOn(t, dir)
	if r.Layout == nil {
		t.Fatal("expected layout info")
	}
	if got := r.Layout.SourceDirs; len(got) != 1 || got[0] != "src" {
		t.Errorf("source_dirs = %v, want [src]", got)
	}
}

func TestFlatLayoutNonPython(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "Gemfile", "source 'https://rubygems.org'\n")
	writeProjectFile(t, dir, "mygem/version.rb", "VERSION = '1.0'\n")
	writeProjectFile(t, dir, "examples/demo.rb", "")
	writeProjectFile(t, dir, "spec/mygem_spec.rb", "")

	r := runOn(t, dir)
	if r.Layout == nil {
		t.Fatal("expected layout info")
	}
	if got := r.Layout.SourceDirs; len(got) != 1 || got[0] != "mygem" {
		t.Errorf("source_dirs = %v, want [mygem]", got)
	}
}

func TestEmptyProject(t *testing.T) {
	engine := New(loadKB(t), "../testdata/empty-project")
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(r.Languages) != 0 {
		t.Errorf("expected no languages, got %v", r.Languages)
	}
	if len(r.PackageManagers) != 0 {
		t.Errorf("expected no package managers, got %v", r.PackageManagers)
	}
}

func TestKnowledgeBaseLoads(t *testing.T) {
	knowledgeBase := loadKB(t)

	if len(knowledgeBase.Tools) == 0 {
		t.Fatal("expected tools to be loaded")
	}

	ecosystems := knowledgeBase.AllEcosystems()
	if len(ecosystems) == 0 {
		t.Fatal("expected ecosystems to be loaded")
	}

	categories := knowledgeBase.Categories()
	if len(categories) == 0 {
		t.Fatal("expected categories to be loaded")
	}

	// Check that manifest files are loaded from config
	if len(knowledgeBase.ManifestFiles) == 0 {
		t.Fatal("expected manifest files to be loaded from _manifests.toml")
	}

	// Check that script sources are loaded
	if len(knowledgeBase.ScriptSources) == 0 {
		t.Fatal("expected script sources to be loaded")
	}

	// Check that resources are loaded
	if len(knowledgeBase.Resources) == 0 {
		t.Fatal("expected resources to be loaded")
	}
}

func TestGitSubmoduleManifestDependencies(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".gitmodules", `[submodule "lib/foo"]
	path = lib/foo
	url = https://github.com/example/foo.git
[submodule "vendor/bar"]
	path = vendor/bar
	url = git@github.com:example/bar.git
`)

	report := runOn(t, dir)
	wantManifest := brief.ManifestInfo{
		Ecosystem: "git",
		Path:      ".gitmodules",
		Kind:      "manifest",
	}
	if !slices.Contains(report.Manifests, wantManifest) {
		t.Errorf("manifests should contain %+v, got %+v", wantManifest, report.Manifests)
	}
	wantDependencies := map[string]string{
		"github.com/example/foo": "pkg:git/github.com/example/foo",
		"github.com/example/bar": "pkg:git/github.com/example/bar",
	}
	for name, purl := range wantDependencies {
		if !slices.ContainsFunc(report.Dependencies, func(dependency brief.DepInfo) bool {
			return dependency.Name == name && dependency.PURL == purl &&
				dependency.Scope == brief.ScopeRuntime && dependency.Direct
		}) {
			t.Errorf("dependencies should contain direct Git dependency %q, got %+v", name, report.Dependencies)
		}
	}
}

func TestNoEmptyToolNames(t *testing.T) {
	knowledgeBase := loadKB(t)

	for _, tool := range knowledgeBase.Tools {
		if tool.Tool.Name == "" {
			t.Errorf("tool with empty name loaded into knowledge base (category=%q)", tool.Tool.Category)
		}
	}
}

func TestNoDuplicateToolNames(t *testing.T) {
	knowledgeBase := loadKB(t)

	seen := make(map[string]string) // name -> first source path
	for _, tool := range knowledgeBase.Tools {
		if tool.Tool.Name == "" {
			continue
		}
		if prev, ok := seen[tool.Tool.Name]; ok {
			t.Errorf("duplicate tool name %q: first in %s, also in %s", tool.Tool.Name, prev, tool.Source)
		} else {
			seen[tool.Tool.Name] = tool.Source
		}
	}
}

func TestScriptPriority(t *testing.T) {
	engine := New(loadKB(t), "../testdata/ruby-project")
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Ruby project has Makefile with test: target and RSpec detected
	// The test tool's command should come from the project script
	tests, ok := r.Tools["test"]
	if !ok || len(tests) == 0 {
		t.Fatal("expected test tools")
	}

	// First test tool should have script-sourced command
	first := tests[0]
	if first.Command == nil {
		t.Fatal("expected command on first test tool")
	}
	if first.Command.Source != brief.SourceProjectScript {
		t.Errorf("expected source project_script, got %s", first.Command.Source)
	}
	if first.Command.Run != "make test" {
		t.Errorf("expected 'make test', got %s", first.Command.Run)
	}
	if first.Command.InferredTool == "" {
		t.Error("expected inferred_tool to be set")
	}
}

func TestKeyExists(t *testing.T) {
	knowledgeBase := loadKB(t)
	engine := New(knowledgeBase, "../testdata/node-project")

	// package.json has a top-level "jest" key check via key_exists
	// and also has devDependencies with jest, so it should be detected
	matched := engine.hasKey("package.json", []string{"scripts.test"})
	if !matched {
		t.Error("expected key_exists to match scripts.test in package.json")
	}

	matched = engine.hasKey("package.json", []string{"scripts.nonexistent"})
	if matched {
		t.Error("expected key_exists to not match scripts.nonexistent")
	}

	matched = engine.hasKey("nonexistent.json", []string{"anything"})
	if matched {
		t.Error("expected key_exists to not match nonexistent file")
	}
}

func TestShouldSkipDir(t *testing.T) {
	engine := New(loadKB(t), "../testdata/empty-project")

	tests := []struct {
		name string
		skip bool
	}{
		{"node_modules", true},
		{"vendor", true},
		{".git", true},
		{"coverage", true},
		{"src", false},
		{"lib", false},
		{"app", false},
	}

	for _, tt := range tests {
		if got := engine.shouldSkipDirPath(filepath.Join(engine.Root, tt.name)); got != tt.skip {
			t.Errorf("shouldSkipDirPath(%q) = %v, want %v", tt.name, got, tt.skip)
		}
	}
}

func TestDepsDirectorySkip(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	gitInit := func(t *testing.T, dir string) {
		t.Helper()
		cmd := exec.Command("git", "init", "-q")
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git init: %v\n%s", err, out)
		}
	}

	t.Run("tracked files without Mix", func(t *testing.T) {
		dir := t.TempDir()
		gitInit(t, dir)
		writeProjectFile(t, dir, "deps/crates/example/src/lib.rs", "pub fn fixture() {}\n")
		cmd := exec.Command("git", "add", "deps/crates/example/src/lib.rs")
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git add: %v\n%s", err, out)
		}

		engine := New(loadKB(t), dir)
		if engine.shouldSkipDirPath(filepath.Join(dir, "deps")) {
			t.Error("deps with tracked files and no sibling mix.exs should be scanned")
		}
	})

	t.Run("untracked files", func(t *testing.T) {
		dir := t.TempDir()
		gitInit(t, dir)
		writeProjectFile(t, dir, "deps/example/lib.ex", "defmodule Example do\nend\n")

		engine := New(loadKB(t), dir)
		if !engine.shouldSkipDirPath(filepath.Join(dir, "deps")) {
			t.Error("deps with no tracked files should be skipped")
		}
	})

	t.Run("Mix sibling", func(t *testing.T) {
		dir := t.TempDir()
		writeProjectFile(t, dir, "mix.exs", "defmodule Example.MixProject do\nend\n")
		writeProjectFile(t, dir, "deps/example/lib.ex", "defmodule Example do\nend\n")

		engine := New(loadKB(t), dir)
		if !engine.shouldSkipDirPath(filepath.Join(dir, "deps")) {
			t.Error("deps with a sibling mix.exs should be skipped")
		}
	})
}

func TestSCCArgsIncludeResolvedSkipDirs(t *testing.T) {
	dir := t.TempDir()
	engine := New(loadKB(t), dir)
	engine.SkipDirs = []string{"generated"}
	args := engine.sccArgs(dir, "")

	excludeIndex := slices.Index(args, "--exclude-dir")
	if excludeIndex == -1 || excludeIndex+1 >= len(args) {
		t.Fatalf("scc args missing --exclude-dir: %v", args)
	}
	excluded := strings.Split(args[excludeIndex+1], ",")
	for _, want := range []string{"node_modules", "target", "vendor", "generated"} {
		if !slices.Contains(excluded, want) {
			t.Errorf("scc exclusions should contain %q, got %v", want, excluded)
		}
	}
	if slices.Contains(excluded, "deps") {
		t.Errorf("scc exclusions should not contain deps without a Mix project, got %v", excluded)
	}

	writeProjectFile(t, dir, "mix.exs", "defmodule Example.MixProject do\nend\n")
	if err := os.Mkdir(filepath.Join(dir, "deps"), 0o755); err != nil {
		t.Fatal(err)
	}
	engine = New(loadKB(t), dir)
	args = engine.sccArgs(dir, "")
	excludeIndex = slices.Index(args, "--exclude-dir")
	excluded = strings.Split(args[excludeIndex+1], ",")
	if !slices.Contains(excluded, "deps") {
		t.Errorf("scc exclusions should contain Mix deps, got %v", excluded)
	}
}

func TestSCCArgsResolveDepsFromRelativeRoot(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(cwd, "brief-relative-root-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Errorf("RemoveAll: %v", err)
		}
	})
	gitFixtureCommand(t, dir, "init", "-q")
	writeProjectFile(t, dir, "deps/example/lib.ex", "defmodule Example do\nend\n")
	relativeRoot, err := filepath.Rel(cwd, dir)
	if err != nil {
		t.Fatal(err)
	}
	absRoot, err := filepath.Abs(relativeRoot)
	if err != nil {
		t.Fatal(err)
	}

	engine := New(loadKB(t), relativeRoot)
	args := engine.sccArgs(absRoot, "")
	excludeIndex := slices.Index(args, "--exclude-dir")
	if excludeIndex == -1 || excludeIndex+1 >= len(args) {
		t.Fatalf("scc args missing --exclude-dir: %v", args)
	}
	excluded := strings.Split(args[excludeIndex+1], ",")
	if !slices.Contains(excluded, "deps") {
		t.Errorf("scc exclusions should contain deps for a relative root, got %v", excluded)
	}
}

func TestTokeiArgsIncludeResolvedSkipDirsAndSubmodules(t *testing.T) {
	dir := t.TempDir()
	engine := New(loadKB(t), dir)
	engine.SkipDirs = []string{"generated"}
	engine.submodulesLoaded = true
	engine.submodules = []submoduleInfo{{Path: "modules/native"}}
	args := engine.tokeiArgs(dir, "")

	var excluded []string
	for i, arg := range args {
		if arg == "--exclude" && i+1 < len(args) {
			excluded = append(excluded, args[i+1])
		}
	}
	for _, want := range []string{"generated/", "modules/native/", "vendor/"} {
		if !slices.Contains(excluded, want) {
			t.Errorf("tokei exclusions should contain %q, got %v", want, excluded)
		}
	}
}

func TestDetectSelf(t *testing.T) {
	dir := t.TempDir()
	gomod := "module github.com/git-pkgs/brief\n\ngo 1.22.0\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0o644); err != nil {
		t.Fatal(err)
	}

	r, err := New(loadKB(t), dir).Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertToolDetected(t, r, "introspection", "brief")
}

func TestDetectSelfNotTriggeredOnOtherGoProjects(t *testing.T) {
	r, err := New(loadKB(t), "../testdata/go-project").Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := r.Tools["introspection"]; ok {
		t.Error("introspection category should not appear for non-brief go projects")
	}
}

func TestTaskRunnerDetection(t *testing.T) {
	cases := []struct {
		name     string
		files    map[string]string
		category string
		command  string
	}{
		{
			name:     "Just",
			files:    map[string]string{"justfile": "default:\n\techo hi\n"},
			category: "build",
			command:  "just --list",
		},
		{
			name:     "Task",
			files:    map[string]string{"Taskfile.yml": "version: '3'\ntasks:\n  hello:\n    cmds: [echo hi]\n"},
			category: "build",
			command:  "task --list-all",
		},
		{
			name:     "Pixi",
			files:    map[string]string{"pixi.toml": "[project]\nname = \"x\"\n"},
			category: "environment",
			command:  "pixi install",
		},
		{
			name: "Spin",
			files: map[string]string{
				"x.py":           "x = 1\n",
				"pyproject.toml": "[project]\nname = \"x\"\n[tool.spin]\npackage = \"x\"\n",
			},
			category: "build",
			command:  "spin",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, body := range tc.files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			r, err := New(loadKB(t), dir).Run()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			assertToolDetected(t, r, tc.category, tc.name)
			for _, d := range r.Tools[tc.category] {
				if d.Name == tc.name {
					if d.Command == nil || d.Command.Run != tc.command {
						t.Errorf("expected command %q, got %v", tc.command, d.Command)
					}
				}
			}
		})
	}
}

func TestInvokeDetection(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "foo.py"), []byte("x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tasks := "from invoke import task\n\n@task\ndef build(c):\n    c.run('true')\n"
	if err := os.WriteFile(filepath.Join(dir, "tasks.py"), []byte(tasks), 0o644); err != nil {
		t.Fatal(err)
	}

	r, err := New(loadKB(t), dir).Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertToolDetected(t, r, "build", "Invoke")
	for _, d := range r.Tools["build"] {
		if d.Name == "Invoke" {
			if d.Command == nil || d.Command.Run != "invoke --list" {
				t.Errorf("expected 'invoke --list' command, got %v", d.Command)
			}
		}
	}

	// A tasks.py that doesn't import invoke should not trigger detection.
	celery := "from celery import shared_task\n\n@shared_task\ndef foo():\n    pass\n"
	if err := os.WriteFile(filepath.Join(dir, "tasks.py"), []byte(celery), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err = New(loadKB(t), dir).Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, d := range r.Tools["build"] {
		if d.Name == "Invoke" {
			t.Error("tasks.py without invoke import should not trigger Invoke detection")
		}
	}
}

func TestGlobIgnoresDirectories(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"NEWS.d", "scratch.js"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	r, err := New(loadKB(t), dir).Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, lang := range r.Languages {
		if lang.Name == "D" || lang.Name == "JavaScript" {
			t.Errorf("directory with source extension should not trigger %s detection", lang.Name)
		}
	}
	if len(r.Languages) == 0 || r.Languages[0].Name != "Go" {
		t.Errorf("expected Go as primary language, got %v", r.Languages)
	}
}

func TestFileContainsGlob(t *testing.T) {
	const marker = "native extension marker"

	t.Run("root file", func(t *testing.T) {
		dir := t.TempDir()
		writeProjectFile(t, dir, "example.gemspec", marker)

		if !New(loadKB(t), dir).contains("**/*.gemspec", []string{marker}) {
			t.Error("expected **/*.gemspec to inspect a root file")
		}
	})

	t.Run("nested file", func(t *testing.T) {
		dir := t.TempDir()
		writeProjectFile(t, dir, "lib/example.ex", marker)

		if !New(loadKB(t), dir).contains("**/*.ex", []string{marker}) {
			t.Error("expected **/*.ex to inspect a nested file")
		}
	})

	t.Run("multiple matches", func(t *testing.T) {
		dir := t.TempDir()
		writeProjectFile(t, dir, "src/a.rs", "near miss")
		writeProjectFile(t, dir, "src/b.rs", marker)

		engine := New(loadKB(t), dir)
		tool := &kb.ToolDef{
			Detect: kb.DetectInfo{
				FileContains: map[string][]string{"**/*.rs": {marker}},
			},
		}
		if got := engine.matchTool(tool); got != brief.ConfidenceHigh {
			t.Errorf("glob-backed file_contains confidence = %q, want %q", got, brief.ConfidenceHigh)
		}
	})

	t.Run("skipped directory", func(t *testing.T) {
		dir := t.TempDir()
		writeProjectFile(t, dir, "vendor/native.rs", marker)

		if New(loadKB(t), dir).contains("**/*.rs", []string{marker}) {
			t.Error("file_contains glob should not inspect skipped directories")
		}
	})

	t.Run("regular files only", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "native.rs"), 0o755); err != nil {
			t.Fatal(err)
		}

		if New(loadKB(t), dir).contains("**/*.rs", []string{marker}) {
			t.Error("file_contains glob should not inspect directories")
		}
	})

	t.Run("near miss", func(t *testing.T) {
		dir := t.TempDir()
		writeProjectFile(t, dir, "src/native.rs", "no matching content")
		writeProjectFile(t, dir, "notes.txt", marker)

		if New(loadKB(t), dir).contains("**/*.rs", []string{marker}) {
			t.Error("content in a non-matching file should not satisfy file_contains")
		}
	})

	t.Run("exact path", func(t *testing.T) {
		dir := t.TempDir()
		writeProjectFile(t, dir, "config/tool.toml", marker)

		if !New(loadKB(t), dir).contains("config/tool.toml", []string{marker}) {
			t.Error("exact file_contains path should retain its existing behavior")
		}
	})

	t.Run("bounded read", func(t *testing.T) {
		dir := t.TempDir()
		writeProjectFile(t, dir, "deploy/large.yaml", strings.Repeat("x", contentGlobReadLimit)+marker)

		if New(loadKB(t), dir).contains("**/*.yaml", []string{marker}) {
			t.Error("file_contains glob should not inspect content beyond its read limit")
		}
	})
}

func TestDirectoryGlobPattern(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "Foo.xcodeproj"), 0o755); err != nil {
		t.Fatal(err)
	}

	engine := New(loadKB(t), dir)
	if !engine.exists("*.xcodeproj/") {
		t.Error("expected *.xcodeproj/ to match Foo.xcodeproj directory")
	}
	if engine.exists("*.xcodeproj") {
		t.Error("*.xcodeproj without trailing slash should not match a directory")
	}
}

func TestTrackedOnly(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	dir := t.TempDir()
	gitCmd := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(name, body string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	gitCmd("init", "-q")
	write("main.go", "package main\n")
	write("go.mod", "module example.com/m\n\ngo 1.22\n")
	gitCmd("add", "main.go", "go.mod")
	gitCmd("commit", "-q", "-m", "init")

	// Untracked noise that would normally trigger npm/JS detection.
	write("package.json", `{"name":"x"}`)
	write("package-lock.json", `{"name":"x","lockfileVersion":3}`)
	write("htmlcov/index.html", "<html></html>")
	write("htmlcov/app.js", "var x = 1;")

	engine := New(loadKB(t), dir)
	engine.TrackedOnly = true
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	for _, lang := range r.Languages {
		if lang.Name == "JavaScript" {
			t.Errorf("untracked .js files should not trigger JavaScript detection, got languages: %v", langNames(r))
		}
	}
	for _, pm := range r.PackageManagers {
		if pm.Name == "npm" {
			t.Errorf("untracked package.json should not trigger npm detection, got package managers: %v", pmNames(r))
		}
	}
	if len(r.Languages) == 0 || r.Languages[0].Name != "Go" {
		t.Errorf("expected Go as primary language, got %v", langNames(r))
	}

	// Without TrackedOnly the untracked files should be picked up.
	engine = New(loadKB(t), dir)
	r, err = engine.Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	sawNpm := false
	for _, pm := range r.PackageManagers {
		if pm.Name == "npm" {
			sawNpm = true
		}
	}
	if !sawNpm {
		t.Errorf("expected npm to be detected without -tracked, got %v", pmNames(r))
	}
}

func TestTrackedOnlyNotARepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	engine := New(loadKB(t), dir)
	engine.TrackedOnly = true
	if _, err := engine.Run(); err == nil {
		t.Error("expected error when -tracked is used outside a git repository")
	}
}

func langNames(r *brief.Report) []string {
	names := make([]string, len(r.Languages))
	for i, l := range r.Languages {
		names[i] = l.Name
	}
	return names
}

func pmNames(r *brief.Report) []string {
	names := make([]string, len(r.PackageManagers))
	for i, p := range r.PackageManagers {
		names[i] = p.Name
	}
	return names
}

func assertToolDetected(t *testing.T, r *brief.Report, category, name string) {
	t.Helper()
	tools, ok := r.Tools[category]
	if !ok {
		t.Errorf("expected %s category in tools", category)
		return
	}
	for _, tool := range tools {
		if tool.Name == name {
			return
		}
	}
	t.Errorf("expected %s in %s category", name, category)
}

func assertToolNotDetected(t *testing.T, r *brief.Report, category, name string) {
	t.Helper()
	for _, tool := range r.Tools[category] {
		if tool.Name == name {
			t.Errorf("did not expect %s in %s category", name, category)
			return
		}
	}
}

func assertHighConfidenceToolDetected(
	t *testing.T,
	r *brief.Report,
	category string,
	name string,
) {
	t.Helper()
	for _, tool := range r.Tools[category] {
		if tool.Name != name {
			continue
		}
		if tool.Confidence != brief.ConfidenceHigh {
			t.Errorf("%s confidence = %q, want %q", name, tool.Confidence, brief.ConfidenceHigh)
		}
		return
	}
	t.Errorf("expected %s in %s category", name, category)
}
