package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGenerateWritesAPagePerCommand(t *testing.T) {
	dir := t.TempDir()
	if err := generate(dir, time.Unix(0, 0).UTC()); err != nil {
		t.Fatal(err)
	}
	for _, page := range []string{"brief.1", "brief-list.1", "brief-threat-model.1", "brief-completion.1", "brief-completion-bash.1"} {
		if _, err := os.Stat(filepath.Join(dir, page)); err != nil {
			t.Errorf("missing %s: %v", page, err)
		}
	}
}

func TestBuildDateUsesSourceDateEpoch(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1764547200")
	got, err := buildDate()
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2025, time.December, 1, 0, 0, 0, 0, time.UTC)
	if !got.Equal(want) || got.Location() != time.UTC {
		t.Fatalf("buildDate() = %v, want %v", got, want)
	}
}

func TestBuildDateRejectsInvalidEpoch(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "yesterday")
	if _, err := buildDate(); err == nil {
		t.Fatal("expected an error for a non-numeric SOURCE_DATE_EPOCH")
	}
}

func TestBuildDateDefaultsToNow(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "")
	before := time.Now().UTC()
	got, err := buildDate()
	if err != nil {
		t.Fatal(err)
	}
	if got.Before(before) || got.Location() != time.UTC {
		t.Fatalf("buildDate() = %v, want a UTC time at or after %v", got, before)
	}
}
