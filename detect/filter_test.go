package detect

import (
	"slices"
	"testing"

	"github.com/git-pkgs/brief"
	"github.com/git-pkgs/brief/kb"
)

func TestFilterResources(t *testing.T) {
	res := &brief.ResourceInfo{
		Readme:    "README.md",
		Changelog: "CHANGELOG.md",
		License:   "LICENSE",
		Community: map[string]string{
			"contributing": "CONTRIBUTING.md",
			"codeowners":   ".github/CODEOWNERS",
		},
		Metadata: map[string]string{
			"funding": ".github/FUNDING.yml",
		},
		Agents: map[string]string{
			"agents": "AGENTS.md",
			"claude": "CLAUDE.md",
		},
	}
	fc := &filterContext{}
	out := fc.filterResources(res, []string{"README.md", ".github/FUNDING.yml", "CLAUDE.md"})
	if out == nil {
		t.Fatal("expected filtered resources")
	}
	if out.Readme != "README.md" {
		t.Errorf("readme = %q", out.Readme)
	}
	if out.Changelog != "" {
		t.Errorf("changelog should be filtered out, got %q", out.Changelog)
	}
	if len(out.Community) != 0 {
		t.Errorf("community should be empty, got %v", out.Community)
	}
	if out.Metadata["funding"] != ".github/FUNDING.yml" {
		t.Errorf("metadata.funding = %q", out.Metadata["funding"])
	}
	if out.Agents["claude"] != "CLAUDE.md" {
		t.Errorf("agents.claude = %q", out.Agents["claude"])
	}
	if _, ok := out.Agents["agents"]; ok {
		t.Errorf("agents.agents should be filtered out, got %v", out.Agents)
	}

	if fc.filterResources(res, []string{"main.go"}) != nil {
		t.Error("expected nil when no resources changed")
	}
}

func TestFilterTemplates(t *testing.T) {
	res := &brief.ResourceInfo{
		Templates: &brief.TemplateInfo{
			Issue: []string{
				".github/ISSUE_TEMPLATE/bug.md",
				".github/ISSUE_TEMPLATE/feature.yml",
			},
			PullRequest: []string{".github/PULL_REQUEST_TEMPLATE.md"},
			Config:      ".github/ISSUE_TEMPLATE/config.yml",
		},
	}
	fc := &filterContext{}

	out := fc.filterResources(res, []string{".github/ISSUE_TEMPLATE/bug.md"})
	if out == nil || out.Templates == nil {
		t.Fatal("expected filtered templates")
	}
	if len(out.Templates.Issue) != 1 || out.Templates.Issue[0] != ".github/ISSUE_TEMPLATE/bug.md" {
		t.Errorf("issue = %v", out.Templates.Issue)
	}
	if len(out.Templates.PullRequest) != 0 {
		t.Errorf("pull_request should be empty, got %v", out.Templates.PullRequest)
	}
	if out.Templates.Config != "" {
		t.Errorf("config should be empty, got %q", out.Templates.Config)
	}

	if fc.filterResources(res, []string{"main.go"}) != nil {
		t.Error("expected nil when no templates changed")
	}
}

func TestFilterSkills(t *testing.T) {
	skills := []brief.Skill{
		{Name: "pdf", Path: "skills/pdf/SKILL.md", Format: "claude"},
		{Name: "excel", Path: ".claude/skills/excel/SKILL.md", Format: "claude"},
	}
	fc := &filterContext{}

	out := fc.filterSkills(skills, []string{"skills/pdf/helper.py", "main.go"})
	if len(out) != 1 || out[0].Name != "pdf" {
		t.Errorf("expected only pdf skill, got %+v", out)
	}

	out = fc.filterSkills(skills, []string{".claude/skills/excel/SKILL.md"})
	if len(out) != 1 || out[0].Name != "excel" {
		t.Errorf("expected only excel skill, got %+v", out)
	}

	if got := fc.filterSkills(skills, []string{"main.go"}); got != nil {
		t.Errorf("expected nil when no skills changed, got %+v", got)
	}
}

func TestFilterByChangedFiles_Languages(t *testing.T) {
	knowledgeBase := loadKB(t)

	engine := New(knowledgeBase, "../testdata/go-project")
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Filter with only .go files changed - should keep Go language.
	filtered := FilterByChangedFiles(r, knowledgeBase, []string{"main.go"})
	if len(filtered.Languages) == 0 {
		t.Fatal("expected Go language to be kept when .go file changed")
	}
	foundGo := false
	for _, l := range filtered.Languages {
		if l.Name == "Go" {
			foundGo = true
		}
	}
	if !foundGo {
		t.Error("expected Go in filtered languages")
	}

	// Filter with only .txt file changed - should not keep Go.
	filtered = FilterByChangedFiles(r, knowledgeBase, []string{"notes.txt"})
	for _, l := range filtered.Languages {
		if l.Name == "Go" {
			t.Error("did not expect Go language when only .txt changed")
		}
	}
}

func TestFilterByChangedFiles_KeepsDependencyDetectedLanguageForManifest(t *testing.T) {
	typeScript := &kb.ToolDef{
		Tool: kb.ToolInfo{Name: "TypeScript", Category: "language"},
		Detect: kb.DetectInfo{
			Dependencies: []string{"typescript"},
		},
	}
	knowledgeBase := &kb.KnowledgeBase{
		ByName:        map[string]*kb.ToolDef{"TypeScript": typeScript},
		ManifestFiles: []string{"yarn.lock", "Cargo.toml"},
	}
	report := &brief.Report{
		Languages: []brief.Detection{{Name: "TypeScript"}},
		Dependencies: []brief.DepInfo{{
			Manifest: "apps/web/yarn.lock",
			Name:     "typescript",
		}},
	}

	filtered := FilterByChangedFiles(report, knowledgeBase, []string{"./apps/web/yarn.lock"})
	if len(filtered.Languages) != 1 || filtered.Languages[0].Name != "TypeScript" {
		t.Fatalf("languages = %#v", filtered.Languages)
	}

	filtered = FilterByChangedFiles(report, knowledgeBase, []string{"README.md"})
	if len(filtered.Languages) != 0 {
		t.Fatalf("unrelated languages = %#v", filtered.Languages)
	}

	filtered = FilterByChangedFiles(report, knowledgeBase, []string{"Cargo.toml"})
	if len(filtered.Languages) != 0 {
		t.Fatalf("unrelated manifest languages = %#v", filtered.Languages)
	}
}

func TestFilterByChangedFiles_KeepsDevelopmentToolForScopeLessLockfile(t *testing.T) {
	storyBook := &kb.ToolDef{
		Tool:   kb.ToolInfo{Name: "Storybook", Category: "docs"},
		Detect: kb.DetectInfo{DevDependencies: []string{"@storybook/react"}},
	}
	knowledgeBase := &kb.KnowledgeBase{
		ByName:        map[string]*kb.ToolDef{"Storybook": storyBook},
		ManifestFiles: []string{"package.json", "yarn.lock"},
	}
	report := &brief.Report{
		Tools: map[string][]brief.Detection{
			"docs": {{Name: "Storybook"}},
		},
		Manifests: []brief.ManifestInfo{
			{Ecosystem: "npm", Path: "apps/web/package.json", Kind: "manifest"},
			{Ecosystem: "npm", Path: "apps/web/yarn.lock", Kind: "lockfile"},
			{Ecosystem: "npm", Path: "services/api/package.json", Kind: "manifest"},
			{Ecosystem: "npm", Path: "services/api/yarn.lock", Kind: "lockfile"},
		},
		Dependencies: []brief.DepInfo{
			{Manifest: "apps/web/package.json", Name: "@storybook/react", Scope: string(brief.ScopeDevelopment)},
			{Manifest: "apps/web/yarn.lock", Name: "@storybook/react", Scope: string(brief.ScopeRuntime)},
			{Manifest: "services/api/package.json", Name: "@storybook/react", Scope: string(brief.ScopeRuntime)},
			{Manifest: "services/api/yarn.lock", Name: "@storybook/react", Scope: string(brief.ScopeRuntime)},
		},
	}

	filtered := FilterByChangedFiles(report, knowledgeBase, []string{"apps/web/yarn.lock"})
	assertToolDetected(t, filtered, "docs", "Storybook")

	filtered = FilterByChangedFiles(report, knowledgeBase, []string{"services/api/yarn.lock"})
	assertToolNotDetected(t, filtered, "docs", "Storybook")
}

func TestFilterByChangedFiles_Tools(t *testing.T) {
	knowledgeBase := loadKB(t)

	engine := New(knowledgeBase, "../testdata/go-project")
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Filter with golangci-lint config changed.
	filtered := FilterByChangedFiles(r, knowledgeBase, []string{".golangci.yml"})
	found := false
	if tools, ok := filtered.Tools["lint"]; ok {
		for _, tool := range tools {
			if tool.Name == "golangci-lint" {
				found = true
			}
		}
	}
	if !found {
		t.Error("expected golangci-lint when its config file changed")
	}
}

func TestFilterByChangedFiles_NestedDetectionPatterns(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "analysis/nested/model.R", "x <- 1\n")
	writeFile(t, dir, "analysis/nested/report.Rmd", "# Report\n")
	writeFile(t, dir, "ext/pkg/sub/extconf.rb", "require \"mkmf\"\ncreate_makefile(\"example\")\n")

	knowledgeBase := loadKB(t)
	r, err := New(knowledgeBase, dir).Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !slices.Contains(languageNames(r), "R") {
		t.Fatal("expected R in the full report")
	}
	assertToolDetected(t, r, "docs", "R Markdown")
	assertToolDetected(t, r, "native_extension", "mkmf")

	filtered := FilterByChangedFiles(r, knowledgeBase, []string{"analysis/nested/model.R"})
	if !slices.Contains(languageNames(filtered), "R") {
		t.Error("expected R when a nested .R file changed")
	}
	assertToolNotDetected(t, filtered, "native_extension", "mkmf")

	filtered = FilterByChangedFiles(r, knowledgeBase, []string{"analysis/nested/report.Rmd"})
	assertToolDetected(t, filtered, "docs", "R Markdown")

	filtered = FilterByChangedFiles(r, knowledgeBase, []string{"ext/pkg/sub/extconf.rb"})
	assertToolDetected(t, filtered, "native_extension", "mkmf")
	assertToolNotDetected(t, filtered, "docs", "R Markdown")
}

func TestMatchesPathPatterns(t *testing.T) {
	tests := []struct {
		pattern string
		changed string
		want    bool
	}{
		{pattern: "*.R", changed: "analysis/nested/model.R", want: true},
		{pattern: "*.Rmd", changed: "analysis/nested/report.Rmd", want: true},
		{pattern: "*.go", changed: "cmd/main.go", want: true},
		{pattern: "ext/**/extconf.rb", changed: "ext/extconf.rb", want: true},
		{pattern: "ext/**/extconf.rb", changed: "ext/pkg/sub/extconf.rb", want: true},
		{pattern: "ext/**/extconf.rb", changed: "other/pkg/sub/extconf.rb", want: false},
		{pattern: "config/tool-*", changed: "config/tool-test", want: true},
		{pattern: "config/tool-*", changed: "config/nested/tool-test", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.pattern+"/"+tt.changed, func(t *testing.T) {
			fc := newFilterContext(&kb.KnowledgeBase{}, []string{tt.changed})
			if got := matchesPathPatterns([]string{tt.pattern}, fc.changed, fc.changedExts); got != tt.want {
				t.Errorf("matchesPathPatterns(%q, %q) = %v, want %v", tt.pattern, tt.changed, got, tt.want)
			}
		})
	}
}

func TestToolMatchesChangedFiles_FileContainsGlob(t *testing.T) {
	tool := &kb.ToolDef{
		Detect: kb.DetectInfo{
			FileContains: map[string][]string{
				"**/*.rs":          {"native extension marker"},
				"config/tool.toml": {"enabled = true"},
			},
		},
	}

	tests := []struct {
		name    string
		changed string
		want    bool
	}{
		{name: "root glob match", changed: "lib.rs", want: true},
		{name: "nested glob match", changed: "native/example/src/lib.rs", want: true},
		{name: "exact path", changed: "config/tool.toml", want: true},
		{name: "near miss", changed: "native/example/src/lib.go", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			changed := map[string]bool{tt.changed: true}
			if got := toolMatchesChangedFiles(tool, changed, nil); got != tt.want {
				t.Errorf("toolMatchesChangedFiles(%q) = %v, want %v", tt.changed, got, tt.want)
			}
		})
	}
}

func TestToolMatchesChangedFiles_YAMLResource(t *testing.T) {
	tool := &kb.ToolDef{
		Detect: kb.DetectInfo{
			YAMLResources: []kb.YAMLResourceInfo{{APIGroups: []string{"example.io"}}},
		},
	}

	if !toolMatchesChangedFiles(tool, map[string]bool{"deploy/example.yaml": true}, map[string]bool{".yaml": true}) {
		t.Error("expected YAML resource tool to match changed YAML file")
	}
	if toolMatchesChangedFiles(tool, map[string]bool{"deploy/example.json": true}, map[string]bool{".json": true}) {
		t.Error("expected YAML resource tool not to match changed non-YAML file")
	}
}

func TestToolMatchesChangedFiles_ExcludeFileContains(t *testing.T) {
	tool := &kb.ToolDef{
		Detect: kb.DetectInfo{
			Files: []string{"BUILD"},
			ExcludeFileContains: map[string][]string{
				"requirements.yaml": {"dependencies:"},
			},
		},
	}
	changed := map[string]bool{"requirements.yaml": true}
	if !toolMatchesChangedFiles(tool, changed, nil) {
		t.Error("expected exclusion content target to match changed file")
	}
}

func TestFilterByChangedFiles_ExcludeFileRemoved(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "BUILD", "py_library(name = \"example\")\n")
	writeFile(t, dir, "example.py", "VALUE = 1\n")

	knowledgeBase := loadKB(t)
	r, err := New(knowledgeBase, dir).Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertToolDetected(t, r, "monorepo", "Bazel")

	filtered := FilterByChangedFiles(r, knowledgeBase, []string{"pants.toml"})
	assertToolDetected(t, filtered, "monorepo", "Bazel")
}

func TestFilterByChangedFiles_PackageManagers(t *testing.T) {
	knowledgeBase := loadKB(t)

	engine := New(knowledgeBase, "../testdata/go-project")
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// go.mod is both a config file and a manifest.
	filtered := FilterByChangedFiles(r, knowledgeBase, []string{"go.mod"})
	foundGoMod := false
	for _, pm := range filtered.PackageManagers {
		if pm.Name == "Go Modules" {
			foundGoMod = true
		}
	}
	if !foundGoMod {
		t.Error("expected Go Modules when go.mod changed")
	}
	if len(filtered.Manifests) == 0 {
		t.Error("expected manifests when a manifest changed")
	}
}

func TestFilterByChangedFiles_RemovedLockfile(t *testing.T) {
	knowledgeBase := loadKB(t)
	dir := t.TempDir()
	writeProjectFile(t, dir, "main.py", "")
	writeProjectFile(t, dir, "pyproject.toml", "[project]\nname = \"demo\"\ndependencies = [\"fastapi\"]\n")

	r := runOn(t, dir)
	filtered := FilterByChangedFiles(r, knowledgeBase, []string{"uv.lock"})
	if got := packageManagerNames(filtered); !slices.Equal(got, []string{"pip"}) {
		t.Errorf("package managers = %v after uv.lock was removed, want pip", got)
	}
	filtered = FilterByChangedFiles(r, knowledgeBase, []string{"main.py"})
	if got := packageManagerNames(filtered); len(got) != 0 {
		t.Errorf("package managers = %v after main.py changed, want none", got)
	}
}

func TestFilterByChangedFiles_UnrelatedTextFile(t *testing.T) {
	knowledgeBase := loadKB(t)
	dir := t.TempDir()
	writeProjectFile(t, dir, "package.json", "{\"name\": \"demo\"}\n")
	writeProjectFile(t, dir, "package-lock.json", "{}\n")
	writeProjectFile(t, dir, "docs/notes.txt", "notes\n")

	r := runOn(t, dir)
	filtered := FilterByChangedFiles(r, knowledgeBase, []string{"docs/notes.txt"})
	if got := packageManagerNames(filtered); len(got) != 0 {
		t.Errorf("package managers = %v after docs/notes.txt changed, want none", got)
	}
	for _, changed := range []string{"requirements-dev.txt", "requirements/dev.txt"} {
		filtered = FilterByChangedFiles(r, knowledgeBase, []string{changed})
		if got := packageManagerNames(filtered); !slices.Equal(got, []string{"npm"}) {
			t.Errorf("package managers = %v after %s changed, want npm", got, changed)
		}
	}
}

func TestFilterByChangedFiles_NestedManifest(t *testing.T) {
	knowledgeBase := loadKB(t)
	r := &brief.Report{
		Tools: make(map[string][]brief.Detection),
		Manifests: []brief.ManifestInfo{
			{Ecosystem: "cargo", Path: "compiler/Cargo.toml", Kind: "manifest"},
		},
	}

	filtered := FilterByChangedFiles(r, knowledgeBase, []string{"compiler/Cargo.toml"})
	if !slices.Equal(filtered.Manifests, r.Manifests) {
		t.Errorf("nested manifest change should preserve manifests, got %+v", filtered.Manifests)
	}
}

func TestFilterByChangedFiles_NoRelevantChanges(t *testing.T) {
	knowledgeBase := loadKB(t)

	engine := New(knowledgeBase, "../testdata/go-project")
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Filter with a completely unrelated file.
	filtered := FilterByChangedFiles(r, knowledgeBase, []string{"random.xyz"})
	if len(filtered.Languages) != 0 {
		t.Errorf("expected no languages, got %d", len(filtered.Languages))
	}
	if len(filtered.PackageManagers) != 0 {
		t.Errorf("expected no package managers, got %d", len(filtered.PackageManagers))
	}
	total := 0
	for _, tools := range filtered.Tools {
		total += len(tools)
	}
	if total != 0 {
		t.Errorf("expected no tools, got %d", total)
	}
}

func TestFilterByChangedFiles_Scripts(t *testing.T) {
	knowledgeBase := loadKB(t)

	engine := New(knowledgeBase, "../testdata/ruby-project")
	r, err := engine.Run()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Makefile changed - should keep Makefile scripts.
	filtered := FilterByChangedFiles(r, knowledgeBase, []string{"Makefile"})
	if len(filtered.Scripts) == 0 {
		t.Error("expected scripts when Makefile changed")
	}

	// Unrelated file - should not keep scripts.
	filtered = FilterByChangedFiles(r, knowledgeBase, []string{"random.xyz"})
	if len(filtered.Scripts) != 0 {
		t.Errorf("expected no scripts, got %d", len(filtered.Scripts))
	}
}

func TestFilterByChangedFiles_PreservesMetadata(t *testing.T) {
	knowledgeBase := loadKB(t)

	r := &brief.Report{
		Version:      "test",
		Path:         "/test",
		DiffRef:      "main..HEAD",
		ChangedFiles: []string{"main.go"},
		Tools:        make(map[string][]brief.Detection),
		Git: &brief.GitInfo{
			Branch: "feature",
		},
	}

	filtered := FilterByChangedFiles(r, knowledgeBase, []string{"main.go"})
	if filtered.Version != "test" {
		t.Error("expected version to be preserved")
	}
	if filtered.DiffRef != "main..HEAD" {
		t.Error("expected diff_ref to be preserved")
	}
	if filtered.Git == nil || filtered.Git.Branch != "feature" {
		t.Error("expected git info to be preserved")
	}
}
