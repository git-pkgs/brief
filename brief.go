// Package brief detects a software project's toolchain, configuration,
// and conventions, then outputs a structured report.
package brief

import (
	"runtime/debug"
	"time"
)

// Version is set at build time via ldflags.
var Version = "dev"

func init() {
	if Version != "dev" {
		return
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		Version = bi.Main.Version
	}
}

// Confidence indicates how reliable a detection signal is.
type Confidence string

const (
	ConfidenceHigh   Confidence = "high"
	ConfidenceMedium Confidence = "medium"
	ConfidenceLow    Confidence = "low"
)

// Source indicates where a detected command came from.
type Source string

const (
	SourceProjectScript Source = "project_script"
	SourceKnowledgeBase Source = "knowledge_base"
	SourceConfigFile    Source = "config_file"
)

// Scope indicates the dependency scope.
type Scope = string

// Scope values for DepInfo.
const (
	ScopeRuntime     Scope = "runtime"
	ScopeDevelopment Scope = "development"
	ScopeTest        Scope = "test"
	ScopeBuild       Scope = "build"
)

// Command is a runnable command with provenance.
type Command struct {
	Run          string   `json:"run"`
	Alternatives []string `json:"alternatives,omitempty"`
	Source       Source   `json:"source"`
	InferredTool string   `json:"inferred_tool,omitempty"`
}

// Detection is a single detected tool or feature.
type Detection struct {
	Name             string     `json:"name"`
	Category         string     `json:"category"`
	Confidence       Confidence `json:"confidence"`
	Command          *Command   `json:"command,omitempty"`
	ConfigFiles      []string   `json:"config_files,omitempty"`
	Lockfile         string     `json:"lockfile,omitempty"`
	Homepage         string     `json:"homepage,omitempty"`
	Docs             string     `json:"docs,omitempty"`
	Repo             string     `json:"repo,omitempty"`
	Description      string     `json:"description,omitempty"`
	Taxonomy         *Taxonomy  `json:"taxonomy,omitempty"`
	DeclarationsOnly *bool      `json:"declarations_only,omitempty"`
}

// Taxonomy holds oss-taxonomy facet classifications carried through from
// the tool definition. Values are kebab-case term IDs.
type Taxonomy struct {
	Role       []string `json:"role,omitempty"`
	Function   []string `json:"function,omitempty"`
	Layer      []string `json:"layer,omitempty"`
	Domain     []string `json:"domain,omitempty"`
	Audience   []string `json:"audience,omitempty"`
	Technology []string `json:"technology,omitempty"`
}

// Script is a project-defined task (Makefile target, package.json script, etc.).
type Script struct {
	Name   string `json:"name"`
	Run    string `json:"run"`
	Source string `json:"source"` // e.g. "Makefile", "package.json"
}

// StyleInfo describes detected coding style conventions.
type StyleInfo struct {
	Indentation     string `json:"indentation,omitempty"`   // e.g. "2-space", "4-space", "tabs"
	IndentSource    string `json:"indent_source,omitempty"` // e.g. "editorconfig", "inferred"
	LineEnding      string `json:"line_ending,omitempty"`   // "LF" or "CRLF"
	TrailingNewline *bool  `json:"trailing_newline,omitempty"`
}

// LayoutInfo describes the project's file layout conventions.
type LayoutInfo struct {
	SourceDirs    []string `json:"source_dirs,omitempty"` // e.g. ["src/", "lib/", "app/"]
	TestDirs      []string `json:"test_dirs,omitempty"`   // e.g. ["spec/", "test/"]
	MirrorsSource bool     `json:"mirrors_source,omitempty"`
}

// PlatformInfo describes detected platforms and runtime versions.
type PlatformInfo struct {
	RuntimeVersionFiles map[string]string   `json:"runtime_version_files,omitempty"`
	CIMatrixVersions    map[string][]string `json:"ci_matrix_versions,omitempty"`
	CIMatrixOS          []string            `json:"ci_matrix_os,omitempty"`
}

// ResourceInfo describes project resource files. Paths are relative to the
// repository root.
type ResourceInfo struct {
	Readme      string `json:"readme,omitempty"`
	Changelog   string `json:"changelog,omitempty"`
	Roadmap     string `json:"roadmap,omitempty"`
	License     string `json:"license,omitempty"`
	LicenseType string `json:"license_type,omitempty"`

	Legal     map[string]string `json:"legal,omitempty"`
	Community map[string]string `json:"community,omitempty"`
	Security  map[string]string `json:"security,omitempty"`
	Metadata  map[string]string `json:"metadata,omitempty"`
	Agents    map[string]string `json:"agents,omitempty"`

	Templates    *TemplateInfo `json:"templates,omitempty"`
	Citation     *CitationInfo `json:"citation,omitempty"`
	Codemeta     *CodemetaInfo `json:"codemeta,omitempty"`
	BibTeX       *BibTeXInfo   `json:"bibtex,omitempty"`
	ReadmeBibTeX *BibTeXInfo   `json:"readme_bibtex,omitempty"`
}

// TemplateInfo lists issue and pull request templates the project provides so
// that contributors (and agents) can follow them. Paths are relative to the
// repository root. PullRequest also covers GitLab merge request templates.
type TemplateInfo struct {
	Issue       []string `json:"issue,omitempty"`
	PullRequest []string `json:"pull_request,omitempty"`
	Config      string   `json:"config,omitempty"`
}

// Empty reports whether no templates were found.
func (t *TemplateInfo) Empty() bool {
	return t == nil || (len(t.Issue) == 0 && len(t.PullRequest) == 0 && t.Config == "")
}

// Group returns the map for the named resource group, creating it if needed.
// Returns nil for unknown group names.
func (r *ResourceInfo) Group(name string) map[string]string {
	switch name {
	case "legal":
		if r.Legal == nil {
			r.Legal = map[string]string{}
		}
		return r.Legal
	case "community":
		if r.Community == nil {
			r.Community = map[string]string{}
		}
		return r.Community
	case "security":
		if r.Security == nil {
			r.Security = map[string]string{}
		}
		return r.Security
	case "metadata":
		if r.Metadata == nil {
			r.Metadata = map[string]string{}
		}
		return r.Metadata
	case "agents":
		if r.Agents == nil {
			r.Agents = map[string]string{}
		}
		return r.Agents
	}
	return nil
}

// Empty reports whether no resources were found.
func (r *ResourceInfo) Empty() bool {
	return r.Readme == "" && r.Changelog == "" && r.Roadmap == "" &&
		r.License == "" &&
		len(r.Legal) == 0 && len(r.Community) == 0 &&
		len(r.Security) == 0 && len(r.Metadata) == 0 &&
		len(r.Agents) == 0 && r.Templates.Empty() && r.Citation == nil && r.Codemeta == nil &&
		r.BibTeX == nil && r.ReadmeBibTeX == nil
}

// Skill is an agent skill the project provides: packaged instructions an AI
// coding agent can load on demand. Path is relative to the repository root.
type Skill struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Path        string `json:"path"`
	Format      string `json:"format"`
}

// GitInfo describes the git repository state.
type GitInfo struct {
	Branch        string            `json:"branch,omitempty"`
	DefaultBranch string            `json:"default_branch,omitempty"`
	Remotes       map[string]string `json:"remotes,omitempty"` // name -> URL
	CommitCount   int               `json:"commit_count,omitempty"`
}

// LineCount holds line count information.
type LineCount struct {
	TotalFiles int            `json:"total_files"`
	TotalLines int            `json:"total_lines"`
	ByLanguage map[string]int `json:"by_language,omitempty"`
	Source     string         `json:"source"` // "scc", "tokei", or "fallback"
}

// NotebookInfo contains bounded Jupyter source statistics, separate from line counters.
type NotebookInfo struct {
	Files        []NotebookFile `json:"files"`
	ReadBytes    int64          `json:"read_bytes"`
	SkippedFiles int            `json:"skipped_files"`
}

// NotebookFile describes code cells without returning code or saved outputs.
type NotebookFile struct {
	Path           string `json:"path"`
	Status         string `json:"status"`
	Language       string `json:"language,omitempty"`
	LanguageSource string `json:"language_source,omitempty"`
	CodeCells      int    `json:"code_cells"`
	CodeLines      int    `json:"code_lines"`
	CodeBytes      int    `json:"code_bytes"`
	OutputBytes    int    `json:"output_bytes"` // Serialized code-cell outputs JSON, including syntax and whitespace.
	FileBytes      int64  `json:"file_bytes"`
}

// Stats holds performance and coverage metrics from the detection run.
type Stats struct {
	Duration      time.Duration `json:"-"`
	DurationMS    float64       `json:"duration_ms"`
	FilesChecked  int           `json:"files_checked"`
	ToolsMatched  int           `json:"tools_matched"`
	ToolsChecked  int           `json:"tools_checked"`
	ScanEntries   int           `json:"scan_entries"`
	ScanTruncated bool          `json:"scan_truncated,omitempty"`
}

// DepInfo is a parsed dependency from a manifest file.
type DepInfo struct {
	Manifest string     `json:"manifest"` // project-relative source manifest or lockfile path
	Name     string     `json:"name"`
	Version  string     `json:"version,omitempty"`
	PURL     string     `json:"purl"`            // empty when the ecosystem has no Package URL type
	Scope    string     `json:"scope,omitempty"` // "runtime", "development", "test", "build"
	Direct   bool       `json:"direct"`
	Source   *DepSource `json:"source,omitempty"`
}

// DepSource preserves an explicit dependency source override from the
// manifest, e.g. a git URL or a named private registry. It is only set
// when the dependency is not fetched from the ecosystem's default registry.
type DepSource struct {
	Kind   string `json:"kind"` // "git", "registry", "path", "github", "url"
	Value  string `json:"value,omitempty"`
	Branch string `json:"branch,omitempty"`
	Tag    string `json:"tag,omitempty"`
	Ref    string `json:"ref,omitempty"`
	Rel    string `json:"rel,omitempty"`
}

// ManifestInfo describes a parsed project manifest or lockfile.
type ManifestInfo struct {
	Ecosystem string `json:"ecosystem"`
	Path      string `json:"path"`
	Kind      string `json:"kind"`
}

// EnrichmentInfo holds metadata fetched from external sources about the project itself.
type EnrichmentInfo struct {
	Repo       *RepoEnrichment        `json:"repo,omitempty"`
	Packages   []PublishedPackage     `json:"packages,omitempty"`
	RuntimeEOL map[string]*RuntimeEOL `json:"runtime_eol,omitempty"`
}

// RepoEnrichment holds metadata about the project's own repository.
type RepoEnrichment struct {
	Scorecard     float64 `json:"scorecard,omitempty"`
	ScorecardDate string  `json:"scorecard_date,omitempty"`
}

// PublishedPackage describes a package this repo publishes to a registry.
type PublishedPackage struct {
	Name                   string `json:"name"`
	Ecosystem              string `json:"ecosystem"`
	PURL                   string `json:"purl"`
	LatestVersion          string `json:"latest_version,omitempty"`
	License                string `json:"license,omitempty"`
	Description            string `json:"description,omitempty"`
	Downloads              int    `json:"downloads,omitempty"`
	DownloadsPeriod        string `json:"downloads_period,omitempty"`
	DependentPackagesCount int    `json:"dependent_packages_count,omitempty"`
	DependentReposCount    int    `json:"dependent_repos_count,omitempty"`
	RegistryURL            string `json:"registry_url,omitempty"`
}

// RuntimeEOL holds end-of-life status for a runtime version.
type RuntimeEOL struct {
	EOL       string `json:"eol,omitempty"` // date string or "true"/"false"
	Supported bool   `json:"supported"`
	LTS       bool   `json:"lts,omitempty"`
	Latest    string `json:"latest,omitempty"` // latest patch version
}

// ThreatReport is the output of brief threat-model.
type ThreatReport struct {
	Version    string       `json:"version"`
	Path       string       `json:"path"`
	Ecosystems []string     `json:"ecosystems"`
	Stack      []StackEntry `json:"stack"`
	Threats    []Threat     `json:"threats"`
}

// StackEntry is a detected tool that contributed to the threat model.
type StackEntry struct {
	Name     string    `json:"name"`
	Taxonomy *Taxonomy `json:"taxonomy,omitempty"`
}

// Threat is a threat category that applies to the project's stack.
type Threat struct {
	ID           string   `json:"id"`
	CWE          string   `json:"cwe,omitempty"`
	OWASP        string   `json:"owasp,omitempty"`
	Title        string   `json:"title"`
	IntroducedBy []string `json:"introduced_by"`
	Note         string   `json:"note,omitempty"`
}

// SinkReport is the output of brief sinks.
type SinkReport struct {
	Version string      `json:"version"`
	Path    string      `json:"path"`
	Sinks   []SinkEntry `json:"sinks"`
}

// SinkEntry is a known dangerous function in a detected tool.
type SinkEntry struct {
	Symbol string `json:"symbol"`
	Tool   string `json:"tool"`
	Threat string `json:"threat"`
	CWE    string `json:"cwe,omitempty"`
	Note   string `json:"note,omitempty"`
}

// MissingReport is the output of a brief missing analysis.
type MissingReport struct {
	Version    string            `json:"version"`
	Path       string            `json:"path"`
	Ecosystems []string          `json:"ecosystems"`
	Missing    []MissingCategory `json:"missing"`
}

// MissingCategory describes a tool category that has no detected tools
// despite the ecosystem having known tools for it.
type MissingCategory struct {
	Category     string `json:"category"`
	Label        string `json:"label"`
	Ecosystem    string `json:"ecosystem"`
	Suggested    string `json:"suggested"`
	SuggestedCmd string `json:"suggested_cmd,omitempty"`
	Description  string `json:"description,omitempty"`
	Docs         string `json:"docs,omitempty"`
}

// Report is the complete output of a brief analysis.
type Report struct {
	Version         string                 `json:"version"`
	Path            string                 `json:"path"`
	DiffRef         string                 `json:"diff_ref,omitempty"`
	DiffCommits     []string               `json:"diff_commits,omitempty"`
	ChangedFiles    []string               `json:"changed_files,omitempty"`
	Languages       []Detection            `json:"languages"`
	PackageManagers []Detection            `json:"package_managers"`
	Scripts         []Script               `json:"scripts,omitempty"`
	Tools           map[string][]Detection `json:"tools"`
	Style           *StyleInfo             `json:"style,omitempty"`
	Layout          *LayoutInfo            `json:"layout,omitempty"`
	Platforms       *PlatformInfo          `json:"platforms,omitempty"`
	Resources       *ResourceInfo          `json:"resources,omitempty"`
	Skills          []Skill                `json:"skills,omitempty"`
	Git             *GitInfo               `json:"git,omitempty"`
	Lines           *LineCount             `json:"lines,omitempty"`
	Notebooks       *NotebookInfo          `json:"notebooks,omitempty"`
	Manifests       []ManifestInfo         `json:"manifests,omitempty"`
	Dependencies    []DepInfo              `json:"dependencies,omitempty"`
	Enrichment      *EnrichmentInfo        `json:"enrichment,omitempty"`
	Stats           Stats                  `json:"stats"`
}
