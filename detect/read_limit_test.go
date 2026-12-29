package detect

import (
	"strings"
	"testing"

	"github.com/git-pkgs/brief"
)

func TestDetectFileReadLimits(t *testing.T) {
	const limit = evidenceFileReadLimit

	t.Run("detectSelf", func(t *testing.T) {
		dir := t.TempDir()
		content := strings.Repeat("// pad\n", limit/7+1) + "module " + selfModulePath + "\n"
		writeProjectFile(t, dir, "go.mod", content)

		report := &brief.Report{Tools: map[string][]brief.Detection{}}
		New(loadKB(t), dir).detectSelf(report)
		if len(report.Tools["introspection"]) != 0 {
			t.Error("detectSelf should not read go.mod beyond its read limit")
		}
	})

	t.Run("contains exact path", func(t *testing.T) {
		dir := t.TempDir()
		marker := "UNIQUE_BOUNDED_MARKER"
		writeProjectFile(t, dir, "config/tool.toml", strings.Repeat("x", limit)+marker)

		if New(loadKB(t), dir).contains("config/tool.toml", []string{marker}) {
			t.Error("contains should not inspect exact file content beyond its read limit")
		}
	})

	t.Run("hasKey", func(t *testing.T) {
		dir := t.TempDir()
		content := "{\"pad\":\"" + strings.Repeat("a", limit) + "\",\"scripts\":{\"test\":\"echo ok\"}}"
		writeProjectFile(t, dir, "package.json", content)

		if New(loadKB(t), dir).hasKey("package.json", []string{"scripts.test"}) {
			t.Error("hasKey should not read structured files beyond its read limit")
		}
	})

	t.Run("detectScripts", func(t *testing.T) {
		dir := t.TempDir()
		content := strings.Repeat("# pad\n", limit/6+1) + "build:\n\techo ok\n"
		writeProjectFile(t, dir, "Makefile", content)

		scripts := New(loadKB(t), dir).detectScripts()
		for _, s := range scripts {
			if s.Name == "build" {
				t.Error("detectScripts should not read Makefile beyond its read limit")
			}
		}
	})

	t.Run("detectPlatforms", func(t *testing.T) {
		dir := t.TempDir()
		content := strings.Repeat(" ", limit) + "3.3.0\n"
		writeProjectFile(t, dir, ".ruby-version", content)

		platforms := New(loadKB(t), dir).detectPlatforms()
		if platforms != nil && platforms.RuntimeVersionFiles[".ruby-version"] != "" {
			t.Errorf("detectPlatforms should not read runtime version file beyond its read limit, got %q", platforms.RuntimeVersionFiles[".ruby-version"])
		}
	})

	t.Run("inferStyle", func(t *testing.T) {
		dir := t.TempDir()
		content := strings.Repeat("\n", limit) + "func f() {\n\treturn\n}\n"
		writeProjectFile(t, dir, "main.go", content)

		style := New(loadKB(t), dir).inferStyle()
		if style != nil && style.Indentation != "" {
			t.Errorf("inferStyle should not read source file beyond its read limit, got indent %q", style.Indentation)
		}
	})

	t.Run("parseSkill", func(t *testing.T) {
		dir := t.TempDir()
		content := "---\n# " + strings.Repeat("x", limit) + "\nname: oversized-skill\ndescription: should not be read\n---\n"
		writeProjectFile(t, dir, ".claude/skills/demo/SKILL.md", content)

		skill := New(loadKB(t), dir).parseSkill(".claude/skills/demo/SKILL.md")
		if skill.Name == "oversized-skill" {
			t.Error("parseSkill should not read SKILL.md beyond its read limit")
		}
	})

	t.Run("parseCIWorkflow", func(t *testing.T) {
		dir := t.TempDir()
		content := strings.Repeat("# pad\n", limit/6+1) + "jobs:\n  test:\n    strategy:\n      matrix:\n        go-version: ['1.24']\n"
		writeProjectFile(t, dir, ".github/workflows/ci.yml", content)

		platforms := &brief.PlatformInfo{
			RuntimeVersionFiles: make(map[string]string),
			CIMatrixVersions:    make(map[string][]string),
		}
		New(loadKB(t), dir).parseCIWorkflow(".github/workflows/ci.yml", map[string]string{"go": "go-version"}, platforms)
		if len(platforms.CIMatrixVersions["go"]) != 0 {
			t.Error("parseCIWorkflow should not read workflow file beyond its read limit")
		}
	})

	t.Run("detectLicenseType", func(t *testing.T) {
		dir := t.TempDir()
		mit := "MIT License\n\nPermission is hereby granted, free of charge, to any person obtaining a copy of this software and associated documentation files (the \"Software\"), to deal in the Software without restriction, including without limitation the rights to use, copy, modify, merge, publish, distribute, sublicense, and/or sell copies of the Software, and to permit persons to whom the Software is furnished to do so, subject to the following conditions:\n\nThe above copyright notice and this permission notice shall be included in all copies or substantial portions of the Software.\n\nTHE SOFTWARE IS PROVIDED \"AS IS\", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT.\n"
		writeProjectFile(t, dir, "LICENSE", strings.Repeat("\n", limit)+mit)

		got := New(loadKB(t), dir).detectLicenseType("LICENSE")
		if got != "" {
			t.Errorf("detectLicenseType should not read license file beyond its read limit, got %q", got)
		}
	})
}
