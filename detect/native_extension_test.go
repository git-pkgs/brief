package detect

import "testing"

func TestNativeBridgeFixtures(t *testing.T) {
	for _, tt := range []struct{ fixture, tool string }{
		{"elixir-make-project", "elixir_make"},
		{"cc-crate-project", "cc"},
	} {
		t.Run(tt.tool, func(t *testing.T) {
			assertHighConfidenceToolDetected(t, runOn(t, "../testdata/"+tt.fixture), "native_extension", tt.tool)
		})
	}
}

func TestNativeBridgeSignals(t *testing.T) {
	for _, tt := range []struct{ tool, file, content string }{
		{"elixir_make", "mix.exs", "defmodule M do\n  def project, do: [compilers: [:elixir_make]]\nend\n"},
		{"elixir_make", "mix.exs", "defmodule M do\n  def deps, do: [{:elixir_make, \"~> 0.8\"}]\nend\n"},
		{"elixir_make", "mix.exs", "defmodule M do\n  def project, do: [compilers: [:elixir_make, :yecc] ++ Mix.compilers()]\nend\n"},
		{"cc", "Cargo.toml", "[package]\nname = \"a\"\n\n[build-dependencies]\ncc.workspace = true\n"},
		{"cc", "Cargo.toml", "[package]\nname = \"a\"\n\n[build-dependencies]\ncc=\"1\"\n"},
		{"cc", "Cargo.toml", "[package]\nname = \"a\"\n\n[build-dependencies.cc]\nversion = \"1\"\n"},
		{"cc", "Cargo.toml", "[package]\nname = \"a\"\n\n[dependencies.cc]\nversion = \"1\"\n"},
	} {
		t.Run(tt.tool+"/"+tt.content, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, dir, tt.file, tt.content)
			if tt.tool == "elixir_make" {
				writeFile(t, dir, "lib/m.ex", "")
			}
			if tt.tool == "cc" {
				writeFile(t, dir, "src/lib.rs", "")
			}
			assertHighConfidenceToolDetected(t, runOn(t, dir), "native_extension", tt.tool)
		})
	}
}

func TestNativeBridgeNearMiss(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"mix without elixir_make":  {"mix.exs": "defmodule M do\n  def deps, do: [{:elixir_make_helper, \"~> 1\"}]\nend\n", "lib/m.ex": ""},
		"cargo with similar crate": {"Cargo.toml": "[package]\nname = \"a\"\n\n[dependencies]\ncc-rs-fake = \"1\"\nccache = \"1\"\n", "src/lib.rs": ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for f, c := range files {
				writeFile(t, dir, f, c)
			}
			for _, tool := range runOn(t, dir).Tools["native_extension"] {
				switch tool.Name {
				case "elixir_make", "cc":
					t.Errorf("unexpected detection: %s", tool.Name)
				}
			}
		})
	}
}
