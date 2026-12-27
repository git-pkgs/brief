package report

import (
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/git-pkgs/brief"
)

// Markdown writes the report in markdown format.
func Markdown(w io.Writer, r *brief.Report, verbose bool) {
	_, _ = fmt.Fprintf(w, "# brief %s — %s\n\n", r.Version, sanitize(r.Path))

	if r.DiffRef != "" {
		_, _ = fmt.Fprintf(w, "diff %s (%d files changed)\n\n", r.DiffRef, len(r.ChangedFiles))
	}

	mdTruncatedList(w, "Commits", r.DiffCommits)
	mdTruncatedList(w, "Changed", r.ChangedFiles)
	mdLanguages(w, r.Languages)
	mdPackageManagers(w, r.PackageManagers)
	mdDependencySummary(w, r.Dependencies)
	mdScripts(w, r.Scripts)
	mdTools(w, r.Tools, verbose)
	mdStyle(w, r.Style)
	mdLayout(w, r.Layout)
	mdPlatforms(w, r.Platforms)
	mdResources(w, r.Resources)
	if r.Resources != nil {
		mdCitation(w, r.Resources.Citation, verbose)
		mdCodemeta(w, r.Resources.Codemeta, verbose)
		mdBibTeX(w, r.Resources.BibTeX, verbose)
		mdBibTeX(w, r.Resources.ReadmeBibTeX, verbose)
	}
	mdSkills(w, r.Skills)
	mdGit(w, r.Git)
	mdLines(w, r.Lines)
	mdEnrichment(w, r.Enrichment)

	_, _ = fmt.Fprintf(w, "---\n\n%.1fms | %d files checked | %d/%d tools matched%s\n",
		r.Stats.DurationMS, r.Stats.FilesChecked, r.Stats.ToolsMatched, r.Stats.ToolsChecked, scanStatus(r.Stats, " | "))
}

func mdTruncatedList(w io.Writer, header string, items []string) {
	if len(items) == 0 {
		return
	}
	_, _ = fmt.Fprintf(w, "**%s:**\n\n", header)
	limit := min(len(items), maxDisplayItems)
	for _, item := range items[:limit] {
		_, _ = fmt.Fprintf(w, "- %s\n", sanitize(item))
	}
	if len(items) > maxDisplayItems {
		_, _ = fmt.Fprintf(w, "- ... and %d more\n", len(items)-maxDisplayItems)
	}
	_, _ = fmt.Fprintln(w)
}

func mdLanguages(w io.Writer, languages []brief.Detection) {
	if len(languages) == 0 {
		return
	}
	names := detectionNames(languages)
	if len(names) == 1 {
		_, _ = fmt.Fprintf(w, "**Language:** %s\n", names[0])
	} else {
		_, _ = fmt.Fprintf(w, "**Language:** %s (also: %s)\n", names[0], strings.Join(names[1:], ", "))
	}
}

func mdPackageManagers(w io.Writer, managers []brief.Detection) {
	for _, pm := range managers {
		line := pm.Name
		if pm.Command != nil {
			line += " (`" + sanitizeLine(pm.Command.Run) + "`)"
		}
		_, _ = fmt.Fprintf(w, "**Package Manager:** %s\n", line)
		if pm.Lockfile != "" {
			_, _ = fmt.Fprintf(w, "Lockfile: %s\n", pm.Lockfile)
		}
	}
}

func mdDependencySummary(w io.Writer, deps []brief.DepInfo) {
	if s := depSummary(deps); s != "" {
		_, _ = fmt.Fprintf(w, "Dependencies: %s\n", s)
	}
}

func mdScripts(w io.Writer, scripts []brief.Script) {
	if len(scripts) == 0 {
		return
	}
	_, _ = fmt.Fprintln(w)
	source := scripts[0].Source
	_, _ = fmt.Fprintf(w, "## Scripts (%s)\n\n", source)
	_, _ = fmt.Fprintln(w, "| Name | Command |")
	_, _ = fmt.Fprintln(w, "|------|---------|")
	for _, s := range scripts {
		if s.Source != source {
			_, _ = fmt.Fprintf(w, "\n## Scripts (%s)\n\n", s.Source)
			_, _ = fmt.Fprintln(w, "| Name | Command |")
			_, _ = fmt.Fprintln(w, "|------|---------|")
			source = s.Source
		}
		_, _ = fmt.Fprintf(w, "| %s | `%s` |\n", sanitize(s.Name), sanitize(s.Run))
	}
	_, _ = fmt.Fprintln(w)
}

func mdTools(w io.Writer, tools map[string][]brief.Detection, verbose bool) {
	if !hasAnyTools(tools) {
		return
	}

	_, _ = fmt.Fprintf(w, "\n## Tools\n\n")
	_, _ = fmt.Fprintln(w, "| Category | Tool | Command | Config |")
	_, _ = fmt.Fprintln(w, "|----------|------|---------|--------|")

	for _, cat := range CategoryOrder {
		label := CategoryLabels[cat]
		if label == "" {
			label = cat
		}
		dets, ok := tools[cat]
		if !ok {
			continue
		}
		mdToolRows(w, label, dets)
	}

	// Print any categories not in the fixed order
	for cat, dets := range tools {
		if CategoryLabels[cat] != "" {
			continue
		}
		mdToolRows(w, cat, dets)
	}

	if verbose {
		mdToolLinks(w, tools)
	}

	_, _ = fmt.Fprintln(w)
}

func hasAnyTools(tools map[string][]brief.Detection) bool {
	for _, dets := range tools {
		if len(dets) > 0 {
			return true
		}
	}
	return false
}

func mdToolRows(w io.Writer, label string, dets []brief.Detection) {
	for _, t := range dets {
		cmd := ""
		if t.Command != nil {
			cmd = "`" + sanitize(t.Command.Run) + "`"
		}
		config := ""
		if len(t.ConfigFiles) > 0 {
			config = sanitize(strings.Join(t.ConfigFiles, ", "))
		}
		_, _ = fmt.Fprintf(w, "| %s | %s | %s | %s |\n", label, t.Name, cmd, config)
	}
}

func mdToolLinks(w io.Writer, tools map[string][]brief.Detection) {
	_, _ = fmt.Fprintln(w)
	for _, cat := range CategoryOrder {
		dets, ok := tools[cat]
		if !ok {
			continue
		}
		for _, t := range dets {
			if t.Homepage == "" && t.Docs == "" {
				continue
			}
			_, _ = fmt.Fprintf(w, "**%s:**", t.Name)
			if t.Homepage != "" {
				_, _ = fmt.Fprintf(w, " [homepage](%s)", t.Homepage)
			}
			if t.Docs != "" {
				_, _ = fmt.Fprintf(w, " [docs](%s)", t.Docs)
			}
			_, _ = fmt.Fprintln(w)
		}
	}
}

func mdStyle(w io.Writer, style *brief.StyleInfo) {
	if style == nil {
		return
	}
	var parts []string
	if style.Indentation != "" {
		s := style.Indentation
		if style.IndentSource != "" {
			s += " (" + style.IndentSource + ")"
		}
		parts = append(parts, s)
	}
	if style.LineEnding != "" {
		parts = append(parts, style.LineEnding)
	}
	if style.TrailingNewline != nil {
		if *style.TrailingNewline {
			parts = append(parts, "trailing newline")
		} else {
			parts = append(parts, "no trailing newline")
		}
	}
	if len(parts) > 0 {
		_, _ = fmt.Fprintf(w, "**Style:** %s\n", strings.Join(parts, " | "))
	}
}

func mdLayout(w io.Writer, layout *brief.LayoutInfo) {
	if layout == nil {
		return
	}
	var parts []string
	if len(layout.SourceDirs) > 0 {
		parts = append(parts, "source: "+joinDirs(layout.SourceDirs))
	}
	if len(layout.TestDirs) > 0 {
		parts = append(parts, "test: "+joinDirs(layout.TestDirs))
	}
	if len(parts) > 0 {
		_, _ = fmt.Fprintf(w, "**Layout:** %s\n", strings.Join(parts, " | "))
	}
}

func mdPlatforms(w io.Writer, platforms *brief.PlatformInfo) {
	if platforms == nil {
		return
	}
	_, _ = fmt.Fprintln(w)
	for _, name := range sortedKeys(platforms.CIMatrixVersions) {
		_, _ = fmt.Fprintf(w, "**Platforms:** %s %s (CI matrix)\n", name, sanitize(strings.Join(platforms.CIMatrixVersions[name], ", ")))
	}
	for _, file := range sortedKeys(platforms.RuntimeVersionFiles) {
		_, _ = fmt.Fprintf(w, "- %s: %s\n", sanitize(file), sanitize(platforms.RuntimeVersionFiles[file]))
	}
	if len(platforms.CIMatrixOS) > 0 {
		_, _ = fmt.Fprintf(w, "- OS: %s (CI matrix)\n", sanitize(strings.Join(platforms.CIMatrixOS, ", ")))
	}
}

func mdResources(w io.Writer, res *brief.ResourceInfo) {
	if res == nil || res.Empty() {
		return
	}
	_, _ = fmt.Fprintln(w)
	_, _ = fmt.Fprintln(w, "**Resources:**")
	mdResource(w, res.Readme)
	mdResource(w, res.Changelog)
	mdResource(w, res.Roadmap)
	if res.License != "" {
		label := res.License
		if res.LicenseType != "" {
			label += " (" + res.LicenseType + ")"
		}
		_, _ = fmt.Fprintf(w, "- %s\n", label)
	}
	mdResourceGroup(w, "Legal", res.Legal)
	mdResourceGroup(w, "Community", res.Community)
	mdResourceGroup(w, "Security", res.Security)
	mdResourceGroup(w, "Metadata", res.Metadata)
	mdResourceGroup(w, "Agents", res.Agents)
	mdTemplates(w, res.Templates)
}

func mdTemplates(w io.Writer, t *brief.TemplateInfo) {
	if t.Empty() {
		return
	}
	_, _ = fmt.Fprintln(w, "- Templates:")
	for _, p := range t.Issue {
		_, _ = fmt.Fprintf(w, "  - issue: %s\n", sanitize(p))
	}
	for _, p := range t.PullRequest {
		_, _ = fmt.Fprintf(w, "  - pull request: %s\n", sanitize(p))
	}
	if t.Config != "" {
		_, _ = fmt.Fprintf(w, "  - config: %s\n", sanitize(t.Config))
	}
}

func mdResource(w io.Writer, path string) {
	if path != "" {
		_, _ = fmt.Fprintf(w, "- %s\n", sanitize(path))
	}
}

func mdResourceGroup(w io.Writer, label string, group map[string]string) {
	if len(group) == 0 {
		return
	}
	_, _ = fmt.Fprintf(w, "- %s:\n", label)
	for _, k := range sortedKeys(group) {
		_, _ = fmt.Fprintf(w, "  - %s\n", sanitize(group[k]))
	}
}

func mdSkills(w io.Writer, skills []brief.Skill) {
	if len(skills) == 0 {
		return
	}
	_, _ = fmt.Fprintln(w)
	_, _ = fmt.Fprintln(w, "**Skills:**")
	for _, s := range skills {
		line := s.Name
		if s.Description != "" {
			line += " — " + s.Description
		}
		_, _ = fmt.Fprintf(w, "- %s `%s`\n", sanitize(line), sanitize(s.Path))
	}
}

func mdGit(w io.Writer, git *brief.GitInfo) {
	if git == nil {
		return
	}
	_, _ = fmt.Fprintln(w)
	if git.Branch != "" {
		_, _ = fmt.Fprintf(w, "**Git:** branch `%s`", sanitize(git.Branch))
		if git.DefaultBranch != "" && git.DefaultBranch != git.Branch {
			_, _ = fmt.Fprintf(w, " (default: `%s`)", sanitize(git.DefaultBranch))
		}
		if git.CommitCount > 0 {
			_, _ = fmt.Fprintf(w, " — %d commits", git.CommitCount)
		}
		_, _ = fmt.Fprintln(w)
	}
	for _, name := range sortedKeys(git.Remotes) {
		_, _ = fmt.Fprintf(w, "- %s: %s\n", sanitize(name), sanitize(git.Remotes[name]))
	}
}

func mdLines(w io.Writer, lines *brief.LineCount) {
	if lines == nil {
		return
	}
	_, _ = fmt.Fprintf(w, "\n**Lines:** %d code, %d files (%s)\n",
		lines.TotalLines, lines.TotalFiles, lines.Source)
}

func mdEnrichment(w io.Writer, e *brief.EnrichmentInfo) {
	if e == nil {
		return
	}
	if e.Repo != nil && e.Repo.Scorecard > 0 {
		_, _ = fmt.Fprintf(w, "\n**Scorecard:** %.1f/10 (%s)\n", e.Repo.Scorecard, e.Repo.ScorecardDate)
	}
	if len(e.RuntimeEOL) > 0 {
		_, _ = fmt.Fprintln(w)
		for name, eol := range e.RuntimeEOL {
			_, _ = fmt.Fprintf(w, "**Runtime:** %s\n", enrichmentRuntimeLine(name, eol))
		}
	}
	for _, pkg := range e.Packages {
		_, _ = fmt.Fprintf(w, "\n**Published:** %s (%s)\n", pkg.Name, pkg.Ecosystem)
		for _, line := range packageDetailLines(pkg) {
			_, _ = fmt.Fprintf(w, "- %s\n", line)
		}
	}
}

// MissingMarkdown writes the missing report in markdown format.
func MissingMarkdown(w io.Writer, r *brief.MissingReport) {
	if len(r.Missing) == 0 {
		_, _ = fmt.Fprintln(w, "No missing recommended tooling detected.")
		return
	}

	_, _ = fmt.Fprintf(w, "**Detected:** %s\n\n", strings.Join(r.Ecosystems, ", "))
	_, _ = fmt.Fprintf(w, "## Missing recommended tooling\n\n")
	_, _ = fmt.Fprintln(w, "| Category | Suggested | Command | Docs |")
	_, _ = fmt.Fprintln(w, "|----------|-----------|---------|------|")

	for _, m := range r.Missing {
		suggested := ""
		if m.Suggested != "" {
			suggested = m.Suggested
		}
		cmd := ""
		if m.SuggestedCmd != "" {
			cmd = "`" + sanitize(m.SuggestedCmd) + "`"
		}
		docs := ""
		if m.Docs != "" {
			docs = sanitize(m.Docs)
		}
		_, _ = fmt.Fprintf(w, "| %s | %s | %s | %s |\n", m.Label, suggested, cmd, docs)
	}
}

// ThreatMarkdown writes the threat report in markdown format.
func ThreatMarkdown(w io.Writer, r *brief.ThreatReport) {
	if len(r.Ecosystems) > 0 {
		_, _ = fmt.Fprintf(w, "**Detected:** %s\n\n", strings.Join(r.Ecosystems, ", "))
	}

	if len(r.Threats) == 0 {
		_, _ = fmt.Fprintln(w, "No threat categories match the detected stack.")
		return
	}

	_, _ = fmt.Fprintln(w, "| Threat | CWE | OWASP | Introduced by |")
	_, _ = fmt.Fprintln(w, "|--------|-----|-------|---------------|")
	for _, t := range r.Threats {
		_, _ = fmt.Fprintf(w, "| %s | %s | %s | %s |\n",
			t.Title, t.CWE, t.OWASP, strings.Join(t.IntroducedBy, ", "))
	}
}

// SinksMarkdown writes the sink report in markdown format.
func SinksMarkdown(w io.Writer, r *brief.SinkReport) {
	if len(r.Sinks) == 0 {
		_, _ = fmt.Fprintln(w, "No sink data available for detected tools.")
		return
	}

	_, _ = fmt.Fprintln(w, "| Tool | Symbol | Threat | CWE |")
	_, _ = fmt.Fprintln(w, "|------|--------|--------|-----|")
	for _, s := range r.Sinks {
		_, _ = fmt.Fprintf(w, "| %s | `%s` | %s | %s |\n", s.Tool, s.Symbol, s.Threat, s.CWE)
	}
}

// ArtifactMarkdown writes the artifact report in Markdown format.
func ArtifactMarkdown(w io.Writer, a *brief.Artifact) {
	text := func(value string) string {
		value = strings.Map(func(r rune) rune {
			if unicode.Is(unicode.Cf, r) {
				return -1
			}
			return r
		}, sanitizeLine(value))
		return strings.ReplaceAll(escapeMarkdown(value), "#", `\#`)
	}
	list := func(header string, values []string) {
		items := make([]string, len(values))
		for i, value := range values {
			items[i] = text(value)
		}
		mdTruncatedList(w, header, items)
	}
	field := func(label, value string) {
		if value != "" {
			_, _ = fmt.Fprintf(w, "**%s:** %s\n\n", label, text(value))
		}
	}
	_, _ = fmt.Fprintf(w, "# brief %s — %s\n\n", text(a.Version), text(a.Path))
	field("Format", a.Format)
	field("SHA256", a.SHA256)
	if a.Entries > 0 {
		_, _ = fmt.Fprintf(w, "**Entries:** %d files, %d native objects\n\n", a.Entries, len(a.NativeObjects))
	}

	for _, obj := range a.NativeObjects {
		_, _ = fmt.Fprintf(w, "## Object: %s\n\n", text(obj.Path))
		field("Format", obj.Format)
		field("Architecture", obj.Arch)
		field("SOName", obj.SOName)
		list("Producers", obj.Producer)
		list("Needed", obj.Needed)
		if obj.Go != nil {
			field("Go", obj.Go.Version)
			field("Go path", obj.Go.Path)
			field("Go main", obj.Go.Main)
			list("Go dependencies", obj.Go.Deps)
		}
		for _, hint := range obj.Static {
			label := hint.Library
			if hint.Version != "" {
				label += " " + hint.Version
			}
			field("Static (low confidence)", label)
			field("Matched text", hint.Match)
		}
	}
	_, _ = fmt.Fprintf(w, "---\n\n%.1fms\n", a.DurationMS)
}

func escapeMarkdown(value string) string {
	return strings.NewReplacer(
		"\\", "\\\\", "`", "\\`", "*", "\\*", "_", "\\_", "[", "\\[", "]", "\\]",
		"<", "&lt;", ">", "&gt;", "&", "&amp;", "|", "\\|",
	).Replace(value)
}
