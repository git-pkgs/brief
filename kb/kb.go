// Package kb loads and queries the embedded TOML knowledge base.
package kb

import (
	"embed"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

const maxToolPathSignals = 64

// ToolDef is the parsed representation of a tool TOML file.
type ToolDef struct {
	Tool     ToolInfo     `toml:"tool"`
	Detect   DetectInfo   `toml:"detect"`
	Commands CommandInfo  `toml:"commands"`
	Config   ConfigInfo   `toml:"config"`
	Taxonomy Taxonomy     `toml:"taxonomy"`
	Security SecurityInfo `toml:"security"`
	Source   string       `toml:"-"` // filesystem path this was loaded from
}

// ToolInfo holds metadata about a tool.
type ToolInfo struct {
	Name        string `toml:"name"`
	Category    string `toml:"category"`
	Homepage    string `toml:"homepage"`
	Docs        string `toml:"docs"`
	Repo        string `toml:"repo"`
	Description string `toml:"description"`
	Default     bool   `toml:"default"` // preferred suggestion for this category in the ecosystem
}

// DetectInfo holds the detection primitives for a tool.
type DetectInfo struct {
	Files               []string            `toml:"files"`
	ExcludeFiles        []string            `toml:"exclude_files"`
	Dependencies        []string            `toml:"dependencies"`
	DevDependencies     []string            `toml:"dev_dependencies"`
	FileContains        map[string][]string `toml:"file_contains"`
	ExcludeFileContains map[string][]string `toml:"exclude_file_contains"`
	// ExcludeFilesContaining drops the match of an exact name in Files when the
	// file has one of these strings. FileContains is not affected.
	ExcludeFilesContaining map[string][]string `toml:"exclude_files_containing"`
	KeyExists              map[string][]string `toml:"key_exists"`
	YAMLResources          []YAMLResourceInfo  `toml:"yaml_resources"`
	Ecosystems             []string            `toml:"ecosystems"`
}

// YAMLResourceInfo identifies Kubernetes-style YAML resources by API group and
// optional kinds. Both fields are matched within the same YAML document.
type YAMLResourceInfo struct {
	APIGroups []string `toml:"api_groups"`
	Kinds     []string `toml:"kinds"`
}

// CommandInfo holds the commands associated with a tool.
type CommandInfo struct {
	Run          string   `toml:"run"`
	Alternatives []string `toml:"alternatives"`
}

// ConfigInfo holds paths to a tool's configuration files.
type ConfigInfo struct {
	Files    []string `toml:"files"`
	Lockfile string   `toml:"lockfile"`
}

// Taxonomy holds oss-taxonomy facet classifications for a tool.
// Term values are kebab-case IDs from github.com/ecosyste-ms/oss-taxonomy.
type Taxonomy struct {
	Role       []string `toml:"role"`
	Function   []string `toml:"function"`
	Layer      []string `toml:"layer"`
	Domain     []string `toml:"domain"`
	Audience   []string `toml:"audience"`
	Technology []string `toml:"technology"`
}

// Empty reports whether all facets are unset.
func (t Taxonomy) Empty() bool {
	return len(t.Role) == 0 && len(t.Function) == 0 && len(t.Layer) == 0 &&
		len(t.Domain) == 0 && len(t.Audience) == 0 && len(t.Technology) == 0
}

// Tags returns all facet values as facet:term strings, e.g. "role:framework".
// Used for matching against threat mappings.
func (t Taxonomy) Tags() []string {
	var tags []string
	for _, v := range t.Role {
		tags = append(tags, "role:"+v)
	}
	for _, v := range t.Function {
		tags = append(tags, "function:"+v)
	}
	for _, v := range t.Layer {
		tags = append(tags, "layer:"+v)
	}
	for _, v := range t.Domain {
		tags = append(tags, "domain:"+v)
	}
	for _, v := range t.Audience {
		tags = append(tags, "audience:"+v)
	}
	for _, v := range t.Technology {
		tags = append(tags, "technology:"+v)
	}
	return tags
}

// SecurityInfo holds security-relevant data for a tool.
type SecurityInfo struct {
	Threats []string `toml:"threats"` // explicit threat IDs beyond what taxonomy implies
	Sinks   []Sink   `toml:"sinks"`
}

// Sink is a known dangerous function or method in a tool.
type Sink struct {
	Symbol string `toml:"symbol"` // method/function name, e.g. "html_safe"
	Threat string `toml:"threat"` // threat ID from _threats.toml registry
	CWE    string `toml:"cwe"`    // optional, defaults from threat registry
	Note   string `toml:"note"`
}

// ThreatDef is a threat ID registered in _threats.toml.
type ThreatDef struct {
	ID    string `toml:"id"`
	CWE   string `toml:"cwe"`
	OWASP string `toml:"owasp"`
	Title string `toml:"title"`
}

// ThreatMapping maps a set of taxonomy tags to threat IDs.
// Match is conjunctive: a tool must carry all listed tags to trigger.
type ThreatMapping struct {
	Match   []string `toml:"match"`   // facet:term tags, all must be present
	Threats []string `toml:"threats"` // threat IDs that apply when matched
	Note    string   `toml:"note"`
}

// ScriptSourceDef defines how to extract scripts from a project file.
type ScriptSourceDef struct {
	Source SourceInfo `toml:"source"`
}

// SourceInfo holds metadata about a script source.
type SourceInfo struct {
	Name    string `toml:"name"`
	File    string `toml:"file"`
	Format  string `toml:"format"`  // "makefile", "json_scripts", "targets"
	Command string `toml:"command"` // prefix for run commands (e.g. "make", "just")
}

// ResourceDef defines a project resource to look for.
type ResourceDef struct {
	Resource ResourceInfo `toml:"resource"`
}

// ResourceInfo holds the detection rules for a resource file.
type ResourceInfo struct {
	Name      string   `toml:"name"`
	Field     string   `toml:"field"`     // JSON field name in output
	Group     string   `toml:"group"`     // optional group: legal, community, security, metadata, agents
	Patterns  []string `toml:"patterns"`  // file patterns to match
	Dirs      []string `toml:"dirs"`      // additional subdirectories to search (root is always searched first)
	Recursive bool     `toml:"recursive"` // search every project directory
}

// LayoutDef defines directory layout patterns to detect.
type LayoutDef struct {
	Layout LayoutRules `toml:"layout"`
}

// LayoutRules holds the layout detection rules.
type LayoutRules struct {
	SourceDirs  []string `toml:"source_dirs"`  // directories that indicate source
	TestDirs    []string `toml:"test_dirs"`    // directories that indicate tests
	ExcludeDirs []string `toml:"exclude_dirs"` // directories to skip during flat-layout inference
}

// StyleConfigDef defines style configuration files to check.
type StyleConfigDef struct {
	Style StyleRules `toml:"style"`
}

// StyleRules holds style detection rules.
type StyleRules struct {
	ConfigFiles []StyleConfigFile `toml:"config_files"`
	SampleExts  []string          `toml:"sample_extensions"` // extensions to sample for inference
	SampleLimit int               `toml:"sample_limit"`
}

// StyleConfigFile maps a config file to the style info it provides.
type StyleConfigFile struct {
	File       string `toml:"file"`
	Provides   string `toml:"provides"` // what it configures: "indentation", "all", etc.
	SourceName string `toml:"source_name"`
}

// RuntimeVersionDef defines runtime version files to detect.
type RuntimeVersionDef struct {
	Runtime RuntimeInfo `toml:"runtime"`
}

// RuntimeInfo holds detection rules for runtime version files.
type RuntimeInfo struct {
	Name  string   `toml:"name"`  // e.g. "Ruby", "Node"
	Files []string `toml:"files"` // e.g. [".ruby-version", ".tool-versions"]
}

// CIConfigDef defines CI configuration for matrix parsing.
type CIConfigDef struct {
	CI CIConfig `toml:"ci"`
}

// CIConfig holds CI parsing rules.
type CIConfig struct {
	Format     string            `toml:"format"`
	Files      []CIFilePattern   `toml:"files"`
	MatrixKeys map[string]string `toml:"matrix_keys"` // maps our key name to the CI matrix key
}

// CIFilePattern defines a file pattern for CI configs.
type CIFilePattern struct {
	Pattern string `toml:"pattern"`
}

// ManifestFileDef defines manifest files the dependency checker should look at.
type ManifestFileDef struct {
	Manifests ManifestInfo `toml:"manifests"`
}

// ManifestInfo lists manifest files for dependency detection. Exact names are
// looked up in each analysis root, globs are matched against the project's files.
type ManifestInfo struct {
	Files []string `toml:"files"`
}

// KnowledgeBase holds all loaded definitions.
type KnowledgeBase struct {
	Tools          []*ToolDef
	ByName         map[string]*ToolDef
	ByCategory     map[string][]*ToolDef
	Ecosystems     map[string][]*ToolDef
	ScriptSources  []ScriptSourceDef
	Resources      []ResourceDef
	Layouts        *LayoutDef
	StyleConfig    *StyleConfigDef
	Runtimes       []RuntimeVersionDef
	ManifestFiles  []string
	CIConfig       *CIConfigDef
	Threats        map[string]ThreatDef // threat ID -> definition
	ThreatMappings []ThreatMapping
}

// Load reads all TOML files from the embedded filesystem and returns a KnowledgeBase.
func Load(fsys embed.FS) (*KnowledgeBase, error) {
	base := &KnowledgeBase{
		ByName:     make(map[string]*ToolDef),
		ByCategory: make(map[string][]*ToolDef),
		Ecosystems: make(map[string][]*ToolDef),
		Threats:    make(map[string]ThreatDef),
	}

	err := fs.WalkDir(fsys, "knowledge", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(path) != ".toml" {
			return nil
		}

		data, err := fsys.ReadFile(path)
		if err != nil {
			return fmt.Errorf("reading %s: %w", path, err)
		}

		name := filepath.Base(path)

		// Route to the right parser based on filename convention.
		// Script sources use a _scripts prefix (e.g. _scripts.toml, _scripts_justfile.toml).
		switch {
		case strings.HasPrefix(name, "_scripts"):
			return base.loadScriptSource(data, path)
		case name == "_resources.toml":
			return base.loadResources(data, path)
		case name == "_layout.toml":
			return base.loadLayout(data, path)
		case name == "_style.toml":
			return base.loadStyle(data, path)
		case name == "_runtimes.toml":
			return base.loadRuntimes(data, path)
		case name == "_manifests.toml":
			return base.loadManifests(data, path)
		case name == "_ci.toml":
			return base.loadCIConfig(data, path)
		case name == "_threats.toml":
			return base.loadThreats(data, path)
		default:
			return base.loadTool(data, path)
		}
	})
	if err != nil {
		return nil, err
	}

	if err := base.Validate(); err != nil {
		return nil, fmt.Errorf("knowledge base validation: %w", err)
	}

	return base, nil
}

func (base *KnowledgeBase) loadTool(data []byte, path string) error {
	var def ToolDef
	if err := toml.Unmarshal(data, &def); err != nil {
		return fmt.Errorf("parsing %s: %w", path, err)
	}

	def.Source = path

	dir := filepath.Dir(path)
	ecosystem := filepath.Base(dir)

	ptr := &def
	base.Tools = append(base.Tools, ptr)
	base.ByName[def.Tool.Name] = ptr
	base.ByCategory[def.Tool.Category] = append(base.ByCategory[def.Tool.Category], ptr)

	if ecosystem != "_shared" {
		base.Ecosystems[ecosystem] = append(base.Ecosystems[ecosystem], ptr)
	}
	for _, eco := range def.Detect.Ecosystems {
		if eco != ecosystem {
			base.Ecosystems[eco] = append(base.Ecosystems[eco], ptr)
		}
	}

	return nil
}

func (base *KnowledgeBase) loadScriptSource(data []byte, path string) error {
	var def ScriptSourceDef
	if err := toml.Unmarshal(data, &def); err != nil {
		return fmt.Errorf("parsing %s: %w", path, err)
	}
	base.ScriptSources = append(base.ScriptSources, def)
	return nil
}

func (base *KnowledgeBase) loadResources(data []byte, path string) error {
	// Resources file contains an array of resource definitions
	var wrapper struct {
		Resources []ResourceDef `toml:"resources"`
	}
	if err := toml.Unmarshal(data, &wrapper); err != nil {
		return fmt.Errorf("parsing %s: %w", path, err)
	}
	base.Resources = append(base.Resources, wrapper.Resources...)
	return nil
}

func (base *KnowledgeBase) loadLayout(data []byte, path string) error {
	var def LayoutDef
	if err := toml.Unmarshal(data, &def); err != nil {
		return fmt.Errorf("parsing %s: %w", path, err)
	}
	base.Layouts = &def
	return nil
}

func (base *KnowledgeBase) loadStyle(data []byte, path string) error {
	var def StyleConfigDef
	if err := toml.Unmarshal(data, &def); err != nil {
		return fmt.Errorf("parsing %s: %w", path, err)
	}
	base.StyleConfig = &def
	return nil
}

func (base *KnowledgeBase) loadRuntimes(data []byte, path string) error {
	var wrapper struct {
		Runtimes []RuntimeVersionDef `toml:"runtimes"`
	}
	if err := toml.Unmarshal(data, &wrapper); err != nil {
		return fmt.Errorf("parsing %s: %w", path, err)
	}
	base.Runtimes = append(base.Runtimes, wrapper.Runtimes...)
	return nil
}

func (base *KnowledgeBase) loadManifests(data []byte, path string) error {
	var def ManifestFileDef
	if err := toml.Unmarshal(data, &def); err != nil {
		return fmt.Errorf("parsing %s: %w", path, err)
	}
	base.ManifestFiles = append(base.ManifestFiles, def.Manifests.Files...)
	return nil
}

func (base *KnowledgeBase) loadCIConfig(data []byte, path string) error {
	var def CIConfigDef
	if err := toml.Unmarshal(data, &def); err != nil {
		return fmt.Errorf("parsing %s: %w", path, err)
	}
	base.CIConfig = &def
	return nil
}

func (base *KnowledgeBase) loadThreats(data []byte, path string) error {
	var wrapper struct {
		Threats  []ThreatDef     `toml:"threats"`
		Mappings []ThreatMapping `toml:"mappings"`
	}
	if err := toml.Unmarshal(data, &wrapper); err != nil {
		return fmt.Errorf("parsing %s: %w", path, err)
	}
	for _, t := range wrapper.Threats {
		if _, dup := base.Threats[t.ID]; dup {
			return fmt.Errorf("%s: duplicate threat id %q", path, t.ID)
		}
		base.Threats[t.ID] = t
	}
	base.ThreatMappings = append(base.ThreatMappings, wrapper.Mappings...)
	return nil
}

// Validate checks cross-references in the loaded knowledge base.
// Called after Load to verify threat IDs in mappings and sinks resolve.
func (base *KnowledgeBase) Validate() error {
	for _, m := range base.ThreatMappings {
		for _, id := range m.Threats {
			if _, ok := base.Threats[id]; !ok {
				return fmt.Errorf("threat mapping %v references unknown threat id %q", m.Match, id)
			}
		}
	}
	for _, tool := range base.Tools {
		if err := validateToolPaths(tool); err != nil {
			return err
		}
		for _, id := range tool.Security.Threats {
			if _, ok := base.Threats[id]; !ok {
				return fmt.Errorf("%s: [security].threats references unknown threat id %q", tool.Source, id)
			}
		}
		for _, sink := range tool.Security.Sinks {
			if _, ok := base.Threats[sink.Threat]; !ok {
				return fmt.Errorf("%s: sink %q references unknown threat id %q", tool.Source, sink.Symbol, sink.Threat)
			}
		}
	}
	return nil
}

func validateToolPaths(tool *ToolDef) error {
	total := len(tool.Detect.Files) + len(tool.Detect.ExcludeFiles) +
		len(tool.Detect.FileContains) + len(tool.Detect.ExcludeFileContains) +
		len(tool.Detect.ExcludeFilesContaining) +
		len(tool.Detect.KeyExists) + len(tool.Detect.YAMLResources) + len(tool.Config.Files)
	if tool.Config.Lockfile != "" {
		total++
	}
	if total > maxToolPathSignals {
		return fmt.Errorf("%s: %d path signals exceeds limit of %d", tool.Source, total, maxToolPathSignals)
	}

	checkAll := func(field string, patterns []string) error {
		for _, pattern := range patterns {
			if err := validatePathPattern(pattern); err != nil {
				return fmt.Errorf("%s: %s pattern %q: %w", tool.Source, field, pattern, err)
			}
		}
		return nil
	}
	if err := checkAll("detect.files", tool.Detect.Files); err != nil {
		return err
	}
	if err := checkAll("detect.exclude_files", tool.Detect.ExcludeFiles); err != nil {
		return err
	}
	if err := checkAll("config.files", tool.Config.Files); err != nil {
		return err
	}
	if tool.Config.Lockfile != "" {
		if err := checkAll("config.lockfile", []string{tool.Config.Lockfile}); err != nil {
			return err
		}
	}
	for pattern := range tool.Detect.KeyExists {
		if HasGlobPattern(pattern) {
			return fmt.Errorf("%s: detect.key_exists pattern %q must name a specific file", tool.Source, pattern)
		}
		if err := checkAll("detect.key_exists", []string{pattern}); err != nil {
			return err
		}
	}
	for pattern := range tool.Detect.FileContains {
		if err := validateContentPath(tool, "detect.file_contains", pattern); err != nil {
			return err
		}
	}
	for pattern := range tool.Detect.ExcludeFileContains {
		if err := validateContentPath(tool, "detect.exclude_file_contains", pattern); err != nil {
			return err
		}
	}
	for file := range tool.Detect.ExcludeFilesContaining {
		if HasGlobPattern(file) || strings.HasSuffix(file, "/") || !slices.Contains(tool.Detect.Files, file) {
			return fmt.Errorf("%s: detect.exclude_files_containing %q must be an exact file listed in detect.files", tool.Source, file)
		}
	}
	return validateYAMLResources(tool.Source, tool.Detect.YAMLResources)
}

func validateYAMLResources(source string, resources []YAMLResourceInfo) error {
	for i, resource := range resources {
		if len(resource.APIGroups) == 0 {
			return fmt.Errorf("%s: detect.yaml_resources[%d].api_groups must not be empty", source, i)
		}
		for _, group := range resource.APIGroups {
			if strings.TrimSpace(group) == "" {
				return fmt.Errorf("%s: detect.yaml_resources[%d].api_groups must not contain empty values", source, i)
			}
		}
		for _, kind := range resource.Kinds {
			if strings.TrimSpace(kind) == "" {
				return fmt.Errorf("%s: detect.yaml_resources[%d].kinds must not contain empty values", source, i)
			}
		}
	}
	return nil
}

// validateContentPath keeps content checks to named files. Languages may also
// check every file of one extension, because some extensions are shared.
func validateContentPath(tool *ToolDef, field, pattern string) error {
	source := tool.Source
	if err := validatePathPattern(pattern); err != nil {
		return fmt.Errorf("%s: %s pattern %q: %w", source, field, pattern, err)
	}
	if strings.HasSuffix(pattern, "/") {
		return fmt.Errorf("%s: %s pattern %q must name a specific file", source, field, pattern)
	}
	if !HasGlobPattern(pattern) {
		return nil
	}
	base := path.Base(pattern)
	if ext, ok := strings.CutPrefix(base, "*."); ok && tool.Tool.Category == "language" && !HasGlobPattern(ext) {
		return nil
	}
	if HasGlobPattern(base) {
		return fmt.Errorf("%s: %s pattern %q must name a specific file", source, field, pattern)
	}
	return nil
}

func validatePathPattern(pattern string) error {
	if pattern == "" {
		return fmt.Errorf("must not be empty")
	}
	if strings.Contains(pattern, "\\") {
		return fmt.Errorf("must use forward slashes")
	}
	if path.IsAbs(pattern) {
		return fmt.Errorf("must stay within the project root")
	}
	trimmed := strings.TrimSuffix(pattern, "/")
	if trimmed == "" {
		return fmt.Errorf("must not be empty")
	}
	cleaned := path.Clean(trimmed)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return fmt.Errorf("must stay within the project root")
	}
	doublestar := 0
	for segment := range strings.SplitSeq(trimmed, "/") {
		if strings.Contains(segment, "**") {
			if segment != "**" {
				return fmt.Errorf("** must occupy a complete path segment")
			}
			doublestar++
			continue
		}
		if _, err := path.Match(segment, segment); err != nil {
			return fmt.Errorf("invalid glob: %w", err)
		}
	}
	if doublestar > 1 {
		return fmt.Errorf("must not contain more than one ** segment")
	}
	return nil
}

// ToolsForCategory returns all tools matching a category.
func (base *KnowledgeBase) ToolsForCategory(category string) []*ToolDef {
	return base.ByCategory[category]
}

// ToolsForEcosystem returns all tools for a given ecosystem.
func (base *KnowledgeBase) ToolsForEcosystem(ecosystem string) []*ToolDef {
	return base.Ecosystems[ecosystem]
}

// Resource returns the resource definition for a group and output field.
func (base *KnowledgeBase) Resource(group, field string) *ResourceInfo {
	for i := range base.Resources {
		resource := &base.Resources[i].Resource
		if resource.Group == group && resource.Field == field {
			return resource
		}
	}
	return nil
}

// Categories returns all known tool categories.
func (base *KnowledgeBase) Categories() []string {
	cats := make([]string, 0, len(base.ByCategory))
	for c := range base.ByCategory {
		cats = append(cats, c)
	}
	return cats
}

// AllEcosystems returns all known ecosystem names.
func (base *KnowledgeBase) AllEcosystems() []string {
	ecos := make([]string, 0, len(base.Ecosystems))
	for e := range base.Ecosystems {
		ecos = append(ecos, e)
	}
	return ecos
}

// HasGlobPattern checks if a pattern contains glob characters.
func HasGlobPattern(pattern string) bool {
	return strings.ContainsAny(pattern, "*?[")
}
