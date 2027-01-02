package detect

import (
	"os/exec"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/git-pkgs/brief"
)

func runOnFiles(t *testing.T, files map[string]string) *brief.Report {
	t.Helper()
	project := fstest.MapFS{}
	for name, content := range files {
		project[name] = &fstest.MapFile{Data: []byte(content)}
	}
	report, err := NewFS(loadKB(t), project).Run()
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func TestLanguagePackageProjects(t *testing.T) {
	for _, tt := range []struct {
		dir, language, manager, lockfile string
		manifest                         brief.ManifestInfo
		dependencies                     []brief.DepInfo
	}{
		{
			dir: "luarocks-project", language: "Lua", manager: "LuaRocks",
			manifest: brief.ManifestInfo{Ecosystem: "luarocks", Path: "hello-1.0-1.rockspec", Kind: "manifest"},
			dependencies: []brief.DepInfo{
				{Name: "lua", Version: ">= 5.1", PURL: "pkg:luarocks/lua"},
				{Name: "luasocket", Version: ">= 3.0", PURL: "pkg:luarocks/luasocket"},
			},
		},
		{
			dir: "alire-project", language: "Ada", manager: "Alire",
			manifest: brief.ManifestInfo{Ecosystem: "alire", Path: "alire.toml", Kind: "manifest"},
			dependencies: []brief.DepInfo{
				{Name: "gnatcoll", Version: "^23.0.0"},
			},
		},
		{
			dir: "dub-project", language: "D", manager: "DUB", lockfile: "dub.selections.json",
			manifest: brief.ManifestInfo{Ecosystem: "dub", Path: "dub.json", Kind: "manifest"},
			dependencies: []brief.DepInfo{
				{Name: "vibe-d", Version: "*", PURL: "pkg:dub/vibe-d"},
			},
		},
	} {
		t.Run(tt.dir, func(t *testing.T) {
			r := runOn(t, "../testdata/"+tt.dir)
			if got := languageNames(r); !slices.Equal(got, []string{tt.language}) {
				t.Errorf("languages = %v, want %s", got, tt.language)
			}
			if got := packageManagerNames(r); !slices.Equal(got, []string{tt.manager}) {
				t.Fatalf("package managers = %v, want %s", got, tt.manager)
			}
			if got := r.PackageManagers[0].Lockfile; got != tt.lockfile {
				t.Errorf("lockfile = %q, want %q", got, tt.lockfile)
			}
			if !slices.Equal(r.Manifests, []brief.ManifestInfo{tt.manifest}) {
				t.Errorf("manifests = %+v, want %+v", r.Manifests, tt.manifest)
			}
			for i := range tt.dependencies {
				tt.dependencies[i].Manifest = tt.manifest.Path
				tt.dependencies[i].Scope = string(brief.ScopeRuntime)
				tt.dependencies[i].Direct = true
			}
			if !slices.Equal(r.Dependencies, tt.dependencies) {
				t.Errorf("dependencies = %+v, want %+v", r.Dependencies, tt.dependencies)
			}
		})
	}
}

func TestDubSDLDependencies(t *testing.T) {
	r := runOnFiles(t, map[string]string{"dub.sdl": "name \"hello\"\ndependency \"vibe-d\" version=\"~>0.10.0\"\n"})
	if len(r.Dependencies) != 1 || r.Dependencies[0].Name != "vibe-d" || r.Dependencies[0].Manifest != "dub.sdl" {
		t.Errorf("dependencies = %+v, want vibe-d from dub.sdl", r.Dependencies)
	}
}

func TestRockspecDirectoryIsNotLuaSource(t *testing.T) {
	r := runOnFiles(t, map[string]string{
		"hello/init.lua":                 "return {}\n",
		"rockspecs/hello-1.0-1.rockspec": "package = \"hello\"\nversion = \"1.0-1\"\n",
	})
	if r.Layout == nil || !slices.Equal(r.Layout.SourceDirs, []string{"hello"}) {
		t.Errorf("layout = %+v, want hello as the only source directory", r.Layout)
	}
	if got := packageManagerNames(r); !slices.Equal(got, []string{"LuaRocks"}) {
		t.Errorf("package managers = %v, want LuaRocks", got)
	}
}

func TestOctaveProject(t *testing.T) {
	r := runOn(t, "../testdata/octave-project")
	if got := languageNames(r); !slices.Equal(got, []string{"Octave"}) {
		t.Errorf("languages = %v, want Octave", got)
	}
	if got := packageManagerNames(r); !slices.Equal(got, []string{"Octave Pkg"}) {
		t.Errorf("package managers = %v, want Octave Pkg", got)
	}
}

func TestSharedExtensionAndDescriptionLanguages(t *testing.T) {
	const (
		objc   = "#import <Foundation/Foundation.h>\n\n#if DEBUG\n#endif\n@implementation Hello\n@end\n"
		matlab = "function y = hello(x)\n% HELLO Says hello.\nif x\n  y = 1;\nend\nend\n"
		octave = "function hello ()\n  disp (1);\nendfunction\n"
	)
	for name, tt := range map[string]struct {
		files map[string]string
		want  []string
	}{
		"objective-c":                     {map[string]string{"Hello.m": objc}, []string{"Objective-C"}},
		"objective-c nested":              {map[string]string{"Classes/Hello.m": "// Hello\r\n" + objc}, []string{"Objective-C"}},
		"objective-c++":                   {map[string]string{"Hello.mm": "int x;\n"}, []string{"Objective-C"}},
		"objective-c test only":           {map[string]string{"tests/HelloTest.m": objc}, nil},
		"matlab":                          {map[string]string{"hello.m": matlab}, nil},
		"octave script":                   {map[string]string{"hello.m": octave}, []string{"Octave"}},
		"octave comment like #import":     {map[string]string{"hello.m": "##important note\n" + octave}, []string{"Octave"}},
		"objective-c import with a tab":   {map[string]string{"main.m": "#import\t\"Hello.h\"\n"}, []string{"Objective-C"}},
		"objective-c import, no space":    {map[string]string{"main.m": "#import<Hello.h>\n"}, []string{"Objective-C"}},
		"objective-c spaced directives":   {map[string]string{"main.m": "  #  import \"Hello.h\"\n#if X\n# endif\n"}, []string{"Objective-C"}},
		"octave indented terminator":      {map[string]string{"hello.m": "function hello (x)\n  if (x)\n    disp (x);\n  endif\nend\n"}, []string{"Octave"}},
		"matlab comment naming a keyword": {map[string]string{"hello.m": "% #import \"x\" or endif\n" + matlab}, nil},
		"octave package, matlab code": {map[string]string{
			"DESCRIPTION": "Name: hello\nVersion: 1.0.0\n", "inst/hello.m": matlab,
		}, []string{"Octave"}},
		"octave description text": {map[string]string{
			"DESCRIPTION": "Name: hello\nDescription: An Octave Package: hello.\n",
		}, []string{"Octave"}},
		"r package": {map[string]string{"DESCRIPTION": "Package: hello\nVersion: 1.0.0\n"}, []string{"R"}},
		"r package with a name field": {map[string]string{
			"DESCRIPTION": "Package: hello\nName: Hello\n",
		}, []string{"R"}},
		"r project with only depends": {map[string]string{
			"DESCRIPTION": "Title: Analysis\nDepends: dplyr\n",
		}, []string{"R"}},
		"octave spaced keyword": {map[string]string{
			"DESCRIPTION": "Name : hello\nDepends: octave (>= 4.0.0)\n",
		}, []string{"Octave"}},
		"r indented name in a value": {map[string]string{
			"DESCRIPTION": "Title: Analysis\nDescription: Fields are\n  Name: x\n",
		}, []string{"R"}},
		"r project without a package": {map[string]string{
			"DESCRIPTION": "Title: Analysis\nImports: dplyr\n",
		}, []string{"R"}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := languageNames(runOnFiles(t, tt.files)); !slices.Equal(got, tt.want) {
				t.Errorf("languages = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestObjectiveCFlatLayout(t *testing.T) {
	r := runOnFiles(t, map[string]string{"Hello/Hello.m": "#import <Foundation/Foundation.h>\n"})
	if r.Layout == nil || !slices.Equal(r.Layout.SourceDirs, []string{"Hello"}) {
		t.Errorf("layout = %+v, want Hello as the source directory", r.Layout)
	}
}

func TestSharedExtensionRanking(t *testing.T) {
	r := runOnFiles(t, map[string]string{
		"Bridge.mm": "int x;\n",
		"a.m":       "function a ()\nendfunction\n",
		"b.m":       "function b ()\nendfunction\n",
		"c.m":       "function c ()\nendfunction\n",
		"d.m":       "function d ()\nendfunction\n",
	})
	if got := languageNames(r); !slices.Equal(got, []string{"Octave", "Objective-C"}) {
		t.Errorf("languages = %v, want Octave before Objective-C", got)
	}
}

func TestUnsharedExtensionRankingCountsEveryFile(t *testing.T) {
	r := runOnFiles(t, map[string]string{
		"a.m":   "function a ()\nendfunction\n",
		"b.m":   "function b ()\nend\n",
		"c.m":   "function c ()\nend\n",
		"x.cpp": "int x;\n",
		"y.cpp": "int y;\n",
	})
	if got := languageNames(r); !slices.Equal(got, []string{"Octave", "C++"}) {
		t.Errorf("languages = %v, want Octave before C++", got)
	}
}

func TestContentExclusionAppliesPerFile(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for name, tt := range map[string]struct{ parent, child string }{
		"octave submodule": {"Package: rhello\nVersion: 1.0.0\n", "Name: ohello\nVersion: 1.0.0\n"},
		"r submodule":      {"Name: ohello\nVersion: 1.0.0\n", "Title: Analysis\nDepends: dplyr\n"},
	} {
		t.Run(name, func(t *testing.T) {
			child := initGitProject(t, map[string]string{"DESCRIPTION": tt.child})
			parent := initGitProject(t, map[string]string{"DESCRIPTION": tt.parent})
			addGitSubmodule(t, parent, child, "packages/hello")
			gitFixtureCommand(t, parent, "-c", "protocol.file.allow=always", "submodule", "update", "--init", "--recursive")

			engine := New(loadKB(t), parent)
			engine.IncludeSubmodules = true
			engine.LineCountTimeout = 0
			r, err := engine.Run()
			if err != nil {
				t.Fatal(err)
			}
			got := languageNames(r)
			slices.Sort(got)
			if !slices.Equal(got, []string{"Octave", "R"}) {
				t.Errorf("languages = %v, want Octave and R", got)
			}
		})
	}
}
