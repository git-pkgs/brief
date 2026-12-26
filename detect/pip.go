package detect

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/git-pkgs/brief"
	"github.com/git-pkgs/brief/kb"
)

const (
	categoryPackageManager = "package_manager"
	pyprojectFile          = "pyproject.toml"
)

// uv, Hatch and PDM projects have the [project] dependencies key too, so it can't
// be a detection rule of pip itself.
func (e *Engine) detectPackageManagers(definitions []*kb.ToolDef) []brief.Detection {
	managers := e.detectDefinitions(definitions)

	i := slices.IndexFunc(definitions, func(tool *kb.ToolDef) bool { return tool.Tool.Name == "pip" })
	if i < 0 || e.exists("requirements.txt") {
		return managers
	}
	pip := definitions[i]

	found := slices.IndexFunc(managers, func(d brief.Detection) bool { return d.Name == pip.Tool.Name })
	if fallback, ok := e.detectPipFallback(pip, managers); ok {
		if found >= 0 {
			managers[found] = fallback
			return managers
		}
		e.toolsMatched++
		return append(managers, fallback)
	}
	if found >= 0 {
		if file := e.firstMatch(pip.Detect.Files); file != "" {
			if managers[found].Command == nil {
				managers[found].Command = &brief.Command{Source: brief.SourceKnowledgeBase}
			}
			managers[found].Command.Run = "pip install -r " + shellQuote(file)
			managers[found].ConfigFiles = []string{file}
		}
	}
	return managers
}

// detectPipFallback reports pip for a pyproject.toml with [project]
// dependencies, unless another Python package manager matched.
func (e *Engine) detectPipFallback(pip *kb.ToolDef, managers []brief.Detection) (brief.Detection, bool) {
	python := e.KB.ToolsForEcosystem("python")
	if slices.ContainsFunc(managers, func(d brief.Detection) bool {
		return d.Name != pip.Tool.Name && slices.Contains(python, e.KB.ByName[d.Name])
	}) {
		return brief.Detection{}, false
	}

	fallback := *pip
	fallback.Detect = kb.DetectInfo{
		KeyExists:  map[string][]string{pyprojectFile: {"project.dependencies"}},
		Ecosystems: pip.Detect.Ecosystems,
	}
	fallback.Commands = kb.CommandInfo{Run: "pip install -e ."}
	fallback.Config = kb.ConfigInfo{Files: []string{pyprojectFile}}
	return e.detectDefinition(&fallback)
}

func (e *Engine) firstMatch(patterns []string) string {
	e.loadProjectFiles()
	first := ""
	for _, rel := range e.projectFiles {
		file := filepath.ToSlash(rel)
		if (first == "" || file < first) && slices.ContainsFunc(patterns, func(pattern string) bool {
			return e.matchesProjectPattern(pattern, rel)
		}) {
			first = file
		}
	}
	return first
}

func shellQuote(file string) string {
	if !strings.ContainsFunc(file, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("-_./", r)
	}) {
		return file
	}
	return "'" + strings.ReplaceAll(file, "'", `'\''`) + "'"
}
