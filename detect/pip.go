package detect

import (
	"slices"

	"github.com/git-pkgs/brief"
	"github.com/git-pkgs/brief/kb"
)

const (
	categoryPackageManager = "package_manager"
	pyprojectFile          = "pyproject.toml"
)

// detectPackageManagers finds the package managers that match the project. For a
// pyproject.toml with a [project] dependencies key, it also reports pip when no
// other Python package manager matched and there is no requirements.txt. uv,
// Hatch and PDM projects have that key too, so it can't be a detection rule of
// pip itself.
func (e *Engine) detectPackageManagers(definitions []*kb.ToolDef) []brief.Detection {
	managers := e.detectDefinitions(definitions)

	i := slices.IndexFunc(definitions, func(tool *kb.ToolDef) bool { return tool.Tool.Name == "pip" })
	if i < 0 || e.exists("requirements.txt") {
		return managers
	}
	pip := definitions[i]

	python := e.KB.ToolsForEcosystem("python")
	if slices.ContainsFunc(managers, func(d brief.Detection) bool {
		return d.Name != pip.Tool.Name && slices.Contains(python, e.KB.ByName[d.Name])
	}) {
		return managers
	}

	fallback := *pip
	fallback.Detect = kb.DetectInfo{
		KeyExists:  map[string][]string{pyprojectFile: {"project.dependencies"}},
		Ecosystems: pip.Detect.Ecosystems,
	}
	fallback.Commands = kb.CommandInfo{Run: "pip install -e ."}
	fallback.Config = kb.ConfigInfo{Files: []string{pyprojectFile}}
	found := e.detectDefinitions([]*kb.ToolDef{&fallback})
	if len(found) == 0 {
		return managers
	}
	managers = slices.DeleteFunc(managers, func(d brief.Detection) bool { return d.Name == pip.Tool.Name })
	return append(managers, found...)
}
