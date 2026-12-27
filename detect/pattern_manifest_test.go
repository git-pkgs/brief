package detect

import (
	"slices"
	"testing"

	"github.com/git-pkgs/brief"
	"github.com/git-pkgs/brief/kb"
	"github.com/git-pkgs/manifests"
)

func TestManifestsMatchedByPattern(t *testing.T) {
	for _, tt := range []struct {
		file, content, ecosystem, dependency string
	}{
		{"requirements/base.txt", "flask==3.0.0\n", "pypi", "flask"},
		{"requirements-dev.txt", "pytest==8.0.0\n", "pypi", "pytest"},
		{"dev-requirements.txt", "pytest==8.0.0\n", "pypi", "pytest"},
		{"requirements/dev.in", "pytest\n", "pypi", "pytest"},
		{"services/api/requirements/base.in", "flask\n", "pypi", "flask"},
		{"src/App/App.csproj", `<Project Sdk="Microsoft.NET.Sdk"><ItemGroup>
<PackageReference Include="Serilog" Version="4.0.0" /></ItemGroup></Project>`, "nuget", "Serilog"},
		{"parser.gemspec", "Gem::Specification.new do |spec|\n  spec.name = 'parser'\n  spec.add_dependency 'racc', '~> 1.8'\nend\n", "gem", "racc"},
	} {
		t.Run(tt.file, func(t *testing.T) {
			dir := t.TempDir()
			writeProjectFile(t, dir, "main.py", "print(1)\n")
			writeProjectFile(t, dir, tt.file, tt.content)

			r := runOn(t, dir)
			want := []brief.ManifestInfo{{Ecosystem: tt.ecosystem, Path: tt.file, Kind: "manifest"}}
			if !slices.Equal(r.Manifests, want) {
				t.Errorf("manifests = %+v, want %+v", r.Manifests, want)
			}
			if !slices.ContainsFunc(r.Dependencies, func(dep brief.DepInfo) bool {
				return dep.Name == tt.dependency && dep.Manifest == tt.file
			}) {
				t.Errorf("dependencies = %+v, want %s from %s", r.Dependencies, tt.dependency, tt.file)
			}

			filtered := FilterByChangedFiles(r, loadKB(t), []string{tt.file})
			if !slices.Equal(filtered.Manifests, want) {
				t.Errorf("manifests after changing %s = %+v, want %+v", tt.file, filtered.Manifests, want)
			}
		})
	}
}

func TestManifestPatternExclusions(t *testing.T) {
	const flask = "flask==3.0.0\n"
	for name, tt := range map[string]struct {
		files map[string]string
		want  []string
	}{
		"fixture":            {map[string]string{"testdata/requirements/base.txt": flask}, nil},
		"vendored":           {map[string]string{"vendor/lib/requirements-dev.txt": flask}, nil},
		"hidden directory":   {map[string]string{".github/requirements-ci.txt": flask}, nil},
		"example project":    {map[string]string{"examples/web/requirements-dev.txt": "django==5.0\n"}, nil},
		"docs":               {map[string]string{"docs/requirements-docs.txt": "sphinx==8.0\n"}, []string{"docs/requirements-docs.txt"}},
		"tests":              {map[string]string{"tests/requirements-test.txt": "pytest==8.0.0\n"}, []string{"tests/requirements-test.txt"}},
		"benchmarks":         {map[string]string{"benchmarks/requirements-bench.txt": "pytest==8.0.0\n"}, []string{"benchmarks/requirements-bench.txt"}},
		"nested exact name":  {map[string]string{"docs/requirements.txt": flask}, nil},
		"inactive Bundler":   {map[string]string{"gems.rb": "gem 'rake'\n", "Gemfile": "gem 'rubocop'\n"}, []string{"gems.rb"}},
		"reported once":      {map[string]string{"requirements.txt": flask}, []string{"requirements.txt"}},
		"other JSON":         {map[string]string{"data/sources.json": `{"bbc":{"url":"https://bbc.co.uk"}}`, "web/project.json": `{"name":"web"}`}, nil},
		"other text file":    {map[string]string{"requirements/README.md": flask, "notes.txt": flask}, nil},
		"several at a level": {map[string]string{"requirements.txt": flask, "requirements-dev.txt": flask}, []string{"requirements.txt", "requirements-dev.txt"}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeProjectFile(t, dir, "main.py", "print(1)\n")
			for file, content := range tt.files {
				writeProjectFile(t, dir, file, content)
			}
			var got []string
			for _, manifest := range runOn(t, dir).Manifests {
				got = append(got, manifest.Path)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("manifests = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestFilterByChangedFiles_ManifestOutsideTheProject(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "main.py", "print(1)\n")
	writeProjectFile(t, dir, "requirements.txt", "flask==3.0.0\n")
	r := runOn(t, dir)
	if len(r.Manifests) == 0 || len(r.Dependencies) == 0 {
		t.Fatalf("manifests = %+v, dependencies = %+v, want both", r.Manifests, r.Dependencies)
	}

	for file, kept := range map[string]bool{
		"vendor/lib/foo.gemspec":            false,
		"vendor/lib/go.mod":                 false,
		"testdata/requirements-dev.txt":     false,
		"testdata/app/package.json":         false,
		"examples/web/requirements-dev.txt": false,
		"examples/web/package.json":         true,
		"docs/requirements-docs.txt":        true,
		"requirements.txt":                  true,
	} {
		filtered := FilterByChangedFiles(r, loadKB(t), []string{file})
		if got := len(filtered.Manifests) > 0; got != kept {
			t.Errorf("after changing %s: manifests = %+v, want them kept = %v", file, filtered.Manifests, kept)
		}
		if got := len(filtered.Dependencies) > 0; got != kept {
			t.Errorf("after changing %s: dependencies = %+v, want them kept = %v", file, filtered.Dependencies, kept)
		}
	}
}

func TestManifestPatternsHaveParsers(t *testing.T) {
	files := []string{
		"dev-requirements.txt", "requirements/base.txt", "requirements-dev.in", "requirements/ci/base.in",
		"pylock.dev.toml", "parser.gemspec", "Parser.podspec", "src/App.csproj", "src/App.fsproj", "src/App.vbproj",
		"App.nuspec", "parser.cabal", "parser.nimble", "parser.opam", "parser-1.0-1.rockspec", "src/parser.app.src",
		"gradle/libs.versions.toml", "Package@swift-6.0.swift",
	}
	manifestFiles := loadKB(t).ManifestFiles
	for _, file := range files {
		if !matchesManifestPattern(manifestFiles, file, 0) {
			t.Errorf("no pattern matches %s", file)
		}
		if _, kind, ok := manifests.Identify(file); !ok || kind != manifests.Manifest && kind != manifests.Lockfile {
			t.Errorf("the manifests library does not parse %s", file)
		}
	}
	for _, pattern := range manifestFiles {
		if kb.HasGlobPattern(pattern) && !slices.ContainsFunc(files, func(file string) bool {
			return matchesManifestPattern([]string{pattern}, file, 0)
		}) {
			t.Errorf("no file in this test matches %s", pattern)
		}
	}
}

func TestDependencyToolFromPatternManifest(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "src/App/Program.cs", "class Program {}\n")
	writeProjectFile(t, dir, "src/App/App.csproj", `<Project Sdk="Microsoft.NET.Sdk"><ItemGroup>
<PackageReference Include="Newtonsoft.Json" Version="13.0.3" /></ItemGroup></Project>`)
	for _, tools := range runOn(t, dir).Tools {
		for _, tool := range tools {
			if tool.Name == "Newtonsoft.Json" {
				return
			}
		}
	}
	t.Error("Newtonsoft.Json was not detected from App.csproj")
}
