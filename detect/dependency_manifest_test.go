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
