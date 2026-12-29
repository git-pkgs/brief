package detect

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDependencyManifestPaths(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "Cargo.toml", `[workspace]
members = ["crates/app"]
`)
	writeFile(t, dir, "crates/app/Cargo.toml", `[package]
name = "app"
version = "0.1.0"
[dependencies]
serde = "1"
`)
	for _, path := range []string{"Cargo.lock", "crates/app/Cargo.lock"} {
		writeFile(t, dir, path, `version = 4
[[package]]
name = "serde"
version = "1.0.219"
source = "registry+https://github.com/rust-lang/crates.io-index"
`)
	}
	report := runOn(t, dir)
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var output struct {
		Dependencies []struct {
			Name     string
			Manifest string
		}
	}
	if err := json.Unmarshal(data, &output); err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]int)
	for _, dep := range output.Dependencies {
		if dep.Name == "serde" {
			seen[dep.Manifest]++
		}
	}
	for _, path := range []string{"Cargo.lock", "crates/app/Cargo.toml", "crates/app/Cargo.lock"} {
		if seen[path] != 1 {
			t.Errorf("expected one serde row from %q, got %v", path, seen)
		}
	}
	if seen[""] != 0 {
		t.Errorf("dependencies have no manifest: %s", data)
	}
}

func TestDependencySourceOverride(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "Cargo.toml", `[package]
name = "app"
version = "0.1.0"
[dependencies]
serde = "1"
forked = { git = "https://github.com/example/forked", branch = "patched" }
internal = { version = "0.2", registry = "corp" }
`)
	report := runOn(t, dir)
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var output struct {
		Dependencies []struct {
			Name   string
			Source *struct {
				Kind   string
				Value  string
				Branch string
			}
		}
	}
	if err := json.Unmarshal(data, &output); err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]*struct{ Kind, Value, Branch string })
	for _, dep := range output.Dependencies {
		byName[dep.Name] = dep.Source
	}
	if got := byName["serde"]; got != nil {
		t.Errorf("serde: expected no source override, got %+v", got)
	}
	if got := byName["forked"]; got == nil || got.Kind != "git" || got.Value != "https://github.com/example/forked" || got.Branch != "patched" {
		t.Errorf("forked: got %+v", got)
	}
	if got := byName["internal"]; got == nil || got.Kind != "registry" || got.Value != "corp" {
		t.Errorf("internal: got %+v", got)
	}
}

func TestLoadDepsSkipsAManifestOverTheByteLimit(t *testing.T) {
	old := manifestByteLimit
	manifestByteLimit = 1 << 10
	t.Cleanup(func() { manifestByteLimit = old })

	for _, tc := range []struct {
		name string
		size int64
		want bool
	}{
		{"exactly the limit", manifestByteLimit, true},
		{"one byte over", manifestByteLimit + 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"name":"app","dependencies":{"left-pad":"1.0.0"}}`
			dir := t.TempDir()
			writeFile(t, dir, "package.json", body+strings.Repeat(" ", int(tc.size)-len(body)))

			data, err := json.Marshal(runOn(t, dir))
			if err != nil {
				t.Fatal(err)
			}
			var output struct {
				Dependencies []struct{ Name string }
			}
			if err := json.Unmarshal(data, &output); err != nil {
				t.Fatal(err)
			}
			got := false
			for _, dep := range output.Dependencies {
				got = got || dep.Name == "left-pad"
			}
			if got != tc.want {
				t.Errorf("left-pad reported = %v, want %v: %s", got, tc.want, data)
			}
		})
	}
}

// A workspace root file over the limit must not be read whole to find its
// members: manifestPaths reads these files before loadDeps checks any length.
// Cargo.toml is covered by TestReadManifestEvidenceStopsAtTheByteLimit instead,
// because manifestPaths also finds every nested Cargo.toml on its own.
func TestLoadDepsDoesNotReadAWorkspaceRootOverTheByteLimit(t *testing.T) {
	old := manifestByteLimit
	manifestByteLimit = 1 << 10
	t.Cleanup(func() { manifestByteLimit = old })

	for _, tc := range []struct {
		name    string
		root    string
		body    string
		members map[string]string
		dep     string
	}{
		{
			name: "package.json workspaces",
			root: "package.json",
			body: `{"name":"root","workspaces":["packages/*"]}`,
			members: map[string]string{
				"packages/a/package.json": `{"name":"a","dependencies":{"left-pad":"1.0.0"}}`,
			},
			dep: "left-pad",
		},
		{
			name: "pnpm-workspace.yaml",
			root: "pnpm-workspace.yaml",
			body: "packages:\n  - 'packages/*'\n",
			members: map[string]string{
				"packages/a/package.json": `{"name":"a","dependencies":{"left-pad":"1.0.0"}}`,
			},
			dep: "left-pad",
		},
		{
			name: "go.work",
			root: "go.work",
			body: "go 1.22\n\nuse ./mod\n",
			members: map[string]string{
				"mod/go.mod": "module example.com/m\n\ngo 1.22\n\nrequire github.com/pkg/errors v0.9.1\n",
			},
			dep: "github.com/pkg/errors",
		},
	} {
		for _, size := range []struct {
			name string
			n    int
			want bool
		}{
			{"exactly the limit", int(manifestByteLimit), true},
			{"one byte over", int(manifestByteLimit) + 1, false},
		} {
			t.Run(tc.name+"/"+size.name, func(t *testing.T) {
				dir := t.TempDir()
				writeFile(t, dir, tc.root, tc.body+strings.Repeat(" ", size.n-len(tc.body)))
				for name, content := range tc.members {
					writeFile(t, dir, name, content)
				}

				data, err := json.Marshal(runOn(t, dir))
				if err != nil {
					t.Fatal(err)
				}
				var output struct {
					Dependencies []struct{ Name string }
				}
				if err := json.Unmarshal(data, &output); err != nil {
					t.Fatal(err)
				}
				got := false
				for _, dep := range output.Dependencies {
					got = got || dep.Name == tc.dep
				}
				if got != size.want {
					t.Errorf("%s reported = %v, want %v: %s", tc.dep, got, size.want, data)
				}
			})
		}
	}
}

func TestReadManifestEvidenceStopsAtTheByteLimit(t *testing.T) {
	old := manifestByteLimit
	manifestByteLimit = 1 << 10
	t.Cleanup(func() { manifestByteLimit = old })

	dir := t.TempDir()
	writeFile(t, dir, "at-limit.toml", strings.Repeat("x", int(manifestByteLimit)))
	writeFile(t, dir, "over-limit.toml", strings.Repeat("x", int(manifestByteLimit)+1))
	e := New(loadKB(t), dir)

	if data, ok := e.readManifestEvidence("at-limit.toml"); !ok || int64(len(data)) != manifestByteLimit {
		t.Errorf("at the limit: ok = %v, len = %d, want true, %d", ok, len(data), manifestByteLimit)
	}
	if data, ok := e.readManifestEvidence("over-limit.toml"); ok || data != nil {
		t.Errorf("one byte over: ok = %v, len = %d, want false, nil", ok, len(data))
	}
	if _, ok := e.readManifestEvidence("missing.toml"); ok {
		t.Error("a missing file reported ok")
	}
}

func TestReadEvidenceFileLimitReadsNoMoreThanTheLimit(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "big.txt", strings.Repeat("x", 100))
	e := New(loadKB(t), dir)
	data, err := e.readEvidenceFileLimit("big.txt", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 10 {
		t.Errorf("read %d bytes, want 10", len(data))
	}
}
